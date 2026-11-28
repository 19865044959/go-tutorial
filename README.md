# Go 编译器与源码入门

写给 **有 C/C++ 基础、但没有 Go 和编译器经验** 的工程师。用类比 + 图 + 源码锚点，带你从 `go build` 一路读到调度器、内存分配器和 GC。

- 源码基准：本地树 `/mnt/d/work/Compiler/go`（官方 `golang/go`，commit `26a3c1f26e`，Go 1.28 开发版）
- 工具链：已用 Go 1.26.0 bootstrap 编译完成，见下方"开始阅读"

## 开始阅读

```bash
source /mnt/d/work/Compiler/go-tutorial/env.sh
cd /mnt/d/work/Compiler/go-tutorial
```

然后从 [第 00 章 导读](00-guide.md) 开始。环境细节、两条学习路线都在那里。

## 章节状态

| 章 | 文件 | 状态 |
|---|---|---|
| 00 | [导读：把编译器当成一座翻译工厂](00-guide.md) | ✅ 已完成 |
| 01 | [Go 速成（C/C++ 对照）](01-go-crash-course.md) | ✅ 已完成 |
| 02 | [一次 go build 的旅程](02-build-journey.md) | ✅ 已完成（样章） |
| 03 | [词法/语法分析 → AST](03-syntax.md) | ✅ 已完成 |
| 04 | [类型检查 → unified IR](04-typecheck-ir.md) | ✅ 已完成 |
| 05 | [中端优化：内联、逃逸分析、去虚化](05-middle-end.md) | ✅ 已完成 |
| 06 | [SSA 优化 → 机器码](06-ssa-codegen.md) | ✅ 已完成 |
| 07 | [运行时总览 + 调度器](07-runtime-gmp.md) | ✅ 已完成 |
| 08 | [内存分配器](08-allocator.md) | ✅ 已完成 |
| 09 | [垃圾回收](09-gc.md) | ✅ 已完成 |
| 10 | [1.28-dev 新特性 + 源码地图](10-whats-new.md) | ✅ 已完成 |
| 附录 | [中英术语表](appendix-glossary.md) | ✅ 已完成 |

## 示例

- `examples/pipeline/`：贯穿编译器章节的小程序（函数、循环、接口、闭包）
- `examples/gobasics/`：第 01 章的五个语言差异演示
- `examples/parseflow/`：第 03 章，源码 → token 流 → AST 的完整示例
- `examples/astdump/`：第 03 章，把源码解析成 AST 并打印
- `examples/scantok/`：第 03 章，打印 token 流（含自动插入的分号）
- `examples/astrewrite/`：第 04 章，像 gofmt 一样改写 AST 再打印回源码
- `examples/escape/`：第 05 章，内联/逃逸分析实验
- `examples/devirt/`：第 05 章，去虚化前后的汇编对比
- `examples/move/`：第 06 章，同一个赋值在结构体/数组上的两种命运
- `examples/sched/`：第 07 章，调度器追踪
- `examples/ctxswitch/`：第 07 章，C 的 `swapcontext` 对照演示（对照 goroutine 切换）
- `examples/alloc/`：第 08 章，分配统计
- `examples/gclab/`：第 09 章，GC 压力实验

## 约定

- 📌 源码锚点 = 文件 + 函数名，不用行号（行号会漂移）
- ⚠️ 与上游不同 = 本树是 1.28-dev，网上老资料可能对不上
- ★★★ / ★★ / ★ = 速通必读 / 深入选读 / 按需查阅
- 自测题答案默认折叠

## 验收说明

样章中的每条实验命令均已用本地工具链实跑，输出为真实截取；Mermaid 图已本地渲染验证通过。后续每批交付同样附自检。
