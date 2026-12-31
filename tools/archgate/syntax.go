package main

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func checkSyntaxRules(rootDir, modPath string, pkg *packages.Package, from pkgClass) []Violation {
	var violations []Violation
	isProd := productionLayers[from.layer]
	allowSysCap := from.layer == "platform" || from.layer == "setup" || (from.layer == "cmd" && from.name == "setup") || from.layer == "tools"
	allowGoroutines := from.layer == "platform" || from.layer == "host" || from.layer == "setup" || (from.layer == "cmd" && from.name == "setup") || from.layer == "tools"

	for _, file := range pkg.Syntax {
		relFile := relNodeFile(rootDir, pkg.Fset, file.Pos())
		if strings.HasSuffix(relFile, "_test.go") {
			continue
		}
		violations = append(violations, checkFileImports(rootDir, modPath, pkg, from, allowSysCap, file)...)
		if !isProd || allowGoroutines {
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if goStmt, ok := n.(*ast.GoStmt); ok {
				violations = append(violations, posViolation(rootDir, pkg.Fset, goStmt.Go, "AG-04",
					fmt.Sprintf("goroutine spawn ('go ...') is forbidden in %s", from.rel)))
			}
			return true
		})
	}
	return violations
}

func checkFileImports(rootDir, modPath string, pkg *packages.Package, from pkgClass, allowSysCap bool, file *ast.File) []Violation {
	var violations []Violation
	for _, imp := range file.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		// AG-02：限制系统调用能力的使用范围。
		if !allowSysCap && (impPath == "syscall" || impPath == "unsafe" || impPath == "os/exec" || strings.HasPrefix(impPath, "golang.org/x/sys")) {
			violations = append(violations, posViolation(rootDir, pkg.Fset, imp.Pos(), "AG-02",
				fmt.Sprintf("import %q is confined to internal/platform, internal/setup, cmd/setup, and tools/ (found in %s)", impPath, from.rel)))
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
