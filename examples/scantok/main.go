// 第 03 章配套示例：用标准库 go/scanner 观察自动插入的分号。
// 运行：go run .
package main

import (
	"fmt"
	"go/scanner"
	"go/token"
)

func main() {
	src := `package main

func f() int {
	return
	1
}
`
	fset := token.NewFileSet()
	file := fset.AddFile("demo.go", fset.Base(), len(src))

	var s scanner.Scanner
	s.Init(file, []byte(src), nil, 0)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		fmt.Printf("%-8s %-8q %s\n", tok, lit, fset.Position(pos))
	}
}
