# 第 05 章 中端优化：内联、去虚化、逃逸分析

> **本章目标（60 分钟）**：看懂编译器在 IR 上做的三件大事——把小函数"摊平"、把接口调用"落到实处"、判断变量该住栈还是住堆。
> **路线**：速通必读 ★★★（5.1~5.3 精读，5.4 全读）

---

## 5.1 类比：编辑润色与搬家整理

第 04 章结束时，我们拿到了一份类型完整、格式统一的"世界语"稿子。接下来是编辑润色：

- **内联**：把"参见附录 A"改成直接把附录内容抄进正文——读者少翻一次页（少一次函数调用），编辑还能顺便发现前后文可以合并的地方。
- **去虚化**：把"问前台该找谁"改成"直接找 3 号工位的王师傅"——接口调用变成直接调用。
- **逃逸分析**：搬家前判断哪些行李要寄存到仓库（堆），哪些随身带着（栈）。寄存要登记、要占仓库、以后还要清理（GC）；能随身带就别寄存。

这三个优化是**协同**的：内联之后才能看到更多去虚化和逃逸的机会，所以本树把它们交错执行（interleaved）。

---

## 5.2 内联：把函数体搬到调用点

### 它在解决什么

函数调用有成本：传参、跳转、建栈帧、返回。更重要的是，**优化器被调用边界挡住了**——它看不到被调函数内部，很多优化做不了。

💡 **类比：两篇文章分开写，编辑只能分别润色；把段落合并到一篇里，才能发现重复、删掉过渡句。**

内联就是把被调函数的函数体复制到调用点，然后让后续优化在更大的代码块上施展。

### 代价与预算

无脑内联会让代码膨胀、编译变慢、指令缓存命中率下降。所以编译器给每个函数算一个**代价（cost）**，默认预算 80：

```text
./main.go:28:6: cannot inline escapeFmt: function too complex: cost 83 exceeds budget 80
```

超过预算就不内联。`-gcflags=-l` 可以全局关掉内联（第 02 章的符号对比就用了它）。

### 真实输出

对贯穿示例运行：

```bash
go build -gcflags=-m -o /tmp/pipeline .
```

本机实测（节选）：

```text
./main.go:16:6: can inline Rect.Area
./main.go:18:6: can inline sum
./main.go:26:6: can inline makeAdder
./main.go:27:9: can inline makeAdder.func1
./main.go:34:28: devirtualizing s.Area to Rect
./main.go:33:18: inlining call to makeAdder
./main.go:34:17: inlining call to sum
./main.go:34:28: inlining call to Rect.Area
./main.go:34:35: inlining call to makeAdder.func1
./main.go:34:13: inlining call to fmt.Println
```

`can inline` 表示"有资格"；`inlining call to` 表示"这次真的内联了"。同一个函数可能"有资格"但某些调用点不内联——递归、间接调用等会受限。

> 📌 `src/cmd/compile/internal/inline/inl.go` · `CanInline`、`InlineCallTarget`
> 📌 `src/cmd/compile/internal/inline/interleaved/interleaved.go` · `DevirtualizeAndInlinePackage`（内联与去虚化交错执行）

---

## 5.3 去虚化：把"问前台"改成"直接找人"

接口调用 `s.Area()` 在运行时才根据 itab 找方法（第 01 章）。如果编译器能证明"这里的 `s` 一定是 `Rect`"，就可以直接调用 `Rect.Area`——甚至把它内联掉。

真实输出里这一行：

```text
./main.go:34:28: devirtualizing s.Area to Rect
```

`var s Shape = r` 之后 `s` 的具体类型是已知的 `Rect`，于是虚调用被"去虚化"。

两种来源：

| 方式 | 依据 | 入口 |
|---|---|---|
| 静态去虚化 | 编译器能确定具体类型 | `devirtualize.StaticCall` |
| PGO 去虚化 | 性能剖析显示某实现占绝大多数 | `devirtualize.ProfileGuided` |

> 📌 `src/cmd/compile/internal/devirtualize/devirtualize.go` · `StaticCall`
> 📌 `src/cmd/compile/internal/devirtualize/pgo.go` · `ProfileGuided`

#### 去虚化之后，代码相当于写成了什么样

原始代码：

```go
r := Rect{W: 3, H: 4}
var s Shape = r
return s.Area()
```

编译器证明"这里的 `s` 一定装着 `Rect`"后，**等价于你直接写**：

```go
return r.Area()   // 静态调用，不再查 itab
```

接着 `Rect.Area` 又被内联，最终等价于：

```go
return r.W * r.H
```

IR 里能直接看到这个转变（`-d=astdump=A` 的真实输出，节选）：

```text
devirtualize-and-inline, A
.   .   .   .   .   AS2-Rhs
.   .   .   .   .   .   DOTTYPE UseNilPanic main.Rect   ← 从接口里取出具体值
...
.   .   .   .   .   .   MUL float64
.   .   .   .   .   .   .   DOT main.W
.   .   .   .   .   .   .   DOT main.H
```

`CALLINTER`（查方法表的间接调用）消失了，换成了 `s.(Rect)` 类型断言 + 直接的 `W * H`。

汇编层面的差距更直观。配套示例 `examples/devirt` 用两个函数对比：

```go
// A：接口变量来自本函数内，具体类型已知 → 去虚化 + 内联
func A() float64 {
    r := Rect{W: 3, H: 4}
    var s Shape = r
    return s.Area()
}

// call：接口来自参数，且禁止内联 → 保持虚调用
//
//go:noinline
func call(s Shape) float64 { return s.Area() }
```

本机实测汇编：

```text
main.A STEXT ... size=17
    MOVSD   main..stmp_0(SB), X0      ; 常量 3
    MULSD   main..stmp_0+8(SB), X0    ; × 常量 4
    RET                                ; 连循环都没有，直接算完

main.call STEXT ... size=63
    MOVQ    24(AX), CX                 ; 从 itab 里取出 Area 的地址
    CALL    CX                         ; 间接调用
```

`A` 只有三条指令——因为 `Rect{3,4}` 是编译期已知常量，连乘法都被折叠进 `stmp_0` 了。`call` 必须保留 `MOVQ 24(AX), CX; CALL CX`：它不知道传进来的是 `Rect` 还是别的 `Shape`。

**什么时候去虚化不了**：具体类型只有在编译期能被证明时才行——接口值来自函数参数、来自 `[]Shape` 元素、来自另一个函数的返回值，编译器都看不到真实类型，只能保留虚调用。（PGO 能补上一部分：用性能数据推测"这里多半是 Rect"，插入快速路径判断。）

> itab 本身是怎么生成、地址从哪儿来的（静态符号 vs `runtime.getitab` 运行时查找），见第 01 章「itab 里的内容从哪儿来」。

💡 **类比**：本来每次办事都要"问前台我该找谁"（查 itab），现在直接记住"这事找 3 号工位"。省一次查询，还可能把对方的办事流程整个并进来（内联）。

---

## 5.4 逃逸分析：这件行李要不要寄存

### 核心问题只有一个

> **这个变量的地址或值，会不会活过本次函数调用？**

会 → 放堆（heap），交给 GC 管理；
不会 → 放栈（stack），函数返回即释放，零 GC 成本。

💡 **类比：出差带的行李。** 当天来回就背个包（栈）；要寄给客户、要存酒店、要留给同事转交，就必须寄存（堆）——寄存了就要登记、占地方、以后要取（GC）。

### 为什么会逃逸：三种常见情形

```mermaid
flowchart TD
    V["局部变量 v"] --> Q{"v 的地址/值<br/>会活过本次调用吗？"}
    Q -- "否" --> S["栈分配<br/>函数返回自动释放"]
    Q -- "是" --> H["堆分配<br/>登记给 GC"]
    Q -. "返回 &v" .-> H
    Q -. "被闭包捕获且修改" .-> H
    Q -. "装进 interface 传给未知函数" .-> H
```

### 真实输出

对第 05 章配套示例（`examples/escape`）运行：

```bash
go build -gcflags='-m=2' .
```

本机实测（节选）：

```text
./main.go:17:2: p escapes to heap in escapeReturn:
./main.go:17:2:   flow: ~r0 ← &p:
./main.go:17:2:     from &p (address-of) at ./main.go:18:9
./main.go:17:2:     from return &p (return) at ./main.go:18:2
./main.go:17:2: moved to heap: p
...
./main.go:30:14: 7 escapes to heap in escapeFmt:
...
```

`-m=2` 会打印**完整的数据流路径**：`~r0 ← &p` 读作"返回值引用了 p 的地址"，所以 `p` 被 `moved to heap`。

`onStack` 里的 `p` 则不会出现在逃逸列表里——它随函数返回自然消失，留在栈上。

### 一个反直觉的点：内联会影响逃逸结论

`escapeClosure` 被内联进 `main` 后，闭包相关变量可能被合并到调用者的作用域，逃逸报告会变。想看清函数本身的逃逸行为，先关内联：

```bash
go build -gcflags='-m=2 -l' .
```

本机实测（节选）：

```text
./main.go:23:2: escapeClosure capturing by ref: x (addr=false assign=true width=8)
./main.go:23:2: x escapes to heap in escapeClosure:
./main.go:23:2: moved to heap: x
./main.go:24:9: func literal escapes to heap
```

> 📌 `src/cmd/compile/internal/escape/escape.go` · `Funcs`
> 逃逸分析发生在 `walk` 之前、内联之后，并且与内联交错（所以你先看到内联日志，再看到逃逸日志）。

**记住结论**：逃逸分析是 Go 性能与 GC 的第一道闸门。第 08 章讲内存分配器、第 09 章讲 GC 时，所有"对象怎么来的"都要回到这里。

---

## 5.5 其他中端整理

除了三大件，编译器还会做几次"小扫除"：

| pass | 干什么 | 入口 |
|---|---|---|
| `deadlocals` | 删掉对未使用局部变量的赋值 | `deadlocals.Funcs` |
| `rewriteresults` | 把直接返回的局部变量改用返回值参数的存储 | `rewriteresults.Funcs` |
| `slice` | 优化切片操作（如 `s = s[:n]` 的边界检查） | `slice.Funcs` |
| `loopvar` | 实现 Go 1.22 的"每轮循环新变量"语义 | `loopvar.ForCapture` |

#### "未使用变量不是编译错误吗？"——两个概念要分开

你混淆的是这两件事：

| 概念 | 谁负责 | 阶段 | 结果 |
|---|---|---|---|
| **声明后从未使用**（`x := 1` 且没有任何读取） | 类型检查器（`types2`） | 前端 | **编译错误**：`declared and not used` |
| **变量被使用，但某次赋值的结果从未被读取**（死赋值） | `deadlocals` pass | 中端 | 不报错，**静默删除赋值** |

看例子（可以自己跑，合法编译）：

```go
func f() int {
    x := 1  // x 有读取（return x+1），所以合法
    x = 3   // 这次赋值写入的结果没人读 → 死赋值
    x = 4   // 这次会被人读
    return x + 1
}
```

`x = 3` 是合法代码——语言规则只管"变量是否被使用"，不管"某次赋值是否白写"。但留着它，后面 walk/SSA 就要为一个没人读的值生成栈槽、初始化和移动指令。`deadlocals` 把这类赋值整体替换成 `_, _ = 0`（看源码就是 `*as.lhs = BlankNode; *as.rhs = zero`），让后续阶段直接当作空白跳过。

直觉：**"未使用"是语言层面的违规，编译器要拦你；"死赋值"只是低效，编译器悄悄帮你擦掉。**

> 📌 `src/cmd/compile/internal/deadlocals/deadlocals.go` · `Funcs`
> 📌 `src/cmd/compile/internal/rewriteresults/rewriteresults.go` · `Funcs`
> 📌 `src/cmd/compile/internal/slice/slice.go` · `Funcs`

这些 pass 不做也没错，只是代码质量和性能差一点；它们的存在说明：**中端优化的目标不是"语义正确"，而是"更小、更快、更好优化"**。

---

## 5.6 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

### 🧪 5-A 看内联与去虚化日志

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/pipeline
go build -gcflags=-m -o /tmp/pipeline .
```

对照 5.2 的输出，找出这三类行：`can inline`、`inlining call to`、`devirtualizing`。

### 🧪 5-B 看逃逸的完整数据流

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/escape
go build -gcflags='-m=2' -o /tmp/escape .
```

找到 `moved to heap: p`，顺着上面的 `flow:` 链读：谁引用了谁，为什么逃逸。

### 🧪 5-C 关掉内联再看一次

```bash
go build -gcflags='-m=2 -l' -o /tmp/escape_nl .
```

对比 5-B：闭包捕获的 `x` 现在会明确显示 `x escapes to heap`。

### 🧪 5-D 关掉内联后看二进制符号

```bash
cd ../pipeline
go build -gcflags='-l' -o /tmp/pipeline_nl .
go tool nm /tmp/pipeline_nl | grep " main\."
```

与第 02 章的对比实验呼应：内联让 `sum`、`makeAdder` 从符号表里消失。

---

## 5.7 源码锚点

| 阶段 | 文件 | 函数/类型 |
|---|---|---|
| 判断能否内联 | `src/cmd/compile/internal/inline/inl.go` | `CanInline` |
| 执行内联 | `src/cmd/compile/internal/inline/inl.go` | `InlineCallTarget` |
| 内联+去虚化调度 | `src/cmd/compile/internal/inline/interleaved/interleaved.go` | `DevirtualizeAndInlinePackage` |
| 静态去虚化 | `src/cmd/compile/internal/devirtualize/devirtualize.go` | `StaticCall` |
| PGO 去虚化 | `src/cmd/compile/internal/devirtualize/pgo.go` | `ProfileGuided` |
| 逃逸分析 | `src/cmd/compile/internal/escape/escape.go` | `Funcs` |
| 死局部变量 | `src/cmd/compile/internal/deadlocals/deadlocals.go` | `Funcs` |
| 返回值改写 | `src/cmd/compile/internal/rewriteresults/rewriteresults.go` | `Funcs` |

---

## 本章自测

1. 内联的收益和代价分别是什么？"预算 80"限制的是什么？
2. 逃逸分析要回答的核心问题是什么？返回 `&p` 为什么会让 `p` 上堆？
3. 去虚化把什么调用变成了什么调用？它和内联是什么关系？

<details>
<summary>参考答案</summary>

1. 收益：消除调用开销、让优化器看到更大代码块。代价：代码膨胀、编译变慢、指令缓存压力。预算限制的是内联后函数体被复制带来的"复杂度成本"，默认 80。
2. 核心问题：变量的地址/值是否会活过本次函数调用。返回 `&p` 把 `p` 的地址交给了调用方，调用方可能在函数返回后继续使用，所以 `p` 必须移到堆。
3. 把接口的虚调用（运行时查 itab）变成对具体方法的直接调用。去虚化后目标已知，就可以内联；本树把两者交错执行，互相创造机会。

</details>

---

## 延伸阅读

- [Go 官方：逃逸分析](https://go.dev/doc/faq#stack_or_heap)（FAQ 中的概念说明）
- 书：[《Go 语言设计与实现》第 2 章](https://draven.co/golang/)（编译原理小节）
- 源码：`src/cmd/compile/internal/inline/README.md`（如果存在）

---

**下一章**：[06 SSA 与机器码：给每个变量发工号](06-ssa-codegen.md)
