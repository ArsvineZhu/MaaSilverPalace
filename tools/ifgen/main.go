package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/catalog"
)

func main() {
	var srcPath, outPath, version string
	var releaseFlat, checkOnly bool
	flag.StringVar(&srcPath, "path", "assets/interface.json", "input interface.json path")
	flag.StringVar(&outPath, "out", "", "optional output path (defaults to --path)")
	flag.StringVar(&version, "version", "", "optional version override for release packaging")
	flag.BoolVar(&releaseFlat, "release", false, "emit flattened release-root agent/maasp relative paths")
	flag.BoolVar(&checkOnly, "check", false, "verify zero byte-for-byte drift")
	flag.Parse()

	if err := catalog.CompileOrCheck(srcPath, outPath, releaseFlat, checkOnly, version); err != nil {
		fmt.Fprintf(os.Stderr, "ifgen: %v\n", err)
		os.Exit(1)
	}
}
