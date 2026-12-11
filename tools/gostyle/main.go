package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strconv"
	"strings"
)

type violation struct {
	file    string
	line    int
	message string
}

const (
	ruleAll            = "all"
	ruleNoCodeComments = "no-code-comments"
	ruleCanonicalOrder = "canonical-decl-order"
	ruleImportGrouping = "import-grouping"
	ruleNoNakedReturns = "no-naked-returns"
	ruleNoInitFunc     = "no-init-func"
	moduleImportPrefix = "github.com/noponoponopo/nut/"
)

var validRules = map[string]bool{
	ruleAll:            true,
	ruleNoCodeComments: true,
	ruleCanonicalOrder: true,
	ruleImportGrouping: true,
	ruleNoNakedReturns: true,
	ruleNoInitFunc:     true,
}

func main() {
	rule := flag.String("rule", ruleAll, "")
	flag.Parse()

	if !validRules[*rule] {
		fmt.Fprintf(os.Stderr, "unknown rule: %s\n", *rule)
		os.Exit(2)
	}

	files := flag.Args()
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "no files provided")
		os.Exit(2)
	}

	violations, err := checkFiles(files, *rule)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	for _, v := range violations {
		fmt.Printf("%s:%d:%s\n", v.file, v.line, v.message)
	}
	if len(violations) > 0 {
		os.Exit(1)
	}
}

func checkFiles(files []string, rule string) ([]violation, error) {
	var all []violation
	for _, path := range files {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		vs, err := checkFile(path, rule)
		if err != nil {
			return nil, err
		}
		all = append(all, vs...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].file != all[j].file {
			return all[i].file < all[j].file
		}
		if all[i].line != all[j].line {
			return all[i].line < all[j].line
		}
		return all[i].message < all[j].message
	})
	return all, nil
}

func checkFile(path string, rule string) ([]violation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return checkAST(fset, path, file, rule), nil
}

func checkAST(fset *token.FileSet, path string, file *ast.File, rule string) []violation {
	var vs []violation
	if rule == ruleAll || rule == ruleNoCodeComments {
		vs = append(vs, checkNoCodeComments(fset, path, file)...)
	}
	if rule == ruleAll || rule == ruleCanonicalOrder {
		vs = append(vs, checkCanonicalDeclOrder(fset, path, file)...)
	}
	if rule == ruleAll || rule == ruleImportGrouping {
		vs = append(vs, checkImportGrouping(fset, path, file)...)
	}
	if rule == ruleAll || rule == ruleNoNakedReturns {
		vs = append(vs, checkNoNakedReturns(fset, path, file)...)
	}
	if rule == ruleAll || rule == ruleNoInitFunc {
		vs = append(vs, checkNoInitFunc(fset, path, file)...)
	}
	return vs
}

func checkNoCodeComments(fset *token.FileSet, path string, file *ast.File) []violation {
	var vs []violation
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:build ") {
				continue
			}
			vs = append(vs, violation{
				file:    path,
				line:    fset.Position(c.Pos()).Line,
				message: "code comment is forbidden; document intent in nut specs and tests",
			})
		}
	}
	return vs
}

func checkCanonicalDeclOrder(fset *token.FileSet, path string, file *ast.File) []violation {
	var vs []violation
	maxRank := -1
	maxLabel := ""

	for _, decl := range file.Decls {
		rank, label, name, ok := classifyDecl(decl)
		if !ok {
			continue
		}
		if rank < maxRank {
			vs = append(vs, violation{
				file:    path,
				line:    fset.Position(decl.Pos()).Line,
				message: fmt.Sprintf("declaration order violation: %s (%s) must appear before %s (expected: type -> const -> var -> exported -> unexported)", label, name, maxLabel),
			})
		} else if rank > maxRank {
			maxRank = rank
			maxLabel = label
		}
	}
	return vs
}

func classifyDecl(decl ast.Decl) (int, string, string, bool) {
	switch d := decl.(type) {
	case *ast.GenDecl:
		switch d.Tok {
		case token.TYPE:
			return 0, "type", firstGenDeclName(d), true
		case token.CONST:
			return 1, "const", firstGenDeclName(d), true
		case token.VAR:
			return 2, "var", firstGenDeclName(d), true
		default:
			return 0, "", "", false
		}
	case *ast.FuncDecl:
		if d.Name.IsExported() || (d.Recv == nil && d.Name.Name == "main") {
			return 3, "exported func/method", d.Name.Name, true
		}
		return 4, "unexported func/method", d.Name.Name, true
	default:
		return 0, "", "", false
	}
}

func firstGenDeclName(d *ast.GenDecl) string {
	for _, s := range d.Specs {
		switch spec := s.(type) {
		case *ast.TypeSpec:
			return spec.Name.Name
		case *ast.ValueSpec:
			if len(spec.Names) > 0 {
				return spec.Names[0].Name
			}
		}
	}
	return d.Tok.String()
}

func checkImportGrouping(fset *token.FileSet, path string, file *ast.File) []violation {
	var vs []violation
	var importDecls []*ast.GenDecl
	for _, decl := range file.Decls {
		if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
			importDecls = append(importDecls, gd)
		}
	}
	if len(importDecls) == 0 {
		return nil
	}
	if len(importDecls) > 1 {
		vs = append(vs, violation{
			file:    path,
			line:    fset.Position(importDecls[1].Pos()).Line,
			message: "multiple import blocks are forbidden; combine into a single import block",
		})
	}

	gd := importDecls[0]
	prevGroup := -1
	prevPath := ""
	prevLine := 0

	for _, s := range gd.Specs {
		is, ok := s.(*ast.ImportSpec)
		if !ok {
			continue
		}
		line := fset.Position(is.Pos()).Line
		if is.Name != nil && is.Name.Name == "." {
			vs = append(vs, violation{
				file:    path,
				line:    line,
				message: "dot import is forbidden",
			})
		}
		impPath, err := strconv.Unquote(is.Path.Value)
		if err != nil {
			continue
		}
		group := classifyImportGroup(impPath)
		if prevGroup != -1 {
			if group < prevGroup {
				vs = append(vs, violation{
					file:    path,
					line:    line,
					message: fmt.Sprintf("import %q must appear before internal imports", impPath),
				})
			} else if group == prevGroup {
				if line > prevLine+1 {
					vs = append(vs, violation{
						file:    path,
						line:    line,
						message: fmt.Sprintf("unexpected blank line inside import group before %q", impPath),
					})
				}
				if impPath < prevPath {
					vs = append(vs, violation{
						file:    path,
						line:    line,
						message: fmt.Sprintf("imports must be sorted alphabetically (%q before %q)", impPath, prevPath),
					})
				}
			} else if line <= prevLine+1 {
				vs = append(vs, violation{
					file:    path,
					line:    line,
					message: fmt.Sprintf("missing blank line separating stdlib and internal import %q", impPath),
				})
			}
		}
		prevGroup = group
		prevPath = impPath
		prevLine = line
	}
	return vs
}

func classifyImportGroup(impPath string) int {
	if strings.HasPrefix(impPath, moduleImportPrefix) {
		return 1
	}
	firstSeg := impPath
	if idx := strings.IndexByte(impPath, '/'); idx >= 0 {
		firstSeg = impPath[:idx]
	}
	if strings.Contains(firstSeg, ".") {
		return 1
	}
	return 0
}

func checkNoNakedReturns(fset *token.FileSet, path string, file *ast.File) []violation {
	var vs []violation
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		vs = append(vs, checkBodyNakedReturns(fset, path, fd.Type.Results, fd.Body, fd.Name.Name)...)
	}
	return vs
}

func checkBodyNakedReturns(fset *token.FileSet, path string, results *ast.FieldList, body *ast.BlockStmt, funcName string) []violation {
	var vs []violation
	named := hasNamedResults(results)
	ast.Inspect(body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			if lit.Body != nil {
				vs = append(vs, checkBodyNakedReturns(fset, path, lit.Type.Results, lit.Body, funcName)...)
			}
			return false
		}
		if named {
			if ret, ok := n.(*ast.ReturnStmt); ok && len(ret.Results) == 0 {
				vs = append(vs, violation{
					file:    path,
					line:    fset.Position(ret.Pos()).Line,
					message: fmt.Sprintf("naked return in %s is forbidden; return explicit values", funcName),
				})
			}
		}
		return true
	})
	return vs
}

func hasNamedResults(results *ast.FieldList) bool {
	if results == nil {
		return false
	}
	for _, field := range results.List {
		if len(field.Names) > 0 {
			return true
		}
	}
	return false
}

func checkNoInitFunc(fset *token.FileSet, path string, file *ast.File) []violation {
	var vs []violation
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if ok && fd.Recv == nil && fd.Name.Name == "init" {
			vs = append(vs, violation{
				file:    path,
				line:    fset.Position(fd.Pos()).Line,
				message: "init() function is forbidden; use explicit initialization",
			})
		}
	}
	return vs
}
