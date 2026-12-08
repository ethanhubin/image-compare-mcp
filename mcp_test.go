package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixturePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&data, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func writeImage(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMCPComparison(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "图像 A.png")
	b := filepath.Join(root, "Image B.png")
	image := fixturePNG(t, 800, 600)
	writeImage(t, a, image)
	writeImage(t, b, image)

	store, err := newImageStore(nil, []string{root}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	service := server{images: store}

	var outbound bytes.Buffer
	messages := json.NewEncoder(&outbound)
	send := func(id int, method string, params any) {
		t.Helper()
		if err := messages.Encode(object{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
	}
	send(1, "initialize", object{"protocolVersion": "2025-11-25"})
	send(2, "tools/list", object{})
	send(3, "tools/call", object{"name": compareTool, "arguments": object{"image_a_path": a, "image_b_path": b}})
	send(4, "resources/read", object{"uri": viewURI})
	send(5, "tools/call", object{"name": readTool, "arguments": object{"path": a, "offset": 0}})
	send(6, "tools/call", object{"name": readTool, "arguments": object{"path": a, "offset": chunkBytes}})
	send(7, "tools/call", object{"name": compareTool, "arguments": object{"image_a_path": a}})
	send(8, "resources/read", object{"uri": "ui://image-compare/v10.html"})
	send(9, "tools/call", object{"name": compareTool, "arguments": object{"pairs": []object{
		{"image_a_path": a, "image_b_path": b},
		{"image_a_path": b, "image_b_path": filepath.Join(root, "unavailable.png")},
		{"image_a_path": a},
	}}})

	var inbound bytes.Buffer
	if err := service.serve(&outbound, &inbound); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&inbound)
	read := func(id int, result any) {
		t.Helper()
		var reply struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := decoder.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if reply.ID != id || reply.Error != nil {
			t.Fatalf("unexpected reply %d: %+v", id, reply.Error)
		}
		if err := json.Unmarshal(reply.Result, result); err != nil {
			t.Fatal(err)
		}
	}

	var initialized struct {
		ServerInfo struct{ Version string }
	}
	read(1, &initialized)
	if initialized.ServerInfo.Version != version {
		t.Fatal("wrong server version")
	}
	var catalog struct{ Tools []object }
	read(2, &catalog)
	if len(catalog.Tools) != 2 {
		t.Fatal("expected two tools")
	}
	visible := catalog.Tools[0]["_meta"].(object)["ui"].(object)["resourceUri"]
	private := catalog.Tools[1]["_meta"].(object)["ui"].(object)["visibility"].([]any)
	if visible != viewURI || len(private) != 1 || private[0] != "app" {
		t.Fatal("wrong UI metadata")
	}
	properties := catalog.Tools[0]["inputSchema"].(object)["properties"].(object)
	pairs := properties["pairs"].(object)
	if pairs["type"] != "array" {
		t.Fatal("missing batch input schema")
	}

	type compareResponse struct {
		StructuredContent struct {
			Ready   int
			Paths   map[string]*string
			Sources map[string]string
		}
	}
	var pair compareResponse
	read(3, &pair)
	if pair.StructuredContent.Ready != 2 || *pair.StructuredContent.Paths["a"] != a || *pair.StructuredContent.Paths["b"] != b {
		t.Fatalf("unexpected pair: %+v", pair)
	}
	type resourceResponse struct {
		Contents []struct {
			URI, MIMEType, Text string
		}
	}
	var resource resourceResponse
	read(4, &resource)
	if len(resource.Contents) != 1 {
		t.Fatal("missing embedded view")
	}
	view := resource.Contents[0]
	if view.URI != viewURI || view.MIMEType != viewMIME || !strings.Contains(view.Text, "addEventListener('wheel'") || strings.Contains(view.Text, "ic-canvas-tag") {
		t.Fatal("unexpected embedded view")
	}

	var received []byte
	for _, id := range []int{5, 6} {
		var payload struct{ StructuredContent imageChunk }
		read(id, &payload)
		chunk := payload.StructuredContent
		received = append(received, chunk.Bytes...)
		if chunk.Status != "ready" || chunk.NextOffset != int64(len(received)) || chunk.Image.Name != filepath.Base(a) {
			t.Fatal("invalid image chunk")
		}
	}
	if !bytes.Equal(received, image) {
		t.Fatal("chunk assembly changed the original bytes")
	}
	var missing compareResponse
	read(7, &missing)
	if missing.StructuredContent.Ready != 1 || missing.StructuredContent.Paths["b"] != nil || missing.StructuredContent.Sources["b"] != "missing" {
		t.Fatal("missing image fallback changed")
	}
	var legacy resourceResponse
	read(8, &legacy)
	if len(legacy.Contents) != 1 || legacy.Contents[0].Text != view.Text {
		t.Fatal("legacy UI resource differs")
	}
	var batch struct {
		StructuredContent struct {
			Pairs []comparison
		}
	}
	read(9, &batch)
	wantA := []string{a, b, a}
	wantB := []*string{&b, nil, nil}
	wantReady := []int{2, 1, 1}
	wantStatusB := []string{"ready", "unreadable", "missing"}
	if len(batch.StructuredContent.Pairs) != len(wantA) {
		t.Fatalf("unexpected number of pairs: %+v", batch)
	}
	for i, pair := range batch.StructuredContent.Pairs {
		if pair.Ready != wantReady[i] || pair.Paths["a"] == nil || *pair.Paths["a"] != wantA[i] || pair.Sources["b"] != wantStatusB[i] {
			t.Fatalf("unexpected pair %d: %+v", i, pair)
		}
		path := pair.Paths["b"]
		if (path == nil) != (wantB[i] == nil) || (path != nil && *path != *wantB[i]) {
			t.Fatalf("unexpected path for B in pair %d: %v", i, path)
		}
	}
}

func TestRejectInvalidBatchArguments(t *testing.T) {
	service := server{}
	for _, args := range []string{
		`{"pairs":[]}`,
		`{"pairs":[{"image_a_path":"/one.png"}],"image_b_path":"/two.png"}`,
		`{"pairs":[{"image_a_path":7}]}`,
	} {
		if _, err := service.callTool(compareTool, json.RawMessage(args)); err == nil || err.Code != -32602 {
			t.Errorf("expected invalid arguments for %s, got %v", args, err)
		}
	}
}

func TestImageSourcesAndRevision(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	storage := t.TempDir()
	store, err := newImageStore(nil, []string{root}, storage)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	image := fixturePNG(t, 800, 600)
	external := filepath.Join(other, "outside.png")
	inside := filepath.Join(root, "inside.png")
	writeImage(t, inside, image)
	writeImage(t, external, image)
	writeImage(t, filepath.Join(root, "not-an-image.png"), []byte("text file"))

	if got := store.inspect(external); got != "outside-local-roots" {
		t.Errorf("external image: %s", got)
	}
	if got := store.inspect(filepath.Join(root, "not-an-image.png")); got != "unsupported-image-type" {
		t.Errorf("invalid image: %s", got)
	}
	t.Run("symlink outside root", func(t *testing.T) {
		link := filepath.Join(root, "link.png")
		if err := os.Symlink(external, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if got := store.inspect(link); got != "outside-local-roots" {
			t.Errorf("symlink escaped root: %s", got)
		}
	})

	digest := sha256.Sum256(image)
	hash := hex.EncodeToString(digest[:])
	if err := os.Mkdir(filepath.Join(storage, hash[:2]), 0700); err != nil {
		t.Fatal(err)
	}
	attachment := filepath.Join(storage, hash[:2], hash)
	writeImage(t, attachment, image)
	const invalid = "sha256:../inside.png"
	if got := store.inspect(invalid); got != "invalid-attachment" {
		t.Fatalf("invalid attachment accepted: %s", got)
	}
	if got := store.inspect("sha256:" + hash); got != "ready" {
		t.Fatalf("DSH attachment: %s", got)
	}
	if got := store.inspect(attachment); got != "ready" {
		t.Fatalf("DSH absolute object path: %s", got)
	}
	misplaced := filepath.Join(storage, hash)
	writeImage(t, misplaced, image)
	if got := store.inspect(misplaced); got != "outside-local-roots" {
		t.Fatalf("unexpected access to a file outside the DSH object layout: %s", got)
	}

	offset := int64(0)
	attachmentChunk := store.readChunk(attachment, &offset, nil)
	if attachmentChunk.Status != "ready" || !bytes.Equal(attachmentChunk.Bytes, image[:chunkBytes]) {
		t.Fatalf("DSH absolute object path returned an invalid image chunk: %s", attachmentChunk.Status)
	}
	first := store.readChunk(inside, &offset, nil)
	if first.Status != "ready" {
		t.Fatalf("failed to read first chunk: %s", first.Status)
	}
	changeTime := time.Now().Add(-time.Minute)
	if err := os.Chtimes(inside, changeTime, changeTime); err != nil {
		t.Fatal(err)
	}
	second := store.readChunk(inside, &first.NextOffset, &first.Image.Revision)
	if second.Status != "file-changed" {
		t.Fatalf("mixed revisions: %s", second.Status)
	}
}

func TestLargeImageRoundTrip(t *testing.T) {
	root := t.TempDir()
	store, err := newImageStore(nil, []string{root}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	want := fixturePNG(t, 2048, 2048)
	if len(want) <= 3*1024*1024 {
		t.Fatal("test image must exceed the former 3 MiB limit")
	}
	path := filepath.Join(root, "large.png")
	writeImage(t, path, want)
	if got := store.inspect(path); got != "ready" {
		t.Fatalf("large image rejected: %s", got)
	}

	var offset int64
	var revision *string
	for offset < int64(len(want)) {
		chunk := store.readChunk(path, &offset, revision)
		if chunk.Status != "ready" || len(chunk.Bytes) == 0 || len(chunk.Bytes) > chunkBytes ||
			chunk.NextOffset != offset+int64(len(chunk.Bytes)) || chunk.NextOffset > int64(len(want)) {
			t.Fatalf("invalid chunk at byte %d: %s", offset, chunk.Status)
		}
		if !bytes.Equal(chunk.Bytes, want[offset:chunk.NextOffset]) {
			t.Fatalf("chunk at byte %d changed the original bytes", offset)
		}
		revision = &chunk.Image.Revision
		offset = chunk.NextOffset
	}
}

func TestVersionFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--version"}, strings.NewReader(""), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != version {
		t.Fatal("incorrect version output")
	}
}
