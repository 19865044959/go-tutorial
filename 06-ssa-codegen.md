# 第 06 章 SSA 与机器码：给每个变量发工号

> **本章目标（60 分钟）**：理解 SSA 是什么、为什么优化器偏爱它、Go 的 pass 流水线长什么样，以及 SSA 如何变成汇编。
> **路线**：速通必读 ★★★（6.1~6.3），6.4 选读

---

## 6.1 类比：工号制与有限工位

### 工号制

传统写法里，一个变量可以被反复赋值：

```go
s = 0
s = s + i
s = s + 1
```

优化器每次看到 `s` 都要问："这是哪一次的 `s`？"——很累。

**SSA（Static Single Assignment，静态单赋值）**规定：**每个值只生一次，后续修改产生新名字**。

```text
s1 = 0
s2 = s1 + i1
s3 = s2 + 1
```

💡 **类比：工号制。** 1 号工件只生产一次；要改，就生产 1′ 号。质检员看到工号就能追溯来源，不用猜"这是上一批的还是这一批的"。

### 基本块与 φ 节点

控制流会分叉、汇合。汇合处需要一张"交接单"说明"我从哪条路来、带的是哪个版本的值"——这就是 **φ（phi）节点**。

💡 **类比：两条流水线汇合到总装车间。** φ 节点写：从 A 线来的工件用 3 号，从 B 线来的用 5 号。

```text
b1: i1 = 0; s1 = 0; goto b2
b2: i2 = φ(i1 from b1, i3 from b3)
    s2 = φ(s1 from b1, s3 from b3)
    if i2 < n goto b3 else b4
b3: s3 = s2 + i2
    i3 = i2 + 1
    goto b2
b4: return s2
```

这段就是 `sum` 循环的 SSA 形态：循环头 `b2` 用 φ 合并"初始值"和"上一轮的值"。

### 寄存器分配

SSA 假设寄存器无限多（虚拟寄存器）。真实 CPU 只有有限个寄存器。

💡 **类比：工位有限。** 车间有 16 个工位，同时开工的工件可能 30 个；调度员得决定谁先上工位、谁先放货架（栈槽）。这就是 `regalloc`。

---

## 6.2 IR → SSA：`buildssa`

`ssagen` 负责把 IR 函数变成 SSA：

```mermaid
flowchart LR
    A["IR 函数<br/>ir.Func"] --> B["buildssa<br/>划基本块、建 Value、插 φ"]
    B --> C["SSA 优化<br/>opt / cse / prove"]
    C --> D["lower<br/>降级为目标机器操作"]
    D --> E["regalloc<br/>虚拟寄存器 → 物理寄存器"]
    E --> F["genssa → obj<br/>机器指令"]
```

> 📌 `src/cmd/compile/internal/ssagen/ssa.go` · `buildssa`
> 📌 `src/cmd/compile/internal/ssagen/pgen.go` · `Compile`
> 📌 `src/cmd/compile/internal/ssacompile/compile.go` · `Compiler.Compile`

SSA 的三种核心数据结构：

| 结构 | 是什么 | 类比 |
|---|---|---|
| `ssa.Func` | 一个函数的 SSA 容器 | 一张施工总图 |
| `ssa.Block` | 基本块（一段顺序执行、末尾跳转的代码） | 一个施工段 |
| `ssa.Value` | 一个 SSA 值/操作 | 一个带工号的工件 |

> 📌 `src/cmd/compile/internal/ssa/func.go` · `Func`
> 📌 `src/cmd/compile/internal/ssa/block.go` · `Block`
> 📌 `src/cmd/compile/internal/ssa/value.go` · `Value`

---

## 6.3 pass 流水线：一条由几十道工序组成的装配线

`ssacompile` 里有一张 **pass 表**，编译器按顺序执行。节选（真实代码）：

```go
var passes = [...]ssa.Pass{
    {Name: "number lines", Fn: numberLines, Required: true},
    {Name: "early deadcode", Fn: deadcode},
    {Name: "opt", Fn: opt, Required: true},
    {Name: "generic cse", Fn: cse},
    {Name: "prove", Fn: prove},
    ...
    {Name: "writebarrier", Fn: writebarrier, Required: true},
    {Name: "lower", Fn: lower, Required: true},
    {Name: "late lower", Fn: lateLower, Required: true},
    ...
    {Name: "regalloc", Fn: regalloc, Required: true},
    {Name: "loop rotate", Fn: loopRotate},
    {Name: "trim", Fn: trim},
}
```

> 📌 `src/cmd/compile/internal/ssacompile/compile.go` · `var passes`

按职责分组：

| 组 | 代表 pass | 干什么 |
|---|---|---|
| 清理 | `deadcode`、`copyelim`、`phielim` | 删死代码、合并重复值 |
| 优化 | `opt`、`cse`、`prove`、`sccp` | 常量折叠、公共子表达式、范围证明 |
| 降级 | `expand calls`、`decompose`、`lower`、`late lower` | 把通用操作变成目标机器操作 |
| 分配 | `regalloc` | 虚拟寄存器 → 物理寄存器/栈槽 |
| 布局 | `layout`、`schedule` | 排布基本块、安排指令顺序 |
| 收尾 | `trim`、`tighten` | 删空块、把值挪近使用点 |

💡 **类比：施工流水线。** 先清理废料（deadcode），再合并重复工序（cse），然后按目标工厂的设备降级（lower），分配工位（regalloc），最后排工序顺序（schedule）。

**注意**：pass 顺序不是随便排的。比如 `writebarrier` 必须在 `lower` 之前——写屏障要用还没降级的高级操作来表达（第 09 章会讲）。

---

## 6.4 从 SSA 到汇编

### lower：世界语 → 某家工厂的设备语言

`lower` 把与机器无关的操作换成目标架构的指令。比如把"加法"变成 amd64 的 `ADDQ`，把"内存读取"变成带寻址模式的 `MOVQ`。

`lateLower` 再处理一些必须在寄存器分配前才能做的细节。

> 📌 `src/cmd/compile/internal/ssacompile/lower.go` · `lower`、`lateLower`

### regalloc：有限工位

经过 `lower` 后，虚拟寄存器数量可能远超真实寄存器。`regalloc` 决定：

- 哪些值留在寄存器；
- 哪些溢出（spill）到栈槽；
- 函数栈帧多大。

> 📌 `src/cmd/compile/internal/ssacompile/regalloc.go` · `regalloc`

### genssa → obj：写机器指令

最后 `genssa` 把 SSA 翻译成 `obj.Prog`（目标机器的指令描述），再写出目标文件。

> 📌 `src/cmd/compile/internal/ssagen/ssa.go` · `genssa`
> 📌 `src/cmd/internal/obj/link.go` · `type Prog struct`

### 进阶：`move` 的两种命运与写屏障责任

`walk` 负责把 `copy`、`append`、`map` 赋值、`chan` 收发这类"大操作"降级成 runtime 调用；而**赋值/移动**（`*dst = *src`、结构体/数组拷贝）的最终形态，要等到 `ssagen` 构造 SSA 时才决定，而且会分成**两条不同的路**。

#### 例：同一个 800 字节赋值，两种命运

新建 `examples/move`（配套示例），四个函数只差类型：

```go
type Big struct{ A [100]*int } // 800 字节，含指针：结构体
type Arr [100]*int             // 800 字节，含指针：数组
type SmallArr [2]*int          // 16 字节，含指针：小数组
type IntArr [100]int           // 800 字节，不含指针：数组

//go:noinline
func structMove(dst, src *Big) { *dst = *src }

//go:noinline
func arrayMove(dst, src *Arr) { *dst = *src }

//go:noinline
func smallArrayMove(dst, src *SmallArr) { *dst = *src }

//go:noinline
func intArrayMove(dst, src *IntArr) { *dst = *src }
```

观察：

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/move
go build -gcflags=-S -o /tmp/moveapp . 2>&1 | grep -E "TEXT main\.|CALL\s+runtime\.(wbMove|typedmemmove|memmove)"
```

本机实测结论：

| 类型 | 大小 | 最终调用的 runtime 函数 |
|---|---|---|
| `Big`（结构体） | 800B 含指针 | `wbMove` + 内联拷贝循环 |
| `Arr`（数组） | 800B 含指针 | `typedmemmove`（唯一调用） |
| `SmallArr`（数组） | 16B 含指针 | `wbMove` + 2 条 `MOVUPS` |
| `IntArr`（数组） | 800B **无**指针 | `memmove`（无屏障） |

**同样的 800 字节、同样的内存布局，结构体和数组走了完全不同的路。** 下面看为什么。

#### 命运一：`structMove` —— 编译器自己搬

`ssagen` 生成一条 `OpMove`（真实 SSA dump，`GOSSAFUNC=main.structMove`）：

```text
v9  = NilCheck dst
v8  = NilCheck src
v10 = Move <mem> {Big} [800] v9 v8 v1     ← Aux=类型, AuxInt=字节数
```

写屏障 pass 看到它：类型含指针、目标是解引用指针（可能在堆上）→ 升级并展开成：

```text
b1:
  v5  = Addr {runtime.writeBarrier}
  v12 = Load <uint32> v5
  v13 = Neq32 v12, 0
  If v13 -> b2 b3 (unlikely)          ← GC 没在标记 → 跳过屏障
b2:
  v16 = StaticCall {runtime.wbMove} (type:Big, dst, src)
  → b3
b3: <- b1 b2
  v18 = Phi <mem> v1 v17              ← 两条路汇合
  v20 = Move <mem> {Big} [800]        ← 拷贝本体，两条路都执行
  v10 = WBend <mem> v20               ← 屏障区结束标记（liveness 用）
```

`lower` 再把 `Move [800]` 降级成 `LoweredMoveLoop`，最终汇编（节选）：

```text
TESTB  AL, (BX)                    ; src 空指针检查
CMPL   runtime.writeBarrier(SB), $0
JEQ    copy                        ; 屏障关闭 → 直接拷
...
CALL   runtime.wbMove(SB)          ; ← 屏障（只登记，不搬）
...
copy:
MOVL   $12, CX                     ; 12 轮 × 64 字节 = 768
loop:
MOVUPS (BX), X14   ; MOVUPS X14, (AX)
MOVUPS 16(BX), X14 ; MOVUPS X14, 16(AX)
MOVUPS 32(BX), X14 ; MOVUPS X14, 32(AX)
MOVUPS 48(BX), X14 ; MOVUPS X14, 48(AX)
ADDQ   $64, BX ; ADDQ $64, AX ; DECL CX ; JNE loop
MOVUPS (BX), X14   ; MOVUPS X14, (AX)     ; 尾部 32 字节
MOVUPS 16(BX), X14 ; MOVUPS X14, 16(AX)
RET
```

要点：**屏障和搬运是两件事**。`wbMove` 只做 `bulkBarrierPreWrite`（告诉 GC"这片要改了"）；800 字节的拷贝永远是编译器生成的 SIMD 循环。

#### 命运二：`arrayMove` —— 外包给 runtime

`Arr` 是数组，`ssagen` 直接生成调用，不走 `OpMove`：

```text
StaticCall {runtime.typedmemmove} (type:Arr, dst, src)
```

写屏障 pass 找不到 `Move`/`Store`，什么都不做。汇编只有骨架：

```text
TESTB AL,(AX)                      ; dst 非空
TESTB AL,(BX)                      ; src 非空
MOVQ  BX, CX ; MOVQ AX, BX         ; 参数重排
LEAQ  type:main.Arr(SB), AX
CALL  runtime.typedmemmove(SB)     ; 搬运+屏障全在里面
RET
```

`typedmemmove` 内部（`runtime/mbarrier.go`）：

```go
if dst == src { return }
if writeBarrier.enabled && typ.Pointers() {
    bulkBarrierPreWrite(dst, src, typ.PtrBytes, typ)  // 屏障
}
memmove(dst, src, typ.Size_)                          // 搬运
```

#### 编译器怎么决定的

核心函数 `ssagen/ssa.go` 的 `moveWhichMayOverlap`：

```go
if mayOverlap && t.IsArray() && t.NumElem() > 1 &&
    !ssa.IsInlinableMemmove(dst, src, t.Size(), s.f.Config) {
    if t.HasPointers() {
        s.rtcall(ir.Syms.Typedmemmove, true, nil, s.reflectType(t), dst, src)
    } else {
        s.rtcall(ir.Syms.Memmove, true, nil, dst, src,
            s.constInt(types.Types[types.TUINTPTR], t.Size()))
    }
    return
}
store := s.newValue3I(ssaop.OpMove, types.TypeMem, t.Size(), dst, src, s.mem())
store.Aux = t
```

```mermaid
flowchart TD
    M["mem→mem 搬运<br/>*dst = *src"] --> Q1{"类型是数组<br/>且元素数 > 1？"}
    Q1 -- "否（结构体等）" --> OM["OpMove"]
    Q1 -- "是" --> Q2{"IsInlinableMemmove？<br/>≤16B 或 证明不相交"}
    Q2 -- "是" --> OM
    Q2 -- "否" --> Q3{"类型含指针？"}
    Q3 -- "是" --> TM["CALL typedmemmove<br/>内部自带屏障"]
    Q3 -- "否" --> MM["CALL memmove<br/>无需屏障"]
    OM --> WB{"WB pass：<br/>含指针且目标不在栈上？"}
    WB -- "是" --> OMWB["OpMoveWB → wbMove + OpMove"]
    WB -- "否" --> OM2["纯 OpMove 拷贝"]
```

三个条件逐条解释：

1. **`mayOverlap`**：只有 `*x = *y` 两边都是解引用时才可能为 true。
2. **`t.IsArray() && NumElem > 1`**：**关键的一条**——部分重叠只可能发生在数组上。Go 允许切片转数组指针：
   ```go
   var a [3]int
   p := (*[2]int)(a[:])   // p 指 a[0..1]
   q := (*[2]int)(a[1:])  // q 指 a[1..2]
   *p = *q                // 部分重叠！
   ```
   用"先读后写"的直线拷贝，第二段读会读到已被覆盖的数据；`memmove` 会判断方向、必要时反序拷贝。结构体不存在这个问题——两个同类型结构体要么完全不相交，要么完全同一地址。
3. **`IsInlinableMemmove`**：amd64 的规则是 `sz <= 16 || (sz < 1024 && 证明不相交)`（`ssa/rewrite.go`）。`SmallArr` 只有 16 字节，属于第一种，仍可内联；`Arr` 800 字节但参数指针证明不了不相交，只能外包。**为什么小尺寸可以内联？** 因为小 Move 保证"所有 load 在 store 之前"完成，重叠也安全。

#### 写屏障 pass 只处理它看得见的东西

- `OpStore` / `OpMove` / `OpZero`，类型含指针且目标不在栈上 → 标记为 `OpStoreWB` / `OpMoveWB` / `OpZeroWB`；
- `OpMoveWB` 展开成 `wbMove(typ, dst, src)` + 原始 `OpMove`；`OpStoreWB` 插入屏障调用 + 原始 `OpStore`；
- 对 `typedmemmove` 这种 CALL，pass 看不到函数内部——屏障由 runtime 函数自己负责。

**一句话原则：谁写下最终的内存写入，谁负责写屏障。** 编译器生成 `OpMove`，它插屏障；生成了 CALL，被调函数插。

> ⚠️ 网上有些笔记写 `saaCheckMove` / `saaCheckStore`，本树里搜不到这两个函数；WB 的展开就是 `wbMove` / `wbZero` + 原始 `OpMove` / `OpZero`。另外，`walk` 产出 runtime 调用时有条件：`copy` 只有元素含指针才走 `typedslicecopy`，`append` 只有容量不足才 `growslice`，`map` 扩容在 runtime 的 `mapassign` 内部完成。

---

## 6.5 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

### 🧪 6-A 看 SSA 的每一步（本教程最有用的工具）

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/pipeline
GOSSAFUNC=main.sum go build -o /tmp/pipeline .
```

本机实测输出：

```text
# example.com/pipeline
dumped SSA for sum,1 to ./ssa.html
```

打开 `ssa.html`：

- 左侧是源码；
- 中间是每个 pass 的 SSA 快照；
- 点源码任意一行，会高亮它在每个阶段对应的 SSA 值。

建议重点看 `buildssa`（初始 φ）、`opt`（常量折叠）、`lower`（指令降级）、`regalloc`（寄存器分配）四个阶段。

### 🧪 6-B 看最终汇编

```bash
go build -gcflags=-S -o /tmp/pipeline . 2>&1 | sed -n '/^main\.sum /,/RET/p'
```

第 02 章已经看过一次。现在你能读懂更多：

```text
main.sum STEXT nosplit size=21 align=0x0 args=0x8 locals=0x0 funcid=0x0
    0x0000 00000 (main.go:20)    XORL    CX, CX
    0x0006 00006 (main.go:21)    ADDQ    CX, DX
    0x0009 00009 (main.go:20)    INCQ    CX
    0x000f 00015 (main.go:20)    JGT     6
    0x0011 00017 (main.go:23)    MOVQ    DX, AX
    0x0014 00020 (main.go:23)    RET
```

- `XORL CX, CX`：把循环变量清零（比 `MOVQ $0` 短）；
- `ADDQ CX, DX`：累加；
- `INCQ CX`：i++；
- `JGT 6`：跳回循环体；
- `MOVQ DX, AX`：把结果放到返回值寄存器（amd64 ABI 用 AX 返回）。

### 🧪 6-C 反汇编二进制

```bash
go build -gcflags='-l' -o /tmp/pipeline_nl .
go tool objdump -s 'main\.sum' /tmp/pipeline_nl | head -15
```

本机实测开头：

```text
TEXT main.sum(SB) /mnt/d/work/Compiler/go-tutorial/examples/pipeline/main.go
  main.go:20    0x4921a0    31c9    XORL CX, CX
  main.go:20    0x4921a2    31d2    XORL DX, DX
  main.go:20    0x4921a4    eb06    JMP 0x4921ac
  main.go:21    0x4921a6    4801ca  ADDQ CX, DX
  ...
```

> 为什么必须先 `-gcflags='-l'`？因为默认优化下 `sum` 被内联进 `main`，二进制里根本没有独立的 `main.sum` 符号（第 05 章）。

---

## 6.6 源码锚点

| 阶段 | 文件 | 函数/类型 |
|---|---|---|
| IR→SSA | `src/cmd/compile/internal/ssagen/ssa.go` | `buildssa` |
| 后端总入口 | `src/cmd/compile/internal/ssagen/pgen.go` | `Compile` |
| pass 表 | `src/cmd/compile/internal/ssacompile/compile.go` | `passes` |
| 降级 | `src/cmd/compile/internal/ssacompile/lower.go` | `lower`、`lateLower` |
| 寄存器分配 | `src/cmd/compile/internal/ssacompile/regalloc.go` | `regalloc` |
| 生成机器指令 | `src/cmd/compile/internal/ssagen/ssa.go` | `genssa` |
| SSA 数据结构 | `src/cmd/compile/internal/ssa/` | `Func`、`Block`、`Value` |
| 目标指令 | `src/cmd/internal/obj/link.go` | `Prog` |

---

## 本章自测

1. SSA 的"单赋值"解决了什么问题？φ 节点是干什么的？
2. `lower` 在做什么？为什么 `writebarrier` 必须排在它前面？
3. 寄存器分配器面对的核心矛盾是什么？

<details>
<summary>参考答案</summary>

1. 每个值只有一个定义点，优化器不用追"这个变量现在是最新哪个版本"。φ 节点在控制流汇合处合并来自不同路径的值版本。
2. `lower` 把与机器无关的操作降级成目标架构指令。写屏障需要用高级操作表达（第 09 章），降级后原始语义就不好表达了，所以必须提前。
3. 同时活跃的值可能远多于物理寄存器；要在"留寄存器"和"溢出到栈"之间做选择，同时尽量少访存、少占栈帧。

</details>

---

## 延伸阅读

- `src/cmd/compile/internal/ssa/README.md`：Go 官方对 SSA 包和规则的说明（本树中 pass 已拆到 `ssacompile`，但 IR 概念仍适用）
- [Go 官方 SSA 文档](https://github.com/golang/go/blob/master/src/cmd/compile/internal/ssa/README.md)
- 书：[《Go 语言设计与实现》第 2.4 节 中间代码生成](https://draven.co/golang/)

---

**下一章**：[07 运行时总览与调度器：一张订单、一个灶台、一位厨师](07-runtime-gmp.md)
