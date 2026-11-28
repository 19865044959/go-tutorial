# 第 00 章 导读：把编译器当成一座翻译工厂

> **本章目标（15 分钟）**：知道这本书怎么读、工具链怎么用、源码怎么找。
> **路线**：速通必读 ★★★

---

## 0.1 先给你一个能把整本书串起来的画面

你写过 C/C++，对 `gcc main.c -o main` 背后发生的事大概有个模糊印象。现在换成 Go：

```bash
go build -o app main.go
```

**把 Go 编译器想象成一座翻译工厂。**

你交进去的 `main.go` 是一份中文手稿。工厂里有一条流水线：

| 车间 | 干什么 | 现实类比 | 本书章节 |
|---|---|---|---|
| 词法分析 | 把手稿切成一个个有意义的词 | 把句子切成单词 | 03 |
| 语法分析 | 检查词能否按语法组成句子，产出 AST | 分析主谓宾、画出句子结构图 | 03 |
| 类型检查 | 检查语义是否成立 | 校对"苹果吃了我"——语法没错，事理不通 | 04 |
| 中间表示（IR） | 翻译成一种与具体机器无关的"世界语" | 先把中文译成世界语，再分发各国译者 | 04 |
| 优化 | 让译文更短、更快 | 编辑润色，删废话、合并重复句 | 05 |
| SSA / 机器码 | 变成目标机器的具体指令 | 把世界语译成日语，逐字逐句定稿 | 06 |
| 汇编与链接 | 把各章节装订成一本完整的书 | 印刷厂装订成册 | 02/06 |

而程序跑起来之后，`goroutine` 调度、内存分配、GC 又是另一套体系——**把运行时想象成一座城市的市政系统**：调度器是交通指挥，分配器是仓储物流，GC 是环卫部门。

这两个类比会贯穿全书。每章都会在同一个类比体系里往下钻，不会每章换一套比喻让你重新适应。

---

## 0.2 这本书承诺什么，不承诺什么

**读完你会：**

1. 能在本地的 Go 源码树里，按"问题 → 包 → 文件 → 函数"独立定位代码；
2. 能说清一次 `go build` 从源码到可执行文件经过了哪些阶段、每个阶段由哪个包负责；
3. 能说清 Go 运行时三大件——调度器、内存分配器、GC——各自解决什么问题、关键数据结构长什么样；
4. 会用手册里的工具（`GOSSAFUNC`、`-gcflags`、`GODEBUG`、pprof）观察编译器与运行时的真实行为。

**这本书不承诺：**

- 不教你写一个编译器（那是《Crafting Interpreters》的事）；
- 不逐行讲解 Go 语法（第 01 章只讲读源码必需的差异点）；
- 不覆盖全部优化 pass（只挑主干和与运行时密切相关的）。

---

## 0.3 两条阅读路线

```mermaid
flowchart LR
    subgraph FAST["3 天速通线"]
        direction LR
        A0[00 导读] --> A1[01 Go 速成] --> A2[02 总览★] --> A3[03 词法语法] --> A4[04 类型与 IR] --> A5[05 内联/逃逸★] --> A6[06 SSA 概念★] --> A7[07 调度器★] --> A8[08 分配器★] --> A9[09 GC★]
    end
    subgraph DEEP["完整深入线"]
        direction LR
        B2[02] --> B3[03] --> B4[04] --> B5[05] --> B6[06 全] --> B7[07] --> B8[08] --> B9[09] --> B10[10 新特性]
    end
```

- **3 天速通**：按上表顺序，只读标了 ★ 的小节，实验只做标 ★ 的。目标是建立全景图，能跟人讲明白，遇到问题知道去哪儿查。
- **完整深入**：全部小节 + 全部实验 + 第 10 章的"加一个 pass"练习。目标是能动手改。

每章开头都会标注：`速通必读 ★★★` / `深入选读 ★★` / `按需查阅 ★`。

---

## 0.4 工具链：已经装好了，你只管用

本教程的所有实验，都使用**从当前目录这棵 Go 源码树编译出来的工具链**——读的源码和跑的行为是同一套。

### 每次开新终端，先执行

```bash
source /mnt/d/work/Compiler/go-tutorial/env.sh
```

它做三件事：把 `GOROOT` 指向本地源码树、把本地 `go` 放到 `PATH` 最前、设置 `GOTOOLCHAIN=local` 禁止自动切换。

验证：

```bash
go version        # 应显示 go1.28-devel_26a3c1f26e ...
go env GOROOT     # 应为 /mnt/d/work/Compiler/go
```

本机实测输出：

```text
$ go version
go version go1.28-devel_26a3c1f26e Tue Nov 10 22:40:45 2026 -0800 linux/amd64
```

> ⚠️ 不要把这个 `go` 写进全局 PATH 覆盖系统 Go。它是开发版工具链，只服务本书实验。

### 用 GoLand 读源码（Windows + WSL）

如果你的 GoLand 跑在 Windows 上，**不能**在 `Settings → Go → GOROOT` 里直接填 `/mnt/d/...`：那是 Linux SDK，Windows 端无法执行 `bin/go` 来校验，会提示"不是有效的 Go SDK 主路径"。

正确做法：

1. GoLand 欢迎页 → **Remote Development → WSL** → 选择 Ubuntu；
2. 在 WSL 远程窗口里打开 `/mnt/d/work/Compiler/go-tutorial`（读源码时再挂载 `/mnt/d/work/Compiler/go`）；
3. 在**远程窗口**的 `Settings → Go → GOROOT` 里填 `/mnt/d/work/Compiler/go`。

源码树根目录已经补上 SDK 校验需要的 `VERSION` 文件。若不用 GoLand 远程模式，也可以用 VS Code + Remote-WSL，设置 `"go.goroot": "/mnt/d/work/Compiler/go"`。

### 如果工具链坏了，怎么重建

我已经用 Go 1.26.0（bootstrap，位于 `/home/zhy/toolchains/go1.26.0`）编译过一次。需要重建时：

```bash
cd /mnt/d/work/Compiler/go/src
GOROOT_BOOTSTRAP=/home/zhy/toolchains/go1.26.0 ./make.bash
```

原理在第 02 章讲：新编译器必须由"上一代编译器"编译出来，`GOROOT_BOOTSTRAP` 就是上一代。

---

## 0.5 源码阅读工具箱

本书的源码锚点长这样：

> 📌 `src/cmd/compile/internal/gc/main.go` · `func Main`

意思是：在本地树里打开这个文件，找这个函数。**不用行号**——源码会变，函数名不会。

三个够用的查找命令（在 `/mnt/d/work/Compiler/go` 下执行）：

```bash
# 1. 按函数名找定义
grep -rn "func Main(" src/cmd/compile/internal/gc

# 2. 按包找文件
ls src/cmd/compile/internal/syntax

# 3. 找谁调用了某个函数
grep -rn "noder.LoadPackage" src/cmd/compile
```

读源码时记住一句话：**先看调用链，再看实现**。`gc/main.go` 的 `Main` 函数就是整条编译流水线的目录，顺着它往下读，比从任何一个细节文件钻进去都快。

---

## 0.6 阅读约定

| 记号 | 含义 |
|---|---|
| ★★★ / ★★ / ★ | 速通必读 / 深入选读 / 按需查阅 |
| 📌 | 源码锚点：文件 + 函数名 |
| ⚠️ 与上游不同 | 本树快照（1.28-dev）与网上常见资料（1.24~1.27）写法不一致的地方 |
| 🧪 | 动手实验，命令可直接复制 |
| 💡 | 现实类比 |
| `<details>` 折叠 | 自测题答案，先自己想再点开 |

本树是官方 `golang/go` 在 commit `26a3c1f26e` 的快照（Go 1.28 开发版），不是魔改分支。网上老教程找不到的包（如 `ssacompile`、`midway`），是上游 1.27/1.28 的新代码——遇到时按 ⚠️ 标注理解即可。

---

## 0.7 开始之前：一个 30 秒的热身

工具链就绪后，跑一次贯穿全书的示例（后面每章都会回到它）：

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/pipeline
go run .
```

看到输出就说明环境没问题。记下这个程序——第 03 章我们把它拆成 token，第 05 章看它哪些变量逃逸到堆，第 06 章看它的 SSA。

---

## 本章自测

1. 为什么本书要求用本地树编译出的 `go`，而不是系统自带的 Go？
2. 源码锚点为什么用"文件 + 函数名"而不是行号？
3. 如果 `make.bash` 报错说 bootstrap 版本太低，你应该检查哪个环境变量？

<details>
<summary>参考答案</summary>

1. 为了"读的源码"和"跑的行为"是同一套；否则实验现象可能和你正在读的代码对不上。
2. 源码会随版本变动，行号会漂移；函数名相对稳定。需要固定证据时可加 GitHub permalink（固定 commit）。
3. `GOROOT_BOOTSTRAP`，它必须指向 ≥ Go 1.26.0 的工具链（本树 `src/cmd/dist/buildtool.go` 的 `minBootstrap` 常量）。

</details>

---

**下一章**：[01 Go 速成：只讲 C/C++ 老手需要知道的差异](01-go-crash-course.md)
