// 第 08 章配套示例：观察分配与 GC 前后的堆统计。
// 运行：go run .
package main

import (
	"fmt"
	"runtime"
)

type Item struct{ A, B, C int }

func allocs(n int) []*Item {
	out := make([]*Item, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, &Item{A: i})
	}
	return out
}

func stats(label string, ms *runtime.MemStats) {
	runtime.ReadMemStats(ms)
	fmt.Printf("%-12s Alloc=%6.1f MB  TotalAlloc=%6.1f MB  Sys=%6.1f MB  NumGC=%d\n",
		label,
		float64(ms.Alloc)/1e6,
		float64(ms.TotalAlloc)/1e6,
		float64(ms.Sys)/1e6,
		ms.NumGC)
}

// keep 是全局变量，作为 GC 根，保证对象在第二次 GC 前一直存活。
var keep []*Item

func main() {
	var ms runtime.MemStats
	stats("start", &ms)

	keep = allocs(1_000_000)
	stats("after alloc", &ms)

	runtime.GC()
	stats("after GC", &ms)

	keep = nil
	runtime.GC()
	stats("after free", &ms)
}
