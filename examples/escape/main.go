// 第 05 章配套示例：观察内联与逃逸分析。
// 运行：go build -gcflags='-m=2' .
package main

import "fmt"

type Point struct{ X, Y int }

// 栈上：值没有被带出函数
func onStack() int {
	p := Point{1, 2}
	return p.X
}

// 堆上：返回了局部变量的地址
func escapeReturn() *Point {
	p := Point{3, 4}
	return &p
}

// 堆上：闭包捕获并修改了局部变量（按引用捕获）
func escapeClosure() func() int {
	x := 5
	return func() int { x++; return x }
}

// 交给 fmt（参数是 any）通常会导致装箱/逃逸
func escapeFmt() {
	v := 7
	fmt.Println(v)
}

func main() {
	fmt.Println(onStack(), escapeReturn().X, escapeClosure()())
	escapeFmt()
}
