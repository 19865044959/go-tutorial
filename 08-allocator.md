# 第 08 章 内存分配器：从零件盒到总仓库

> **本章目标（90 分钟）**：看懂一次 `new`/`make` 背后，内存从哪儿来、经过哪几层结构、为什么 GC 能看到你的对象。
> **路线**：速通必读 ★★★

---

## 8.1 四层结构与类比

Go 的内存分配器像一家工厂的仓储系统：

| Go 概念 | 仓库角色 | 说明 |
|---|---|---|
| `mcache` | 每个工位旁的**零件盒** | **每个逻辑处理器一个**，取用不用加锁 |
| `mcentral` | 车间的**共享货架** | 每个对象规格一个，按规格分类，取用要加锁 |
| `mheap` | 工厂的**总仓库（土地台账）** | 管理所有页，向操作系统要内存 |
| `mspan` | 一整箱**同规格零件** | **一段连续的页（1~10+ 页）**，内部按固定大小切成对象槽 |
| size class | 零件规格 | 把对象大小向上取整到几十种档位之一 |

> "每个逻辑处理器一个"里的逻辑处理器，就是第 07 章的许可证（processor），数量 = `GOMAXPROCS`。所以 `mcache` 的份数 = 许可证份数，默认等于 CPU 核数——**不是每个 goroutine 一个，也不是每条线程一个**（线程可能有几千条，缓存只有 N 份）。

### 谁包含谁：一张总图

```text
进程地址空间
├─ arena 0（64MB）── heapArena { spans[每页]→*mspan, 页位图 }
├─ arena 1（64MB）── …
└─ …

mheap_（全进程 1 个，分配器的"土地局"）
 ├─ lock
 ├─ pageAlloc          空闲页位图：哪些 8KB 页已分给 span
 ├─ central[136]       每个 spanClass 一个 mcentral（值数组，按 cache line 对齐）
 │    └─ mcentral
 │         ├─ partial[2]  有空洞的 span 列表（swept / unswept 两份）
 │         └─ full[2]     已满的 span 列表
 │              └── mspan（很多）
 │                    ├─ 连续 N 页（通常 1 页 = 8KB）
 │                    ├─ 按固定大小切成 nelems 个对象槽
 │                    └─ allocBits / gcmarkBits 位图
 └─ allspans[]         所有 span 的登记表

mcache（每个逻辑处理器 1 个，共 N 个 = GOMAXPROCS）
 └─ alloc[136] *mspan  每个类当前"借用"的那一个 span
```

一句话：**mheap 管页；mcentral 管"同一规格的 span 库存"；mspan 是一段切好的页；mcache 是每个逻辑处理器私有的"当前在用 span"指针表。**

> 注意：`mheap` 不是一大块内存，而是**一本土地台账**——记录每块地（页）归谁（span）、哪里还有空地（`pageAlloc`）、以及所有地块的产权（`allspans`）。

---

## 8.2 分配流程

```mermaid
flowchart TD
    A["mallocgc(size, typ)"] --> B{"size > 32KB？"}
    B -- "是" --> L["大对象<br/>mallocgcLarge → mheap"]
    B -- "否" --> C{"size < 16B 且无指针？"}
    C -- "是" --> T["tiny 分配器"]
    C -- "否" --> D{"含指针？"}
    D -- "否" --> N["small noscan 快速路径"]
    D -- "是" --> S["small scan 路径<br/>需要位图/对象头"]
    T --> MC["mcache 当前 span"]
    N --> MC
    S --> MC
    MC -. "span 用满" .-> MCE["mcentral"]
    MCE -. "也不够" .-> MH["mheap"]
    MH -. "还不够" .-> OS["向 OS 申请（mmap）"]
```

> ⚠️ 与老文章不同：本树（1.28-dev）把 `mallocgc` 拆成了多条专用快路径：`mallocgcTiny`、`mallocgcSmallNoscan`、`mallocgcSmallScanNoHeader`、`mallocgcSmallScanHeader`、`mallocgcLarge`。你搜到的旧文章常只写"mcache → mcentral → mheap"，主干思想一样，但代码入口已经分散。

各路径的要点：

- **tiny**：小于 16 字节且不含指针的对象，会被塞进同一个 16 字节块里"拼单"分配，减少浪费；
- **small**：按 size class 向上取整到固定规格（比如要 20 字节，可能给 24 字节的槽）；
- **large**：大对象（> 32KB，`MaxSmallSize = 32768`）直接按页从 `mheap` 分配；
- **含指针的对象**需要类型里的指针位图（堆上叫 `gcdata`；栈帧上的才叫 stackmap），GC 才知道哪些字是指针。

> 📌 `src/runtime/malloc.go` · `mallocgc`、`mallocgcTiny`、`mallocgcSmallNoscan`、`mallocgcLarge`
> 📌 `src/internal/runtime/gc/sizeclasses.go` · `MaxSmallSize = 32768`

---

## 8.3 mheap：分配器的土地台账

**层级**：分配器的最底层、唯一全局层。上面服务 mcentral，下面直接和操作系统打交道（`mmap` 要内存、`madvise` 还内存）。整个进程只有一个 `mheap_` 实例。

核心字段（`runtime/mheap.go`，节选）：

```go
type mheap struct {
    lock mutex
    pages pageAlloc          // 空闲页管理：位图 + 基数树
    central [136]struct {    // 按 spanClass 索引
        mcentral mcentral
        pad      [...]byte   // 让每个 mcentral 独占缓存行
    }
    allspans []*mspan        // 所有 span 的登记
    arenas [1<<L1]*[1<<L2]*heapArena  // 虚拟地址 → arena 元数据
    ...
}
```

它管理的几样东西：

| 东西 | 规模 | 作用 |
|---|---|---|
| 页（page） | 8KB | 最小分配单位 |
| arena | 64MB（64 位 Linux） | 向 OS 一次映射的块；每块有 `heapArena` 元数据 |
| `heapArena.spans[]` | 每页一项 | **页 → 它属于哪个 span**，GC 和释放时靠它反查 |
| `pageAlloc` | 位图 + 基数树 | 记录哪些页空闲、哪些已分给 span |
| `allspans` | 数组 | 所有 span 的总账，GC 清扫时遍历 |

### 页与 span 的关系：8KB 是页，span 是"若干页"

最容易混淆的一点：**8KB 是页的大小，不是 span 的大小。**

- **页（page）**：8KB，mheap 记账的最小单位。`pageAlloc` 只认页，不认 span；
- **span**：由 `npages` 个**连续、页对齐**的页组成。大小 = `npages × 8KB`，不固定；
- span 内部再按对象档位，切成 `nelems` 个固定大小的对象槽。

```text
页（最小记账单位，8KB）
┌────────┐┌────────┐┌────────┐┌────────┐┌────────┐
│ 8KB    ││ 8KB    ││ 8KB    ││ 8KB    ││ 8KB    │
└────────┘└────────┘└────────┘└────────┘└────────┘

span A：npages = 1（8KB），档位 96B，85 个对象 + 32B 尾巴
┌────┬────┬────┬─────┬────────┐
│ 96 │ 96 │ 96 │ ... │ 余 32  │
└────┴────┴────┴─────┴────────┘

span B：npages = 4（32KB），档位 32KB，1 个对象
┌──────────────────────────────────┐
│           1 个 32KB 对象          │
└──────────────────────────────────┘

span C：npages = 10（80KB），档位 27264B，3 个对象
┌─────────────┬─────────────┬─────────────┬────────┐
│ 27264B      │ 27264B      │ 27264B      │ 余 2048│
└─────────────┴─────────────┴─────────────┴────────┘
```

为什么 span 要允许多页？**不是为了"对象放得下"这一条**——真正的规则在档位表生成器里：**对每一档挑选页数，让"页切分造成的浪费 ≤ 12.5%"**（`runtime/_mkmalloc/mksizeclasses.go` 顶部注释）。算几笔账就清楚：

| 对象大小 | 用 1 页 | 用更多页 | 最终选择 |
|---|---|---|---|
| 1408B | 5 个，浪费 1152B（14.1%） | 2 页：11 个，浪费 896B（5.5%） | **2 页** |
| 3072B | 2 个，浪费 2048B（25%） | 3 页：8 个，浪费 0 | **3 页** |
| 6784B | 1 个，浪费 1408B（17.2%） | 5 页：6 个，浪费 256B | **5 页** |
| **8192B** | **1 个，浪费 0** | — | **1 页**（恰好整除） |
| 32768B | 一个都放不下 | 4 页：1 个，浪费 0 | **4 页** |

两个反直觉的结论：

- **多页从 1408B 就开始了**，不是"对象超过 8KB 才跨页"；6784B 的对象已经用 5 页；
- **8192B 的对象恰好用 1 页**——因为 8192 能被对象大小整除，没有浪费，不需要多页。

还有一类例外：**对象 > 32768 字节（`MaxSmallSize`）时不查档位表**，直接按对象大小向上取整页数，span 里 1 个对象（比如 100KB → 13 页的 span）。

所以准确的关系是：

> **对象大小 → 决定档位；档位连同"浪费 ≤ 12.5%"的约束 → 决定页数；页数 → 决定 span 大小。span 的大小是这三步推导出来的结果，不是独立参数。**

元数据怎么对应：`mspan` 结构体本身不存在 span 内存里，而是由 mheap 单独分配（`spanalloc`）；`heapArena.spans[页号]` 把每个页映射到它的 `mspan`——一个 span 的所有页都指向同一个 `mspan`。GC 拿到任意对象指针，用 `spanOf` 查页号就能找到所属 span。

### 从 OS 到堆

`mheap` 在需要时向操作系统要一大块内存（Linux 上是 `mmap`），按 64MB 的 arena 切分，再在 arena 内按 8KB 页管理。GC 清扫后释放的页由 **scavenger** 归还给 OS。

> 📌 `src/runtime/mheap.go` · `type mheap struct`、`spanOf`
> 📌 `src/runtime/mgcscavenge.go` · `bgscavenge`

---

## 8.4 size class：对象尺寸档位

**它是一张"对象尺寸档位表"**：申请多少字节，先向上取整到某档，分配器只按档位切分 span。

本树共 **68 档**（0 号不用，实际 1~67），从 8 字节到 32KB。节选（完整表在 `internal/runtime/gc/sizeclasses.go`，由生成器产出）：

| 档位 | 字节 | 每 span 页数 | 每 span 对象数 | 尾部浪费 | 最坏浪费 |
|---|---|---|---|---|---|
| 1 | 8 | 1 | 1024 | 0 | 87.50% |
| 2 | 16 | 1 | 512 | 0 | 43.75% |
| 3 | 24 | 1 | 341 | 8 | 29.24% |
| 4 | 32 | 1 | 256 | 0 | 21.88% |
| 5 | 48 | 1 | 170 | 32 | 31.52% |
| 6 | 64 | 1 | 128 | 0 | 23.44% |
| 8 | 96 | 1 | 85 | 32 | 15.95% |
| 10 | 128 | 1 | 64 | 0 | 11.72% |
| 18 | 256 | 1 | 32 | 0 | 5.86% |
| 26 | 512 | 1 | 16 | 0 | 6.05% |
| 32 | 1024 | 1 | 8 | 0 | 12.40% |
| … | … | … | … | … | … |
| 51 | 8192 | 1 | 1 | 0 | — |
| 67 | 32768 | 4 | 1 | 0 | — |

三条规律：

1. 档位按约 **1.25 倍**的几何级数增长，把浪费控制在合理范围（小档位的"最坏浪费"更差：8 字节档申请 1 字节也给 8 字节，浪费 87.5%）；
2. 每档的"每 span 页数"由生成器按"浪费 ≤ 12.5%"挑选，不是"对象超过 8KB 才多页"。例如：档位 1~34 用 1 页；档位 35（1408B）就用 2 页装 11 个；档位 51（8192B）恰好 1 页装 1 个；档位 65（27264B）用 10 页装 3 个；档位 67（32768B）正好 4 页装 1 个。超过 32768 字节的对象不走档位，直接按页凑足；
3. **`spanClass` = 档位 × 2 + scan 位**，所以共 `68 × 2 = 136` 个 spanClass：每个档位都分"含指针"和"不含指针"两种 span（见 8.5）。

按档位分配的收益：回收的空槽可以立刻被同档位的下一次分配复用，不会因为大小不一而产生外部碎片；代价是少量内部碎片（申请 20 字节给 24 字节的槽）。

> 📌 `src/internal/runtime/gc/sizeclasses.go` · `NumSizeClasses = 68`
> 📌 `src/runtime/mheap.go` · `makeSpanClass`、`numSpanClasses = 136`

---

## 8.5 为什么区分含指针与不含指针

先纠正一个说法：**栈帧**上的指针位图叫 stackmap（编译器生成）；**堆对象**靠的是类型里的指针位图（`gcdata`），或者 span 上记录的信息。两者来源不同，这里讨论的是堆。

区分 scan / noscan 对分配器有三个直接影响：

**① GC 可以整片跳过**

span 的 `spanclass` 里有一位 `noscan`。不含指针的对象所在的整个 span 都标成 noscan，GC 标记时**直接跳过整片**，不需要逐对象查类型——这是吞吐上的大头。

**② 决定对象里要不要存类型信息**

含指针的对象必须让 GC 知道"哪些字是指针"。本树的做法（`runtime/mbitmap.go` 的 `typePointersOfUnchecked`）：

- noscan span → 返回空，根本不查；
- 小对象且位图能放进 span → 用 `span.heapBitsSmallForAddr(addr)`；
- 其他小对象 → 对象内存第一个字存 `*_type`（malloc header）；
- 大对象 → 用 `span.largeType`。

不含指针的对象不需要任何这些开销。

**③ 最直接的一条：tiny 分配器只能用于不含指针的小对象**

tiny 分配器把多个 <16 字节的对象**拼进同一个 16 字节块**。如果里面有指针，GC 既分不清对象边界，也分不清哪个指针属于哪个对象，没法扫描。所以在分配路径上：

```text
size < 16B 且不含指针 → tiny（拼单）
其余                  → 普通 span（按档位独立对象）
```

这就是"含不含指针"和"内存分配"的直接联系——它不是抽象的类型系统要求，而是分配器能不能合并对象的硬约束。

---

## 8.6 四层之间的关系：拥有与借用

| 层 | 数量 | 拥有什么 | 并发保护 |
|---|---|---|---|
| mheap | 1 | 所有页、所有 span、136 个 mcentral | 自己的 `lock`（只在慢路径用） |
| mcentral | 136 | 每个类别的 span 链表（partial 有空位 / full 已满） | spanSet 自带的 `spineLock` |
| mspan | 很多 | 一段连续页 + 切好的对象槽 + 位图 | 同一时刻只属于一个 mcache 或一个 central 列表 |
| mcache | N（每个逻辑处理器 1 个） | 每个类别**当前借用的那一个 span** 的指针 | 无锁：同一时刻只有持有该许可证的线程访问 |

要点：

- **mheap 拥有 mcentral**（值内嵌的数组），**拥有所有 span**（页由 `pageAlloc` 分配）；
- **mcentral 只是 span 的"货架"，不拥有页**——span 的页还是 mheap 分配的；
- **mcache 不拥有 span，只借用**：每个类别借一个当前 span，用满了 `refill` 去 mcentral 换一个新的，旧的归还（`uncacheSpan`）；
- **一个 span 同一时刻只在一个地方**：要么在某个 mcache 手里，要么在某个 mcentral 的 partial/full 链表上。

### 一次分配，从下到上串起来

```text
mallocgc(20 字节，无指针)
  │
  ├─ 20 字节 → 向上取整到档位 3（24 字节），noscan
  │
  ├─ 取当前逻辑处理器的 mcache
  │    └─ alloc[spanClass(3,noscan)] → 当前 span
  │         ├─ 有位图显示有空槽 → 直接分配，返回（无锁，绝大多数情况）
  │         └─ 用满了 → mcache.refill()
  │
  ├─ refill → mcentral.partial 链表中取一个有空洞的 span
  │    └─ 链表也空 → mcentral 向 mheap 要新 span
  │
  └─ mheap.allocSpan()
       ├─ pageAlloc 找 N 个空闲页
       ├─ 初始化 mspan（档位、nelems、位图）
       ├─ 登记到 allspans 和 arena.spans[]
       └─ 返回给 mcentral
```

反过来，GC 拿着一个对象指针时：`spanOf(ptr)` 通过 `arena.spans[页号]` 找到它属于哪个 span，再从 `spanclass` 判断要不要扫描、按哪种位图扫描——这就把"分配"和"GC"闭合了。

> 📌 `src/runtime/mcache.go` · `type mcache struct`（`alloc [136]*mspan`）、`refill`
> 📌 `src/runtime/mcentral.go` · `type mcentral struct`、`cacheSpan`、`uncacheSpan`
> 📌 `src/runtime/mheap.go` · `type mspan struct`、`spanOf`

---

## 8.7 栈分配 vs 堆分配

第 05 章的逃逸分析决定"这个变量去哪"：

- 不逃逸 → 栈，函数返回自动释放，GC 完全不经手；
- 逃逸 → 堆，走本章的分配器，最终由第 09 章的 GC 回收。

所以：**减少堆分配的两条路**是"少让变量逃逸"（写好代码）和"减少分配次数"（复用、池化）。这也是 `sync.Pool` 存在的意义。

---

## 8.8 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/alloc
go run .
```

本机实测：

```text
start        Alloc=   0.1 MB  TotalAlloc=   0.1 MB  Sys=   8.1 MB  NumGC=0
after alloc  Alloc=  32.2 MB  TotalAlloc=  32.2 MB  Sys=  43.1 MB  NumGC=2
after GC     Alloc=  32.2 MB  TotalAlloc=  32.2 MB  Sys=  43.3 MB  NumGC=3
after free   Alloc=   0.2 MB  TotalAlloc=  32.2 MB  Sys=  43.4 MB  NumGC=4
```

四个字段怎么读：

| 字段 | 含义 |
|---|---|
| `Alloc` | 当前**存活**对象的字节数（GC 后下降的就是它） |
| `TotalAlloc` | 从程序启动至今**累计分配**的字节数（只增不减） |
| `Sys` | 向操作系统要到的内存总量 |
| `NumGC` | 已完成的 GC 轮数 |

实验设计：`keep` 是全局变量，作为 GC 根，所以第一次 `runtime.GC()` 后 32 MB 仍然存活；把 `keep = nil` 后再跑一次 GC，才降到 0.2 MB。

> 小坑：如果 `keep` 只是局部变量且之后不再被读取，编译器可能让它在 GC 前就"死亡"，你看到的 `Alloc` 会提前掉下去——这正是 Go 精确 GC 加活性分析的结果，不是 bug（本教程的示例用全局变量规避了这一点）。

### 🧪 8-B 把分配和逃逸对上

```bash
cd ../escape
go build -gcflags='-m' .
```

`moved to heap` 的每一行，都会在运行时走本章的分配路径。

---

## 8.9 源码锚点

| 概念 | 文件 | 类型/函数 |
|---|---|---|
| 分配入口 | `src/runtime/malloc.go` | `mallocgc` |
| tiny 分配 | `src/runtime/malloc.go` | `mallocgcTiny` |
| 小对象路径 | `src/runtime/malloc.go` | `mallocgcSmallNoscan`、`mallocgcSmallScanHeader` |
| 大对象路径 | `src/runtime/malloc.go` | `mallocgcLarge` |
| 每个逻辑处理器的缓存 | `src/runtime/mcache.go` | `mcache`（`alloc [136]*mspan`）、`refill` |
| 中央货架 | `src/runtime/mcentral.go` | `mcentral`、`cacheSpan`、`uncacheSpan` |
| 总仓库 | `src/runtime/mheap.go` | `mheap`、`pageAlloc`、`allocSpan` |
| 页块 | `src/runtime/mheap.go` | `mspan`、`spanOf` |
| 规格档位 | `src/internal/runtime/gc/sizeclasses.go` | `NumSizeClasses = 68`、`MaxSmallSize = 32768` |
| span 类别 | `src/runtime/mheap.go` | `makeSpanClass`、`numSpanClasses = 136` |
| 指针位图 | `src/runtime/mbitmap.go` | `typePointersOfUnchecked` |
| 页面回收 | `src/runtime/mgcscavenge.go` | `bgscavenge` |

---

## 本章自测

1. `mcache`、`mcentral`、`mheap`、`mspan` 分别是什么？谁拥有谁、谁借用谁？
2. 为什么 `mcache` 可以无锁？它的份数由什么决定？
3. size class 一共有多少档？为什么要按档位分配，而不是按需精确切分？
4. 为什么要区分"含指针"和"不含指针"的对象？tiny 分配器为什么只能用于不含指针的对象？
5. 为什么 GC 后 `Alloc` 下降，而 `TotalAlloc` 不变？

<details>
<summary>参考答案</summary>

1. `mheap` 是全进程唯一的土地台账，管理所有页、所有 span 和 136 个 `mcentral`；`mcentral` 每类一个，持有该类的 span 链表；`mspan` 是一段连续页，按档位切成对象槽；`mcache` 是每个逻辑处理器私有的"当前 span"指针表，只借用不拥有。
2. 同一时刻一个逻辑处理器（许可证）只被一条线程持有，所以它的 `mcache` 只有一个访问者，不需要锁。份数 = `GOMAXPROCS`，默认 CPU 核数。
3. 68 档（1~67 使用），8 字节到 32KB。按档位分配便于回收的空槽立刻被同档位的分配复用，避免外部碎片；代价是少量内部碎片。
4. 不含指针的对象所在 span 标为 noscan，GC 可以整片跳过，也不需要保存类型位图；tiny 分配器把多个 <16 字节对象拼进同一个 16 字节块，如果含指针，GC 无法分辨对象边界和指针归属，所以只能用于不含指针的对象。
5. `Alloc` 是当前存活字节数，GC 回收不可达对象后下降；`TotalAlloc` 是累计分配量，只增不减。

</details>

---

## 延伸阅读

- [Go 官方 GC 指南：内存分配与堆](https://go.dev/doc/gc-guide)
- 书：[《Go 语言设计与实现》7.1 内存分配器](https://draven.co/golang/)
- 源码：`src/runtime/malloc.go` 顶部注释（分配器总览）

---

**下一章**：[09 垃圾回收：三色标记与写屏障](09-gc.md)
