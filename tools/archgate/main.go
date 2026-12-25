package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	var rootDir string
	flag.StringVar(&rootDir, "root", ".", "workspace root directory containing go.mod")
	flag.Parse()

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		fatalConfig("resolve root %q: %v", rootDir, err)
	}
	modPath, err := readModulePath(filepath.Join(absRoot, "go.mod"))
	if err != nil {
		fatalConfig("%v", err)
	}
	violations, err := checkWorkspace(absRoot, modPath)
	if err != nil {
		fatalConfig("%v", err)
	}
	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Fprintf(os.Stderr, "archgate: FAILED with %d violation(s)\n", len(violations))
		os.Exit(1)
	}
	fmt.Println("archgate: PASS (AG-01..AG-04, AG-06)")
}

func fatalConfig(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "archgate: "+format+"\n", args...)
	os.Exit(2)
}

func readModulePath(goModPath string) (string, error) {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", goModPath, err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		t, _, _ := strings.Cut(line, "//")
		if after, ok := strings.CutPrefix(strings.TrimSpace(t), "module "); ok {
			if mod := strings.Trim(strings.TrimSpace(after), `"`); mod != "" {
				return mod, nil
			}
		}
	}
	return "", fmt.Errorf("no module directive found in %s", goModPath)
}
