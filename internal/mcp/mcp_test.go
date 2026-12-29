package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	s := &Server{Name: "fleetdeck", Version: "v1", Tools: []Tool{
		{Name: "echo", Description: "echo", InputSchema: Schema(map[string]string{"text": "what to say", "loud?": "shout"}),
			Run: func(a map[string]any) (string, error) { return "said " + Str(a, "text"), nil }},
		{Name: "fail", Description: "fails", InputSchema: Schema(nil),
			Run: func(map[string]any) (string, error) { return "", errors.New("nope") }},
		{Name: "boom", Description: "panics", InputSchema: Schema(nil),
			Run: func(map[string]any) (string, error) { panic("bad") }},
	}}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"fail"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"boom"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"nope"}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	if err := s.Serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 {
		t.Fatalf("want 7 answers (none for the notification), got %d:\n%s", len(lines), out.String())
	}
	var got []map[string]any
	for _, l := range lines {
		var m map[string]any
		json.Unmarshal([]byte(l), &m)
		got = append(got, m)
	}
	if v := got[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-03-26" {
		t.Errorf("protocol version %v", v)
	}
	tools := got[1]["result"].(map[string]any)["tools"].([]any)
	schema := tools[0].(map[string]any)["inputSchema"].(map[string]any)
	if req := schema["required"].([]any); len(req) != 1 || req[0] != "text" {
		t.Errorf("required %v", req)
	}
	if !strings.Contains(lines[2], "said hi") || strings.Contains(lines[2], "isError") {
		t.Errorf("echo: %s", lines[2])
	}
	if !strings.Contains(lines[3], `"isError":true`) || !strings.Contains(lines[3], "nope") {
		t.Errorf("fail: %s", lines[3])
	}
	if !strings.Contains(lines[4], `"isError":true`) {
		t.Errorf("panic not caught: %s", lines[4])
	}
	if got[5]["error"] == nil || got[6]["error"] == nil {
		t.Errorf("errors: %s / %s", lines[5], lines[6])
	}
}

func TestHandleJSONStreamableHTTP(t *testing.T) {
	s := &Server{Name: "fleetdeck", Version: "v1", Tools: []Tool{
		{Name: "echo", Description: "echo", InputSchema: Schema(map[string]string{"text": "msg"}),
			Run: func(a map[string]any) (string, error) { return "got " + Str(a, "text"), nil }},
	}}
	// Notification returns 202 Accepted with empty body.
	if resp, code := s.HandleJSON([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); code != 202 || len(resp) != 0 {
		t.Fatalf("notification: %d %s", code, resp)
	}
	// Single call returns 200 OK.
	resp, code := s.HandleJSON([]byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"echo","arguments":{"text":"muse"}}}`))
	if code != 200 || !strings.Contains(string(resp), "got muse") {
		t.Fatalf("single call: %d %s", code, resp)
	}
	// Batch call returns JSON array of responses (excluding notifications).
	batch := `[{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":8,"method":"ping"}]`
	resp, code = s.HandleJSON([]byte(batch))
	if code != 200 || !strings.HasPrefix(string(resp), "[") {
		t.Fatalf("batch: %d %s", code, resp)
	}
}
