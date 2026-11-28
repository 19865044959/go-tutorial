// 贯穿编译器章节的示例程序：函数调用、循环、接口、闭包各一处。
// 后续章节用它观察 AST、IR、逃逸分析、SSA 和汇编。
//
// 小技巧：改动本文件任意一行内容，go build 就会重新调用 compile；
// 构建缓存按内容哈希命中，仅触摸文件（touch）不会触发重编译。
package main

import "fmt"

type Shape interface {
	Area() float64
}

type Rect struct{ W, H float64 }

func (r Rect) Area() float64 { return r.W * r.H }

func sum(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s += i
	}
	return s
}

func makeAdder(base int) func(int) int {
	return func(x int) int { return base + x }
}

func main() {
	r := Rect{W: 3, H: 4}
	var s Shape = r
	add := makeAdder(10)
	fmt.Println(sum(5), s.Area(), add(7))
}
