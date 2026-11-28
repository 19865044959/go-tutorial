// 第 03 章配套示例：把一段最小程序完整走一遍 词法 → 语法 → AST。
// 运行：go run .
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"strings"
)

const src = `package hello

func add(a, b int) int {
	return a + b
}
`

// dump 用简化树展示 AST，只保留我们关心的节点。
func dump(n ast.Node, depth int) {
	ind := strings.Repeat("  ", depth)
	switch n := n.(type) {
	case *ast.File:
		fmt.Printf("%sFile: package %s\n", ind, n.Name.Name)
		for _, d := range n.Decls {
			dump(d, depth+1)
		}
	case *ast.FuncDecl:
		fmt.Printf("%sFuncDecl: %s\n", ind, n.Name.Name)
		if n.Type != nil {
			dump(n.Type, depth+1)
		}
		if n.Body != nil {
			dump(n.Body, depth+1)
		}
	case *ast.FuncType:
		fmt.Printf("%sFuncType\n", ind)
		if n.Params != nil {
			dump(n.Params, depth+1)
		}
		if n.Results != nil {
			dump(n.Results, depth+1)
		}
	case *ast.FieldList:
		fmt.Printf("%sFieldList\n", ind)
		for _, f := range n.List {
			dump(f, depth+1)
		}
	case *ast.Field:
		var names []string
		for _, id := range n.Names {
			names = append(names, id.Name)
		}
		label := strings.Join(names, ",")
		if label == "" {
			label = "(unnamed)"
		}
		fmt.Printf("%sField: %s\n", ind, label)
		dump(n.Type, depth+1)
	case *ast.Ident:
		fmt.Printf("%sIdent: %s\n", ind, n.Name)
	case *ast.BlockStmt:
		fmt.Printf("%sBlockStmt\n", ind)
		for _, s := range n.List {
			dump(s, depth+1)
		}
	case *ast.ReturnStmt:
		fmt.Printf("%sReturnStmt\n", ind)
		for _, r := range n.Results {
			dump(r, depth+1)
		}
	case *ast.BinaryExpr:
		fmt.Printf("%sBinaryExpr: %s\n", ind, n.Op)
		dump(n.X, depth+1)
		dump(n.Y, depth+1)
	default:
		fmt.Printf("%s%T\n", ind, n)
	}
}

func main() {
	// 1. 词法分析：字符流 -> token 流
	fmt.Println("== 1. token 流 ==")
	fset := token.NewFileSet()
	file := fset.AddFile("hello.go", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), nil, 0)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		fmt.Printf("%-8s %-8q %s\n", tok, lit, fset.Position(pos))
	}

	// 2. 语法分析：token 流 -> AST
	fmt.Println("\n== 2. AST ==")
	fset2 := token.NewFileSet()
	f, err := parser.ParseFile(fset2, "hello.go", src, 0)
	if err != nil {
		panic(err)
	}
	dump(f, 0)
}
