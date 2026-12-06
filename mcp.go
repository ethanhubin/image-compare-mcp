package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"strings"
	"time"
)

const compareTool = "compare_images"
const readTool = "read_image_chunk"
const viewURI = "ui://image-compare/v7.html"
const viewMIME = "text/html;profile=mcp-app"

//go:embed view.html
var viewHTML string

type object = map[string]any

type server struct {
	images      *imageStore
	diagnostics io.Writer
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content           []textContent `json:"content"`
	StructuredContent any           `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError,omitempty"`
}

func (s server) trace(fields object) {
	if s.diagnostics == nil {
		return
	}
	fields["at"] = time.Now().UTC().Format(time.RFC3339Nano)
	fields["serverVersion"] = version
	fields["implementation"] = "go"
	_ = json.NewEncoder(s.diagnostics).Encode(fields)
}

func toolDescriptors() []object {
	annotations := object{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	imageRef := object{"type": "string", "description": "Absolute local image path, or a DSH sha256: attachment reference when configured."}
	return []object{
		{
			"name": compareTool, "title": "图像对比",
			"description": "Open an interactive A/B image comparison for requests like “对比这两张图”, “A/B 对比”, or before/after comparison. " +
				"Use the exact two image attachment paths or DSH references, in the order provided unless the user specifies A/B. " +
				"Reuse the previous pair when the user asks to reopen it. Omit an unavailable reference to let the user choose that image in the viewer.",
			"inputSchema": object{
				"type": "object", "additionalProperties": false,
				"properties": object{"image_a_path": imageRef, "image_b_path": imageRef},
			},
			"annotations": annotations,
			"_meta":       object{"ui": object{"resourceUri": viewURI}, "openai/outputTemplate": viewURI},
		},
		{
			"name": readTool, "title": "加载对比图片",
			"description": "Read one bounded chunk of an image selected in the comparison viewer.",
			"inputSchema": object{
				"type": "object", "additionalProperties": false, "required": []string{"path", "offset"},
				"properties": object{
					"path": imageRef, "offset": object{"type": "integer", "minimum": 0}, "revision": object{"type": "string"},
				},
			},
			"annotations": annotations,
			"_meta":       object{"ui": object{"visibility": []string{"app"}}, "openai/widgetAccessible": true, "openai/visibility": "private"},
		},
	}
}

func (s server) serve(in io.Reader, out io.Writer) error {
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 16*1024), 1024*1024)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)

	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 {
			continue
		}
		reply := response{JSONRPC: "2.0", ID: json.RawMessage("null")}
		var call request
		if !json.Valid(line) {
			reply.Error = &rpcError{-32700, "Parse error"}
		} else if err := json.Unmarshal(line, &call); err != nil || call.JSONRPC != "2.0" || call.Method == "" {
			reply.Error = &rpcError{-32600, "Invalid request"}
		} else {
			if len(call.ID) == 0 {
				continue
			}
			reply.ID = call.ID
			reply.Result, reply.Error = s.handle(call.Method, call.Params)
		}
		if err := encoder.Encode(reply); err != nil {
			return err
		}
	}
	return lines.Err()
}

func decodeParams(raw json.RawMessage, target any) bool {
	return len(raw) == 0 || json.Unmarshal(raw, target) == nil
}

func (s server) handle(method string, params json.RawMessage) (any, *rpcError) {
	invalidParams := &rpcError{-32602, "Invalid parameters"}
	switch method {
	case "initialize":
		var p struct {
			Protocol string `json:"protocolVersion"`
		}
		if !decodeParams(params, &p) {
			return nil, invalidParams
		}
		switch p.Protocol {
		case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			p.Protocol = "2025-11-25"
		}
		s.trace(object{"event": "initialize"})
		return object{
			"protocolVersion": p.Protocol,
			"capabilities":    object{"tools": object{}, "resources": object{}},
			"serverInfo":      object{"name": "image-compare", "version": version},
		}, nil
	case "ping":
		return object{}, nil
	case "tools/list":
		return object{"tools": toolDescriptors()}, nil
	case "resources/templates/list":
		return object{"resourceTemplates": []any{}}, nil
	case "resources/list":
		return object{"resources": []object{{"uri": viewURI, "name": "图像对比", "mimeType": viewMIME}}}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if !decodeParams(params, &p) {
			return nil, invalidParams
		}
		switch p.URI {
		case viewURI, "ui://image-compare/view.html", "ui://image-compare/v2.html", "ui://image-compare/v3.html", "ui://image-compare/v4.html", "ui://image-compare/v5.html", "ui://image-compare/v6.html":
		default:
			return nil, &rpcError{-32002, "Resource not found"}
		}
		s.trace(object{"event": "resources/read", "uri": p.URI})
		return object{"contents": []object{{
			"uri": p.URI, "mimeType": viewMIME, "text": viewHTML,
			"_meta": object{"ui": object{"prefersBorder": false}},
		}}}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !decodeParams(params, &p) {
			return nil, invalidParams
		}
		return s.callTool(p.Name, p.Arguments)
	default:
		return nil, &rpcError{-32601, "Method not found"}
	}
}

func (s server) callTool(name string, args json.RawMessage) (any, *rpcError) {
	invalidParams := &rpcError{-32602, "Invalid tool arguments"}
	switch name {
	case compareTool:
		var p struct {
			A string `json:"image_a_path"`
			B string `json:"image_b_path"`
		}
		if !decodeParams(args, &p) {
			return nil, invalidParams
		}
		return s.compare(p.A, p.B), nil
	case readTool:
		var p struct {
			Path     string  `json:"path"`
			Offset   *int64  `json:"offset"`
			Revision *string `json:"revision"`
		}
		if !decodeParams(args, &p) {
			return nil, invalidParams
		}
		chunk := s.images.readChunk(p.Path, p.Offset, p.Revision)
		s.trace(object{"event": readTool, "status": chunk.Status, "offset": p.Offset, "nextOffset": chunk.NextOffset})
		return toolResult{Content: []textContent{}, StructuredContent: chunk, IsError: chunk.Status != "ready"}, nil
	default:
		return nil, &rpcError{-32602, "Unknown tool"}
	}
}

func (s server) compare(a, b string) toolResult {
	sources := object{}
	paths := object{}
	ready := 0
	for _, source := range []struct{ slot, path string }{{"a", a}, {"b", b}} {
		status := s.images.inspect(source.path)
		sources[source.slot] = status
		paths[source.slot] = nil
		if status == "ready" {
			ready++
			paths[source.slot] = source.path
		}
	}

	message := "图像对比器已创建。可以在页面里补选未带入的图片。"
	if ready == 2 {
		message = "图像对比器正在加载两张原图。"
	}
	s.trace(object{"event": "tools/call", "tool": compareTool, "sources": sources, "ready": ready})
	return toolResult{
		Content:           []textContent{{Type: "text", Text: strings.TrimSpace(message)}},
		StructuredContent: object{"sources": sources, "ready": ready, "paths": paths},
	}
}
