//go:build unix

package main

import (
	"os"
	"syscall"
)

func openImageFile(root *os.Root, path string) (*os.File, error) {
	// A renamed FIFO must not block the MCP connection between Lstat and Open.
	return root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
