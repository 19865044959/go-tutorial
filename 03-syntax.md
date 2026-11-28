# 第 03 章 词法/语法分析：把源码切成词，再画成树

> **本章目标（45 分钟）**：看懂编译器前端的第一步——字符流如何变成 token，再变成 AST；知道报错为什么能一次报好几条。
> **路线**：速通必读 ★★★

---

## 3.1 类比：读懂一句话的两个动作

你读这句话时，大脑其实做了两件事：

1. **切词**：把连续的字符切成"你 / 读 / 这句话 / 时"；
2. **分析结构**：认出"你"是主语，"读"是谓语，"这句话"是宾语——画出一棵句子结构树。

编译器也一样，分成两个车间：

- **词法分析（lexing / scanning）**：字符流 → token 流；
- **语法分析（parsing）**：token 流 → 语法树（AST）。

💡 **词法像切菜，语法像摆盘。** 先把整棵菜切成标准大小的块（token），再按菜谱规定的关系摆成一道菜（AST）。

---

## 3.2 词法分析：`scanner` 怎么切

Go 的扫描器在 `internal/syntax/scanner.go`，核心是一个 `next()`：每次调用，从源码里吃掉一个 token，填到 `s.tok` 里。

```go
s += i
```

会被切成：

```text
_Name("s")   _AssignOp("+=")   _Name("i")   _Semi
```

> 实际 token 名以 `src/cmd/compile/internal/syntax/tokens.go` 为准：标识符是 `_Name`，字面量是 `_Literal`，`+=` 这类赋值运算符共用一个 `_AssignOp`，具体文本存在 `lit` 里。

### 扫描器怎么知道在哪切？

它不"理解"代码，只执行两条规则：

1. **空白是分隔符**：空格、制表、换行在扫描时被跳过，不产生 token。
2. **最大匹配（maximal munch）**：从当前字符决定 token 类别，然后尽量多吃，直到再吃就不合法为止。

- 首字符是字母/下划线 → 调 `ident()`，一直吃到"非字母、非数字、非下划线"为止；
- 首字符是数字 → 调 `number()`；
- 首字符是运算符 → **看下一个字符**，决定是单字符还是多字符运算符。

把 `next()` 的控制流压缩成伪代码（省去了字符串、注释等分支）：

```text
next():
    跳过空白
    if 首字符是字母/下划线 → ident()：循环吃字母/数字/下划线   // 规则，不是枚举
    if 首字符是数字        → number()                         // 规则，不是枚举
    switch 首字符 {                                           // 按首字符分派
    case '+': 看下一个: '+'→++ ; '='→+= ; 否则 +                // 运算符才需要枚举
    case '&': 看下一个: '&'→&& ; '^'→&^ ; '='→&= ; 否则 &
    ...
    }
```

**标识符和数字靠"循环规则"，运算符靠"枚举少数几种更长形态"**——这就是手写扫描器的基本结构。

以 `+` 为例（真实代码）：

```go
case '+':
    s.op, s.prec = Add, precAdd
    if s.ch != '+' {
        goto assignop
    }
    ...
assignop:
    if s.ch == '=' {
        s.nextch()
        s.tok = _AssignOp   // +=
        return
    }
    s.tok = _Operator       // 单独的 +
```

`+` 先看是不是 `++`，不是就跳到 `assignop` 看是不是 `+=`，都不是才是普通的 `+`。`&` 更典型：先看 `&&`，再看 `&^`，最后才轮到 `&`——**能配成更长的合法运算符，就绝不拆开**。

所以 `s += i` 的切法完全由规则决定：

| 输入位置 | 扫描器动作 | 产出 |
|---|---|---|
| `s` | 字母 → `ident()` 吃到空格停 | `_Name("s")` |
| 空格 | 跳过 | — |
| `+` | 不是 `++`，看下一个是 `=` → 吃掉 | `_AssignOp("+=")` |
| 空格 | 跳过 | — |
| `i` | 字母 → `ident()` | `_Name("i")` |
| 行尾 | 自动分号规则 | `_Semi` |

`+=` 不可能和 `s` 合并成一个 token：标识符只能由字母/数字/下划线组成，空格也不是任何 token 的一部分；**词法阶段没有"标识符 + 运算符"这种 token 类别**。即使去掉空格写成 `s+=i`，结果仍是 `_Name`、`_AssignOp`、`_Name`——因为 `ident()` 在 `+` 处就停了。

> 📌 `src/cmd/compile/internal/syntax/scanner.go` · `func (s *scanner) next`
> 📌 `src/cmd/compile/internal/syntax/tokens.go` · 所有 token 常量（`_Name`、`_Literal`、`_For`……）

几个你会在源码里反复见到的概念：

| 概念 | 说明 |
|---|---|
| 标识符 / 关键字 | `sum` 是标识符；`func`、`for`、`if` 是关键字（扫描器直接识别成专门 token） |
| 字面量 | 整数、浮点、字符串、rune、注释都会被归类 |
| 操作符 / 分隔符 | `+=`、`(`、`}` 等 |
| `lit` | token 的原始文本（如标识符名字、数字字面量） |
| `pos` | 位置（文件、行、列），后面报错全靠它 |

### 自动分号：Go 的"句末自动补句号"

Go 源码里几乎不写分号，但语法上每条语句都需要分号。扫描器用一个 `nlsemi` 标志实现自动插入：

> 一行末尾如果出现"标识符、字面量、`break`、`continue`、`fallthrough`、`return`、`++`、`--`、`)`、`]`、`}`"，就自动补一个分号。

> 📌 `scanner.go` 里的 `nlsemi` 字段和 `next` 中的分支，就是这条规则。

这也解释了 Go 最著名的坑之一：**`return` 后面换行，会被自动补成分号**，返回值就丢了：

```go
func f() int {
    return
    1        // 扫描器在 return 后面补了分号；1 变成一条独立语句
}
```

我们 3.6 节会实际跑一遍，看编译器怎么报错。

### 分号是给谁看的？

不是给运行时，也不是给人——是给**语法分析器（parser）**。

- 扫描器把 `return` 后的换行变成一个 `_Semi` token；
- parser 用 `_Semi` 判断一条语句在哪里结束（源码里到处是 `p.got(_Semi)`、`p.want(_Semi)`）；
- 自动插入的分号只是**分隔符**，解析完成后不会留下对应的 AST 节点；运行时更看不到。

Go 为什么需要它：Go 的语法是 C 系，语句之间必须有分隔符。设计者想让你少写分号，于是在词法层做了一次"句末自动补句号"。显式分号仍然存在，用在 `for i := 0; i < n; i++` 这种一行内需要多个分隔符的地方，或者一行写多条语句。

### 那 Python 没有分号，为什么能跑？

Python 的 tokenizer 不补分号，而是产出三种"看不见的 token"：

- **NEWLINE**：一条语句结束；
- **INDENT / DEDENT**：进入/退出一层代码块（靠缩进）。

parser 同样消费这些 token；Python 里的分号只是可选的"一行多条简单语句"分隔符，不是必需的终止符。

| | Go | Python |
|---|---|---|
| 语句分隔 | 扫描器自动插入 `;` | tokenizer 产出 NEWLINE |
| 代码块 | `{}` | INDENT / DEDENT |
| 分号角色 | 必需的语法分隔符（自动插入） | 可选，一行多条语句时用 |
| 谁消费 | parser | parser |
| 运行时 | 看不到 | 看不到 |

💡 **类比**：Go 是"句末自动补句号"，Python 是"用换行和缩进断句"。两者都需要断句，只是断句符号不同。

### 注释与 `//go:` 指令

普通注释在词法阶段被跳过。但 `//go:` 开头的指令不是普通注释：扫描器把它交给 `PragmaHandler`，最终存到对应的声明节点上（比如 `//go:noinline` 会挂到函数声明上）。

这类指令叫 **pragma（编译指示）**，是给工具链下的命令，不是给人看的说明。常见的有：

| 指令 | 作用 | 谁处理 |
|---|---|---|
| `//go:noinline` | 禁止这个函数被内联 | 编译器 |
| `//go:nosplit` | 不插入栈增长检查（runtime 底层用） | 编译器 |
| `//go:noescape` | 声明参数不会逃逸（常配汇编函数） | 编译器 |
| `//go:norace` | 关闭竞态检测插桩 | 编译器 |
| `//go:linkname` | 绑定到另一个符号（可跨包取内部符号） | 编译器/链接器 |
| `//go:embed` | 把文件内容嵌入变量 | 编译器 + `embed` 包 |
| `//go:build` | 文件级构建约束（按平台/版本筛选文件） | go 命令（编译前） |
| `//go:generate` | 声明 `go generate` 要执行的命令 | `go generate` 工具 |
| `//go:wasmimport` / `//go:wasmexport` | WebAssembly 导入/导出 | 编译器 |

几个要点：

- `//go:` 和 `//` 之间**不能有空格**；`// go:noinline` 只是普通注释；
- 大多数指令只对**紧邻的那条声明**生效；
- `//go:build` 不是编译器改代码，而是 go 命令在编译前决定"这个文件参不参与编译"；
- `//go:linkname`、`//go:nosplit`、`//go:noescape` 属于 runtime/编译器内部工具，写错会导致 GC 漏扫、栈溢出或版本升级即失效，**业务代码不要碰**。

编译器侧的解析在 `noder/lex.go`：它把指令文本翻译成 `ir.PragmaFlag` 位标志，存进 `ir.Func.Pragma`；后续内联、逃逸、栈检查等逻辑读这些标志决定行为。

> 📌 `src/cmd/compile/internal/noder/lex.go` · `pragmaFlag`
> 📌 `src/cmd/compile/internal/noder/noder.go` · `func (p *noder) pragma`
> 📌 `src/cmd/compile/internal/ir/func.go` · `Pragma PragmaFlag`

### 和 C 的 `#pragma` 是什么关系？

同一个词，不同的机制：

- C 的 `#pragma` 由**预处理器**处理，属于文本阶段；Go 没有预处理器，`//go:` 由编译器的扫描器/parser 识别，转成标志位，**不展开文本**。
- `#pragma once` 解决的是"头文件被重复 include"；Go 没有 `#include`，一个包在一次构建里只编译一次，所以根本不需要它。
- C 里更接近 Go `//go:` 的是 GCC/Clang 的 `__attribute__((noinline))` 这类**声明级属性**；而 Go 的 `//go:build` 相当于文件级条件编译（`#ifdef` 的构建标签版）。

| | C/C++ | Go |
|---|---|---|
| 形式 | `#pragma ...` | `//go:...` |
| 处理者 | 预处理器 | 编译器扫描器/parser（`//go:build` 由 go 命令） |
| 作用域 | 文件级或实现定义 | 多数紧邻声明；`//go:build` 文件级 |
| 是否展开文本 | 可能（宏/预处理） | 不展开，只设标志 |
| 典型指令 | `#pragma once`、`#pragma pack` | `//go:noinline`、`//go:build`、`//go:embed` |

所以：**概念上同源（都是语言之外的编译器指令），机制上 Go 更"轻"**——没有预处理阶段，只有扫描器识别 + 标志位。

> 📌 `src/cmd/compile/internal/syntax/syntax.go` · `type PragmaHandler`

---

## 3.3 语法分析：递归下降画树

词法之后，`parser` 拿着 token 流，按 Go 语法逐段"认领"：

```mermaid
flowchart LR
    A["字符流<br/>func sum(n int) int {"] --> B["scanner.next<br/>逐个 token"]
    B --> C["token 流<br/>_Func _Name _Lparen ..."]
    C --> D["parser.fileOrNil<br/>递归下降"]
    D --> E["*syntax.File<br/>AST"]
    E --> F["types2 类型检查<br/>第 04 章"]
```

入口很短：

```go
func Parse(base *PosBase, src io.Reader, errh ErrorHandler, pragh PragmaHandler, mode Mode) (*File, error) {
    var p parser
    p.init(base, src, errh, pragh, mode)
    p.next()
    return p.fileOrNil(), p.first
}
```

> 📌 `src/cmd/compile/internal/syntax/syntax.go` · `func Parse`
> 📌 `src/cmd/compile/internal/syntax/parser.go` · `func (p *parser) fileOrNil`

所谓**递归下降**，就是给每种语法结构写一个函数：`funcDeclOrNil` 解析函数声明，`blockStmt` 解析函数体，`stmtOrNil` 遇到 `_For` 调 `forStmt`、遇到 `_Return` 处理返回语句，表达式走 `expr`。一层层往下递归，像按菜谱逐段执行。**这个例子的完整调用栈见 3.4。**

Go 的解析器是**手写**的，没用 yacc/bison 生成——好处是错误信息可以写得很贴心，代价是代码量大。你会在 `parser.go` 里看到大量 `p.got(_Lparen)`、`p.want(_Rbrace)` 这种"期待某个 token"的代码。

### AST 节点长什么样

所有节点都实现同一个接口：

```go
type Node interface {
    Pos() Pos
    SetPos(Pos)
    aNode() // 未导出的标记方法：只有 syntax 包内的类型才能实现它
}
```

具体节点定义在 `nodes.go`：

| 节点 | 对应源码 |
|---|---|
| `FuncDecl` | 函数声明 |
| `BlockStmt` | `{ ... }` |
| `ForStmt` | `for ...` |
| `CallExpr` | 函数调用 `f(x)` |

> 📌 `src/cmd/compile/internal/syntax/nodes.go` · `FuncDecl`、`BlockStmt`、`ForStmt`、`CallExpr`

把贯穿示例里的 `sum` 画成树，大致是：

```text
FuncDecl sum
└── Body *BlockStmt
    ├── AssignStmt      s := 0
    ├── ForStmt
    │   ├── Init        i := 0
    │   ├── Cond        i < n
    │   ├── Post        i++
    │   └── Body
    │       └── AssignStmt  s += i
    └── ReturnStmt      return s
```

**注意：AST 只关心"语法结构"，不关心"类型对不对"。** `s += i` 里的 `s` 是 int 还是 string，AST 不知道——那是下一章类型检查的事。

---

## 3.4 完整走一遍：从源码到 AST

用一个最小程序（配套示例 `examples/parseflow`）把三个阶段串起来：

```go
package hello

func add(a, b int) int {
	return a + b
}
```

### 第一步：词法分析

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/parseflow
go run .
```

token 流（本机实测，节选）：

```text
package  "package" hello.go:1:1
IDENT    "hello"  hello.go:1:9
;        "\n"     hello.go:1:14
func     "func"   hello.go:3:1
IDENT    "add"    hello.go:3:6
(        ""       hello.go:3:9
IDENT    "a"      hello.go:3:10
,        ""       hello.go:3:11
IDENT    "b"      hello.go:3:13
IDENT    "int"    hello.go:3:15
)        ""       hello.go:3:18
IDENT    "int"    hello.go:3:20
{        ""       hello.go:3:24
return   "return" hello.go:4:2
IDENT    "a"      hello.go:4:9
+        ""       hello.go:4:11
IDENT    "b"      hello.go:4:13
;        "\n"     hello.go:4:14
}        ""       hello.go:5:1
;        "\n"     hello.go:5:2
```

三个容易忽略的点：

- 空格、缩进、换行都被跳过；`; "\n"` 是扫描器自动插入的分号；
- `a, b int` 被切成四个 token（`a`、`,`、`b`、`int`）——"它俩共享类型"是**语法层**的结论，词法层不知道；
- 标点 token 的 `lit` 是空字符串，它的身份由 token 类型（`(`, `)`, `{`, `+`）表示。

> 这个示例用的是标准库 `go/scanner`，它把标识符叫 `IDENT`；编译器内部的 `syntax` 包叫 `_Name`，指的是同一种 token。

### 第二步：语法分析（parser 视角）

parser 按语法规则消费 token：

| 看到的 token | 动作 | 产出节点 |
|---|---|---|
| `package` `hello` `;` | 解析包声明 | `File` 的包名 |
| `func` `add` `(` … `)` `int` `{` | 解析函数声明与签名 | `FuncDecl` + `FuncType` + `FieldList` |
| `return` `a` `+` `b` `;` | 解析返回语句与二元表达式 | `ReturnStmt` + `BinaryExpr` |
| `}` `;` | 函数体结束 | `BlockStmt` 收尾 |

关键：parser 看到 `a` `,` `b` `int` 四个 token，才知道前两个名字共享第三个 token 表示的类型；看到 `+`，才把左右两个表达式组合成 `BinaryExpr`。

### parser 内部：递归下降具体长什么样

parser 只有三个基本动作：

```go
p.tok        // 当前 token
p.next()     // 读到下一个 token
p.got(tok)   // 当前是 tok？是则吃掉并前进，返回 true
p.want(tok)  // 必须是 tok，否则报错
```

然后每种语法结构一个函数。拿上面的示例走一遍，缩进表示调用栈，右边是这一步消耗的 token：

```text
fileOrNil()
├─ got(_Package)              package
├─ name()                     hello
├─ want(_Semi)                ;
├─ next() 吃掉 func
├─ funcDeclOrNil()
│  ├─ name()                  add
│  ├─ funcType()
│  │  ├─ want(_Lparen)        (
│  │  ├─ paramList()          a , b int )
│  │  │  ├─ paramDeclOrNil() → a
│  │  │  ├─ paramDeclOrNil() → b int
│  │  │  └─ 从右往左分发类型 → a 也得到 int
│  │  └─ funcResult()         int
│  └─ funcBody() → blockStmt()
│     ├─ want(_Lbrace)        {
│     ├─ stmtList()
│     │  └─ stmtOrNil()       return → ReturnStmt
│     │     ├─ next()         return
│     │     └─ exprList() → expr() → binaryExpr()
│     │        ├─ unaryExpr() → a
│     │        ├─ 看到 +（precAdd），next()
│     │        └─ binaryExpr(nil, precAdd) → b
│     └─ want(_Rbrace)        }
└─ _EOF
```

三个要点：

- 每个函数只负责自己那条语法规则，吃掉自己的 token 就返回；
- **递归 = 调用栈嵌套**：`blockStmt` 调 `stmtList`，`stmtList` 调 `stmtOrNil`，`stmtOrNil` 调 `expr`……源码嵌套多深，调用栈就多深；
- **不需要回溯**：每个函数看当前 token 就能决定走哪个分支（`stmtOrNil` 看是不是 `_Return`，`funcDeclOrNil` 看是不是 `_Name`）。

#### `a, b int` 的共享类型是怎么实现的

parser 先逐个收参数，然后**从右往左**把类型补给前面没写类型的名字。真实代码（`paramList` 末尾，省略了报错分支）：

```go
} else if named != len(list) {
    var typ Expr
    for i := len(list) - 1; i >= 0; i-- {
        par := list[i]
        if par.Type != nil {
            typ = par.Type   // b int：记住 int
        } else if typ != nil {
            par.Type = typ   // a：补上 int
        }
    }
}
```

`b` 先拿到 `int`；向左走到 `a`，`a` 没类型，就把 `int` 补给它。这就是"前两个名字共享第三个 token 的类型"在代码里的样子。

#### `a + b` 的递归是怎么发生的

```go
func (p *parser) expr() Expr { return p.binaryExpr(nil, 0) }

func (p *parser) binaryExpr(x Expr, prec int) Expr {
    if x == nil {
        x = p.unaryExpr()          // 吃掉 a
    }
    for (p.tok == _Operator || p.tok == _Star) && p.prec > prec {
        t := new(Operation)
        t.Op = p.op                // +
        tprec := p.prec            // precAdd
        p.next()
        t.X = x
        t.Y = p.binaryExpr(nil, tprec) // 递归吃掉 b
        x = t
    }
    return x
}
```

`unaryExpr` 吃掉 `a`；看到 `+`（优先级 `precAdd`），递归调 `binaryExpr` 吃掉 `b`；返回后组装成 `Operation{Op: Add, X: a, Y: b}`。

> 名字差异：编译器内部把二元表达式叫 `Operation`（`syntax/nodes.go`）；标准库 `go/ast` 叫 `BinaryExpr`。前面的示例用的是后者，所以树里显示 `BinaryExpr`，指的是同一个东西。

### 第三步：AST

同一程序解析后的 AST（简化树，本机实测）：

```text
File: package hello
  FuncDecl: add
    FuncType
      FieldList
        Field: a,b
          Ident: int
      FieldList
        Field: (unnamed)
          Ident: int
    BlockStmt
      ReturnStmt
        BinaryExpr: +
          Ident: a
          Ident: b
```

读法：

- `File` 是根，包含包名和一个函数声明；
- `FuncDecl` 有类型（参数 + 返回值）和函数体；
- 参数 `a,b` 共享一个 `Field`，类型是 `Ident: int`；
- 返回值没有名字，所以是 `(unnamed)`；
- `return` 的表达式是 `BinaryExpr(+)`，左右分别是 `Ident: a`、`Ident: b`。

### 三阶段对照

| 阶段 | 输入 | 输出 | 丢掉了什么 |
|---|---|---|---|
| 词法 | 字符流 | token 流 | 空白、注释、换行的原始形式 |
| 语法 | token 流 | AST | 关键字/标点/分号的具体写法，只保留结构 |
| 类型检查（第 04 章） | AST | 带类型的 AST/IR | 纯语法结构，换成类型与语义信息 |

> AST 不保留 `package`、`func`、`{`、`;` 这些符号本身，但**保留位置信息**（每个节点的 `Pos`），所以报错能指回源码。

## 3.5 报错为什么能一次报好几条？

C++ 编译器常常"第一个错误就停"，Go 的解析器会**尽量往下读**。秘诀是错误恢复：

- 遇到不认识的 token，调用 `p.errorAt(pos, msg)` 记一笔；
- 然后调用 `p.advance(followlist...)`，一路跳过 token，直到看见一个"能重新开始"的 token（比如 `;`、`)`、`}`）；
- 从那里继续解析。

💡 **类比：老师批改作文。** 看到一个错别字不会停笔，而是继续读，把后面的毛病也一起圈出来。

> 📌 `src/cmd/compile/internal/syntax/parser.go` · `errorAt`、`advance`
> 另外 `syntax.CheckBranches` 是一个解析模式：开启后会额外检查 `break`/`continue`/`goto` 的标签是否合法。

---

## 3.6 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

### 🧪 3-A 把示例程序解析成 AST

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/astdump
go run .
```

本机实测输出（节选）：

```text
== 顶层声明 ==
GenDecl  import       ../pipeline/main.go:8:1
GenDecl  type         ../pipeline/main.go:10:1
GenDecl  type         ../pipeline/main.go:14:1
FuncDecl Area         ../pipeline/main.go:16:1
FuncDecl sum          ../pipeline/main.go:18:1
FuncDecl makeAdder    ../pipeline/main.go:26:1
FuncDecl main         ../pipeline/main.go:30:1

== sum 的 AST（节选） ==
     0  *ast.BlockStmt {
     1  .  Lbrace: ../pipeline/main.go:18:21
     2  .  List: []ast.Stmt (len = 3) {
     3  .  .  0: *ast.AssignStmt {
     ...
    19  .  .  .  Rhs: []ast.Expr (len = 1) {
    20  .  .  .  .  0: *ast.BasicLit {
    23  .  .  .  .  .  Kind: INT
    24  .  .  .  .  .  Value: "0"
```

你能清楚看到：`BlockStmt` 里 3 条语句、第一条是 `AssignStmt`、右边是整数字面量 `0`。

> 这个例子用的是标准库 `go/parser`，与编译器的 `internal/syntax` 语法相同、节点命名相似。编译器内部的 AST 用 `-d=astdump` 也能导出（第 04 章演示）。

### 🧪 3-B 亲手触发一次"自动分号"错误

```bash
mkdir -p /tmp/syntaxlab && cd /tmp/syntaxlab
cat > semi.go <<'EOF'
package main

func f() int {
	return
	1
}
func main() { _ = f() }
EOF
go tool compile semi.go
```

本机实测输出：

```text
semi.go:4:2: not enough return values
	have ()
	want (int)
semi.go:5:2: 1 (untyped int constant) is not used
semi.go:6:1: missing return
```

一个换行错误报出三条——这就是错误恢复 + 多阶段检查的效果。把 `return` 和 `1` 写到同一行，错误就消失了。

---

### 🧪 3-C 亲眼看见"被插入的分号"

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/scantok
go run .
```

本机实测（节选）：

```text
return   "return" demo.go:4:2
;        "\n"     demo.go:4:8
INT      "1"      demo.go:5:2
;        "\n"     demo.go:5:3
}        ""       demo.go:6:1
;        "\n"     demo.go:6:2
```

源码里没有这几个 `;`，是扫描器在换行处插入的。`lit` 列显示 `"\n"`，说明它是"由换行转换来的分号"；显式写 `;` 时 `lit` 会是 `";"`。

## 3.7 源码锚点

| 阶段 | 文件 | 函数/类型 |
|---|---|---|
| 词法扫描 | `src/cmd/compile/internal/syntax/scanner.go` | `next` |
| token 定义 | `src/cmd/compile/internal/syntax/tokens.go` | token 常量 |
| 解析入口 | `src/cmd/compile/internal/syntax/syntax.go` | `Parse` |
| 递归下降主体 | `src/cmd/compile/internal/syntax/parser.go` | `fileOrNil` |
| 错误恢复 | `src/cmd/compile/internal/syntax/parser.go` | `errorAt`、`advance` |
| AST 节点 | `src/cmd/compile/internal/syntax/nodes.go` | `FuncDecl`、`ForStmt`、`BlockStmt` 等 |

---

## 本章自测

1. Go 为什么不写分号也不会语法错？换行在什么情况下会被当成 `;`？
2. AST 节点为什么要保存位置（`Pos`）？哪些地方会用到它？
3. 为什么一个"return 换行"的错误能报出三条消息？

<details>
<summary>参考答案</summary>

1. 扫描器在行末自动插入分号。规则：行末 token 是标识符、字面量、`break`/`continue`/`fallthrough`/`return`、`++`/`--`、`)`/`]`/`}` 时，插入 `;`。
2. 报错定位、DWARF 调试信息、`//line` 指令映射、优化日志（如 `-m` 的输出来源行）都依赖位置。
3. 扫描器在 `return` 后补了分号；类型检查发现"返回值不够"，又把 `1` 当成未使用表达式，并发现函数末尾缺 return。解析器在错误后继续工作，所以多条错误能一起报出来。

</details>

---

## 延伸阅读

- [Go 语言规范：词法与语法](https://go.dev/ref/spec#Lexical_elements)
- 书：[《Go 语言设计与实现》第 2 章](https://draven.co/golang/)（词法/语法小节）
- 源码：`src/cmd/compile/internal/syntax/README.md`（如果存在），以及 `parser_test.go` 里的用例

---

**下一章**：[04 类型检查与 IR：从"语法正确"到"可以施工"](04-typecheck-ir.md)
