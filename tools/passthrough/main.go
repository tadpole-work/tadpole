package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const message = "This function only forwards its parameters and has one caller. Inline it at the caller."

var skippedDirs = map[string]bool{".git": true, "node_modules": true, "testdata": true, "web": true}

type forwarder struct {
	pos  token.Position
	name string
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, err := scan(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Printf("%s: passthrough: %s: %s\n", f.pos, f.name, message)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func scan(root string) ([]forwarder, error) {
	packages := map[string][]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		dir := filepath.Dir(path)
		packages[dir] = append(packages[dir], f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []forwarder
	for _, files := range packages {
		out = append(out, packageForwarders(fset, files)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos.String() < out[j].pos.String() })
	return out, nil
}

func packageForwarders(fset *token.FileSet, files []*ast.File) []forwarder {
	uses := map[string]int{}
	var candidates []*ast.FuncDecl
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if !ast.IsExported(n.Name.Name) && forwardsParams(n) {
					candidates = append(candidates, n)
				}
			case *ast.Ident:
				uses[n.Name]++
			}
			return true
		})
	}
	var out []forwarder
	for _, fn := range candidates {
		if uses[fn.Name.Name]-1 == 1 {
			out = append(out, forwarder{pos: fset.Position(fn.Pos()), name: fn.Name.Name})
		}
	}
	return out
}

func forwardsParams(fn *ast.FuncDecl) bool {
	if fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	var call *ast.CallExpr
	switch stmt := fn.Body.List[0].(type) {
	case *ast.ReturnStmt:
		if len(stmt.Results) == 1 {
			call, _ = stmt.Results[0].(*ast.CallExpr)
		}
	case *ast.ExprStmt:
		call, _ = stmt.X.(*ast.CallExpr)
	}
	if call == nil {
		return false
	}
	var params []string
	for _, field := range fn.Type.Params.List {
		for _, name := range field.Names {
			params = append(params, name.Name)
		}
	}
	if len(params) == 0 || len(params) != len(call.Args) {
		return false
	}
	for i, arg := range call.Args {
		id, ok := arg.(*ast.Ident)
		if !ok || id.Name != params[i] {
			return false
		}
	}
	return true
}
