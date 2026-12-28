//go:build !linux

package server

import "os"

func dropCache(*os.File) {}
