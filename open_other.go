//go:build !unix

package main

import "os"

func openImageFile(root *os.Root, path string) (*os.File, error) {
	return root.Open(path)
}
