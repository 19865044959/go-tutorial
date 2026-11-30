# 第 07 章 运行时总览与调度器

> **本章目标（60 分钟）**：理解 Go 运行时是什么，goroutine、OS 线程、逻辑处理器各是什么，以及调度器如何让海量 goroutine 在少量线程上运行、既快又不互相饿死。
> **路线**：速通必读 ★★★

---

## 7.1 三个对象

Go 的并发由三个对象协作完成（源码里分别叫 `g`、`m`、`p`）：

| 对象 | 本质 | 数量 |
|---|---|---|
| goroutine | 一条可以暂停/恢复的执行流，带一个从 2KB 起、可增长的用户态栈 | 几十万级 |
| OS 线程 | 内核线程，真正执行机器指令 | 按需创建，上限 10000 |
| 逻辑处理器 | 一张**执行许可** + 一组每核资源（本地运行队列、内存分配缓存等） | `GOMAXPROCS`，默认 = CPU 核数 |

一句话关系：**OS 线程必须持有一张逻辑处理器（许可），才能执行 goroutine。**

> 命名说明：正文统一用全称；源码里这三个结构体分别叫 `g`、`m`、`p`，只在引用源码时出现。

---

## 7.2 运行时是什么

你写的 Go 程序不是直接跑在操作系统上的。编译器和链接器会把一个叫 **runtime** 的库链接进你的二进制：

- 程序启动时，先跑运行时的启动代码，再调用 `main.main`；
- `go f()` 被编译器降级成 `runtime.newproc`；
- `make(chan)`、`map` 操作、`defer`、GC、栈增长……背后都是 runtime。

> 📌 `src/runtime/proc.go` · 调度器主体，约 8000 行
> 📌 `src/runtime/runtime2.go` · goroutine、OS 线程、逻辑处理器的结构体定义（源码名 `g`、`m`、`p`）

---

## 7.3 为什么需要逻辑处理器

理解了 goroutine（任务）和 OS 线程（执行者）之后，"再要一个逻辑处理器"看起来是多余的：runtime 把 goroutine 分给线程跑不就行了？

用真实场景算一笔账。

### 场景：HTTP 服务器，4 核，同时有 2000 个请求在处理

每个请求做两件事：

```go
func handler(...) {
    data := db.Query(...)   // 查数据库，阻塞 10ms，几乎不占 CPU
    render(data)            // 渲染，占 CPU 0.5ms
}
```

两个关键数字：

| 需要什么 | 数量 | 原因 |
|---|---|---|
| 同时在途的请求 | 2000 | 每个都在等数据库，不占 CPU，但必须挂着 |
| 同时在跑 Go 代码的线程 | 4 | 机器只有 4 核，再多就是互相抢 |

**2000 和 4 差了 500 倍。**

### 只有"任务"和"线程"时，没有第三个选择

**选择 A：线程数固定为 4**
同一时刻只有 4 个请求在途，其余 1996 个排队等线程。吞吐 ≈ 4 ÷ 10ms = 400 请求/秒，CPU 大部分时间空转。
原因是：一个线程查数据库阻塞 10ms 期间，它自己什么都干不了，而线程总数又锁死在 4。

**选择 B：线程按需创建，几千个**
2000 个请求都能在途。但数据库返回的那一刻，几千个线程同时想执行 `render()`，4 个核上挤着几千个可运行线程，内核被迫频繁切换，缓存全部失效。
更糟的是：`GOMAXPROCS`（"最多几个线程跑 Go 代码"）在这个模型里**无处安放**——没有任何东西在数这个数。

**选择 C：线程几千个，另发 4 张许可证**
只有拿到许可证的线程才能执行 Go 代码；没拿到的线程即使活着也在等。

于是得到：

- 在途请求：2000（吞吐高）；
- 同时跑 Go 代码：≤ 4（CPU 可控）；
- `GOMAXPROCS` = 许可证数量。

### 许可证必须能从阻塞的线程手里收回来

这是逻辑处理器存在的第二个理由。看时间线：

| 时刻 | 发生什么 | 许可证 |
|---|---|---|
| t=0 | 线程 1 拿到许可证，执行 handler，进入数据库查询 → 阻塞 | 线程 1 阻塞前把许可证交还 |
| t=0 | 调度器把许可证发给线程 2，执行下一个 handler → 也阻塞 | 交还 |
| t=0 | ……重复，2000 个线程都卡在数据库上 | 0 张在外 |
| t=10ms | 第一个查询返回，线程 1 醒来，想继续跑 render | 先申请许可证；拿不到就排队睡 |

如果许可证焊死在线程身上（比如"线程数就是并行度"），线程阻塞时并行度就掉一格——这就是选择 A 的困境。

**许可证必须是一个独立对象：可以从一个线程手里拿走、交给另一个线程。**

### 许可证顺便携带每核资源

既然许可证要在线程之间转手，它就顺手装上了那些"每核一份才高效"的东西：

- **本地运行队列**：待执行的 goroutine 放在许可证旁边。线程阻塞时队列跟着许可证一起移交，队列里的任务不会因为线程阻塞而停摆；
- **内存分配缓存 `mcache`**：小对象分配不用抢全局锁（第 08 章）。许可证固定 4 张，缓存就固定 4 份；若挂在几千个线程上，就是几千份缓存，创建销毁的开销也随之爆炸。

所以逻辑处理器 = **执行许可 + 本地队列 + 缓存**，装在一个可以原子移交的包里。

---

## 7.4 逻辑处理器里装了什么

```go
type p struct {
    status   uint32
    m        muintptr      // 当前持有它的 OS 线程
    runqhead uint32
    runqtail uint32
    runq     [256]guintptr // 本地运行队列：待执行的 goroutine
    runnext  guintptr      // 优先于队列执行的下一个 goroutine
    mcache   *mcache       // 内存分配缓存（第 08 章）
    deferpool []*_defer    // defer 结构体池
    sudogcache []*sudog    // channel 等待者池
    timers   timers        // 定时器堆
    ...
}
```

这些字段的共同点：都是"每个执行单元一份、访问频繁、放全局就要加锁"的东西。

> 📌 `src/runtime/runtime2.go` · `type p struct`

---

## 7.5 调度循环：`schedule`

调度器的核心是一个永不返回的循环（简化）：

```text
schedule():
    for {
        gp = findRunnable()   // 找一个可运行的 goroutine
        execute(gp)           // 切到它去跑
    }
```

`findRunnable` 按顺序找活：

1. 先看当前逻辑处理器的本地队列（`runqget`，无锁、快）；
2. 本地没有，去全局队列拿（`globrunqget`）；
3. 还没有，非阻塞地问一下网络轮询器（netpoll）有没有 IO 就绪的 goroutine；
4. 再没有，去别的逻辑处理器那里**偷**一半（`stealWork`，work stealing）；
5. 实在没有，就让 OS 线程休眠，进入阻塞式网络轮询等唤醒。

> 📌 `src/runtime/proc.go` · `schedule`、`findRunnable`、`runqget`、`stealWork`
> 📌 `src/runtime/netpoll.go` · 网络轮询器的通用逻辑（具体实现在 `netpoll_epoll.go` 等平台文件）

```mermaid
flowchart TB
    subgraph OS0["OS 线程 0（持有许可证，正在执行）"]
        subgraph P0["逻辑处理器 0（许可证）"]
            Q0["本地运行队列<br/>goroutine 1、2、3 排队中"]
        end
    end
    subgraph OS1["OS 线程 1（持有许可证，队列已空）"]
        subgraph P1["逻辑处理器 1（许可证）"]
            Q1["本地运行队列<br/>（空）"]
        end
    end
    P1 -. "队列空了：从处理器 0 的队列偷走一半" .-> Q0
```

读法：

- **持有关系**：OS 线程持有逻辑处理器，逻辑处理器包含本地队列，队列里排着待执行的 goroutine；
- **goroutine 在队列里时还没在跑**；只有线程从队列取出它，才真正在 CPU 上执行；
- 虚线表示 work stealing：线程 1 的队列空了，就去线程 0 的队列里偷一半任务。

### goroutine 的状态

```mermaid
stateDiagram-v2
    [*] --> Runnable: go f() / 被唤醒
    Runnable --> Running: schedule() 选中
    Running --> Runnable: 时间片用尽 / 被抢占
    Running --> Waiting: channel / 锁 / IO
    Waiting --> Runnable: 事件就绪
    Running --> [*]: 函数返回
```

主要状态（源码常量在 `runtime/runtime2.go`）：

| 状态 | 源码常量 | 含义 | 它在哪 |
|---|---|---|---|
| idle | `_Gidle` | 刚分配，尚未初始化 | — |
| runnable | `_Grunnable` | 可运行，在排队等调度 | 本地运行队列 / 全局队列 |
| running | `_Grunning` | 正在某个 OS 线程上执行 | 某个线程的 `curg` |
| syscall | `_Gsyscall` | 正在执行系统调用 | 某个线程上 |
| waiting | `_Gwaiting` | 阻塞在运行时里（等 channel、锁、IO、sleep） | 不在任何运行队列，等待被唤醒 |
| dead | `_Gdead` | 已结束，结构体可复用 | 空闲列表 |

两个容易忽略的点：

- **只有 runnable 的 goroutine 在运行队列里**，所以 work stealing 只能偷到 runnable 的：running 的在 CPU 上执行，waiting 的不在队列里，syscall 的在核心里；
- 读源码时还会看到 `_Gscan` 位（如 `_Gscanrunning`）：它不是独立状态，而是 GC 扫描栈时临时 OR 上去的标记，判断状态时要先把它掩掉。

---

## 7.6 阻塞、让出与抢占

这一节回答三个问题：goroutine 卡住时，运行时怎么知道？许可证什么时候换手？一个霸占 CPU 的 goroutine 怎么被打断？

### 情况一：Go 层面的等待（channel、锁、sleep、网络 IO）

这些等待都是 goroutine **主动调用运行时函数**完成的，运行时当然知道：

```go
// runtime/proc.go
func gopark(...) {
    ...
    gp.waitreason = reason   // 记下为什么睡
    mcall(park_m)            // 保存现场，转入调度循环
}
```

`chanrecv`、`mutex.lock`、`time.Sleep` 内部最终都调 `gopark`。它做三件事：

1. 把 goroutine 的状态改成 waiting；
2. 把寄存器快照保存到 `g.sched`；
3. 调用 `schedule()` 挑下一个 goroutine。

**注意：这里是同一个 OS 线程原地换人，许可证不交接**——线程没停，只是换了个 goroutine 执行。

大部分网络 IO 也走这条路：文件描述符是非阻塞的，epoll 说没数据时，goroutine 就 `gopark` 睡了，线程继续跑别的。

### 情况二：系统调用把线程卡住

这时 goroutine 在内核里，没法执行 Go 代码去通知谁。运行时的办法是：**在进门之前记账**。

编译器给系统调用加了包装入口：

```go
entersyscall()       // 普通系统调用：先保留许可证（赌它很快返回）
entersyscallblock()  // 确定会阻塞的调用（如 cgocall、竞争激烈的 futex 等待）：
                     // 进门之前就把许可证交回去
```

- **普通系统调用**：许可证先留着。`sysmon`（后台巡检线程）每 20µs~10ms 醒一次，发现某个许可证在同一线程上卡在系统调用太久（超过一个巡检周期，约 20µs 起；没有其他活时最多等 10ms），就收走许可证、交给另一个线程（`handoffp`）；
- **确定阻塞的调用**：`entersyscallblock` 里直接交出许可证，然后才进内核。

线程从系统调用返回时调 `exitsyscall`：有闲置许可证就接着跑，没有就排队等。

> 📌 `src/runtime/proc.go` · `entersyscall`、`entersyscallblock`、`exitsyscall`、`handoffp`
> 📌 `src/runtime/proc.go` · `sysmon`、`retake`

### 情况三：CPU 密集、永不主动让出的 goroutine

这种 goroutine 不调用任何运行时函数，运行时怎么打断它？

`sysmon` 的 `retake` 巡逻时发现：某个许可证的 `schedtick` 连续 **10ms**（`forcePreemptNS`）没变，说明上面的 goroutine 霸占太久，于是 `preemptone` 出手：

```go
gp.preempt = true
gp.stackguard0 = stackPreempt   // 把抢占标记伪装成"栈溢出"阈值
preemptM(gp)                    // 发 SIGURG 信号
```

之后有两条响应路径：

**路径 1：协作式（依赖函数调用）**
编译器在**每个函数入口**生成栈空间检查，比较当前栈指针和 `stackguard0`。正常情况它查栈溢出；现在 `stackguard0` 被改成特殊值，检查失败 → 调 `morestack` → `newstack` 识别出抢占标记 → `gopreempt_m`：把 goroutine 放回运行队列，调度下一个。

**路径 2：异步抢占（Go 1.14+，对付没有函数调用的死循环）**
`SIGURG` 的信号处理函数 `asyncPreempt` 在任意指令处打断，保存寄存器，调同一个 `gopreempt_m`。

两条路最终都做同一件事：**保存现场、把 goroutine 放回队列、换下一个跑。**

### 许可证解决饿死吗？不，抢占才解决

这两个机制经常被混淆：

| 机制 | 负责什么 | 实现 |
|---|---|---|
| 逻辑处理器（许可证） | **同时有几个**在跑（并行度封顶） | `GOMAXPROCS` 张许可证，线程持证才能跑 |
| 抢占 | **一个最多能跑多久**（防止饿死） | `sysmon` 每 10ms 检查一次，设标记 + 发信号 |

只有许可证、没有抢占：一个死循环的 goroutine 可以永久占着许可证，同队列的其他 goroutine 全部饿死。
只有抢占、没有许可证：几千个线程可以同时跑 Go 代码，互相抢核、缓存失效，`GOMAXPROCS` 无法表达。

两个都需要。

### 三种情形对照

| 场景 | 运行时怎么知道 | 谁让出什么 |
|---|---|---|
| channel / 锁 / sleep / 网络等待 | goroutine 自己调 `gopark` | 只把 goroutine 换下，**许可证不交接** |
| 普通系统调用 | 进门前的 `entersyscall` 记账；`sysmon` 超时后收走 | 超时后交**许可证**给别的线程 |
| 确定阻塞的系统调用 | `entersyscallblock` 进门就交 | 立刻交**许可证** |
| CPU 密集、10ms 不让 | `sysmon` 设 `stackguard0` + 发 `SIGURG` | 把 goroutine 放回队列，**许可证不动** |

### 流程图：一次系统调用里，谁去了哪

下面几张图用短记号是为了在有限宽度里画清楚；正文一律用全称，对应关系如下：

| 图中记号 | 含义 | 源码里的结构体 |
|---|---|---|
| T1 / T2 | 第 1 / 2 条 OS 线程（内核线程，真正执行指令） | `struct m` |
| P0 | 第 0 张逻辑处理器许可证（自带本地运行队列、分配缓存） | `struct p` |
| G1 | 第 1 个 goroutine | `struct g` |
| 本地运行队列 | 某个许可证名下的待执行 goroutine 队列（最多 256 个） | `pp.runq` |
| 全局运行队列 | 所有线程共享的待执行 goroutine 队列 | `sched.runq` |
| 空闲链表 | 暂时无人持有的许可证列表 | `sched.pidle` |

编号里的 0、1、2 只是举例，不代表固定绑定。

图中分三列，代表三个不同的世界：

- **goroutine 列**：你的业务代码，它不知道证的存在；
- **runtime 列**：Go 运行时的代码（多数是 Go 写的，边界动作用汇编），**证只在这一列里被检查、移交**；
- **内核列**：系统调用、线程睡眠与唤醒。

> 术语纠正：Go 在 Linux 上用 `clone` 创建线程，不是 `fork`。`fork` 复制的是整个进程；`clone` 可以共享地址空间，用来造线程。

**图 1：从线程出生到进入系统调用**

```text
       goroutine 用户代码              runtime（Go + 汇编）                    内核
 ───────────────────────────    ────────────────────────────────    ──────────────────
                                ① clone 创建线程 T1
                                   入口函数 = runtime.mstart
                                   mstart1
                                   acquirep(P0)   ← 领证：P0 从空闲链表中取出
                                   schedule
                                   execute
                                   gogo ─────────────┐
   G1 业务代码 ◄──────────────────────────────────────┘
     │
     │  file.Read（普通调用；此刻它不知道证的存在）
     ▼
                                ② syscall.Syscall（仍在用户态）
                                   entersyscall()  ← 记账：
                                     G1.status := syscall
                                     （普通调用：证先不交）
                                   RawSyscall6
                                     SYSCALL ──────────────────────► ③ 内核执行 read
                                                                        T1 挂进等待队列
                                                                        （CPU 去跑别人）
```

注意：**证（P0）从头到尾没有进入内核。** `entersyscall` 只是在 runtime 的内存里改了两笔账：goroutine 的状态、以及"证还挂在 T1 名下"。

**图 2：系统调用期间证的流向，以及返回后的分流**

```text
       goroutine 用户代码              runtime（Go + 汇编）                    内核
 ───────────────────────────    ────────────────────────────────    ──────────────────
                                ④ sysmon 巡检（另一条线程）
                                   发现 P0 在 T1 名下太久没动静
                                   （几十 µs 起，没别的活时最多 10ms）
                                   takeP(P0)      ← 把证从 T1 名下摘走
                                   handoffp(P0)
                                     ├ P0 本地队列有活
                                     │   → 唤醒/新建线程 T2
                                     │     T2 acquirep(P0)
                                     │     T2 跑 P0 队列里的下一个 G
                                     └ 没活
                                         → P0 放进空闲链表

                                                                       ⑤ 数据就绪
                                                                          唤醒 T1
                                ⑥ RawSyscall6 返回 ◄───────────────────────┘
                                   exitsyscall()
                                     T1 手里还有证吗？
                                     ├─ 有 → G1.status := running
                                     │        G1 在 T1 上继续跑
                                     └─ 没有 → 去空闲链表抢证
                                          ├ 抢到 → acquirep(P)
                                          │         G1 在新证上继续跑
                                          └ 抢不到 → G1.status := runnable
                                                     G1 → 【全局运行队列】
                                                     T1 去睡觉（stopm）
                                          以后任何持证的线程都可能取到 G1
```

要点：

- **证只在 runtime 这一列里流动**：T1 领证 → sysmon 摘证 → T2 接手（或回空闲链表）→ 返回时再抢证；
- 系统调用返回的 goroutine **不一定回到原来的线程，也不一定回本地队列**：抢得到证就地继续，抢不到就进**全局运行队列**；
- `G1` 在 ③~⑥ 期间一直是 `syscall` 状态，不在任何运行队列里——它没有任何"感知"或"配合"。

**图 3（对照）：Go 层面的阻塞，不涉及内核**

```text
 G1 调用 gopark（channel / 锁 / sleep）
   │
   ├─ G1.status := waiting      ← 挂在等待队列，不在运行队列
   ├─ 证不交（T1 没停，也没进内核）
   └─ T1 在 runtime 里继续 schedule
        → 从 P0 本地队列取下一个人继续执行
```

**状态 ↔ 队伍 对照表**

| goroutine 状态 | 在哪个队伍 | 谁把它放进去 |
|---|---|---|
| 刚 `go f()` 创建（runnable） | 当前证的**本地队列**（满了则全局队列） | `runqput` |
| running | 不在任何队列，在某条线程手上 | `execute` |
| syscall | 不在任何运行队列，线程在内核里 | `entersyscall` |
| waiting | 不在运行队列（在 channel / 锁 / 定时器的等待队列） | `gopark` |
| 系统调用返回但抢不到证 | **全局运行队列** | `exitsyscallNoP` |
| 被抢占 / 主动让出 | **全局运行队列**（STW 例外） | `goschedImpl` |

一句话把三张图串起来：

> **线程出生：`clone` 让它在 `mstart` 里先领证，才允许进调度循环；进系统调用：goroutine 变 syscall 状态离队，线程进内核，证暂留或由 `sysmon` 摘走交给别的线程；返回：抢得到证就地继续，抢不到就进全局运行队列。证只在 runtime 里流动，从不进入内核。**

另外，如果调用方一开始就知道要久等（等锁、cgo），走的是 `entersyscallblock`：**图 2 里 sysmon 那一整段，在进内核之前就自己做完了**。

---

## 7.7 底层：一次 goroutine 切换到底发生了什么

前面说"goroutine 让出后，线程原地换人"。这一节把这句抽象的话拆到寄存器和指令级别，顺便补上"程序是如何被 CPU 执行的"这个背景。

### 7.7.1 CPU 怎么执行程序

CPU 的核心循环只有三步：

```text
loop {
    指令 = 内存[PC]     // 取指
    PC += 指令长度       // 程序计数器前移
    执行(指令)           // 译码并执行
}
```

- **PC**（x86-64 上叫 `RIP`）指向下一条要执行的指令；
- **SP**（`RSP`）指向当前栈顶；
- CPU 不认识"进程""线程""goroutine"，它只看 PC 指向哪里。

所谓"某个线程在运行"，物理上就是**某个 CPU 核的 PC 正指向那个线程的代码**。所谓"切换"，就是让 PC/SP 指向另一个现场。

### 7.7.2 三层调度

调度不是一层，而是三层叠起来的：

```text
┌──────────────────────────────────────────┐
│ goroutine 调度 —— Go runtime（用户态）     │  改 PC/SP，换一段用户代码
├──────────────────────────────────────────┤
│ 线程调度 —— 操作系统内核                    │  决定哪个线程上哪个核
├──────────────────────────────────────────┤
│ CPU 硬件                                  │  执行 PC 指向的指令，仅此而已
└──────────────────────────────────────────┘
```

| 层 | 谁做决定 | 靠什么抢占 | 切换时改什么 |
|---|---|---|---|
| goroutine | Go runtime | 协作式安全点 + SIGURG 信号 | 用户态 PC/SP |
| 线程 | 操作系统内核 | 时钟中断（时间片）+ 系统调用 | 内核栈 + 寄存器 |
| CPU 核 | 硬件 | 中断 | 流水线状态（对软件透明） |

### 7.7.3 程序是怎么被内核调度的

程序从不"向 CPU 申请"什么。CPU 只是硬件，调度是内核的事。内核手里有三个手段：

**① 时钟中断**

定时器每隔几毫秒向 CPU 发一次中断。CPU 暂停当前线程，跳进内核的中断处理函数。内核借机判断要不要换人：

```text
保存当前线程的寄存器
从运行队列挑下一个线程
恢复它的寄存器
返回用户态，PC 指向新线程上次停下的位置
```

**② 系统调用**

线程执行 `read`、`futex`、`nanosleep` 时通过 trap 指令主动进内核。内核若要它等待，就把它挂起，换别的线程跑——这是线程"申请"让出的唯一方式，申请对象是**内核**。

**③ 多核**

每个核独立取指执行，内核给每个核维护一个待运行队列，各自调度。

### 7.7.4 goroutine 切换：`mcall` 存、`schedule` 选、`gogo` 跳

goroutine 切换完全在用户态完成，涉及两个汇编函数（`runtime/asm_amd64.s`）和一段 Go 调度代码：

```text
goroutine 调用 chanrecv
  └─ gopark (proc.go)
      └─ mcall(park_m)        ← 保存当前 SP/PC/BP，切到 g0 栈
          └─ park_m (proc.go) ← 状态改成 waiting
              └─ schedule (proc.go)
                  └─ findRunnable  ← 决策：选下一个 goroutine
                  └─ execute (proc.go)
                      └─ gogo(&gp.sched)   ← 恢复寄存器，JMP
                          └─ 下一个 goroutine 的代码
```

**第一步：`mcall` 保存现场**（汇编，节选）

```asm
MOVQ 8(BX), BX                     ; 从栈上取调用者的 PC（返回地址）
MOVQ BX, (g_sched+gobuf_pc)(R14)   ; 存进 g.sched.pc
MOVQ SP, ...                       ; 存 SP
MOVQ BP, ...                       ; 存 BP
; 然后把 SP 切到 g0（线程的系统栈），调用 park_m
```

调度器代码跑在每个线程专用的 **g0 栈**上，不占用即将被挂起的那个 goroutine 的栈。

**第二步：`schedule` 做决策**
`findRunnable` 从本地队列 / 全局队列 / 网络轮询 / 偷取中找到下一个 goroutine。

**第三步：`gogo` 恢复现场并跳转**（全部汇编就这几行）

```asm
MOVQ gobuf_sp(BX), SP    ; SP = 目标 goroutine 上次的栈顶
MOVQ gobuf_bp(BX), BP    ; BP = 帧指针
MOVQ gobuf_pc(BX), BX
JMP  BX                  ; RIP = 目标 goroutine 上次停下的地址
```

`JMP` 一执行，CPU 的下一条取指就来自新地址。对 CPU 而言，这和普通跳转毫无区别。

**为什么只存 SP/PC/BP 三个寄存器？**

因为其余状态都在内存里：每次 `CALL` 都把返回地址压栈，局部变量本来就在栈帧中。而且 Go 的内部 ABI **没有 callee-saved 寄存器**（`abi-internal.md`："There are no callee-save registers"），函数调用边界上任何寄存器都可能被覆盖，编译器不会把活值留在里面。

所以恢复 SP（从哪继续用栈）和 PC（从哪继续执行），旧的调用链（`goroutineA → chanrecv → gopark`）就能自然接上——它就是 `setjmp` / `longjmp` 做的事。

### 7.7.5 C 的等价物：`swapcontext`

同一件事在 C 里可以亲手验证。配套示例 `examples/ctxswitch/demo.c`：

```c
#include <stdio.h>
#include <ucontext.h>

static ucontext_t main_ctx, a_ctx, b_ctx;
static char a_stack[64 * 1024];
static char b_stack[64 * 1024];

void a(void) {
    for (int i = 0; i < 3; i++) {
        printf("A%d\n", i);
        swapcontext(&a_ctx, &b_ctx);   /* 存 A 的寄存器 → 恢复 B 的寄存器 */
    }
    swapcontext(&a_ctx, &main_ctx);
}

void b(void) {
    for (int i = 0; i < 3; i++) {
        printf("B%d\n", i);
        swapcontext(&b_ctx, &a_ctx);
    }
    swapcontext(&b_ctx, &main_ctx);
}

int main(void) {
    getcontext(&a_ctx);
    a_ctx.uc_stack.ss_sp = a_stack;
    a_ctx.uc_stack.ss_size = sizeof a_stack;
    a_ctx.uc_link = &main_ctx;
    makecontext(&a_ctx, a, 0);

    getcontext(&b_ctx);
    b_ctx.uc_stack.ss_sp = b_stack;
    b_ctx.uc_stack.ss_size = sizeof b_stack;
    b_ctx.uc_link = &main_ctx;
    makecontext(&b_ctx, b, 0);

    swapcontext(&main_ctx, &a_ctx);
    printf("done\n");
    return 0;
}
```

编译运行：

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/ctxswitch
gcc -O0 -o demo demo.c && ./demo
```

本机实测输出：

```text
A0
B0
A1
B1
A2
B2
done
```

**一个 OS 线程，两个执行流交替**。`swapcontext` 干的事和 Go 的 `mcall` + `gogo` 完全同构：保存当前寄存器到第一个参数，恢复第二个参数的寄存器，返回到它上次停下的地方。

### 7.7.6 新 goroutine 的现场是怎么造出来的

新 goroutine 还没跑过，没有"旧现场"可保存。runtime 在创建时**手动伪造**一份（`newproc1`）：

```go
newg.sched.pc = abi.FuncPCABI0(goexit) + sys.PCQuantum  // 返回地址 = goexit
gostartcallfn(&newg.sched, fn)                          // pc 指向 fn，栈上压好 goexit
```

效果等价于："这个 goroutine 是被 `goexit` 调用了一次 `fn`"。所以 `gogo` 一跳，它就开始执行 `fn`；`fn` 返回时落到 `goexit`，由 `goexit` 收尾并把线程交给下一个 goroutine。

### 7.7.7 为什么全程不需要内核

因为涉及的每一样东西，用户态都允许操作：

| 操作 | 用户态可做？ |
|---|---|
| 读/写 SP、BP、通用寄存器 | 可以 |
| `JMP` 到任意用户态地址 | 可以 |
| 读写自己进程的栈内存 | 可以 |
| 跳到内核地址、执行特权指令 | 不可以（CPU 会拒绝） |

只要目标还是自己的代码，CPU 根本不检查"你是不是在切换线程"。特权级别只在访问内核内存、执行特权指令、处理中断时才起作用。

### 7.7.8 一句话总结

> **goroutine 切换 = `mcall` 把当前 SP/PC/BP 存进 `g.sched` + `schedule` 选出下一个 + `gogo` 把它的 SP/PC/BP 装回寄存器然后 `JMP`。** 全是用户态指令，没有系统调用；内核调度的是线程，goroutine 的调度内核毫不知情。

---

## 7.8 对比：Go 的 OS 线程与 C++/Python 的线程

有 C/C++ 或 Python 经验的读者会问：Go 的 OS 线程和 `std::thread` / `threading.Thread` 有什么不同？

先说结论：**它本身没有任何特殊之处，就是一根普通的内核线程**（Linux 上和 pthread 同源，都是 `clone` 出来的）。区别不在线程，而在 **Go 把"线程"和"执行流"解耦了**。

| | C++ `std::thread` / Python `threading` | Go 的 OS 线程 |
|---|---|---|
| 底层实体 | OS 线程 | 同一个东西：OS 线程 |
| 谁创建 | 你的代码 `new Thread(...)` | runtime 按需自动创建（系统调用阻塞、GC、cgo 等） |
| 执行单元 | 线程本身 | goroutine；OS 线程只是运行 goroutine 的载体 |
| 谁调度 | 内核直接调度线程 | Go 调度器调度 goroutine，内核只调度 OS 线程 |
| 一个线程跑什么 | 一条固定执行流 | 一个 OS 线程会不断换着跑成千上万个 goroutine |
| 上下文切换 | 内核态，微秒级 | goroutine 之间的切换在用户态，纳秒级 |
| 栈大小 | 固定（默认 1~8MB） | goroutine 栈 2KB 起、可增长；OS 线程另有固定大小的系统栈 |
| 阻塞时 | 整个线程被内核挂起 | goroutine 标记为 waiting，OS 线程可能解绑去跑别的 goroutine，或 runtime 新开一个线程 |
| 数量级 | 几千个线程就很吃力 | 几十万 goroutine 轻松 |
| 语言层可见性 | 是你能 new 的对象 | 用户不可见，只在 `GODEBUG=schedtrace` 的 `threads=N` 里能看到 |

三处容易被简化掉的关键细节：

1. **不是固定线程池，是弹性伸缩的。** 空闲线程会 park（睡眠）等待复用；某个线程卡在阻塞系统调用时，runtime 把它的许可证转交给另一个线程（或新建）。活跃执行 Go 代码的线程数 = 许可证数（默认 CPU 核数），但线程总数可按需增长，上限 `maxmcount = 10000`（`runtime/proc.go`）。
2. **切换只在"安全点"发生。** goroutine 不会跑到一半被随意换下：切换点通常是函数调用入口的栈检查、channel 操作、阻塞调用、`runtime.Gosched()`，以及 `sysmon` 异步抢占（SIGURG 信号）后到达的下一个安全点。切换动作本身是保存寄存器快照到 `g.sched`、恢复下一个 goroutine 的快照——全程用户态。
3. **goroutine 不是"接一个活干到底"。** 它可以中途暂停、换下一个执行，之后从暂停处继续。

"量大"的真正原因不只是切换快，还有内存：每个 goroutine 初始栈只有 **2KB**（`runtime/stack.go` 的 `stackMin = 2048`），按需增长；创建 goroutine 不进入内核，runtime 在用户态分配 `g` 结构 + 2KB 栈。所以瓶颈通常是内存（10 万 goroutine ≈ 200MB 起），不是调度器。

---

## 7.9 从 `go f()` 到真正执行

1. 编译器把 `go f()` 降级成 `runtime.newproc`；
2. `newproc` 创建一个新 goroutine，设置好入口和栈；
3. 新 goroutine 被放进当前逻辑处理器的本地队列（满了丢全局队列）；
4. 当前 goroutine 继续执行；某个时刻调度循环选中新 goroutine；
5. 新 goroutine 开始执行，栈不够时触发栈增长（`newstack`）。

> 📌 `src/runtime/proc.go` · `newproc`
> 📌 `src/runtime/stack.go` · `newstack`

---

## 7.10 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/sched
go build -o /tmp/sched .
GODEBUG=schedtrace=100 /tmp/sched
```

本机实测（节选）：

```text
SCHED 0ms: gomaxprocs=6 idleprocs=3 threads=5 spinningthreads=1 needspinning=0 idlethreads=0 runqueue=0 [ 1 0 0 0 0 0 ] schedticks=[ 0 0 0 0 0 0 ]
GOMAXPROCS: prev = 6 now = 2
SCHED 106ms: gomaxprocs=2 idleprocs=0 threads=5 spinningthreads=0 needspinning=1 idlethreads=2 runqueue=3 [ 2 1 ] schedticks=[ 7 7 ]
SCHED 207ms: gomaxprocs=2 idleprocs=2 threads=5 spinningthreads=0 needspinning=0 idlethreads=3 runqueue=0 [ 0 0 ] schedticks=[ 13 13 ]
done
```

逐字段读：

| 字段 | 含义 | 本例 |
|---|---|---|
| `gomaxprocs` | 逻辑处理器的数量 | 第一行是 6（还没执行到 `main` 里的设置）；之后是 2 |
| `idleprocs` | 空闲的逻辑处理器数 | 106ms 时为 0，说明两张许可证都在忙 |
| `threads` | 现有 OS 线程数 | 5 |
| `runqueue` | **全局**运行队列长度 | 106ms 时有 3 个 goroutine 在全局队列 |
| `[ 2 1 ]` | 每个逻辑处理器的**本地**队列长度 | 处理器 0 有 2 个，处理器 1 有 1 个 |
| `schedticks` | 每个逻辑处理器的调度次数累计 | `[7 7]` 表示两个处理器各调度了 7 次 |

> 为什么第一行是 `gomaxprocs=6`？因为追踪在 `main` 之前就开始了，此时还是默认值；`runtime.GOMAXPROCS(2)` 执行后才变成 2。这个小细节正好说明：**调度器在你写 `main` 之前就已经在工作了。**

把 `GOMAXPROCS` 改成 4 或去掉，再观察 `runqueue` 和 `[ ]` 的变化。

---

## 7.11 源码锚点

| 概念 | 文件 | 类型/函数 |
|---|---|---|
| 三件套的结构体（源码名） | `src/runtime/runtime2.go` | `g`（goroutine）、`m`（OS 线程）、`p`（逻辑处理器） |
| goroutine 状态常量 | `src/runtime/runtime2.go` | `_Grunnable` 等 |
| 创建 goroutine | `src/runtime/proc.go` | `newproc`、`newproc1`、`gostartcallfn` |
| 调度循环 | `src/runtime/proc.go` | `schedule` |
| 执行选中的 goroutine | `src/runtime/proc.go` | `execute` |
| 保存现场 / 恢复现场 | `src/runtime/asm_amd64.s` | `mcall`、`gogo` |
| 现场结构体 | `src/runtime/runtime2.go` | `gobuf`（`sp`/`pc`/`bp`） |
| 找可运行 goroutine | `src/runtime/proc.go` | `findRunnable` |
| 本地队列取 goroutine | `src/runtime/proc.go` | `runqget` |
| 工作窃取 | `src/runtime/proc.go` | `stealWork` |
| 许可证交接 | `src/runtime/proc.go` | `handoffp`、`releasep`、`acquirep` |
| 进入/退出系统调用 | `src/runtime/proc.go` | `entersyscall`、`entersyscallblock`、`exitsyscall` |
| 系统监控与抢占 | `src/runtime/proc.go` | `sysmon`、`retake`、`preemptone` |
| 协程挂起 | `src/runtime/proc.go` | `gopark` |
| 被抢占后让出 | `src/runtime/proc.go` | `gopreempt_m` |
| 网络轮询 | `src/runtime/netpoll.go`（通用）+ `netpoll_epoll.go`（Linux） | `netpoll` |
| 栈增长 | `src/runtime/stack.go` | `newstack` |
| goroutine 最小栈 | `src/runtime/stack.go` | `stackMin = 2048` |
| OS 线程数上限 | `src/runtime/proc.go` | `sched.maxmcount = 10000` |

---

## 本章自测

1. goroutine、OS 线程、逻辑处理器分别是什么？为什么逻辑处理器的数量默认等于 CPU 核数？
2. 逻辑处理器解决了什么问题？只用 goroutine 和 OS 线程时，会遇到哪两个困境？
3. 许可证和抢占分别负责什么？为什么两个都需要？
4. 一个 OS 线程阻塞在系统调用时，它手里的许可证会怎样？普通系统调用和确定阻塞的调用有什么区别？
5. goroutine 切换具体改了哪些寄存器？为什么不需要进内核？
6. Go 的 OS 线程和 C++ 的 `std::thread` 在操作系统层面有什么不同？goroutine 为什么能开到几十万个？

<details>
<summary>参考答案</summary>

1. goroutine 是任务（执行流），OS 线程是执行者，逻辑处理器是执行许可 + 本地队列 + 缓存。默认核数是让"同时执行 Go 代码的线程数"与物理核数匹配，避免线程过多导致争抢与缓存失效。
2. 没有许可证时：线程数固定则系统调用阻塞会损失并行度；线程数按需则无法封顶并行度、`GOMAXPROCS` 无处安放。逻辑处理器把"并行度"从"线程数"中分离出来，并在线程阻塞时把许可与本地队列移交出去。
3. 许可证负责"同时有几个在跑"；抢占负责"一个最多能跑多久"。只有许可证，死循环的 goroutine 会永久占着许可饿死同伴；只有抢占，几千个线程会同时抢核，并行度不可控。
4. 交给调度器（`releasep`），调度器再交给别的线程（`handoffp`）。普通系统调用先保留许可证，`sysmon` 巡检发现超时后才收走；确定阻塞的调用（`entersyscallblock`）在进内核前就交出。
5. `mcall` 把当前 goroutine 的 SP/PC/BP 存进 `g.sched`，`gogo` 把目标 goroutine 的 SP/PC/BP 装回寄存器并 `JMP`。只存三个寄存器，是因为 Go 内部 ABI 没有 callee-saved 寄存器、其余状态都在栈上。这些都是用户态指令和内存操作，没有系统调用，所以不需要内核。
6. 操作系统层面没有不同——就是普通内核线程。差别在 Go 把执行流从线程上解耦：一个线程轮流跑很多 goroutine，切换在用户态完成；goroutine 初始栈仅 2KB 且按需增长，创建不进入内核。所以瓶颈是内存而非线程数。

</details>

---

## 延伸阅读

- [Ardan Labs: Scheduling in Go](https://www.ardanlabs.com/blog/2018/08/scheduling-in-go-part1.html)（三篇，图示很好）
- 书：[《Go 语言设计与实现》6.5 调度器](https://draven.co/golang/)
- 源码：`src/runtime/HACKING.md`（如果存在）与 `proc.go` 顶部注释

---

**下一章**：[08 内存分配器：从零件盒到总仓库](08-allocator.md)
