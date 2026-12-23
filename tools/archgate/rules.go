package main

import (
	"bytes"
	"cmp"
	"fmt"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

const maxGoFileLines = 700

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

type AllowConfig struct {
	MagicConstantFiles []string `toml:"magic_constant_files"`
}

type pkgClass struct {
	layer string
	name  string
	rel   string
}

var (
	bannedFileSuffixes   = []string{"_helpers.go", "_utils.go", "_common.go", "_misc.go", "_old.go", "_bak.go", "_shim.go", "_compat.go"}
	bannedExactFileNames = toSet("util.go", "utils.go", "common.go", "helper.go", "helpers.go", "misc.go", "legacy.go", "compat.go", "shim.go")
	bannedPkgOrDirNames  = toSet("util", "utils", "common", "legacy", "compat", "shim", "helpers", "misc")
	netListenSymbols     = toSet("Listen", "ListenConfig", "ListenTCP", "ListenUnix", "ListenPacket", "ListenUDP", "ListenIP")
	productionLayers     = toSet("contract", "config", "platform", "vision", "c3", "ariadne", "domain", "catalog", "host", "cli", "cmd", "banned")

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

func checkWorkspace(rootDir, modPath string, allow AllowConfig) ([]Violation, error) {
	violations, err := checkFilesystemRules(rootDir)
	if err != nil {
		return nil, err
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode:  packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo,
		Dir:   rootDir,
		Tests: false,
	}, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	magicAllowSet := make(map[string]bool, len(allow.MagicConstantFiles))
	for _, p := range allow.MagicConstantFiles {
		magicAllowSet[filepath.ToSlash(strings.TrimSpace(p))] = true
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
		violations = append(violations, checkSyntaxRules(rootDir, modPath, pkg, fromClass, magicAllowSet)...)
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

func checkFilesystemRules(rootDir string) ([]Violation, error) {
	var violations []Violation
	for _, top := range []string{"cmd", "internal", "tools", "tests"} {
		targetDir := filepath.Join(rootDir, top)
		if _, err := os.Stat(targetDir); err != nil {
			continue
		}
		isProd := top == "internal" || top == "cmd"
		err := filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, relErr := filepath.Rel(rootDir, path)
			if relErr != nil {
				rel = path
			}
			relSlash := filepath.ToSlash(rel)
			nameLower := strings.ToLower(d.Name())
			if d.IsDir() {
				if isProd && bannedPkgOrDirNames[nameLower] {
					violations = append(violations, Violation{
						Rule:    "AG-07",
						File:    relSlash,
						Message: fmt.Sprintf("forbidden package directory name %q", d.Name()),
					})
				}
				return nil
			}
			if !strings.HasSuffix(nameLower, ".go") {
				return nil
			}
			if raw, rErr := os.ReadFile(path); rErr == nil {
				lines := bytes.Count(raw, []byte{'\n'})
				if len(raw) > 0 && raw[len(raw)-1] != '\n' {
					lines++
				}
				if lines > maxGoFileLines {
					violations = append(violations, Violation{
						Rule:    "AG-07",
						File:    relSlash,
						Line:    lines,
						Col:     1,
						Message: fmt.Sprintf("Go file exceeds hard %d-line limit (%d lines)", maxGoFileLines, lines),
					})
				}
			}
			if isProd && !strings.HasSuffix(nameLower, "_test.go") {
				if bannedExactFileNames[nameLower] {
					violations = append(violations, Violation{
						Rule:    "AG-07",
						File:    relSlash,
						Line:    1,
						Col:     1,
						Message: fmt.Sprintf("forbidden generic filename %q", d.Name()),
					})
				}
				for _, suf := range bannedFileSuffixes {
					if strings.HasSuffix(nameLower, suf) {
						violations = append(violations, Violation{
							Rule:    "AG-07",
							File:    relSlash,
							Line:    1,
							Col:     1,
							Message: fmt.Sprintf("forbidden filename suffix %q on %q", suf, d.Name()),
						})
						break
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return violations, nil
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
			if bannedPkgOrDirNames[strings.ToLower(parts[1])] {
				return pkgClass{layer: "banned", name: parts[1], rel: rel}, true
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
	case to.layer == "banned":
		return false, fmt.Sprintf("%s imports forbidden package %s", from.rel, to.rel)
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

		if from.layer != "cmd" && targetPkg == "net" && netListenSymbols[symName] && obj.Parent() == obj.Pkg().Scope() {
			violations = append(violations, posViolation(rootDir, pkg.Fset, ident.Pos(), "AG-05",
				fmt.Sprintf("net.%s is forbidden inside internal/ production package %s", symName, from.rel)))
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
