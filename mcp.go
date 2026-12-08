package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"time"
)

const compareTool = "compare_images"
const readTool = "read_image_chunk"
const viewURI = "ui://image-compare/v11.html"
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

type imagePair struct {
	A string `json:"image_a_path"`
	B string `json:"image_b_path"`
}

type comparison struct {
	Sources map[string]string  `json:"sources"`
	Ready   int                `json:"ready"`
	Paths   map[string]*string `json:"paths"`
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
	pairProperties := object{"image_a_path": imageRef, "image_b_path": imageRef}
	return []object{
		{
			"name": compareTool, "title": "图像对比",
			"description": "Open one interactive A/B comparison card for one or more image pairs, including requests like “对比这两张图” or “批量对比”. " +
				"For one pair, pass top-level image_a_path and image_b_path. For multiple pairs, call once with an ordered pairs array and omit the top-level paths. " +
				"Use exact attachment paths or DSH references and follow the user's pairing and ordering instructions. " +
				"Reuse the previous pair or pairs when asked to reopen the comparison. Omit an unavailable reference to let the user choose that image in the viewer.",
			"inputSchema": object{
				"type": "object", "additionalProperties": false,
				"properties": object{
					"image_a_path": imageRef, "image_b_path": imageRef,
					"pairs": object{
						"type": "array", "minItems": 1,
						"description": "Ordered image pairs for a single batch comparison card. Each entry has an A and a B reference. Repeat the same reference across pairs to use a shared baseline.",
						"items":       object{"type": "object", "additionalProperties": false, "properties": pairProperties},
					},
				},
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
		case viewURI, "ui://image-compare/view.html", "ui://image-compare/v2.html", "ui://image-compare/v3.html", "ui://image-compare/v4.html", "ui://image-compare/v5.html", "ui://image-compare/v6.html", "ui://image-compare/v7.html", "ui://image-compare/v8.html", "ui://image-compare/v9.html", "ui://image-compare/v10.html":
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
			imagePair
			Pairs []imagePair `json:"pairs"`
		}
		if !decodeParams(args, &p) {
			return nil, invalidParams
		}
		if p.Pairs != nil {
			if len(p.Pairs) == 0 || p.A != "" || p.B != "" {
				return nil, invalidParams
			}
			return s.compareBatch(p.Pairs), nil
		}
		return s.compare(p.imagePair), nil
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

func (s server) inspectPair(pair imagePair) comparison {
	result := comparison{Sources: map[string]string{}, Paths: map[string]*string{}}
	for _, source := range []struct{ slot, path string }{{"a", pair.A}, {"b", pair.B}} {
		status := s.images.inspect(source.path)
		result.Sources[source.slot] = status
		result.Paths[source.slot] = nil
		if status == "ready" {
			result.Ready++
			result.Paths[source.slot] = &source.path
		}
	}
	return result
}

func (s server) compare(pair imagePair) toolResult {
	result := s.inspectPair(pair)
	message := "图像对比器已创建。可以在页面里补选未带入的图片。"
	if result.Ready == 2 {
		message = "图像对比器正在加载两张原图。"
	}
	s.trace(object{"event": "tools/call", "tool": compareTool, "sources": result.Sources, "ready": result.Ready})
	return toolResult{
		Content:           []textContent{{Type: "text", Text: message}},
		StructuredContent: result,
	}
}

func (s server) compareBatch(inputs []imagePair) toolResult {
	pairs := make([]comparison, len(inputs))
	ready := 0
	for i, pair := range inputs {
		pairs[i] = s.inspectPair(pair)
		ready += pairs[i].Ready
	}

	message := "批量图像对比器已创建。切换组时会加载该组原图。"
	if ready < len(pairs)*2 {
		message += "可以在页面里补选未带入的图片。"
	}
	s.trace(object{"event": "tools/call", "tool": compareTool, "pairs": len(pairs), "ready": ready})
	return toolResult{
		Content:           []textContent{{Type: "text", Text: message}},
		StructuredContent: object{"pairs": pairs},
	}
}
