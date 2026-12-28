//go:build unix

package main

import (
	"os"
	"syscall"
)

// replace goes on with another program in the same process, so it stays the first one in the container.
func replace(path string) error { return syscall.Exec(path, os.Args, os.Environ()) }
