package main

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testWorkspaceRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
}

func TestMCPServerInitializeListAndCall(t *testing.T) {
	srv := &server{
		mode:          "all",
		workspaceRoot: testWorkspaceRoot(t),
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"go_list_packages","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"discord_lookup_route","arguments":{"method":"POST","path":"/guilds/123456789012345678/bulk-ban"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"discord_specdiff_routes","arguments":{"domain":"guilds"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.serveStdio(strings.NewReader(input), &out); err != nil && err.Error() != "EOF" {
		t.Fatalf("serveStdio failed: %v", err)
	}

	respLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(respLines) != 5 {
		t.Fatalf("expected 5 JSON-RPC responses (notification skipped), got %d:\n%s", len(respLines), out.String())
	}
	if !strings.Contains(respLines[2], "DAG Status: OK") {
		t.Fatalf("expected go_list_packages response to verify DAG Status: OK, got %s", respLines[2])
	}
	if !strings.Contains(respLines[3], "/guilds/:id/bulk-ban") {
		t.Fatalf("expected discord_lookup_route to normalize /guilds/:id/bulk-ban, got %s", respLines[3])
	}
}
