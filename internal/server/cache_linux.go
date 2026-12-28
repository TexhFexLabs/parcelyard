package server

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropCache makes the next read come from the disk and not from memory.
func dropCache(f *os.File) { unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED) }
