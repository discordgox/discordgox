package specdiff

import (
	"path/filepath"
	"runtime"
	"testing"
)

func workspaceRootDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestScanWorkspaceAndOpenAPIParsing(t *testing.T) {
	root := workspaceRootDir(t)
	inv, err := ScanWorkspace(root)
	if err != nil {
		t.Fatalf("ScanWorkspace failed: %v", err)
	}
	if len(inv.RESTMethods) < 30 {
		t.Fatalf("expected at least 30 REST methods, got %d", len(inv.RESTMethods))
	}
	if !inv.ImplementedRoutes["GET /gateway/bot"] {
		t.Fatalf("expected GET /gateway/bot in ImplementedRoutes")
	}
	if inv.ErrorCodes[50013] != "ErrCodeMissingPermissions" {
		t.Fatalf("expected ErrCodeMissingPermissions (50013), got %q", inv.ErrorCodes[50013])
	}
	if !inv.GatewayEvents["GUILD_CREATE"] || !inv.GatewayEvents["INTERACTION_CREATE"] {
		t.Fatalf("expected GUILD_CREATE and INTERACTION_CREATE in GatewayEvents")
	}

	sampleOpenAPI := []byte(`{
		"openapi": "3.1.0",
		"paths": {
			"/gateway/bot": {
				"get": {"operationId": "get_bot_gateway"}
			},
			"/channels/{channel_id}/messages": {
				"get": {"operationId": "list_messages"},
				"post": {"operationId": "create_message"}
			},
			"/guilds/{guild_id}/bulk-ban": {
				"post": {"operationId": "bulk_guild_ban"}
			}
		}
	}`)

	cat, err := ParseOpenAPISpec(sampleOpenAPI)
	if err != nil {
		t.Fatalf("ParseOpenAPISpec failed: %v", err)
	}
	if len(cat.Endpoints) != 4 {
		t.Fatalf("expected 4 endpoints in parsed spec, got %d", len(cat.Endpoints))
	}

	rep := Compare(inv, cat)
	if rep.MatchedSpecEndpoints < 3 {
		t.Fatalf("expected at least 3 matched endpoints, got %d", rep.MatchedSpecEndpoints)
	}
}

func TestFullV10RESTAndErrorCodeCoverage(t *testing.T) {
	root := workspaceRootDir(t)
	inv, err := ScanWorkspace(root)
	if err != nil {
		t.Fatalf("ScanWorkspace failed: %v", err)
	}
	rep := Compare(inv, DefaultV10Catalog())
	if len(rep.MissingEndpoints) != 0 {
		t.Fatalf("expected 0 missing REST v10 endpoints, got %d: %+v", len(rep.MissingEndpoints), rep.MissingEndpoints)
	}
	if len(rep.MissingErrorCodes) != 0 {
		t.Fatalf("expected 0 missing ErrorCodes, got %d: %+v", len(rep.MissingErrorCodes), rep.MissingErrorCodes)
	}
	if len(rep.MissingGatewayEvents) != 0 {
		t.Fatalf("expected 0 missing Gateway dispatch events, got %d: %+v", len(rep.MissingGatewayEvents), rep.MissingGatewayEvents)
	}
}
