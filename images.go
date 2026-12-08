package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const chunkBytes = 384 * 1024

type imageStore struct {
	roots []*os.Root
	dsh   *os.Root
}

type imageInfo struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	Revision string `json:"revision"`
}

func newImageStore(defaults, allowed []string, dshPath string) (*imageStore, error) {
	store := &imageStore{}
	for _, path := range defaults {
		if filepath.IsAbs(path) {
			_ = store.addRoot(path)
		}
	}
	for _, path := range allowed {
		if err := store.addRoot(path); err != nil {
			store.close()
			return nil, fmt.Errorf("allow-root: %w", err)
		}
	}
	if dshPath != "" {
		root, err := openRoot(dshPath)
		if err != nil {
			store.close()
			return nil, fmt.Errorf("dsh-attachments: %w", err)
		}
		store.dsh = root
	}
	return store, nil
}

func openRoot(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("expected absolute directory: %q", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(resolved)
}

func (s *imageStore) addRoot(path string) error {
	root, err := openRoot(path)
	if err != nil {
		return err
	}
	for _, existing := range s.roots {
		if existing.Name() == root.Name() {
			return root.Close()
		}
	}
	s.roots = append(s.roots, root)
	return nil
}

func (s *imageStore) close() {
	for _, root := range s.roots {
		root.Close()
	}
	if s.dsh != nil {
		s.dsh.Close()
	}
}

func attachmentObjectPath(hash string) (string, bool) {
	if len(hash) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", false
	}
	hash = strings.ToLower(hash)
	return filepath.Join(hash[:2], hash), true
}

func (s *imageStore) resolve(source string) (*os.Root, string, string, string) {
	if source == "" {
		return nil, "", "", "missing"
	}
	if hash, ok := strings.CutPrefix(source, "sha256:"); ok {
		path, valid := attachmentObjectPath(hash)
		if !valid {
			return nil, "", "", "invalid-attachment"
		}
		if s.dsh == nil {
			return nil, "", "", "attachment-storage-unconfigured"
		}
		return s.dsh, path, "attachment", "ready"
	}
	if !filepath.IsAbs(source) {
		return nil, "", "", "invalid-path"
	}
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, "", "", "unreadable"
	}
	for _, root := range s.roots {
		path, err := filepath.Rel(root.Name(), resolved)
		if err == nil && filepath.IsLocal(path) {
			return root, path, filepath.Base(source), "ready"
		}
	}
	if s.dsh != nil {
		relative, err := filepath.Rel(s.dsh.Name(), resolved)
		expected, valid := attachmentObjectPath(filepath.Base(relative))
		if err == nil && valid && relative == expected {
			return s.dsh, relative, "attachment", "ready"
		}
	}
	return nil, "", "", "outside-local-roots"
}

func mimeType(header []byte) string {
	switch {
	case bytes.HasPrefix(header, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(header, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(header, []byte("GIF87a")), bytes.HasPrefix(header, []byte("GIF89a")):
		return "image/gif"
	case len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP":
		return "image/webp"
	default:
		return ""
	}
}

func fileRevision(stat os.FileInfo) string {
	return strconv.FormatInt(stat.Size(), 10) + ":" + strconv.FormatInt(stat.ModTime().UnixNano(), 10)
}

func (s *imageStore) open(source string) (*os.File, imageInfo, string) {
	root, path, name, status := s.resolve(source)
	if status != "ready" {
		return nil, imageInfo{}, status
	}
	before, err := root.Lstat(path)
	if err != nil {
		return nil, imageInfo{}, "unreadable"
	}
	if !before.Mode().IsRegular() {
		return nil, imageInfo{}, "unsupported-file"
	}
	file, err := openImageFile(root, path)
	if err != nil {
		return nil, imageInfo{}, "unreadable"
	}
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || !os.SameFile(before, stat) {
		file.Close()
		return nil, imageInfo{}, "file-changed"
	}
	header := make([]byte, 12)
	n, err := file.ReadAt(header, 0)
	if err != nil && err != io.EOF {
		file.Close()
		return nil, imageInfo{}, "unreadable"
	}
	kind := mimeType(header[:n])
	if kind == "" {
		file.Close()
		return nil, imageInfo{}, "unsupported-image-type"
	}
	return file, imageInfo{Name: name, Type: kind, Size: stat.Size(), Revision: fileRevision(stat)}, "ready"
}

func (s *imageStore) inspect(source string) string {
	f, _, status := s.open(source)
	if f != nil {
		f.Close()
	}
	return status
}

type imageChunk struct {
	Status     string     `json:"status"`
	Image      *imageInfo `json:"image,omitempty"`
	NextOffset int64      `json:"nextOffset,omitempty"`
	Bytes      []byte     `json:"bytes,omitempty"`
}

func (s *imageStore) readChunk(source string, offset *int64, revision *string) imageChunk {
	file, image, status := s.open(source)
	if status != "ready" {
		return imageChunk{Status: status}
	}
	defer file.Close()

	if offset == nil || *offset < 0 || *offset >= image.Size {
		return imageChunk{Status: "invalid-offset"}
	}
	if revision != nil && *revision != image.Revision {
		return imageChunk{Status: "file-changed"}
	}
	data := make([]byte, min(chunkBytes, image.Size-*offset))
	if _, err := file.ReadAt(data, *offset); err != nil {
		return imageChunk{Status: "file-changed"}
	}
	after, err := file.Stat()
	if err != nil || fileRevision(after) != image.Revision {
		return imageChunk{Status: "file-changed"}
	}
	return imageChunk{Status: "ready", Image: &image, NextOffset: *offset + int64(len(data)), Bytes: data}
}
