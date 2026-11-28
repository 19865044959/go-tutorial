# 第 10 章 1.28-dev 新东西与源码地图

> **本章目标（30 分钟）**：知道这棵树相比网上大多数 Go 教程"新"在哪，避免照着旧文章找不到代码；拿到一张可长期使用的源码地图。
> **路线**：按需查阅 ★

---

## 10.1 版本坐标

本教程基于官方 `golang/go` 的 commit `26a3c1f26e`，版本 `go1.28-devel`。网上大部分 Go 编译器文章写于 1.20~1.24，**目录和 pass 位置已经变过**。

```mermaid
flowchart LR
    A["Go 1.24 ~ 1.25<br/>SSA pass 都在 internal/ssa"] --> B["Go 1.26<br/>新增 bloop、slice"]
    B --> C["Go 1.27<br/>新增 midway、SIMD 实验"]
    C --> D["Go 1.28-dev（本树）<br/>拆出 ssacompile<br/>新增 contraire、rewriteresults、stats"]
```

| 包/特性 | 从哪个版本开始 | 作用 |
|---|---|---|
| `bloop` | 1.26 | 处理 `testing.B.Loop` 的保活 |
| `slice` | 1.26 | 切片操作优化 pass |
| `midway` + `src/simd` | 1.27 | AST 层 SIMD 改写（需 `GOEXPERIMENT=simd`） |
| `ssacompile` | 1.28-dev | 从 `internal/ssa` 拆出的 pass 驱动与实现 |
| `contraire` | 1.28-dev | 类型检查器的语法模糊测试器（不在编译主链路） |
| `rewriteresults` | 1.28-dev | 把返回局部变量改用结果参数存储 |
| `stats` | 1.28-dev | 编译器统计信息（`-stats`） |
| `testimporter` | 1.28-dev | 取代原 `importer` 的测试导入器 |

> 这些结论来自对官方仓库各版本标签的目录/导入对照，不是猜的。

---

## 10.2 最大的结构变化：`ssa` 与 `ssacompile` 分家

旧文章常说："SSA pass 在 `cmd/compile/internal/ssa`，pass 表是 `ssa/compile.go` 里的 `passes`。"

在本树里：

- `internal/ssa`：只保留 **SSA 的数据结构和接口**（`Func`、`Value`、`Block`、`Compiler` 接口）；
- `internal/ssacompile`：**pass 表和全部 pass 实现**；
- `internal/ssagen`：负责把 IR 构造成 SSA。

```go
// internal/ssa/compile.go（本树，节选）
type Compiler interface {
    Compile(f *Func, htmlWriter HTMLWriter)
    Passes() []Pass
}
```

```go
// internal/ssacompile/compile.go（本树）
var passes = [...]ssa.Pass{
    {Name: "number lines", Fn: numberLines, Required: true},
    ...
}
```

💡 **类比：把"图纸"和"施工队"分开。** `ssa` 是图纸格式，`ssacompile` 是施工队；换施工队不用改图纸，实验新 pass 也不用动数据结构。

> ⚠️ 本树自带的 `src/cmd/compile/README.md` 还没更新这一点（仍写着 pass 在 `ssa`）。**以代码为准。**

---

## 10.3 SIMD：`midway` 和 `GOEXPERIMENT=simd`

1.27 起，Go 引入实验性的 SIMD 支持：

- 构建时必须开 `GOEXPERIMENT=simd`；
- 类型检查之后，`midway.RewriteWrapper` 在 AST 上做向量化改写；
- 改写后可能改变类型信息，所以会 `goto recheck` **重新类型检查**；
- SSA 里还有两个受 SIMD 控制的 pass：`cpufeatures`、`rewrite tern`。

> 📌 `src/cmd/compile/internal/noder/irgen.go` · `if buildcfg.Experiment.SIMD { ... midway.RewriteWrapper ... }`
> 📌 `src/cmd/compile/internal/midway/rewrite.go` · `RewriteWrapper`

本教程的工具链用**默认实验集**构建，所以 `midway` 不会执行。想实验：

```bash
cd /mnt/d/work/Compiler/go/src
GOEXPERIMENT=simd GOROOT_BOOTSTRAP=/home/zhy/toolchains/go1.26.0 ./make.bash
```

（会覆盖当前工具链；不实验时建议保持默认构建。）

---

## 10.4 其他新东西

### `bloop`：`testing.B.Loop` 的保活

`testing.B.Loop` 是新的基准测试写法。编译器需要保证循环体里的语句和结果不被优化掉，`bloop.Walk` 会给它们包上 `runtime.KeepAlive`。

它只在包导入了 `testing` 时生效，普通程序无感。

> 📌 `src/cmd/compile/internal/bloop/bloop.go` · `Walk`

### `contraire`：类型检查器的模糊测试器

名字取自法语"相反"。它随机生成 Go 程序，专门挑两个类型检查器（`types2` 与 `go/types`）的分歧。**它不在编译主链路**，是开发者工具。

> 📌 `src/cmd/compile/internal/contraire/doc.go`

### `rewriteresults` 与 `stats`

- `rewriteresults`：把 `x := f(); return x` 改写成直接写结果参数，减少一次拷贝；默认开启，`-N` 关闭；
- `stats`：`-stats` 时收集每个函数的编译统计（时间、内存等）。

> 📌 `src/cmd/compile/internal/rewriteresults/rewriteresults.go`
> 📌 `src/cmd/compile/internal/stats/stats.go`

---

## 10.5 源码地图（长期用）

### 编译器

| 你要找 | 去这里 |
|---|---|
| 编译总流程 | `src/cmd/compile/internal/gc/main.go` · `Main` |
| 词法/语法 | `src/cmd/compile/internal/syntax/` |
| 类型检查 | `src/cmd/compile/internal/types2/` |
| 类型信息收集 | `src/cmd/compile/internal/noder/irgen.go` · `checkFiles` |
| IR 节点 | `src/cmd/compile/internal/ir/` |
| 内联/去虚化 | `src/cmd/compile/internal/inline/`、`devirtualize/` |
| 逃逸分析 | `src/cmd/compile/internal/escape/` |
| 语法降级 | `src/cmd/compile/internal/walk/` |
| 构造 SSA | `src/cmd/compile/internal/ssagen/` |
| SSA 数据结构 | `src/cmd/compile/internal/ssa/` |
| SSA pass | `src/cmd/compile/internal/ssacompile/` |
| 机器指令/目标文件 | `src/cmd/internal/obj/` |

### 运行时

| 你要找 | 去这里 |
|---|---|
| goroutine/OS 线程/逻辑处理器、调度 | `src/runtime/proc.go`、`runtime2.go` |
| 栈增长 | `src/runtime/stack.go` |
| 内存分配 | `src/runtime/malloc.go`、`mcache.go`、`mcentral.go`、`mheap.go` |
| GC | `src/runtime/mgc*.go` |
| 写屏障 | `src/runtime/mwbbuf.go`、`stubs.go` |
| channel | `src/runtime/chan.go` |
| map | `src/runtime/map*.go` |
| select | `src/runtime/select.go` |
| defer/panic/recover | `src/runtime/panic.go` 等 |
| 网络轮询 | `src/runtime/netpoll*.go` |

---

## 10.6 练习：自己逛一遍

1. 数一数本树的 SSA pass 有多少个：

   ```bash
   grep -c "{Name:" /mnt/d/work/Compiler/go/src/cmd/compile/internal/ssacompile/compile.go
   ```

2. 找到 `writebarrier` 在 pass 表中的位置，解释它为什么必须在 `lower` 之前（第 09 章）。
3. 打开 `prove`（范围证明）的实现，配合 `GOSSAFUNC` 观察它在 `opt` 之后做了什么。
4. **进阶（可选）**：在 `ssacompile/compile.go` 的 `passes` 里加一个只打印函数名的 pass：

   ```go
   func helloPass(f *ssa.Func) { fmt.Printf("pass: %s\n", f.Name) }
   ```

   然后在表里加 `{Name: "hello", Fn: helloPass}`，重新 `make.bash`，编译任意程序观察输出。**做完记得还原**——这是理解 pass 机制最快的方式。

> 练习 4 会修改并重编译工具链，属于"破坏性实验"；不想动源码就跳过，不影响阅读。

---

## 本章自测

1. 为什么说"照着 1.22 的文章找 SSA pass 会扑空"？
2. `midway` 在什么条件下执行？为什么要重新类型检查？
3. `contraire` 是编译器的一部分吗？

<details>
<summary>参考答案</summary>

1. 1.28-dev 把 pass 表与实现从 `internal/ssa` 拆到了 `internal/ssacompile`，`internal/ssa` 只保留数据结构和接口；旧文章的路径已失效。
2. 仅当 `GOEXPERIMENT=simd` 时执行。它在 AST 上做 SIMD 改写，可能改变类型信息，所以必须重新做类型检查。
3. 不是。它是开发者用的类型检查器模糊测试器，不被编译器主流程导入。

</details>

---

## 延伸阅读

- [Go Release Notes](https://go.dev/doc/devel/release)（每次升级先看这里）
- `git log --oneline -20 -- src/cmd/compile/internal/ssacompile`
- `go tool compile -d help`（编译器调试开关大全）

---

**附录**：[中英术语表](appendix-glossary.md)
