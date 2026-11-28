# 第 01 章 Go 速成：只讲 C/C++ 老手需要知道的差异

> **本章目标（60 分钟）**：能读懂 Go 编译器与运行时的源码，而不是成为 Go 语言专家。
> **路线**：速通必读 ★★★

---

## 1.1 先建立对照表

你已经会的：变量、函数、指针、结构体、循环、递归、栈与堆。这些在 Go 里都有，不用重学。

真正会让你读源码时卡住的，是下面这些"看起来像，其实不一样"的东西：

| C/C++ | Go | 一句话差异 |
|---|---|---|
| `class` + 继承 + `virtual` | `struct` + 方法 + 接口 | 没有继承，接口**隐式实现** |
| `std::vector` | `slice` | 切片是"头 + 底层数组"，传参传头 |
| `throw` / `try` / `catch` | `error` 返回值 + `panic` | 错误是普通返回值 |
| 析构函数 / RAII | `defer` | 函数级、后进先出的收尾清单 |
| `std::thread` | `goroutine` | 一行启动，运行时调度，不是 OS 线程 |
| 模板 `template<T>` | 泛型 `[T any]` | 有约束、无特化 |
| `new` / `delete` | `new` / 自动 GC | 内存回收是第 07~09 章的主题 |
| 头文件 + 源文件 | 同一目录的 `.go` 文件同属一个包 | 包是编译单位 |

下面只展开五个**读源码必经**的差异。

---

## 1.2 差异一：没有类，接口是"隐式签约"

C++ 里，一个类要实现接口，得明确写 `class Dog : public Speaker`。Go 不写。

💡 **类比：公司招聘不看毕业院校，只看手艺。** `Dog` 只要会 `Speak()`，它就是一个 `Speaker`，不需要在简历上声明"我应聘 Speaker"。

```go
type Speaker interface{ Speak() string }

type Dog struct{ Name string }

func (d Dog) Speak() string { return d.Name + ": 汪" }

var sp Speaker = Dog{Name: "旺财"} // 不需要 implements
```

**那运行时怎么找到 `Speak`？** 编译器会为"具体类型 + 接口"这一对生成一张方法表（itab）。接口变量在内存里就两样东西：

```text
iface（接口值）
+----------------+       +-----------------------------+
| tab  ----------|-----> | itab: 类型信息 + 方法地址表  |
+----------------+       |   Speak -> Dog.Speak 的地址  |
| data ----------|---->  +-----------------------------+
+----------------+       实际数据（或指向它的指针）
```

> 📌 `src/runtime/runtime2.go` · `type iface struct`、`type eface struct`
> `iface` 是"带方法的接口"（如 `Speaker`），`eface` 是空接口 `any`（`interface{}`）。

调用时发生的事：

```mermaid
flowchart LR
    A["sp.Speak()"] --> B["iface<br/>tab + data"]
    B --> C["itab 方法表<br/>Speak -> Dog.Speak"]
    C --> D["Dog.Speak<br/>执行并返回 string"]
```

调用 `sp.Speak()` 时，运行时按 `tab` 里的方法表跳转——这就是 Go 版的虚函数调用。**没有继承，只有"方法集满足接口"。**

### itab 里的内容从哪儿来

`itab` 的布局（`internal/abi/iface.go`）：

```go
type ITab struct {
    Inter *InterfaceType  // 这个接口是谁（如 Shape）
    Type  *Type           // 装的具体类型（如 Rect）
    Hash  uint32          // Type.Hash 的拷贝，类型 switch 用
    Fun   [1]uintptr      // 变长数组：接口方法按名字排序后的地址表
}
```

`Fun` 是 `[1]uintptr` 但实际是变长的——接口有几个方法就有几项。`Rect.Area` 的地址放在 `Fun[0]`，偏移量是 `8(Inter) + 8(Type) + 4(Hash) + 4(对齐) = 24`，所以虚调用是 `MOVQ 24(AX), CX; CALL CX`。

**谁填这张表？分两种情况：**

**情况一：编译期知道具体类型**（`var s Shape = r`，`r` 是 `Rect`）

编译器在 `reflectdata.ITabLsym` 里生成一个**静态符号** `go:itab.main.Rect,main.Shape`，链接器把它的内容写进只读数据段：

```text
go:itab.main.Rect,main.Shape SRODATA size=32
    rel 0+8  type:main.Shape          ; Inter
    rel 8+8  type:main.Rect           ; Type
    rel 24+8 main.(*Rect).Area        ; Fun[0]
```

方法地址是**链接期就确定好的**。代码里直接引地址：

```text
LEAQ go:itab.main.Rect,main.Shape(SB), AX    ; 组装接口值：tab 部分
```

方法表怎么排出来的？`writeITab` 把接口的方法列表与具体类型的方法集**都按名字排序后单趟求交**——这也是编译器要求方法集有序的原因。

**情况二：具体类型只有运行时才知道**（如 `x.(Shape)` 类型断言，`x` 是 `any`）

编译器只能生成调用：

```text
CALL runtime.typeAssert
```

`typeAssert` → `getitab(inter, typ)`，运行时现场查找：

1. 哈希：`itabHashFunc = inter.Hash ^ typ.Hash`；
2. 在全局哈希表 `itabTable` 里**二次探测**查找（无锁快速路径）；
3. 找不到 → 加锁、分配一块内存、把方法地址填进 `Fun`、`itabAdd` 插入表中（此后全局复用）。

💡 **类比**：情况一是"出厂就印好的对照表"，情况二是"临时查电话簿，查到就抄下来存进抽屉"。第二种更贵，所以编译器在能去虚化时（第 05 章）会尽量绕开它。

> 📌 `src/internal/abi/iface.go` · `ITab`
> 📌 `src/cmd/compile/internal/reflectdata/reflect.go` · `ITabLsym`、`writeITab`
> 📌 `src/runtime/iface.go` · `getitab`、`itabAdd`、`itabTableType.find`
> 📌 `src/runtime/iface.go` · `typeAssert`（还带一个 1024 项的类型断言缓存）

> ⚠️ 与 C++ 不同：Go 的接口值是**值语义**的。把 `Dog` 装进接口变量会拷贝一份（`data` 指向这份拷贝）；装指针则共享。第 07 章讲调度器时会再遇到这个结构。

---

## 1.3 差异二：切片是"带长度和容量的取景窗"

`std::vector` 是一个对象，里面有指针、大小、容量；Go 的 `slice` 也一样，但它被**显式地拆成一个 24 字节的头**：

```text
slice 头（按值传递）              底层数组（在堆上）
+-----------+---------+-------+   +----+----+----+----+
| array ----|--len    |-cap   |-> | 1  | 2  | 3  |    |
+-----------+---------+-------+   +----+----+----+----+
            长度=3    容量=4
```

💡 **类比：一扇可以滑动的取景窗。** `len` 是窗里能看到几格，`cap` 是窗框最大能拉多宽，`array` 是窗外那面墙。

关键推论（读源码时天天用）：

- 函数传参传的是**头**（拷贝）。函数内改元素，调用方看得见；函数内 `append` 扩容，调用方**看不见**新数组。
- `append` 超过 `cap` 会申请新数组并拷贝——这就是第 08 章内存分配的常客。

> 📌 `src/runtime/slice.go` · `type slice struct`
> 只有 `array`、`len`、`cap` 三个字段，没有魔法。

```go
s := make([]int, 0, 2)
s = append(s, 1, 2)
first := &s[0]
s = append(s, 3)            // 超过 cap=2，换新数组
fmt.Println(first != &s[0]) // true
```

---

## 1.4 差异三：错误是返回值，不是异常

C++ 用 `throw` 把错误"发射"到上层；Go 把错误**当成另一个返回值**，随结果一起交给你：

```go
f, err := os.Open("config.json")
if err != nil {
    return err
}
```

💡 **类比：快递面单。** 每次收货都附一张面单，你得当面签收（检查 `err`）；不检查，包裹坏了也没人管。`throw` 更像火警——一旦拉响，整层楼停摆，直到有人处理。

- `error` 是一个接口，通常用 `errors.New` / `fmt.Errorf` 构造；
- `panic` 才是"火警"，用于真正无法恢复的情形；
- `recover` 只能在 `defer` 里生效。

> 读源码时看到 `if err != nil { return err }`，不要觉得啰嗦——这是 Go 的错误传播主干，编译器和 runtime 源码里到处是它。

---

## 1.5 差异四：`defer` 是函数级的"离店清单"

C++ 的 RAII 在**离开作用域**时析构；Go 的 `defer` 在**函数返回**时执行，而且是**后进先出**。

💡 **类比：出门前在门后贴便签。** 每写一个 `defer` 就贴一张；真正离开这间屋子（函数返回）时，从最后贴的那张开始，一张张执行。

```go
func deferDemo() (n int) {
    defer func() { n++ }()          // 后执行
    defer fmt.Println("B")          // 先执行
    fmt.Println("函数体")
    return 10
}
// 输出：函数体、B；返回值变成 11
```

两个容易踩的点：

1. `defer` 的参数在**写下 defer 的那一刻**求值，不是执行时；
2. 命名返回值可以被 `defer` 修改——上面的 `n++` 就是。

---

## 1.6 差异五：goroutine 不是线程

```go
go handleRequest(req) // 一行，起一个并发任务
```

💡 **类比：取餐叫号。** 你在柜台点完餐拿个号就走（启动 goroutine），后厨（Go 调度器）决定哪位厨师（OS 线程）来做。C++ 的 `std::thread` 更像是"你自己站到灶台前"——一个线程对应一份昂贵的系统资源。

由此带来一个读源码时的重要认知：**`go` 语句不是语言魔法，编译器会把它降级成对 `runtime.newproc` 的调用**。

> 📌 `src/runtime/proc.go` · `func newproc`
> 第 07 章会从这行调用开始，拆开 goroutine、OS 线程、逻辑处理器组成的调度器。

---

## 1.7 读源码还会遇到的语法

| 写法 | 含义 | 一句话 |
|---|---|---|
| `func f() (int, error)` | 多返回值 | 错误就是这么传的 |
| `func f() (n int)` | 命名返回值 | 函数内可直接 `return`，`defer` 能改它 |
| `x, ok := v.(T)` | 类型断言 | 判断接口里装的是不是 `T` |
| `type MyInt int` | 定义新类型 | 方法可以挂在任何**本包命名类型**上，不限于 struct |
| `struct { A; B }` | 嵌入 | 字段/方法被"提升"，是 Go 版的组合复用 |
| `func F[T any](x T) T` | 泛型 | 1.18 起支持，编译器里大量使用 |
| `any` | `interface{}` 的别名 | 空接口 |
| `iota` | 常量计数器 | 定义枚举时常见 |
| `init()` | 包初始化函数 | 每个包可以有多个，自动执行 |

看到一个没见过的方法接收者，比如：

```go
func (s *scanner) next() { ... }
```

读作："`scanner` 类型有一个方法 `next`，接收者是指针"。等价于 C++ 的成员函数，但没有 `this`，要显式写 `s`。

---

## 1.8 动手实验

> 先执行 `source /mnt/d/work/Compiler/go-tutorial/env.sh`。

```bash
cd /mnt/d/work/Compiler/go-tutorial/examples/gobasics
go run .
```

本机实测输出：

```text
初始   len=0 cap=2
追加后 len=3 cap=4 首元素地址变了=true
接口调用： 旺财: 汪
函数体：先执行
defer B：后注册，先执行
deferDemo 返回： 11
闭包改写外部变量后 x = 2
goroutine 2
goroutine 1
```

最后两行的顺序**可能相反**——这正是并发的特征，也是第 07 章要解释的调度问题。

再做一个 30 秒的小改动：把 `make([]int, 0, 2)` 改成 `make([]int, 0, 8)`，重新运行，观察"首元素地址变了"是否变成 `false`。

---

## 1.9 源码锚点

| 概念 | 文件 | 类型/函数 |
|---|---|---|
| 接口值 | `src/runtime/runtime2.go` | `iface`、`eface` |
| 切片头 | `src/runtime/slice.go` | `slice` |
| goroutine 创建 | `src/runtime/proc.go` | `newproc` |

---

## 本章自测

1. `Dog` 没有写 `implements Speaker`，为什么能赋给 `Speaker`？运行时靠什么找到 `Speak`？
2. 函数内对切片 `append` 后，调用方为什么有时看得到、有时看不到？
3. `defer` 和 RAII 的执行时机差在哪？为什么命名返回值能被 `defer` 改掉？

<details>
<summary>参考答案</summary>

1. Go 接口是隐式实现：`Dog` 的方法集包含 `Speak`，就满足 `Speaker`。运行时通过接口值里的 `itab` 方法表找到 `Dog.Speak` 的地址。
2. 传参传的是 slice 头（array、len、cap 的拷贝）。容量够时 `append` 写同一底层数组，调用方看得到；容量不够时重新分配数组，调用方手里的旧头仍指向旧数组，看不到。
3. RAII 在作用域退出时析构；`defer` 在函数返回时执行，且后进先出。命名返回值是函数栈上的变量，`defer` 在 `return` 赋值之后、真正返回之前执行，所以能改它。

</details>

---

## 延伸阅读

- [A Tour of Go](https://go.dev/tour/)：语法速成，4~6 小时可刷完
- [Effective Go](https://go.dev/doc/effective_go)：Go 的惯用写法（部分章节偏老，概念仍有效）
- [Go 语言规范](https://go.dev/ref/spec)：查语法细节用

---

**下一章**：[02 一次 go build 的旅程](02-build-journey.md)
