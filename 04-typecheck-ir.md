# 第 04 章 类型检查与 IR：从"语法正确"到"可以施工"

> **本章目标（60 分钟）**：理解类型检查器在查什么、为什么 AST 之后还要转成 IR、unified IR 的"统一"到底统一了什么。
> **路线**：速通必读 ★★★

---

## 4.1 类比：图纸、结构工程师、世界语、集装箱

第 03 章的 AST 只是把图画工整了。但"画得工整"不等于"盖得起来"：

- `"hello" + 1` 语法完全正确，但事理不通；
- 把 `Dog` 塞进 `Speaker`，得先确认它真的会 `Speak`。

💡 **类型检查 = 结构工程师审图。** 他不管你的线条画得好不好看（语法），只管承重、尺寸、材料是否成立（类型）。

审完图，还要把设计转成**施工方看得懂的标准图**——这就是 IR（中间表示）：

- 💡 **AST → IR = 中文手稿 → 世界语。** 后面的工序（优化、代码生成）只认世界语，不再回头读中文。
- 💡 **unified IR = 标准集装箱。** 自家生产的货物和外面运来的货物，用同一种箱子装；港口（导入方/导出方）不用为每种货准备不同的装卸设备。

本章就走完这条链路：`AST → 类型检查 → IR → 统一 IR → export data`。

---

## 4.2 类型检查器在哪儿

入口在 `noder` 包：

```go
// noder/irgen.go
pkg, err := conf.Check(base.Ctxt.Pkgpath, files, info)
```

`conf` 是 `types2.Config`，`files` 是第 03 章产出的 `[]*syntax.File`，`info` 是类型信息的"收集袋"。

> 📌 `src/cmd/compile/internal/noder/irgen.go` · `checkFiles`
> 📌 `src/cmd/compile/internal/types2/api.go` · `func (conf *Config) Check`

检查器返回两样东西：

1. `*types2.Package`：这个包的完整类型信息；
2. `*types2.Info`：一张张"对照表"，记录每个语法节点对应什么类型/对象。

`Info` 里最常用的几张表：

| 字段 | 记录什么 | 类比 |
|---|---|---|
| `Types` | 每个表达式是什么类型、常量值是多少 | 每个零件的规格 |
| `Defs` | 每个定义的名字指向哪个对象 | 每个新零件的出厂登记 |
| `Uses` | 每个使用处的名字指向哪个定义 | 每个零件的来源追溯 |
| `Selections` | `x.f` 这种选择表达式选了哪个字段/方法 | "去 3 号仓库取货" |
| `Instances` | 泛型实例化信息 | 通用零件按订单定制 |

> `types2` 的 API 与标准库 `go/types` 非常像。读懂一个，另一个基本能读懂。

---

## 4.3 它到底在查什么

类型检查器主要干这些事：

1. **赋值/传参是否兼容**：`int` 能不能放进 `Shape`；
2. **接口是否真的实现**：方法集够不够（第 01 章的隐式接口，在这里兑现）；
3. **类型推断**：`x := 1`、泛型调用 `F[int](x)`；
4. **常量与溢出**：`const x uint8 = 300`；
5. **作用域与重复声明**：同名变量、未使用变量/导入。

其中"未使用变量/导入"在 Go 里是**编译错误**，不是警告——C/C++ 转过来的人第一次遇到会很不习惯。

### 真实报错长什么样

把贯穿示例里的 `var s Shape = r` 改成 `var s Shape = 42`，运行 `go build .`，本机实测：

```text
./main.go:31:2: declared and not used: r
./main.go:32:16: cannot use 42 (constant of type int) as Shape value in variable declaration: int does not implement Shape (missing method Area)
```

第一条是因为 `r` 改完后没人用了；第二条才是主角：

> `int does not implement Shape (missing method Area)`

翻译成人话：`int` 没有 `Area()` 方法，所以它不满足 `Shape` 接口。**类型检查器就是在这里检查"隐式签约"的合同条款。**

---

## 4.4 AST 之后为什么还要 IR

AST 是给"人"和"语法"看的：它保留源码结构、语法糖、位置。但优化器不喜欢这些：

- AST 节点种类多、层次高（`for`、`switch`、`range` 各是一套）；
- 很多写法语义相同、形状不同（`s += i` 和 `s = s + i`）；
- 没有统一的类型标注，也没有稳定的序列化格式。

于是编译器定义了自己的 IR（`internal/ir`）：**带类型、更接近执行、节点种类可控**。第 02 章说的 `walk` 阶段会进一步把语法糖拆掉。

AST 与 IR 的对照：

| | AST | IR |
|---|---|---|
| 面向 | 语法结构 | 优化与代码生成 |
| 类型信息 | 不一定有 | 每个节点都带类型 |
| 语法糖 | 保留（`for`、`range`、`switch`） | 逐步拆成基本操作 |
| 位置 | 有 | 有（`# main.go:18:6`） |
| 能否直接序列化 | 否 | 能（unified IR） |

### "AST 是给人和语法看的"是什么意思

这句话拆成两层：

**"给语法看"**——AST 的节点形状**贴着源码的书写方式**：`a + b` 就是 `BinaryExpr{Op: +, X: a, Y: b}`，`for` 就是 `ForStmt{Init, Cond, Post, Body}`。你写的每一种语法形式，AST 里都有对应节点。它忠实地记录"程序员写了什么"。

**"给人看"**——世界上大量工具直接拿 AST 做事，因为"源码的结构化形式"对工具最有用。Go 标准库自带的例子：

| 工具 | 拿 AST 干什么 |
|---|---|
| `gofmt` | 解析 → 按 AST 重新打印：统一缩进/括号/空格 |
| `go/fix`（旧 gofix） | 在 AST 上做**语法级重写**：老 API 换新 API |
| `go/cover` | 在每个函数体里**插入计数语句**，再打印回源码 |
| `go doc` / godoc | 从 `Doc` 字段（注释组）提取文档 |
| `go/types` | 在 AST 上做类型检查（它就是 `types2` 的同源版本） |
| gopls / 各类 linter | "找到所有 fmt.Errorf 的调用"这类**结构化查询** |

注意共性：这些工具的输入输出都是**源码**，操作单位是**语法结构**（"把这里的表达式换成那个"）——AST 天然适合。

**但优化器不这么想**。它不关心"你写的是 `for` 还是 `goto`"，只关心"数据怎么流、哪些计算重复"。`for`/`switch`/`range` 这些"写法"对它没有意义，反而碍事；它要的是"更接近执行"的形式。所以编译器拿到 AST 的第一件事就是把它**翻译**成 IR，然后 AST 就功成身退（编译器内部甚至不用 `go/ast`，用的是自己的 `syntax` 包，更精简）。

一句话：**AST 停留在"源码的结构化照片"，IR 开始变成"执行的模型"。**

### 🧪 4-D 像 gofmt 一样改写 AST

新建 `examples/astrewrite`，完整走一遍"解析 → 按结构修改 → 打印回源码"：

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/astrewrite
go run .
```

输入（故意写乱）：

```go
func add(a, b int) int {
	x:=a + b
	return x
}
```

本机实测输出：

```go
func add(a, b int) int {
	sum := a + b
	return sum
}
```

核心就三步：

```go
f, _ := parser.ParseFile(fset, "in.go", src, 0)   // 源码 → AST

ast.Inspect(f, func(n ast.Node) bool {            // 遍历
    if id, ok := n.(*ast.Ident); ok && id.Name == "x" {
        id.Name = "sum"                           // 改节点
    }
    return true
})

printer.Fprint(&buf, fset, f)                     // AST → 源码（已规范化）
```

`x:=a + b` 变成 `sum := a + b`——空格、格式被顺手修正了。gofmt、gofix、cover 都是这条流水线上的变体：**对它们来说，AST 就是源码的"可编辑中间格式"。**

### IR 长什么样

对 `sum` 跑一次 dump（命令见 4.7），本机输出的开头：

```text
start, sum
.   DCLFUNC main.sum ABI:ABIInternal FUNC-func(int) int tc(1) # main.go:18:6
.   DCLFUNC-Dcl
.   .   NAME-main.n Class:PPARAM Offset:0 OnStack Used int tc(1) # main.go:18:10
.   .   NAME-main.~r0 Class:PPARAMOUT Offset:0 OnStack int tc(1) # main.go:18:17
.   .   NAME-main.s Class:PAUTO Offset:0 OnStack Used int tc(1) # main.go:19:2
.   .   NAME-main.i Class:PAUTO Offset:0 OnStack Used int tc(1) # main.go:20:6
```

怎么读：

- `DCLFUNC`：一个函数声明节点；
- `NAME-main.n`：名为 `n` 的对象，`PPARAM` 表示函数参数；
- `~r0`：编译器生成的第一个返回值（`int`）；
- `PPARAMOUT`：返回值；`PAUTO`：局部自动变量（C++ 里的栈变量）；
- `OnStack`：当前判断是放在栈上——第 05 章逃逸分析会改写它；
- `tc(1)`：typechecked，类型检查已完成。

> 📌 `src/cmd/compile/internal/ir/` · `Func`、`Package`、`Name` 等节点定义
> IR 的节点类型在 `ir/expr.go`、`ir/func.go` 等文件里，数量比 AST 少，但字段更多。

---

### AST 是怎么变成 IR 的

前文说"编译器把 AST 翻译成 IR"，但没讲**怎么**翻译。实际路径出人意料：不是"AST 直接构造 IR"，而是**先把 AST 序列化成字节流，再从字节流构建 IR**：

```text
syntax.File (AST)
   ① types2 类型检查（类型信息挂到 AST 节点上）
   ② writer.go：遍历 AST，逐节点写出 tag + 字段 → pkgbits 字节流
   ③ reader.go：读回字节流，按 tag 构建 ir.Node
```

看到这里自然会有疑问：**这不是两套映射规则吗？** "AST → 字节流"一套，"字节流 → IR"又一套？

对了一半：确实是**两份代码**（`writer.go` 的写端、`reader.go` 的读端），但它们**共用一套"编码表"**，所以不是两套独立规则，而是**一个协议的两端**——类似网络协议的编解码两端，或 Protobuf 的 `.proto` 文件与两端生成代码的关系。

```text
writer.go（写端）              codes.go（共享编码表）            reader.go（读端）
switch AST 节点类型 ──写 tag──▶ stmtAssign stmtIf ... ◀──读 tag── switch tag 构建 ir.Node
```

两端的"共同语言"是 `noder/codes.go` 里的一张枚举表：

```go
// codes.go（节选）
const (
    stmtEnd codeStmt = iota
    stmtLabel
    stmtBlock
    stmtAssign      ← 写端和读端都用这个名字
    stmtAssignOp
    stmtIncDec
    ...
)
```

写端（`writer.go`）拿到一个 AST 语句，`switch` 它的类型，写出 tag 再写字段：

```go
case *syntax.BlockStmt:
    w.Code(stmtBlock)     // 写下 tag
    w.blockStmt(stmt)     // 递归写字段

case *syntax.BranchStmt:
    w.Code(stmtBranch)
    w.pos(stmt)
    ...                   // break/continue/goto 转成 ir.OBREAK 等
```

读端（`reader.go`）读出 tag，按同一个枚举分派，构建 IR 节点：

```go
switch tag {
case stmtAssign:
    pos := r.pos()
    names, lhs := r.assignList()
    rhs := r.multiExpr()
    ...                   // 构建 ir.NewAssignStmt ...
}
```

两边靠什么保持一致？就靠 `codes.go`：写端产出的每种 tag，读端必须有对应分支。**加一种节点形态，两边必须同步改**——`noder/README.md` 专门写了升级流程：先加版本号，再改 writer，最后改所有 reader（x/tools 等外部工具也在读这套字节流，不能随便破坏兼容）。

还有一个容易误解的点：**读端不是"解包还原 AST"**。它直接构建 `ir.Node`，而且干了不少 AST 里没有的活——把 `break/continue/goto` 映射成 `ir.OBREAK` 等 op、处理多值赋值展开、给节点跑 `typecheck.Stmt`。字节流是**AST 的序列化形式**，但读出来的是**另一棵树（IR）**。

💡 类比：出口方和进口方各持一份相同的报关单编码表。出口方按货物类型填单（写端），进口方按编码拆货，但重新上架时按**自己仓库的货架体系**（IR）摆放，不是照原样恢复。

> 📌 `src/cmd/compile/internal/noder/writer.go` · `stmt`、`expr`（写端）
> 📌 `src/cmd/compile/internal/noder/reader.go` · `stmt`、`expr`、`funcBody`（读端）
> 📌 `src/cmd/compile/internal/noder/codes.go` · 共享编码表

### ".a" 文件到底是什么

读到 4.5 节你会发现：编译产物除了可执行文件，还有 `.a` 文件。它是**包的编译结果**——"一个包 = 一个 `.a`"这个直觉是对的，但有几个细节常被误解：

- `.a` 是 **ar 归档**（和 C 的 `.a` 同格式），里面两个成员：`__.PKGDEF`（导出数据，即上文说的 unified IR 字节流）和 `_go_.o`（机器码）。本机实测：

  ```text
  $ go tool pack t b001/_pkg_.a
  __.PKGDEF
  _go_.o
  ```

- 存放位置**不是 bin 目录**，而是**构建缓存**（`~/.cache/go-build/`，按内容哈希命名）和临时工作目录 `WORK/b001/`；`GOROOT/bin/` 下只有 `go`、`gofmt` 两个可执行文件；
- **import 发生在编译时**，不是运行时。`cmd/go` 生成 `importcfg` 文件告诉编译器去哪找依赖：

  ```text
  # import config
  packagefile fmt=$WORK/export/b002.a
  packagefile runtime=$WORK/export/b009.a
  ```

  编译器读 `fmt` 的 `__.PKGDEF`，拿到它的类型信息和**可内联函数的 IR 函数体**（跨包内联因此才可能），再把这些声明并进自己的编译过程。

### 为什么 IR 更适合优化

4.4 节说"AST 不适合优化"，这里给出三个具体理由：

**理由一：节点种类可控、粒度统一。**
AST 节点几十种，还带语法糖：`for`、`range`、`select`、`defer` 各是一套。IR 把它们拆成更少的"基本动作"（赋值、调用、跳转）。**优化器要写的模式匹配数量 = 节点种类数**——种类越少，每种模式能命中的场景越多。比如"消除重复的 `a+b`"，如果 AST 里 `a+b` 有 5 种写法（括号、常量折叠前/后），模式匹配就要写 5 遍；IR 统一后写一遍。

**理由二：每个节点有确定类型。**
"这个变量是 int 还是 string"在 AST 里要查作用域表才知道；IR 里**每个节点自带类型**。优化器看到 `ADD`（int）可以直接换成强度削减（乘 2 → 左移），不用先做一遍类型检查。

**理由三：有统一的"元链"（memory chain）。**
IR 里有 `OpStore`/`OpLoad` 这类**显式的内存操作**，且按顺序串联（每个操作引用前一个的 mem 状态）。优化器问"这两次写谁先谁后"时，沿链读一遍就有答案。AST 里"赋值顺序"藏在语句列表和表达式求值规则里，推起来要懂语言语义。

**一句话**：AST 保留"怎么写的"，IR 重新表达成"执行时会发生什么"——优化是针对执行的重排，当然在"执行模型"上做。SSA 再往前走一步（每个值单一定义点），把"数据从哪来"变成显式的图边。

## 4.5 unified IR：为什么叫"统一"

类型检查之后，编译器调用 `unified`：

```go
func unified(m posMap, noders []*noder) {
    data := writePkgStub(m, noders)
    // ... 中间的设置略 ...
    localPkgReader = newPkgReader(pkgbits.NewPkgDecoder(types.LocalPkg.Path, data))
    readPackage(localPkgReader, types.LocalPkg, true)
}
```

它做了一件看起来很奇怪的事：**先把自己的包写成一串字节，再立刻读回来**。

💡 **类比：发货前先按物流标准装箱，再自己拆箱验收。** 如果装箱/拆箱有任何不一致，编译自己的包时就会暴露；这样"编译本包"和"导入别人的包"走的是同一套代码路径。

这串字节就是 **export data**，最后被打进 `.a` 归档文件。别的包 `import` 你时，读的就是它——里面有：

- 包的类型信息；
- 可内联函数**已经类型检查过的 IR 函数体**（所以跨包内联才可能）；
- 泛型实例化所需的信息。

```mermaid
flowchart TD
    A["syntax.File<br/>AST"] --> B["types2 类型检查"]
    B --> C["写出 unified IR<br/>writePkgStub"]
    C --> D[("export data<br/>装进 .a")]
    D --> E["读回 IR<br/>newPkgReader"]
    E --> F["内联 / 逃逸 / walk"]
    B -.->|"类型错误"| X["报错并终止"]
```

> 📌 `src/cmd/compile/internal/noder/unified.go` · `unified`
> 📌 `src/cmd/compile/internal/noder/pkgbits`（序列化格式）
> 补充：`internal/typecheck` 包仍然存在，负责类型检查**之后**的一些改写（如多返回值调用的展开）；本章聚焦最核心的 `types2` 与 `noder`。

---

## 4.6 类型检查之后，还有两次"改写"

在把 IR 交给后续优化前，本树会做两次可选的 AST 改写：

| 改写 | 触发条件 | 干什么 |
|---|---|---|
| `midway` | `GOEXPERIMENT=simd` | 在 AST 上做 SIMD 向量化改写；改完要**重新类型检查**（`goto recheck`） |
| `rangefunc` | 总是 | 把 `for range f`（range over func）改写成显式调用 + 隐式闭包 |

> 📌 `src/cmd/compile/internal/noder/irgen.go` · `if buildcfg.Experiment.SIMD { ... midway.RewriteWrapper ... }`
> 📌 `src/cmd/compile/internal/rangefunc/rewrite.go` · `Rewrite`

普通构建（不开 SIMD）时，`midway` 不会执行。第 10 章会专门讲这些新东西。

---

## 4.7 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

### 🧪 4-A 触发一次类型错误（真实输出见 4.3）

```bash
rm -rf /tmp/broken
cp -r /mnt/d/work/Compiler/go-tutorial/examples/pipeline /tmp/broken
cd /tmp/broken
sed -i 's/var s Shape = r/var s Shape = 42/' main.go
go build .
```

看完输出后，把 `42` 改回 `r`，或者删掉 `/tmp/broken`。

### 🧪 4-B 导出 IR 并观察

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/pipeline
go build -gcflags='-d=astdump=sum' -o /tmp/pipeline .
ls main.sum.ast main.sum.html main.sum.syntax.html
head -10 main.sum.ast
```

本机实测会生成三个文件：

- `main.sum.ast`：文本版 IR（16 KB 左右）；
- `main.sum.html`：可交互的 IR 可视化；
- `main.sum.syntax.html`：前端 AST 的可视化。

用浏览器打开 HTML，点任意节点，就能看到它对应的源码位置。这是"从名字跳到源码"最快的办法之一。

### 🧪 4-C 看 IR 在 walk 前后的变化（选做）

```bash
go build -gcflags=-W -o /tmp/pipeline . 2>&1 | head -30
```

`-W` 会打印 walk 前后的 IR。本机实测输出以 `before walk Rect.Area` 开头（每个函数两段）。第 06 章会用它观察 `for` 循环被拆成了什么。

> 注意：不要用 `go tool compile -W main.go`——示例引用了 `fmt`，需要 `go build` 帮你准备 import 配置。

---

## 4.8 源码锚点

| 阶段 | 文件 | 函数/类型 |
|---|---|---|
| 类型检查入口 | `src/cmd/compile/internal/noder/irgen.go` | `checkFiles` |
| 类型检查器 | `src/cmd/compile/internal/types2/api.go` | `Config.Check` |
| 类型信息收集袋 | `src/cmd/compile/internal/types2/api.go` | `Info` |
| 统一 IR | `src/cmd/compile/internal/noder/unified.go` | `unified` |
| IR 节点 | `src/cmd/compile/internal/ir/` | `Func`、`Name` 等 |
| SIMD 改写 | `src/cmd/compile/internal/midway/rewrite.go` | `RewriteWrapper` |
| range-over-func 改写 | `src/cmd/compile/internal/rangefunc/rewrite.go` | `Rewrite` |

---

## 本章自测

1. 语法分析通过是不是就代表程序合法？还差哪些检查？
2. `unified` 为什么"先写出自己的 IR，再读回来"？这样设计解决了什么问题？
3. 为什么不直接在 AST 上做优化，而要转成 IR？

<details>
<summary>参考答案</summary>

1. 不是。还要做类型检查（赋值兼容、接口实现、类型推断、常量范围等），以及 Go 特有的未使用变量/导入检查；之后还有 IR/SSA 层面的检查。
2. 让"编译本包"和"导入其他包"共用同一套序列化/反序列化路径。export data 里包含类型信息、可内联函数体、泛型信息，导入方读到的就是编译器内部表示，避免两套格式不一致。
3. AST 保留了太多语法结构（`for`/`switch`/语法糖）且没有统一类型标注；IR 更接近执行、类型完整、易于优化和序列化，后续 walk/SSA 都基于它。

</details>

---

## 延伸阅读

- [Go 语言规范：类型](https://go.dev/ref/spec#Types)
- 书：[《Go 语言设计与实现》第 2.3 节 类型检查](https://draven.co/golang/)
- 源码：`src/cmd/compile/internal/types2/README.md`（如果存在）与 `noder/unified.go` 顶部注释（写得很清楚）

---

**下一章**：[05 中端优化：内联、逃逸分析、去虚化](05-middle-end.md)
