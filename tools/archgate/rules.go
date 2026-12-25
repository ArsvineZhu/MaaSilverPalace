package main

import (
	"cmp"
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

type Violation struct {
	Rule, File, Message string
	Line, Col           int
}

func (v Violation) String() string {
	if v.Line > 0 {
		return fmt.Sprintf("[%s] %s:%d:%d: %s", v.Rule, v.File, v.Line, v.Col, v.Message)
	}
	if v.File != "" {
		return fmt.Sprintf("[%s] %s: %s", v.Rule, v.File, v.Message)
	}
	return fmt.Sprintf("[%s] %s", v.Rule, v.Message)
}

type pkgClass struct {
	layer string
	name  string
	rel   string
}

var (
	productionLayers = toSet("contract", "config", "platform", "vision", "c3", "ariadne", "domain", "catalog", "host", "cli", "cmd")

	layerImports = map[string][]string{
		"contract": {"contract"},
		"config":   {"contract", "config"},
		"platform": {"contract", "config", "platform"},
		"vision":   {"contract", "config", "platform", "vision"},
		"c3":       {"contract", "config", "platform", "vision", "c3"},
		"ariadne":  {"contract", "config", "platform", "vision", "c3", "ariadne"},
		"domain":   {"contract", "config", "platform", "vision", "c3", "ariadne", "domain"},
		"catalog":  {"contract", "config", "catalog"},
		"host":     {"contract", "config", "platform", "vision", "c3", "ariadne", "domain", "catalog", "host"},
		"cli":      {"contract", "config", "platform", "vision", "c3", "ariadne", "domain", "catalog", "host", "cli"},
		"cmd":      {"contract", "config", "platform", "catalog", "host", "cli", "cmd"},
	}
)

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func checkWorkspace(rootDir, modPath string) ([]Violation, error) {
	var violations []Violation
	pkgs, err := packages.Load(&packages.Config{
		Mode:  packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo,
		Dir:   rootDir,
		Tests: false,
	}, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	for _, pkg := range pkgs {
		for _, pkgErr := range pkg.Errors {
			return nil, fmt.Errorf("package %s compile error: %w", pkg.PkgPath, pkgErr)
		}
		if !strings.HasPrefix(pkg.PkgPath, modPath+"/") && pkg.PkgPath != modPath {
			continue
		}
		fromClass, ok := classifyPackage(pkg.PkgPath, modPath)
		if !ok {
			violations = append(violations, Violation{
				Rule:    "AG-01",
				File:    relPackageFile(rootDir, pkg),
				Message: fmt.Sprintf("package %q is outside allowed 5-layer architectural layout", pkg.PkgPath),
			})
			continue
		}
		violations = append(violations, checkTypeInfoRules(rootDir, pkg, fromClass)...)
		violations = append(violations, checkSyntaxRules(rootDir, modPath, pkg, fromClass)...)
	}
	slices.SortFunc(violations, func(a, b Violation) int {
		return cmp.Or(
			strings.Compare(a.Rule, b.Rule),
			strings.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Col, b.Col),
			strings.Compare(a.Message, b.Message),
		)
	})
	return slices.Compact(violations), nil
}

func classifyPackage(pkgPath, modPath string) (pkgClass, bool) {
	if pkgPath == modPath {
		return pkgClass{layer: "root"}, false
	}
	rel := strings.TrimPrefix(pkgPath, modPath+"/")
	parts := strings.Split(rel, "/")
	switch parts[0] {
	case "tests":
		return pkgClass{layer: "tests", rel: rel}, true
	case "tools":
		name := ""
		if len(parts) >= 2 {
			name = parts[1]
		}
		return pkgClass{layer: "tools", name: name, rel: rel}, true
	case "cmd":
		if len(parts) >= 2 {
			return pkgClass{layer: "cmd", name: parts[1], rel: rel}, true
		}
	case "internal":
		if len(parts) >= 2 {
			if slices.Contains([]string{"contract", "config", "platform", "vision", "c3", "ariadne", "catalog", "host", "cli"}, parts[1]) {
				return pkgClass{layer: parts[1], rel: rel}, true
			}
			if parts[1] == "domain" && len(parts) >= 3 {
				return pkgClass{layer: "domain", name: parts[2], rel: rel}, true
			}
		}
	}
	return pkgClass{}, false
}

func isImportAllowed(from, to pkgClass) (bool, string) {
	switch {
	case from.layer == "tests":
		return true, ""
	case to.layer == "tests":
		return false, fmt.Sprintf("%s may not import test package %s", from.rel, to.rel)
	case from.layer == "tools":
		if (to.layer == "tools" && to.name == from.name) || slices.Contains([]string{"contract", "config", "catalog"}, to.layer) {
			return true, ""
		}
		return false, fmt.Sprintf("tool %s may not import %s", from.rel, to.rel)
	case to.layer == "tools":
		return false, fmt.Sprintf("production package %s may not import tool package %s", from.rel, to.rel)
	case (from.layer == "domain" || from.layer == "cmd") && to.layer == from.layer:
		if to.name == from.name {
			return true, ""
		}
		return false, fmt.Sprintf("sibling-%s import forbidden: %s -> %s", from.layer, from.rel, to.rel)
	case slices.Contains(layerImports[from.layer], to.layer):
		return true, ""
	default:
		return false, fmt.Sprintf("5-layer DAG violation: %s (%s) may not import %s (%s)", from.rel, from.layer, to.rel, to.layer)
	}
}

func checkTypeInfoRules(rootDir string, pkg *packages.Package, from pkgClass) []Violation {
	if !productionLayers[from.layer] || pkg.TypesInfo == nil {
		return nil
	}
	var violations []Violation
	isInternalNonCLI := from.layer != "cmd" && from.layer != "cli"
	for ident, obj := range pkg.TypesInfo.Uses {
		if obj == nil || obj.Pkg() == nil {
			continue
		}
		relFile := relNodeFile(rootDir, pkg.Fset, ident.Pos())
		if strings.HasSuffix(relFile, "_test.go") {
			continue
		}
		targetPkg := obj.Pkg().Path()
		symName := obj.Name()

		if strings.HasPrefix(targetPkg, "github.com/MaaXYZ/maa-framework-go") {
			if from.layer != "host" && (symName == "Init" || symName == "Release" || strings.HasPrefix(symName, "AgentServer")) {
				violations = append(violations, posViolation(rootDir, pkg.Fset, ident.Pos(), "AG-03",
					fmt.Sprintf("maa.%s is confined to internal/host (found in %s)", symName, from.rel)))
			}
			if fn, isFn := obj.(*types.Func); isFn && (symName == "GetController" || symName == "GetResource") {
				if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil && strings.Contains(sig.Recv().Type().String(), "maa.Tasker") {
					if relFile != "internal/platform/session.go" {
						violations = append(violations, posViolation(rootDir, pkg.Fset, ident.Pos(), "AG-03",
							fmt.Sprintf("Tasker.%s() must only be called once inside internal/platform/session.go to prevent borrowed-handle UAF", symName)))
					}
				}
			}
		}

		if isInternalNonCLI {
			if targetPkg == "fmt" && (symName == "Print" || symName == "Printf" || symName == "Println") {
				violations = append(violations, posViolation(rootDir, pkg.Fset, ident.Pos(), "AG-06",
					fmt.Sprintf("fmt.%s is forbidden in %s; route telemetry through platform.DiagStream", symName, from.rel)))
			}
			if targetPkg == "log" && obj.Parent() == obj.Pkg().Scope() {
				violations = append(violations, posViolation(rootDir, pkg.Fset, ident.Pos(), "AG-06",
					fmt.Sprintf("log.%s is forbidden in %s; route telemetry through platform.DiagStream", symName, from.rel)))
			}
		}
	}
	return violations
}

func posViolation(rootDir string, fset *token.FileSet, pos token.Pos, rule, msg string) Violation {
	p := fset.Position(pos)
	rel, err := filepath.Rel(rootDir, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	return Violation{Rule: rule, File: filepath.ToSlash(rel), Line: p.Line, Col: p.Column, Message: msg}
}

func relNodeFile(rootDir string, fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	if p.Filename == "" {
		return ""
	}
	rel, err := filepath.Rel(rootDir, p.Filename)
	if err != nil {
		return filepath.ToSlash(p.Filename)
	}
	return filepath.ToSlash(rel)
}

func relPackageFile(rootDir string, pkg *packages.Package) string {
	if len(pkg.GoFiles) == 0 {
		return pkg.PkgPath
	}
	rel, err := filepath.Rel(rootDir, pkg.GoFiles[0])
	if err != nil {
		return filepath.ToSlash(pkg.GoFiles[0])
	}
	return filepath.ToSlash(rel)
}
