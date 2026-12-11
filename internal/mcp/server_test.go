package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeStreamsProtocolAndErrors(t *testing.T) {
	dir := writeSampleSpecDir(t)
	input := strings.Join([]string{
		`{invalid-json`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"unknown/method"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":"bad"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := serveStreams(strings.NewReader(input), &out, dir, nil); err != nil {
		t.Fatalf("serveStreams failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 responses, got %d:\n%s", len(lines), out.String())
	}

	var parseErrResp rpcResponse
	if err := json.Unmarshal([]byte(lines[0]), &parseErrResp); err != nil || parseErrResp.Error == nil || parseErrResp.Error.Code != -32700 {
		t.Fatalf("expected -32700 parse error, got %s", lines[0])
	}
	if !strings.Contains(lines[1], `"protocolVersion"`) {
		t.Errorf("unexpected initialize response: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"nut_check"`) || !strings.Contains(lines[2], `"tool_greet"`) {
		t.Errorf("tools/list missing built-in or dynamic tool: %s", lines[2])
	}
	var methodErrResp rpcResponse
	if err := json.Unmarshal([]byte(lines[3]), &methodErrResp); err != nil || methodErrResp.Error == nil || methodErrResp.Error.Code != -32601 {
		t.Fatalf("expected -32601 method not found, got %s", lines[3])
	}
	var paramsErrResp rpcResponse
	if err := json.Unmarshal([]byte(lines[4]), &paramsErrResp); err != nil || paramsErrResp.Error == nil || paramsErrResp.Error.Code != -32602 {
		t.Fatalf("expected -32602 invalid params, got %s", lines[4])
	}
}

func TestDispatchTools(t *testing.T) {
	dir := writeSampleSpecDir(t)

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"nut_list_blocks", nil},
		{"nut_validate", nil},
		{"nut_explain", map[string]any{"block": "no-todo"}},
		{"nut_tangle", nil},
		{"nut_selftest", nil},
		{"nut_check", map[string]any{"no_ratchet": true}},
		{"nut_gate", map[string]any{"name": "quick"}},
		{"nut_bench", nil},
		{"nut_runs", map[string]any{"limit": float64(5)}},
		{"tool_greet", map[string]any{"args": "world"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := dispatchTool(dir, nil, tc.name, tc.args)
			if err != nil {
				t.Fatalf("dispatchTool(%s) failed: %v", tc.name, err)
			}
			if res == nil {
				t.Fatalf("dispatchTool(%s) returned nil", tc.name)
			}
		})
	}

	if _, err := dispatchTool(dir, nil, "unknown_tool", nil); err == nil {
		t.Fatal("expected error for unknown tool")
	}
	if _, err := dispatchTool(dir, nil, "nut_explain", map[string]any{"block": "missing"}); err == nil {
		t.Fatal("expected error for unknown block")
	}
}

func writeSampleSpecDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("clean\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := strings.Join([]string{
		"# Sample Spec",
		"```nut forbid no-todo in app.txt",
		"TODO",
		"```",
		"```nut example fail no-todo",
		"TODO fix",
		"```",
		"```nut example pass no-todo",
		"clean",
		"```",
		"```nut enforce gen-note -> generated.txt",
		"generated content",
		"```",
		"```nut measure app-lines",
		"lines: app.txt",
		"```",
		"```nut tool greet",
		"description: Say hello",
		"run: echo hello $NUT_ARGS",
		"effects: read",
		"```",
		"```nut gate quick",
		"require: no-todo, gen-note",
		"```",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SPEC.nut"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}
