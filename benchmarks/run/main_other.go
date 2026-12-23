//go:build !darwin

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "benchmarks/run requires macOS with a real display and GPU (Metal + proc_pid_rusage)")
	os.Exit(1)
}
