// Command devtool 提供跨平台的清理辅助命令，避免 Makefile 依赖 rm -rf 等 POSIX 工具。
//
//	go run ./cmd/devtool clean
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "clean" {
		usage()
		os.Exit(2)
	}
	if err := cleanDirs("bin", "dist", ".tmp"); err != nil {
		fmt.Fprintln(os.Stderr, "devtool:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: devtool clean")
	fmt.Fprintln(os.Stderr, "  clean  删除 bin/ dist/ .tmp/")
}

func cleanDirs(dirs ...string) error {
	for _, dir := range dirs {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	fmt.Printf("devtool: 已清理 %v\n", dirs)
	return nil
}
