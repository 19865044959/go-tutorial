// 第 06 章配套示例：同一个 800 字节赋值，结构体和数组走两条不同的路。
//
// 观察方式：
//
//	go build -gcflags=-S -o /tmp/move .   # 看汇编
//	GOSSAFUNC=main.structMove go build    # 看 SSA（会生成 ssa.html）
package main

type Big struct{ A [100]*int } // 800 字节，含指针：结构体
type Arr [100]*int             // 800 字节，含指针：数组
type SmallArr [2]*int          // 16 字节，含指针：小数组
type IntArr [100]int           // 800 字节，不含指针：数组

//go:noinline
func structMove(dst, src *Big) { *dst = *src }

//go:noinline
func arrayMove(dst, src *Arr) { *dst = *src }

//go:noinline
func smallArrayMove(dst, src *SmallArr) { *dst = *src }

//go:noinline
func intArrayMove(dst, src *IntArr) { *dst = *src }

func main() {
	var a, b Big
	structMove(&a, &b)
	var c, d Arr
	arrayMove(&c, &d)
	var e, f SmallArr
	smallArrayMove(&e, &f)
	var g, h IntArr
	intArrayMove(&g, &h)
}
