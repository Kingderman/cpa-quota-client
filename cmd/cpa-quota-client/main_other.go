//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "该桌面伴侣需要 Windows。")
	os.Exit(1)
}
