// 第 04 章配套示例：AST 的典型用途——按语法结构查找、修改，再打印回源码。
// 这正是 gofmt / gofix / cover 这类工具的工作方式。
// 运行：go run .
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
)

const src = `package main

func add(a, b int) int {
	x:=a + b
	return x
}`

func main() {
	// 解析：源码 → AST
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "in.go", src, 0)
	if err != nil {
		panic(err)
	}

	// 1) 按语法结构"找到"：所有名字叫 x 的标识符
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "x" {
			id.Name = "sum" // 2) 修改 AST 节点
		}
		return true
	})

	// 3) 打印回源码：顺手就被规范化了（x:=a + b 变成 sum := a + b）
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, f); err != nil {
		panic(err)
	}
	fmt.Print(buf.String())
}
