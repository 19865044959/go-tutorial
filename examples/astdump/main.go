// 第 03 章配套示例：用标准库 go/parser 把源码解析成 AST。
// 编译器的 internal/syntax 与 go/parser 语法相同、节点命名相似，适合用来观察 AST。
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
)

func main() {
	path := "../pipeline/main.go"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// 1) 顶层声明一览
	fmt.Println("== 顶层声明 ==")
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			fmt.Printf("FuncDecl %-12s %s\n", d.Name.Name, fset.Position(d.Pos()))
		case *ast.GenDecl:
			fmt.Printf("GenDecl  %-12s %s\n", d.Tok, fset.Position(d.Pos()))
		}
	}

	// 2) sum 函数体的完整 AST（只打印前 25 行，避免刷屏）
	fmt.Println("\n== sum 的 AST（节选） ==")
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "sum" {
			continue
		}
		var buf strings.Builder
		if err := ast.Fprint(&buf, fset, fd.Body, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		lines := strings.Split(buf.String(), "\n")
		for i, line := range lines {
			if i == 25 {
				fmt.Println("...（其余省略）")
				break
			}
			fmt.Println(line)
		}
	}
}
