package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

var (
	exemptNumericValues = toSet("-1", "0", "1", "2", "100", "0.0", "0.5", "1.0", "2.0", "100.0")
	strconvArgRules     = map[string][2]int{
		"ParseInt":    {1, 2},
		"ParseUint":   {1, 2},
		"ParseFloat":  {-1, 1},
		"FormatInt":   {1, -1},
		"FormatUint":  {1, -1},
		"FormatFloat": {-1, 3},
	}
)

func checkSyntaxRules(rootDir, modPath string, pkg *packages.Package, from pkgClass, magicAllowSet map[string]bool) []Violation {
	var violations []Violation
	isProd := productionLayers[from.layer]
	allowSysCap := from.layer == "platform" || (from.layer == "cmd" && from.name == "launcher") || from.layer == "tools"
	allowGoroutines := from.layer == "platform" || from.layer == "host" || (from.layer == "cmd" && from.name == "launcher") || from.layer == "tools"
	checkMagic := from.layer == "ariadne" || from.layer == "domain"

	for _, file := range pkg.Syntax {
		relFile := relNodeFile(rootDir, pkg.Fset, file.Pos())
		if strings.HasSuffix(relFile, "_test.go") {
			continue
		}
		violations = append(violations, checkFileImports(rootDir, modPath, pkg, from, allowSysCap, file)...)
		if isProd {
			if pkgName := file.Name.Name; bannedPkgOrDirNames[strings.ToLower(pkgName)] {
				violations = append(violations, posViolation(rootDir, pkg.Fset, file.Name.Pos(), "AG-07",
					fmt.Sprintf("forbidden package name %q", pkgName)))
			}
		}
		if !isProd && !checkMagic {
			continue
		}
		fileMagicAllowed := magicAllowSet[relFile]
		visitedLits := map[*ast.BasicLit]bool{}
		var stack []ast.Node
		var walk func(n ast.Node)
		walk = func(n ast.Node) {
			if n == nil {
				return
			}
			stack = append(stack, n)
			defer func() { stack = stack[:len(stack)-1] }()

			if isProd && !allowGoroutines {
				if goStmt, ok := n.(*ast.GoStmt); ok {
					violations = append(violations, posViolation(rootDir, pkg.Fset, goStmt.Go, "AG-04",
						fmt.Sprintf("goroutine spawn ('go ...') is forbidden in %s", from.rel)))
				}
			}
			if checkMagic && !fileMagicAllowed {
				if magicV, handled := checkMagicLiteralNode(rootDir, pkg, n, stack[:len(stack)-1], visitedLits); handled {
					violations = append(violations, magicV...)
					return
				}
			}
			ast.Inspect(n, func(child ast.Node) bool {
				if child != n {
					walk(child)
					return false
				}
				return true
			})
		}
		walk(file)
	}
	return violations
}

func checkFileImports(rootDir, modPath string, pkg *packages.Package, from pkgClass, allowSysCap bool, file *ast.File) []Violation {
	if from.layer == "banned" {
		return nil
	}
	var violations []Violation
	for _, imp := range file.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		// AG-02: System capability confinement.
		if !allowSysCap && (impPath == "syscall" || impPath == "unsafe" || impPath == "os/exec" || strings.HasPrefix(impPath, "golang.org/x/sys")) {
			violations = append(violations, posViolation(rootDir, pkg.Fset, imp.Pos(), "AG-02",
				fmt.Sprintf("import %q is confined to internal/platform, cmd/launcher, and tools/ (found in %s)", impPath, from.rel)))
			continue
		}
		if impPath != modPath && !strings.HasPrefix(impPath, modPath+"/") {
			continue
		}
		if toClass, ok := classifyPackage(impPath, modPath); !ok {
			violations = append(violations, posViolation(rootDir, pkg.Fset, imp.Pos(), "AG-01",
				fmt.Sprintf("import of unrecognized internal package %q", impPath)))
		} else if allowed, reason := isImportAllowed(from, toClass); !allowed {
			violations = append(violations, posViolation(rootDir, pkg.Fset, imp.Pos(), "AG-01", reason))
		}
	}
	return violations
}

func checkMagicLiteralNode(rootDir string, pkg *packages.Package, n ast.Node, ancestors []ast.Node, visitedLits map[*ast.BasicLit]bool) ([]Violation, bool) {
	if un, ok := n.(*ast.UnaryExpr); ok && (un.Op == token.SUB || un.Op == token.ADD) {
		if lit, isLit := un.X.(*ast.BasicLit); isLit && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
			visitedLits[lit] = true
			sign := ""
			if un.Op == token.SUB {
				sign = "-"
			}
			if !isMagicExempt(pkg.TypesInfo, un, sign+lit.Value, lit.Value, ancestors) {
				return []Violation{posViolation(rootDir, pkg.Fset, un.Pos(), "AG-08",
					fmt.Sprintf("unregistered magic numeric literal %s%s (move threshold to config/registry.toml or data/*.json)", sign, lit.Value))}, true
			}
			return nil, true
		}
	}
	if lit, ok := n.(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
		if !visitedLits[lit] && !isMagicExempt(pkg.TypesInfo, lit, lit.Value, lit.Value, ancestors) {
			return []Violation{posViolation(rootDir, pkg.Fset, lit.Pos(), "AG-08",
				fmt.Sprintf("unregistered magic numeric literal %s (move threshold to config/registry.toml or data/*.json)", lit.Value))}, true
		}
		return nil, true
	}
	return nil, false
}

func isMagicExempt(info *types.Info, node ast.Expr, signedRaw, unsignedRaw string, ancestors []ast.Node) bool {
	if exemptNumericValues[signedRaw] || exemptNumericValues[unsignedRaw] {
		return true
	}
	lower := strings.ToLower(unsignedRaw)
	if strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") || strings.HasPrefix(lower, "0o") {
		return true
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		switch anc := ancestors[i].(type) {
		case *ast.IndexExpr:
			if anc.Index == node {
				return true
			}
		case *ast.SliceExpr:
			if anc.Low == node || anc.High == node || anc.Max == node {
				return true
			}
		case *ast.ArrayType:
			if anc.Len == node {
				return true
			}
		case *ast.BinaryExpr:
			if anc.Op == token.SHL || anc.Op == token.SHR {
				return true
			}
		case *ast.CallExpr:
			if isExemptCallArg(info, anc, node) {
				return true
			}
		}
	}
	return false
}

func isExemptCallArg(info *types.Info, call *ast.CallExpr, arg ast.Expr) bool {
	argIdx := slices.Index(call.Args, arg)
	if argIdx < 0 {
		return false
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && (id.Name == "make" || id.Name == "max" || id.Name == "min") {
		return true
	}
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && info != nil {
		if fn, isFn := info.Uses[sel.Sel].(*types.Func); isFn && fn.Pkg() != nil && fn.Pkg().Path() == "strconv" {
			if pair, has := strconvArgRules[fn.Name()]; has && (argIdx == pair[0] || argIdx == pair[1]) {
				return true
			}
		}
	}
	return false
}
