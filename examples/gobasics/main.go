// 第 01 章配套示例：用最小代码看 Go 与 C/C++ 的五个关键差异。
package main

import (
	"fmt"
	"sync"
)

type Speaker interface{ Speak() string }

type Dog struct{ Name string }

func (d Dog) Speak() string { return d.Name + ": 汪" }

func deferDemo() (n int) {
	defer func() { n++ }() // 后注册，先执行
	defer fmt.Println("defer B：后注册，先执行")
	fmt.Println("函数体：先执行")
	return 10
}

func main() {
	// 1. 切片：len 与 cap，以及 append 何时换底层数组
	s := make([]int, 0, 2)
	fmt.Printf("初始   len=%d cap=%d\n", len(s), cap(s))
	s = append(s, 1, 2)
	first := &s[0]
	s = append(s, 3) // 超过 cap=2，底层数组重新分配
	fmt.Printf("追加后 len=%d cap=%d 首元素地址变了=%v\n", len(s), cap(s), first != &s[0])

	// 2. 接口：隐式实现，无需 implements / 继承
	var sp Speaker = Dog{Name: "旺财"}
	fmt.Println("接口调用：", sp.Speak())

	// 3. defer 与命名返回值
	fmt.Println("deferDemo 返回：", deferDemo())

	// 4. 闭包：捕获的是变量本身，不是拷贝
	x := 1
	f := func() { x++ }
	f()
	fmt.Println("闭包改写外部变量后 x =", x)

	// 5. goroutine：一行启动；循环变量是每轮独立的（Go 1.22+）
	var wg sync.WaitGroup
	wg.Add(2)
	for i := 1; i <= 2; i++ {
		go func() {
			defer wg.Done()
			fmt.Println("goroutine", i)
		}()
	}
	wg.Wait()
}
