// 第 05 章配套示例：对比"去虚化 + 内联"与"保留虚调用"的汇编差异。
//
// 运行：
//
//	go build -gcflags='-m -S' . 2>&1 | grep -E "devirtualizing|inlining|^main\.(A|B) STEXT|CALL"
package main

type Shape interface{ Area() float64 }
type Rect struct{ W, H float64 }

func (r Rect) Area() float64 { return r.W * r.H }

// A：接口变量在函数内创建，具体类型已知 → 去虚化，然后内联，最终折叠成常量。
func A() float64 {
	r := Rect{W: 3, H: 4}
	var s Shape = r
	return s.Area()
}

// call 的参数类型是接口，且禁止内联 → 无法去虚化，保留 itab 间接调用。
//
//go:noinline
func call(s Shape) float64 { return s.Area() }

// B：调用上面的 call，虚调用无法消除。
func B() float64 { return call(Rect{W: 3, H: 4}) }

func main() { println(A() + B()) }
