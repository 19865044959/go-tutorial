// 第 07 章配套示例：观察 goroutine、OS 线程、逻辑处理器的调度。
// 运行：GODEBUG=schedtrace=100 go run .
package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"
)

func worker(id int, wg *sync.WaitGroup) {
	defer wg.Done()
	s := 0
	for i := 0; i < 200_000_000; i++ {
		s += i % 7
	}
	time.Sleep(100 * time.Millisecond)
	_ = s
}

func main() {
	prev := runtime.GOMAXPROCS(2) // 只发 2 张逻辑处理器许可证，观察排队与偷取
	fmt.Println("GOMAXPROCS: prev =", prev, "now =", runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go worker(i, &wg)
	}
	wg.Wait()
	fmt.Println("done")
}
