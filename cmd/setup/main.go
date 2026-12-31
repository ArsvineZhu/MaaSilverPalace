package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/setup"
)

func main() {
	var dir string
	var noMirror, noLaunch bool
	flag.StringVar(&dir, "app-dir", "", "安装目录，默认使用安装器所在目录")
	flag.BoolVar(&noMirror, "no-mirror", false, "直接从 GitHub 下载")
	flag.BoolVar(&noLaunch, "no-launch", false, "安装完成后不启动主程序")
	flag.Parse()
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		dir = filepath.Dir(exe)
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	manifest, err := setup.LoadManifest()
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取安装清单失败：", err)
		if !noLaunch {
			setup.WaitBeforeClose()
		}
		os.Exit(1)
	}
	ui := setup.NewUI(os.Stdout)
	if err := setup.Install(root, manifest, noMirror, ui); err != nil {
		fmt.Fprintln(os.Stderr, "安装失败：", err)
		if !noLaunch {
			setup.WaitBeforeClose()
		}
		os.Exit(1)
	}
	if noLaunch {
		return
	}
	cmd := exec.Command(filepath.Join(root, "MaaSilverPalace.exe"))
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败：", err)
		os.Exit(1)
	}
	_ = cmd.Process.Release()
}
