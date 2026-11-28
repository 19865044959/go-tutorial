# 附录：中英术语表

> 按主题分组。每条给出一句话解释和首次出现的章节，方便回查。

## 编译器前端

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 词法分析 | lexing / scanning | 把字符流切成 token | 03 |
| token | token | 词法单元：标识符、关键字、字面量、运算符等 | 03 |
| 自动分号插入 | semicolon insertion | 行末满足条件时扫描器自动补 `;` | 03 |
| 语法分析 | parsing | 把 token 流组织成语法树 | 03 |
| 抽象语法树 | AST（Abstract Syntax Tree） | 源码语法结构的树形表示 | 03 |
| 递归下降 | recursive descent | 每种语法结构写一个函数、层层调用的解析方式 | 03 |
| 错误恢复 | error recovery | 报错后跳过 token 继续解析，一次报多个错 | 03 |
| pragma | pragma / `//go:` 指令 | 扫描器识别、挂在声明上的编译器指令 | 03 |
| 类型检查 | type checking | 验证类型是否自洽、接口是否实现 | 04 |
| `types2` | types2 | 编译器内部的类型检查器，API 与 `go/types` 相似 | 04 |
| 类型信息表 | `types2.Info` | 记录表达式类型、定义、使用、选择等信息的映射 | 04 |

## 中间表示与优化

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 中间表示 | IR（Intermediate Representation） | 介于 AST 和机器码之间的、带类型的程序表示 | 04 |
| 统一 IR | unified IR | 本包编译与跨包导入导出共用的 IR 格式 | 04 |
| noding | noding | AST → unified IR 的过程 | 04 |
| 导出数据 | export data | 包的类型信息 + 可内联函数体，打进 `.a` 供导入方读取 | 04 |
| 内联 | inlining | 把被调函数体复制到调用点 | 05 |
| 内联预算 | inline budget | 控制内联激进程度的代价上限（默认 80） | 05 |
| 去虚化 | devirtualization | 把接口虚调用变成具体方法的直接调用 | 05 |
| 交错优化 | interleaved | 内联与去虚化交替执行，互相创造机会 | 05 |
| 逃逸分析 | escape analysis | 判断变量是否能留在栈上 | 05 |
| 语法降级 | walking / lowering | 把 `for`、`switch`、`map` 等语法糖拆成基本操作 | 05/06 |
| PGO | Profile-Guided Optimization | 用性能剖析数据指导内联/去虚化 | 05/10 |

## SSA 与代码生成

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 静态单赋值 | SSA（Static Single Assignment） | 每个值只定义一次，修改产生新值 | 06 |
| 基本块 | basic block | 一段顺序执行、末尾只有一个跳转的代码 | 06 |
| φ 节点 | phi node | 在控制流汇合处选择不同路径的值版本 | 06 |
| pass | pass | 对 SSA 的一次遍历/变换 | 06 |
| 降级 | lower / late lower | 把通用操作换成目标架构指令 | 06 |
| 寄存器分配 | register allocation | 把虚拟寄存器映射到物理寄存器或栈槽 | 06 |
| 溢出 | spill | 寄存器不够时把值写到栈槽 | 06 |
| 公共子表达式消除 | CSE | 相同表达式只算一次 | 06 |
| 死代码消除 | dead code elimination | 删掉不产生作用或结果不用的代码 | 06 |
| 目标文件 | object file（`.o`/`.a`） | 含机器码与符号信息，等待链接 | 02/06 |
| 链接 | linking | 合并目标文件、解析符号、重定位、生成可执行文件 | 02 |
| 重定位 | relocation | 把目标文件里的占位地址改成最终地址 | 02 |

## 运行时与调度

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 运行时 | runtime | 链接进二进制的调度、内存、GC 等支撑系统 | 07 |
| goroutine | goroutine | Go 的轻量级任务，由 runtime 调度 | 01/07 |
| G | goroutine | 调度器里的任务对象 | 07 |
| M | machine / OS thread | 真正执行代码的操作系统线程 | 07 |
| P | processor | 执行许可/上下文，数量 = `GOMAXPROCS` | 07 |
| `GOMAXPROCS` | GOMAXPROCS | 同时执行 Go 代码的 P 数量，默认 CPU 核数 | 07 |
| 本地运行队列 | local run queue | 每个 P 的待执行 G 队列（最多 256） | 07 |
| 全局运行队列 | global run queue | 所有 P 共享的待执行 G 队列 | 07 |
| 工作窃取 | work stealing | 空闲 P 从别的 P 队列偷一半任务 | 07 |
| 系统监控 | sysmon | 后台线程，负责抢占、回收、轮询等 | 07 |
| 网络轮询 | netpoll | 基于 epoll/kqueue 的 IO 就绪通知 | 07 |
| 栈增长 | stack growth | 栈不够时分配更大栈并搬迁内容 | 07 |
| 任意 goroutine 栈 | goroutine stack | 从几 KB 开始、按需增长的用户态栈 | 07 |

## 内存分配

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 分配器 | allocator | 把内存切成对象的管理系统 | 08 |
| `mcache` | mcache | 每个 P 的无锁本地缓存 | 08 |
| `mcentral` | mcentral | 按 size class 管理的共享 span 货架（有锁） | 08 |
| `mheap` | mheap | 全局堆，管理页并向 OS 申请内存 | 08 |
| `mspan` | mspan | 一段连续页，按固定大小切分对象 | 08 |
| 规格类 | size class | 对象大小的固定档位，减少碎片 | 08 |
| tiny 分配器 | tiny allocator | 把多个 <16B 无指针对象合并到一个块 | 08 |
| 清扫回收 | scavenger | 把空闲页归还给操作系统 | 08/09 |

## 垃圾回收

| 术语 | 英文 | 一句话解释 | 章节 |
|---|---|---|---|
| 垃圾回收 | GC（Garbage Collection） | 自动回收不可达对象 | 09 |
| GC 根 | GC root | 栈、全局变量等标记起点 | 09 |
| 三色标记 | tri-color marking | 白=未访问、灰=待扫描、黑=已扫描 | 09 |
| 写屏障 | write barrier | 并发标记期间拦截指针写入，防止漏标 | 09 |
| 标记辅助 | mark assist | 分配过快的 goroutine 被拉来帮忙标记 | 09 |
| 标记清除 | mark-sweep | 先标记存活，再清扫未标记对象 | 09 |
| 非移动 | non-moving | 回收时不搬动对象，地址不变 | 09 |
| 停止世界 | STW（Stop The World） | 暂停所有 goroutine 的短暂阶段 | 09 |
| pacer | GC pacer | 根据存活堆决定下一次 GC 时机 | 09 |
| `GOGC` | GOGC | 堆增长百分比阈值，默认 100（翻倍触发） | 09 |
| `GOMEMLIMIT` | GOMEMLIMIT | 软内存上限，接近时更积极 GC | 09 |

## 工具与诊断

| 工具/变量 | 作用 | 章节 |
|---|---|---|
| `GOSSAFUNC=函数名` | 生成 `ssa.html`，看每个 pass 前后的 SSA | 02/06 |
| `-gcflags=-S` | 输出汇编 | 02/06 |
| `-gcflags=-m` / `-m=2` | 内联与逃逸分析日志（`=2` 带数据流） | 05 |
| `-gcflags=-l` | 关闭内联 | 02/05 |
| `-gcflags='-d=astdump=函数'` | 导出 IR 文本/HTML | 04 |
| `go build -x` | 打印 compile/link 的真实命令 | 02 |
| `go build -work` | 保留并打印临时工作目录 | 02 |
| `GODEBUG=schedtrace=100` | 每 100ms 打印调度器状态 | 07 |
| `GODEBUG=gctrace=1` | 每轮 GC 打印一行统计 | 09 |
| `go tool nm` | 列出二进制符号 | 02/05 |
| `go tool objdump -s 函数` | 反汇编指定函数 | 06 |
| `runtime.ReadMemStats` | 读取堆/GC 统计 | 08 |
| `go tool compile -d help` | 列出编译器调试开关 | 10 |

---

[返回目录](README.md)
