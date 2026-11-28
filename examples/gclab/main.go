// 第 09 章配套示例：制造分配压力，观察 GC 日志。
// 运行：GOGC=20 GODEBUG=gctrace=1 go run .
package main

import (
	"fmt"
	"runtime"
)

func main() {
	const n = 200_000
	keep := make([][]byte, 0, n)
	for i := 0; i < n; i++ {
		keep = append(keep, make([]byte, 4096)) // 每个 4KB
	}
	runtime.GC()
	fmt.Println("live objects:", len(keep))
}
