// Package mcp is a small Model Context Protocol server over stdio: enough
// to offer tools to Claude (the desktop app, Claude Code, or any MCP
// client). Messages are JSON-RPC 2.0, one per line.
package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Tool is one tool the server offers.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	// Run handles a call. Its error is shown to the model as a failed call.
	Run func(args map[string]any) (string, error) `json:"-"`
}

// Server answers MCP requests with its tools.
type Server struct {
	Name, Version, Instructions string
	Tools                       []Tool
	// Client is the app that connected, from its initialize request
	// (e.g. "claude-ai", "claude-code").
	Client string
	// AfterEach runs after each answer is written, between requests.
	AfterEach func()
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// supported protocol versions, newest first
var versions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Serve reads requests from in and writes answers to out until in ends.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	send := func(m message) {
		mu.Lock()
		defer mu.Unlock()
		m.JSONRPC = "2.0"
		enc.Encode(m)
	}
	// read one byte at a time: nothing is read ahead of the current request,
	// so AfterEach may hand stdin to another program between requests
	var line []byte
	buf := make([]byte, 1)
	for {
		n, err := in.Read(buf)
		if n == 1 && buf[0] != '\n' {
			if len(line) < 16<<20 {
				line = append(line, buf[0])
			}
			continue
		}
		if n == 1 || (err != nil && len(line) > 0) {
			s.handleLine(line, send)
			line = line[:0]
			if s.AfterEach != nil {
				s.AfterEach()
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *Server) handleLine(line []byte, send func(message)) {
	if len(strings.TrimSpace(string(line))) == 0 {
		return
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		send(message{ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
		return
	}
	if m.ID == nil {
		return // a notification: nothing to answer
	}
	result, rerr := s.handle(m.Method, m.Params)
	if rerr != nil {
		send(message{ID: m.ID, Error: rerr})
	} else {
		send(message{ID: m.ID, Result: result})
	}
}

func (s *Server) handle(method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		json.Unmarshal(params, &p)
		s.Client = p.ClientInfo.Name
		v := versions[0]
		for _, known := range versions {
			if known == p.ProtocolVersion {
				v = known
			}
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": s.Name, "version": s.Version},
			"instructions":    s.Instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.Tools}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		for _, t := range s.Tools {
			if t.Name != p.Name {
				continue
			}
			text, err := safeRun(t, p.Arguments)
			if err != nil {
				return map[string]any{"content": []any{textContent(err.Error())}, "isError": true}, nil
			}
			return map[string]any{"content": []any{textContent(text)}}, nil
		}
		return nil, &rpcError{-32602, "unknown tool " + p.Name}
	}
	return nil, &rpcError{-32601, "method not found: " + method}
}

func safeRun(t Tool, args map[string]any) (text string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s failed: %v", t.Name, r)
		}
	}()
	if args == nil {
		args = map[string]any{}
	}
	return t.Run(args)
}

func textContent(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// Schema builds an input schema of string properties. Names ending in "?"
// are optional.
func Schema(props map[string]string) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for name, desc := range props {
		opt := len(name) > 0 && name[len(name)-1] == '?'
		if opt {
			name = name[:len(name)-1]
		} else {
			required = append(required, name)
		}
		properties[name] = map[string]any{"type": "string", "description": desc}
	}
	sortStrings(required)
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

// Str reads a string argument.
func Str(args map[string]any, name string) string {
	s, _ := args[name].(string)
	return s
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
