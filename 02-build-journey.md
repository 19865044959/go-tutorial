# 第 02 章 一次 go build 的旅程

> **本章目标（40 分钟）**：从 `go build` 到可执行文件，建立一张完整的地图；后面每一章都是把这张图上的一个节点放大。
> **路线**：速通必读 ★★★

---

## 2.1 先纠正一个错觉：`go` 命令不是编译器

你敲下：

```bash
go build -o app main.go
```

直觉上，好像 `go` 这个程序把 `main.go` 读进去、吐出一个 `app`。**不是。**

💡 **把 `go` 命令想象成出版社的项目经理。**

项目经理不翻译、不排版。他做的是：看你的书引用了哪些章节（import 了哪些包）、检查哪些译本已经存在（构建缓存）、把任务分派给各位译者（调用 `compile`）、最后把成品交给装订车间（调用 `link`）。

真正干活的是两个独立的可执行文件：

| 角色 | 可执行文件 | 位置 | 职责 |
|---|---|---|---|
| 项目经理 | `go` | `go/bin/go` | 分析依赖、调度、缓存、参数转发 |
| 译者 | `compile` | `go/pkg/tool/linux_amd64/compile` | 单个包：源码 → 目标文件 |
| 装订工 | `link` | `go/pkg/tool/linux_amd64/link` | 多个目标文件 + 运行时 → 可执行文件 |

> 📌 `src/cmd/go` · 包 `cmd/go` —— 项目经理的源码。它很大，本书不深入，知道它负责调度就够了。

这也解释了一个常见疑问：为什么改了注释，`go build` 有时也很快？因为项目经理发现"这个译本和上次一模一样"，直接从**构建缓存**里拿成品，根本没叫译者。

---

## 2.2 全景图

```mermaid
flowchart TD
    SRC["main.go 及依赖包的源码"] --> GO["cmd/go<br/>项目经理：算依赖、查缓存、派活"]
    GO -.->|"缓存命中，直接复用"| CACHE[("build cache")]
    GO --> C1["compile：逐个包编译"]
    C1 --> OBJ[".a 目标文件<br/>（含机器码和导出数据）"]
    OBJ --> LINK["link：链接器"]
    LINK --> EXE["可执行文件<br/>ELF / PE / Mach-O"]
    EXE --> RUN["运行时接管：<br/>调度 goroutine、GC"]
```

注意右下角：**程序能跑起来，还有运行时的一份功劳**。编译器负责把 `go f()` 变成"调用 `runtime.newproc`"，真正的并发调度是第 07 章的事。编译器和运行时是两套系统，通过约定好的函数调用握手。

---

## 2.3 编译车间内部：八个工位

`compile` 一次只处理**一个包**。走进车间，流水线是这样：

```mermaid
flowchart LR
    A["源码<br/>.go"] --> B["① 词法 + 语法<br/>internal/syntax"]
    B --> C["② 类型检查<br/>internal/types2"]
    C --> D["③ 统一 IR<br/>internal/noder"]
    D --> E["④ 内联 / 去虚化<br/>internal/inline"]
    E --> F["⑤ 逃逸分析<br/>internal/escape"]
    F --> G["⑥ walk：语法降级<br/>internal/walk"]
    G --> H["⑦ 构建 SSA<br/>internal/ssagen"]
    H --> I["⑧ SSA 优化<br/>internal/ssacompile"]
    I --> J["lower 降级 + 寄存器分配<br/>ssacompile"]
    J --> K["机器指令<br/>cmd/internal/obj"]
```

每个工位一句话：

| # | 工位 | 干什么 | 类比 | 详见 |
|---|---|---|---|---|
| ① | 词法/语法 | 字符流 → token → AST | 把句子切成词，再画出句子结构 | 第 03 章 |
| ② | 类型检查 | 验证 AST 的类型是否自洽 | 校对"苹果吃了我"的事理错误 | 第 04 章 |
| ③ | 统一 IR | 把 AST 转成编译器自己的中间表示 | 译成"世界语"，后续工序只认它 | 第 04 章 |
| ④ | 内联/去虚化 | 把小函数塞进调用点；把接口调用变直接调用 | 把"请叫隔壁王师傅"改成直接自己干 | 第 05 章 |
| ⑤ | 逃逸分析 | 判断变量能不能留在栈上 | 判断这件行李是放随身包，还是必须存仓库 | 第 05 章 |
| ⑥ | walk | 把 `switch`、`map`、`select` 等语法糖拆成基本操作 | 把"满汉全席"拆成一道道标准工序 | 第 06 章 |
| ⑦ | 构建 SSA | IR → 静态单赋值形式 | 给每个变量发工号，且只允许写一次 | 第 06 章 |
| ⑧ | SSA 优化 | 常量折叠、公共子表达式、死代码、寄存器分配 | 施工前合并重复工序、精简材料 | 第 06 章 |

### 先认门牌：`internal/gc` 不是垃圾回收

进车间之前先看门牌，否则后面几十个目录名会像乱码。最容易误会的是 `internal/gc`：

> **`gc` = Go Compiler**（Go 编译器早年的名字），和垃圾回收（Garbage Collection，也叫 GC）**没有关系**。

`compile` 命令自己的 `main` 很薄，在 `src/cmd/compile/main.go`：它只负责按目标架构做初始化，然后调用 `gc.Main`。真正的总调度在 `internal/gc` 包的 `Main` 函数（`gc/main.go`）——一个函数按顺序串起了整条流水线（解析、类型检查、内联、walk、SSA……）。**这就是为什么本书把 `gc/main.go` 单独拎出来当入口：顺着它读，比自己从任何细节文件钻进去都快。**

其他主要门牌（每个后面都会专章展开）：

| 目录 | 一句话职责 |
|---|---|
| `internal/gc` | 编译总流程（driver），入口就是 `Main` |
| `internal/syntax` | 词法 + 语法分析，产出 AST |
| `internal/types2` | 类型检查（与标准库 `go/types` 同源的实现） |
| `internal/noder` | 把 AST 转成 IR；统一 IR 的读写 |
| `internal/ir` | IR 的节点定义（编译器的"世界语词汇表"） |
| `internal/inline` | 内联、去虚化 |
| `internal/escape` | 逃逸分析 |
| `internal/walk` | 语法降级（把高层语法糖拆成基本操作） |
| `internal/ssagen` | 把 IR 构造成 SSA |
| `internal/ssa` | SSA 的数据结构（Func/Value/Block） |
| `internal/ssacompile` | SSA 优化 pass 的驱动和实现 |
| `cmd/internal/obj` | 机器指令与目标文件写出 |

### 本树与网上老资料的差异 ⚠️

如果你去搜 Go 编译器文章，会看到"SSA 包在 `cmd/compile/internal/ssa`"。**本树（1.28-dev）刚做过拆分**：

- `internal/ssa`：只放 SSA 的**数据结构**（`Func`、`Value`、`Block` 等）；
- `internal/ssacompile`：放**优化 pass 的驱动和实现**（pass 表在 `ssacompile/compile.go` 的 `passes` 变量里）；
- `internal/ssagen`：负责把 IR 构造成 SSA（`buildssa`）。

看老文章时，把"`ssa` 里的 pass"自动替换成"`ssacompile` 里的 pass"即可。

---

## 2.4 三个关键交接点

整条流水线，数据的形态变了四次：

```text
main.go ──syntax──▶ AST ──types2+noder──▶ IR ──ssagen──▶ SSA ──ssacompile──▶ 机器指令 ──obj──▶ .o ──link──▶ a.out
```

**交接点 1：AST → IR（叫 "noding"）**

语法树很好懂，但优化器不爱用：节点种类太多、语义太"高"。于是编译器把它转成自己的 IR（中间表示），并且用一种叫 **unified IR** 的格式来序列化和导入导出。

💡 类比：各国译者先把原稿统一译成**世界语**。之后无论是出日文版还是英文版，都从世界语转，不再回头啃中文。

> 📌 `src/cmd/compile/internal/noder/unified.go` · `unified`
> 📌 `src/cmd/compile/internal/noder/irgen.go` · `checkFiles`（types2 类型检查入口）

**交接点 2：IR → SSA**

SSA（Static Single Assignment，静态单赋值）是优化器的通用语言：**每个变量只被赋值一次**，之后的修改都产生新名字。这样"这个值从哪来"永远只有一个答案，优化器不用做哲学思辨。

💡 类比：给每个工件贴唯一工号。1 号工件只生产一次；要改，就生产 1′ 号。质检员看到工号就能追溯来源。

> 📌 `src/cmd/compile/internal/ssagen/pgen.go` · `Compile`
> 📌 `src/cmd/compile/internal/ssagen/ssa.go` · `buildssa`

**交接点 3：SSA → 机器指令**

SSA 里还是"与机器无关"的操作；`lower` 把它们降级成目标架构的指令，寄存器分配器再把无限的虚拟寄存器塞进有限的真实寄存器，最后 `obj` 写出目标文件。

💡 类比：把标准工序单翻译成某家工厂的具体设备操作，并给每道工序分配有限的工位。

> 📌 `src/cmd/compile/internal/ssacompile/compile.go` · `passes`（pass 清单）
> 📌 `src/cmd/compile/internal/gc/obj.go` · `dumpobj`

---

## 2.5 链接器：把散装章节装订成书

到这里，每个包都编译成了自己的 `.a`（归档文件，里面是机器码 + 导出数据）。但它们还互相不知道对方在哪。

链接器做三件事：

1. **符号解析**：`main.main` 调用了 `fmt.Println`，后者的地址在哪？把调用方和定义方对上号。
2. **重定位**：先假设地址是 0，最后统一搬到真实地址，把所有引用改过来。
3. **拼装**：把运行时、标准库、你的包按段（代码段、数据段等）装订成一个 ELF 文件，并设置好入口。

💡 类比：每章单独排版时，页码都从 1 开始；装订成书时必须**全局重编页码**，并把目录里的"第 3 章"改成真实页号。

Go 的特别之处：**运行时是链接进去的**，不是操作系统加载的共享库。所以一个 Go 二进制可以在没装 Go 的机器上直接跑。

---

## 2.6 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。
> 所有命令在 `go-tutorial/examples/pipeline` 目录下运行。

### 🧪 2-A 看项目经理派了哪些活

构建缓存按**内容哈希**命中，所以先随便改动 `main.go` 的一行（比如加个空格），再运行：

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/pipeline
go build -x -o /tmp/pipeline . 2>&1 | grep -E "compile|link -o" | head -4
```

本机实测输出（节选，路径有删节）：

```text
/mnt/d/work/Compiler/go/pkg/tool/linux_amd64/compile -o $WORK/export/b001.a \
  -linkobj $WORK/b001/_go_.o -trimpath "$WORK/b001=>" -p main -lang=go1.24 \
  -complete -goversion "go1.28-devel_26a3c1f26e ..." -c=6 \
  -nolocalimports -importcfg $WORK/b001/importcfg ./main.go
...
GOROOT='/mnt/d/work/Compiler/go' /mnt/d/work/Compiler/go/pkg/tool/linux_amd64/link \
  -o $WORK/b001/exe/a.out -importcfg $WORK/b001/importcfg.link \
  -buildmode=exe -extld=gcc ...
```

重点看三个参数：`-p main`（包名）、`-o`（输出）、`-importcfg`（去哪儿找依赖的导出数据）。

### 🧪 2-B 看某个函数的汇编

```bash
go build -gcflags=-S -o /tmp/pipeline . 2>&1 | sed -n '/^main\.sum /,/RET/p' | head -8
```

本机实测输出（行首的源码位置来自 `main.go`）：

```text
main.sum STEXT nosplit size=21 align=0x0 args=0x8 locals=0x0 funcid=0x0
	0x0000 00000 (main.go:18)	TEXT	main.sum(SB), NOSPLIT|NOFRAME|ABIInternal, $0-8
	0x0000 00000 (main.go:18)	FUNCDATA	$0, gclocals·g5+hNtRBP6YXNjfog7aZjQ==(SB)
	0x0000 00000 (main.go:18)	PCDATA	$3, $1
	0x0000 00000 (main.go:20)	XORL	CX, CX
	0x0006 00006 (main.go:21)	ADDQ	CX, DX
	0x0009 00009 (main.go:20)	INCQ	CX
	0x000f 00015 (main.go:20)	JGT	6
	0x0011 00017 (main.go:23)	MOVQ	DX, AX
	0x0014 00020 (main.go:23)	RET
```

输出是 Plan 9 汇编，不是 AT&T。`TEXT main.sum(SB)` 是函数标签，`MOVQ`、`ADDQ` 是 64 位搬移/加法。注意 `NOSPLIT|NOFRAME`：编译器发现这个函数不需要栈帧、不需要栈增长检查——这是它已经"看懂"了你代码的证据（第 07 章讲栈增长时会回来）。

### 🧪 2-C 看 SSA 的每一步（全书最有用的工具）

```bash
GOSSAFUNC=main.sum go build -o /tmp/pipeline .
```

本机实测会打印：

```text
# example.com/pipeline
dumped SSA for sum,1 to ./ssa.html
```

当前目录出现 `ssa.html`（本机约 129 KB）。用浏览器打开：左边是源码，右边是 SSA 的**每一轮 pass**，点任意一行源码，能看到它在每个阶段的形态变化。

> 小提示：`GOSSAFUNC` 的值是"函数名"，不是文件名；`main.sum` 表示 main 包的 sum 函数。

### 🧪 2-D 看最终产物

```bash
go version -m /tmp/pipeline      # 二进制里嵌的构建信息
go tool nm /tmp/pipeline | grep " main\."
```

`go version -m` 会打印 Go 版本、模块路径和一堆构建参数。

`nm` 默认只有一行（本机实测）：

```text
  492120 T main.main
```

**咦？`main.sum` 和 `makeAdder` 哪去了？** 因为它们被**内联**进 `main.main` 了——第 05 章的主角。关掉内联再看：

```bash
go build -gcflags='-l' -o /tmp/pipeline_noinline .
go tool nm /tmp/pipeline_noinline | grep " main\."
```

```text
  492180 T main.Rect.Area
  492220 T main.main
  4921c0 T main.makeAdder
  492320 t main.makeAdder.func1
  4921a0 T main.sum
```

同一个程序、两个二进制：一个是"优化过的世界"，一个是"没优化的世界"。这个对比会在第 05、06 章反复出现。

---

## 2.7 源码锚点汇总

这张表是整条流水线的**源码地图**：左边是 2.3 节讲过的阶段，右边是本地树里实现它的文件和函数（这些包在 2.3 的"门牌表"里都出现过，这里精确到文件）。用法：读到哪个阶段想追代码，直接按表打开文件，搜函数名跳过去（例如 `grep -n "func Compile(" src/cmd/compile/internal/ssagen/pgen.go`），不用全局乱找。

只写函数名、不写行号，是因为源码一更新行号就会漂移，而函数名是稳定的。全书的 📌 锚点都按这个规则。

| 阶段 | 文件 | 函数/变量 |
|---|---|---|
| 编译主流程 | `src/cmd/compile/internal/gc/main.go` | `Main` |
| 解析入口 | `src/cmd/compile/internal/noder/noder.go` | `LoadPackage` |
| 类型检查 | `src/cmd/compile/internal/noder/irgen.go` | `checkFiles` |
| 统一 IR | `src/cmd/compile/internal/noder/unified.go` | `unified` |
| 交错内联 | `src/cmd/compile/internal/inline/interleaved/interleaved.go` | `DevirtualizeAndInlinePackage` |
| 逃逸分析 | `src/cmd/compile/internal/escape/escape.go` | `Funcs` |
| 语法降级 | `src/cmd/compile/internal/walk/walk.go` | `Walk` |
| IR→SSA | `src/cmd/compile/internal/ssagen/pgen.go` | `Compile` |
| SSA 构建 | `src/cmd/compile/internal/ssagen/ssa.go` | `buildssa` |
| SSA pass 表 | `src/cmd/compile/internal/ssacompile/compile.go` | `passes` |
| 目标文件 | `src/cmd/compile/internal/gc/obj.go` | `dumpobj` |

---

## 本章自测

1. `go build` 过程中，"项目经理"和"译者"分别是谁？缓存命中的时候谁没被调用？
2. 排序：AST → SSA → IR → 机器指令 → 目标文件。哪个顺序是对的？中间两次"换语言"分别发生在哪？
3. `GOSSAFUNC` 为什么比直接看 `-S` 汇编更适合学习优化？

<details>
<summary>参考答案</summary>

1. 项目经理是 `go`（`cmd/go`），译者是 `compile`（`compile` 工具，按包调用），装订工是 `link`。缓存命中时 `compile` 不会被调用。
2. 正确顺序：AST → IR → SSA → 机器指令 → 目标文件。第一次换语言是 AST→IR（noding，世界语），第二次是 IR→SSA（静态单赋值，工号制）。
3. `-S` 只给你最终汇编，看不到中间过程；`GOSSAFUNC` 生成 HTML，把每个 pass 前后的 SSA 都画出来，能对照源码看"优化在哪一步发生"。

</details>

---

## 延伸阅读

- 官方：[A Quick Guide to Go's Compiler](https://go.dev/src/cmd/compile/README)（读完本章再看，会很有共鸣）
- 中文：[《Go 语言设计与实现》第 2 章 编译原理](https://draven.co/golang/)（概念图更细，部分包名是旧版）
- 源码：`src/cmd/compile/README.md`（注意：本树里它还没更新 `ssacompile` 的拆分，以代码为准 ⚠️）

---

**下一章**：[03 词法/语法分析：把源码切成词，再画成树](03-syntax.md)
