# 第 08 章 内存分配器：从零件盒到总仓库

> **本章目标（60 分钟）**：看懂一次 `new`/`make` 背后，内存从哪儿来、经过哪几层仓库、为什么 GC 能看到你的对象。
> **路线**：速通必读 ★★★

---

## 8.1 类比：三层仓库

Go 的内存分配器像一家工厂的仓储系统：

| Go 概念 | 仓库角色 | 说明 |
|---|---|---|
| `mcache` | 每个工位旁的**零件盒** | 每个 P 一个，取用不用加锁 |
| `mcentral` | 车间的**共享货架** | 按零件规格（size class）分类，取用要加锁 |
| `mheap` | 工厂的**总仓库** | 管理所有页，向操作系统要内存 |
| `mspan` | 一整箱**同规格零件** | 一段连续的页，按固定大小切分 |
| size class | 零件规格 | 把对象大小向上取整到几十种规格之一 |

💡 **类比**：你（goroutine）要一颗螺丝（小对象）。先看手边的零件盒（`mcache`），没有就去车间货架（`mcentral`）拿一盒，货架也空了就找总仓库（`mheap`）要一箱；总仓库再没有，就向供应商（操作系统）订货。

为什么分三层？**快慢分离**：绝大多数分配在 `mcache` 完成，无锁、极快；只有盒子空了才去碰需要加锁的 `mcentral`。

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
- **large**：大对象直接按页从 `mheap` 分配；
- **含指针的对象**需要类型里的扫描位图（`gcdata`），GC 才知道哪些字是指针。

> 📌 `src/runtime/malloc.go` · `mallocgc`、`mallocgcTiny`、`mallocgcSmallNoscan`、`mallocgcLarge`
> 📌 `src/runtime/mcache.go` · `type mcache struct`
> 📌 `src/runtime/mcentral.go` · `type mcentral struct`
> 📌 `src/runtime/mheap.go` · `type mheap struct`、`type mspan struct`

---

## 8.3 三个层级各自管什么

```text
P0 的 mcache（无锁，每 P 一份）
  ├─ size class 0  → 当前 span（有空位）
  ├─ size class 1  → ...
  └─ ...
        │ span 用完
        ▼
mcentral（按 size class 分类，有锁）
  ├─ 有空位的 span 链表
  └─ 已满的 span 链表
        │ 没有可用 span
        ▼
mheap（全局，管理页）
  └─ 按 8KB 页组织；向 OS mmap；空闲页会被 scavenger 归还
```

几个数字（amd64）：

- 页大小 8KB；`mspan` 管理连续若干页；
- size class 有几十种（8B 到 32KB 量级）；
- 大对象（>32KB）直接走 `mheap`。

💡 **为什么按规格分箱？** 如果所有对象混在一起，分配和回收都会碎片化；按固定规格切分，回收后可以立刻复用，代价是少量内部碎片（20 字节给 24 字节的槽）。

### 从 OS 到堆

`mheap` 在需要时向操作系统申请一大块内存（Linux 上是 `mmap`），切成页，再按 span 管理。GC 清扫后释放的页由 **scavenger** 归还给 OS。

> 📌 `src/runtime/mgcscavenge.go` · `bgscavenge`

---

## 8.4 栈分配 vs 堆分配

第 05 章的逃逸分析决定"这个变量去哪"：

- 不逃逸 → 栈，函数返回自动释放，GC 完全不经手；
- 逃逸 → 堆，走本章的分配器，最终由第 09 章的 GC 回收。

所以：**减少堆分配的两条路**是"少让变量逃逸"（写好代码）和"减少分配次数"（复用、池化）。这也是 `sync.Pool` 存在的意义。

---

## 8.5 动手实验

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

## 8.6 源码锚点

| 概念 | 文件 | 类型/函数 |
|---|---|---|
| 分配入口 | `src/runtime/malloc.go` | `mallocgc` |
| tiny 分配 | `src/runtime/malloc.go` | `mallocgcTiny` |
| 小对象路径 | `src/runtime/malloc.go` | `mallocgcSmallNoscan`、`mallocgcSmallScanHeader` |
| 大对象路径 | `src/runtime/malloc.go` | `mallocgcLarge` |
| 每 P 缓存 | `src/runtime/mcache.go` | `mcache` |
| 中央货架 | `src/runtime/mcentral.go` | `mcentral` |
| 总仓库 | `src/runtime/mheap.go` | `mheap` |
| 页块 | `src/runtime/mheap.go` | `mspan` |
| 页面回收 | `src/runtime/mgcscavenge.go` | `bgscavenge` |

---

## 本章自测

1. `mcache`、`mcentral`、`mheap` 的分工是什么？为什么 `mcache` 可以无锁？
2. tiny 分配器解决什么问题？什么样的对象不能用它？
3. 为什么 GC 后 `Alloc` 下降，而 `TotalAlloc` 不变？

<details>
<summary>参考答案</summary>

1. `mcache` 是每 P 的本地缓存，分配绝大多数在这里完成；`mcentral` 按 size class 管理 span，供各 P 补充；`mheap` 管理所有页并向 OS 申请。`mcache` 只被一个 P 访问，所以不需要锁。
2. 把多个小于 16 字节、不含指针的小对象合并到一个 16 字节块里，减少碎片和分配次数。含指针的对象不能这样拼，因为 GC 需要知道每个对象的边界和指针位置。
3. `Alloc` 是当前存活字节数，GC 回收不可达对象后下降；`TotalAlloc` 是累计分配量，只增不减。

</details>

---

## 延伸阅读

- [Go 官方 GC 指南：内存分配与堆](https://go.dev/doc/gc-guide)
- 书：[《Go 语言设计与实现》7.1 内存分配器](https://draven.co/golang/)
- 源码：`src/runtime/malloc.go` 顶部注释（分配器总览）

---

**下一章**：[09 垃圾回收：三色标记与写屏障](09-gc.md)
