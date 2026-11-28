# SSA 流水线：从源码到汇编的 22 个快照

> 这份文档单独讲 `GOSSAFUNC=main.sum go build` 生成的 `ssa.html` 里那些列——每一列是什么、为什么存在、按什么顺序发生。
> 阅读前提：读完本教程第 05、06 章。

---

## 1. 这些"状态"是怎么来的

`GOSSAFUNC=函数名 go build` 会让编译器在**每个优化 pass 前后**把当前的 SSA 存进一张 HTML 表，每列一个状态。以配套示例的 `sum` 为例，生成的 `ssa.html` 正好 **22 列**：

| # | 列 | 说明 |
|---|---|---|
| 1 | `sources` | 源码本身（读的是文件里的真实代码） |
| 2 | `AST` | 其实是 IR（`buildssa-body`），SSA 的输入 |
| 3 | `before insert phis` | 线性 SSA，φ 还没插入 |
| 4 | `start` | 插入 φ 后的完整 SSA，第一个 pass 之前 |
| 5 | `number lines` | … |
| … | … | 第 5~21 列，共 **17 列**，装下全部 **60 个默认启用的 pass** |
| 22 | `genssa` | SSA → 机器指令（汇编） |

**这 22 列不全是 pass。** `sources`（源码展示）、`AST`（IR dump）、`before insert phis`（buildssa 内部的状态标记）、`start`（优化前初始态）、`genssa`（代码生成步骤，不属于 pass 表）这 5 列都不是 pass；其余 17 列才是 pass，装下了 `passes` 表里 60 个默认启用的 pass（表里共 63 条，其中 `insert resched checks`、`cpufeatures`、`rewrite tern` 三条默认禁用）。

> 列名里的 `--+--` 表示这一列**并排展示了多个 pass**：比如 `opt--+--zero-arg-cse--+--opt-deadcode--+--generic-cse` 就是四连拍。合并规则是**内容哈希**：`WritePhase` 每次对当前函数状态算一个哈希，连续几个 pass 如果没改变 SSA，就并进同一列省地方（见 `ssa/ssahtml/html.go` 的 `WritePhase`/`FlushPhases`）。所以合并结果因函数而异——优化机会多的函数列会更细。HTML 默认把一些列折叠了，点列头可以展开。

pass 的完整顺序定义在一张表里：

> 📌 `src/cmd/compile/internal/ssacompile/compile.go` · `var passes`

---

## 2. 一张图串起来

```mermaid
flowchart TD
    SRC["Go 源码"] --> IR["buildssa-body（IR）<br/>walk 之后的树"]
    IR --> PRE["before insert phis<br/>线性 SSA"]
    PRE --> PHI["插入 φ 节点<br/>汇合处的值版本合并"]
    PHI --> START["start<br/>完整 SSA：值 + 基本块 + φ"]

    subgraph P1["阶段 1：机器无关的整理与优化"]
        START --> A["number lines / copyelim / deadcode<br/>补行号、删冗余 Copy、删死代码"]
        A --> B["short circuit / decompose user"]
        B --> C["opt / cse / phiopt / nilcheckelim<br/>常量折叠、公共子表达式、φ 化简、消冗余 nil 检查"]
        C --> D["prove / divisible / divmod / known bits<br/>范围证明、除法优化、已知位分析"]
        D --> E["early fuse<br/>比较与分支合并"]
    end

    subgraph P2["阶段 2：调用、内存与写屏障"]
        E --> F["expand calls<br/>调用按 ABI 展开"]
        F --> G["decompose builtin / decompose addr<br/>拆复合操作、拆复杂寻址"]
        G --> H["mem2reg<br/>局部变量从内存提升为 SSA 值"]
        H --> I["sccp / late opt / branchelim<br/>条件常量传播、再优化、分支转条件移动"]
        I --> J["check bce / dse / memcombine<br/>边界检查、死存储消除、相邻访存合并"]
        J --> K["writebarrier<br/>给含指针的存储插入写屏障"]
    end

    subgraph P3["阶段 3：降级到目标机器"]
        K --> L["lower<br/>通用操作 → 目标架构指令"]
        L --> M["addressing modes / late lower / pair<br/>寻址模式、补充降级、指令配对"]
        M --> N["lowered cse / tighten / loop invariant<br/>降级后消重、缩短生命周期、循环不变量外提"]
    end

    subgraph P4["阶段 4：布局与分配"]
        N --> O["critical / layout / schedule<br/>拆关键边、排基本块顺序、排指令顺序"]
        O --> P["late nilcheck / flagalloc / regalloc<br/>消冗余 nil 检查、分配 flags、分配寄存器"]
        P --> Q["loop rotate / trim<br/>循环旋转、删空块"]
    end

    Q --> GEN["genssa<br/>SSA → 机器指令"]
    GEN --> ASM["汇编 → 目标文件"]
```

---

## 3. 每个阶段在干什么

### 阶段 0：构建 SSA（第 2~4 列）

| 列 | 谁写的 | 内容 |
|---|---|---|
| `AST` | `ir.FDumpList` | IR 树。注意列名叫 AST，其实是 `buildssa` 的输入 |
| `before insert phis` | `ssagen/ssa.go` 的 `buildssa` | 已经变成"值+基本块"，但控制流汇合处还没有 φ。简单局部变量此时已经是 SSA 值；不满足 SSA 条件的（如取过地址的）仍是内存读写 |
| `start` | `ssacompile.Compile` 开头 | `insertPhis()` 之后：每个汇合点有了 φ 节点，可以看成一个完整的、未优化的 SSA 程序 |

`sum` 的 `start`（真实 dump，节选）：

```text
  b1:
    v6 = Arg <int> {n} (n[int])
    v7 = Const64 <int> [0] (i[int], s[int])
    v15 = Const64 <int> [1]
    Plain -> b2
  b2: <- b1 b4
    v8  = Phi <int> v7 v16 (i[int])     ← 循环变量 i 的汇合
    v21 = Phi <int> v7 v13 (s[int])     ← 累加器 s 的汇合
    v9  = Copy <int> v6 (n[int])
    v10 = Less64 <bool> v8 v9
    If v10 -> b3 b5 (likely)
  b3: <- b2
    v11 = Copy <int> v21 (s[int])
    v12 = Copy <int> v8  (i[int])
    v13 = Add64 <int> v11 v12 (s[int])
    Plain -> b4
  b4: <- b3
    v14 = Copy <int> v12 (i[int])
    v16 = Add64 <int> v14 v15 (i[int])
    Plain -> b2
  b5: <- b2
    v17 = Copy <int> v21 (s[int])
    v19 = MakeResult <int,mem> v17 v18
    Ret v19
```

注意此时**没有寄存器**：`v1`、`v8` 都是虚拟值，`Copy` 满天飞，操作还是 `Less64`/`Add64` 这种"与机器无关"的形态。

### 阶段 1：机器无关的整理与优化

| 列 | 包括 | 干什么 | 类比 |
|---|---|---|---|
| `number lines` | numberLines | 给每个值补上源码行号（调试、内联位置） | 给工件贴标签 |
| `early phielim and copyelim` | copyelim | 删除冗余的复制和退化 φ | 合并重复的运单 |
| `early deadcode` | deadcode | 删掉刚生成就没用的代码 | 扔掉下料时的边角料 |
| `short circuit` | shortcircuit | 把 `&&`/`||` 规范化为更适合生成跳转的形式 | 统一接线方式 |
| `decompose user` | decomposeUser | 拆开用户层的复合值（多返回值 tuple 等） | 大件拆零 |
| `opt` 及其前后 | opt、zero arg cse、generic cse | 常量折叠、代数化简、强度削减、公共子表达式消除 | 合并重复工序 |
| `phiopt` | phiopt | 把 φ 化简成它的某个输入或条件选择 | 去掉多余的岔路口 |
| `nilcheckelim` | nilcheckelim | 消除重复/多余的 nil 检查 | 同一张票只查一次 |
| `prove` | prove | 条件与范围证明：证明分支必真、索引必在界内 | 提前验证，免现场检查 |
| `divisible` / `divmod` | 同名列 | 除法/取模优化（常量除法变乘法等） | 把慢工换成快工 |
| `known bits` | `ssa.KnownBits` | 计算每个值的"哪些位已知"，供后续判断 | 记录每个工件的已知尺寸 |
| `early fuse` | fuseEarly | 比较 + 分支合并为一条比较指令 | 两道工序并一道 |

### 阶段 2：调用、内存与写屏障

| 列 | 包括 | 干什么 | 类比 |
|---|---|---|---|
| `expand calls` | expandCalls | 把带参数的调用展开成 ABI 形式（参数进寄存器/栈、结果取出） | 按对方接口标准重新打包 |
| `decompose builtin` | postExpandCallsDecompose | 拆开内建函数产生的复合操作 | 拆包裹 |
| `decompose addr` | decomposeAddr（类似其他编译器的 SROA） | 把复杂的地址计算拆成可独立分配的小值 | 把大货拆成可上工位的小件 |
| `mem2reg` | mem2reg | **关键一步**：把局部变量的内存读写提升成 SSA 值，不再每次访存 | 把仓库取货改成手边常备 |
| `sccp` | sccp | 稀疏条件常量传播：条件恒定时折叠分支 | 已知结果就不走了 |
| `late opt` | opt | 再跑一次通用优化（mem2reg 之后有新机会） | 二次抛光 |
| `branchelim` | branchelim | 把"小分支"变成条件移动，减少跳转 | 去掉多余的岔口 |
| `check bce` | checkbce | 边界检查相关处理；配合 prove 消除可证明安全的检查 | 免检通道 |
| `dse` | dse | 死存储消除：写了但没人读的内存直接不写 | 没人取的货不发货 |
| `memcombine` | memcombine | 合并相邻的小内存访问成一条宽访问 | 小包裹拼成一件大件 |
| `writebarrier` | writebarrier | 给含指针的 `OpStore`/`OpMove`/`OpZero` 插入写屏障 | 涉指针的搬运必须登记 |

> 为什么 `writebarrier` 必须在 `lower` 之前：写屏障要识别 `OpStore` 这类"高级"内存操作；`lower` 之后它们已经变成目标架构的指令，语义不好再识别。

### 阶段 3：降级到目标机器

| 列 | 包括 | 干什么 | 类比 |
|---|---|---|---|
| `lower` | lower | **世界语 → 目标架构**：`Add64` 变 `ADDQ`、通用访存变带寻址模式的指令 | 标准工序翻译成本厂设备操作 |
| `addressing modes` | addressingModes | 合并"算地址 + 访存"为一类寻址模式（x86 的 `8(AX)`） | 把取货和搬运合成动作 |
| `late lower` | lateLower | 补一些只能在寄存器分配前做的降级 | 二次对表 |
| `pair` | pair | 指令配对（如相邻访存合并成一次宽操作） | 配套工具一起用 |
| `lowered deadcode for cse` / `lowered cse` | deadcode、cse | 降级后再清死代码、再做公共子表达式消除 | 翻译后再排版 |
| `thresholdLow` `elim unread autos` | elimUnreadAutos | 删掉从未被读取的自动变量槽 | 清空没人用的工位 |
| `tighten tuple selectors` | tightenTupleSelectors | 简化多返回值的选择访问 | 简化索引 |
| `checkLower` | checkLower | 断言：降级后不应再有遗留的高级操作（编译器自检） | 出厂检查 |
| `loop invariant` | licm | 循环不变量外提：循环里不变的计算挪到循环外 | 循环内不做重复计算 |
| `tighten` | tighten | 把值尽量挪到使用点附近，缩短生命周期 | 工件用完就撒手，别占工位 |
| `late deadcode` | deadcode | 再清一次 | 收尾清场 |
| `critical` | critical | 拆分关键边（regalloc 需要无关键边的 CFG 来实现 φ） | 给岔路编号 |
| `phi tighten` | phiTighten | 可重物化的 φ 参数挪到使用处 | 减少同时占用的工件 |
| `likelyadjust` | likelyadjust | 调整分支的"可能性"信息，供布局使用 | 按车流调红绿灯 |
| `layout` | layout | 排基本块的实际顺序（按概率，减少跳转） | 安排流水线顺序 |
| `schedule` | schedule | 排每个基本块内指令的顺序 | 排工序节拍 |

### 阶段 4：寄存器分配与收尾

| 列 | 包括 | 干什么 | 类比 |
|---|---|---|---|
| `late nilcheck` | nilcheckelim2 | 再消一轮冗余 nil 检查 | 最后一次查票 |
| `flagalloc` | flagalloc | 分配 x86 的 flags 寄存器（比较结果） | 分配专用工具 |
| `regalloc` | regalloc | **虚拟寄存器 → 物理寄存器/栈槽**，决定谁溢出 | 有限工位排班 |
| `loop rotate` | loopRotate | 循环旋转成"底部判断"形式，少一次跳转 | 把入口检查挪到出口 |
| `trim` | trim | 删掉为拆关键边而插入的空块 | 拆除临时围挡 |
| `genssa` | genssa | SSA → `obj.Prog` 机器指令 | 正式开工产出成品 |

---

## 4. 同一个 `sum`，优化前后对比

### start（阶段 0）vs trim 之后（阶段 4 末）

**start**：虚拟值、`Copy`、机器无关操作。

```text
  b2: <- b1 b4
    v8  = Phi <int> v7 v16 (i[int])
    v21 = Phi <int> v7 v13 (s[int])
    v9  = Copy <int> v6 (n[int])
    v10 = Less64 <bool> v8 v9
    If v10 -> b3 b5 (likely)
  b3: <- b2
    v11 = Copy <int> v21 (s[int])
    v12 = Copy <int> v8  (i[int])
    v13 = Add64 <int> v11 v12 (s[int])
```

**trim 之后**：真实寄存器（AX/CX/DX）、目标指令（`ADDQ`/`CMPQ`/`JGT`）、`Copy` 全没了、块顺序也被 `layout` 重排成 `b1 b4 b2 b5`：

```text
  b1:
    v6  = ArgIntReg <int> {n+0} [0] : AX
    v12 = MOVQconst <int> [0] : CX      ← i = 0
    v10 = MOVQconst <int> [0] : DX      ← s = 0
    Plain -> b2
  b4: <- b2
    v13 = ADDQ <int> v21 v8 : DX        ← s += i
    v16 = ADDQconst <int> [1] v8 : CX   ← i++
    Plain -> b2
  b2: <- b1 b4
    v8  = Phi <int> v12 v16 : CX
    v21 = Phi <int> v10 v13 : DX
    v17 = CMPQ <flags> v6 v8
    GT v17 -> b4 b5 (likely)            ← 条件反转，主体落到 b4
  b5: <- b2
    v14 = Copy <int> v21 : AX
    v19 = MakeResult <int,mem> v14 v1 : <>
    Ret v19
```

### genssa：从值到指令

最后一列 `genssa` 把每个值和生成的指令对应起来：

```text
 v12   00006 (20)  XORL  CX, CX        ← i = 0
 v10   00007 (20)  XORL  DX, DX        ← s = 0
 b1    00008 (20)  JMP   11
 v13   00009 (21)  ADDQ  CX, DX        ← s += i
 v16   00010 (20)  INCQ  CX            ← i++
 v17   00011 (20)  CMPQ  AX, CX        ← i < n
 b2    00012 (20)  JGT   9             ← 循环跳回
 v14   00013 (23)  MOVQ  DX, AX        ← 返回值放 AX
 b5    00014 (23)  RET
```

至此：源码 → IR → SSA → 寄存器化 → 机器指令，链条闭合。

---

## 5. 读 SSA 的符号表

| 记号 | 含义 |
|---|---|
| `v12` | 一个值（Value），编号就是创建顺序 |
| `b2` | 一个基本块（Block） |
| `Phi <int> v12 v16` | φ 节点：按来的路径选 v12 或 v16 |
| `Copy <int> v6` | 复制值（通常在寄存器分配前被消除） |
| `(20)` / `(-18)` / `(?)` | 源码行号；负号表示内联位置，`?` 表示无位置 |
| `: AX` / `: CX` | 已分配到的物理寄存器（regalloc 之后才出现） |
| `ArgIntReg {n+0} [0] : AX` | 参数通过整型寄存器 ABI 传入 |
| `MOVQconst` / `ADDQconst` | 带常量操作数的目标指令 |
| `DEAD` | 该值已无使用者，会被清掉 |
| `likely` | 分支可能性的提示（布局用） |

---

## 6. 排查问题该看哪一列

| 你怀疑的问题 | 先看这一列 | 关键字 |
|---|---|---|
| 变量为什么在栈上而不是寄存器 | `mem2reg` | 是否还有 `LocalAddr`/`Store` |
| 为什么多了边界检查 | `prove` → `check bce` | `IsInBounds` |
| 为什么多了写屏障 | `writebarrier` | `OpStoreWB`/`OpMoveWB` |
| 为什么有接口间接调用 | `start`（看 `CALLINTER`） | 去虚化是否成功（`-m` 日志） |
| 为什么死代码还在 | `deadcode` / `dse` | 看删没删 |
| 为什么寄存器溢出严重 | `tighten` → `regalloc` | `spill`/`: N(SP)` |
| 循环为什么比预期多条跳转 | `loop rotate` | 循环形态 |
| 为什么函数被内联了/没内联 | 内联日志（`-m`），不是 SSA 列 | `can inline`/`inlining call to` |

---

## 7. 两点补充

1. **不是每个 pass 都对每个函数有效**。简单函数（如 `sum`）走完全部 pass 只要微秒级；绝大多数 pass 发现"没得优化"就直接返回。
2. **列多不代表每列都重要**。学习时优先看 `start`、`opt`、`mem2reg`、`writebarrier`、`lower`、`layout`、`regalloc`、`genssa` 这几列，其余按需。

> 想脱离 HTML 看文本：`GOSSAFUNC='main.sum+' go build` 会把每个 pass 的 SSA 直接打到 stdout。
