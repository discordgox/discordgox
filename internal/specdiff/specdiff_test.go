package specdiff

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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

func TestPackageLayeringDAG(t *testing.T) {
	const modulePath = "github.com/discordgox/discordgox"

	layers := map[string]int{
		"snowflake":   0,
		"option":      0,
		"bitfield":    0,
		"formatters":  0,
		"collectors":  0,
		"metrics":     0,
		"types":       1,
		"permissions": 1,
		"rest":        2,
		"builders":    2,
		"cache":       2,
		"router":      2,
		"voice":       2,
		"gateway":     3,
		"oauth2":      3,
		".":           4,
	}

	root := workspaceRootDir(t)
	dirs := []string{"."}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir(%s) failed: %v", root, err)
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "docs" || name == "internal" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, name, "go.mod")); err == nil {
			continue
		}
		dirs = append(dirs, name)
	}

	fset := token.NewFileSet()
	adj := make(map[string][]string)

	for _, rel := range dirs {
		absDir := filepath.Join(root, rel)
		goFiles, err := filepath.Glob(filepath.Join(absDir, "*.go"))
		if err != nil {
			t.Fatalf("Glob(%s) failed: %v", absDir, err)
		}

		var srcFiles []string
		for _, gf := range goFiles {
			if !strings.HasSuffix(gf, "_test.go") {
				srcFiles = append(srcFiles, gf)
			}
		}
		if len(srcFiles) == 0 {
			continue
		}

		srcLayer, ok := layers[rel]
		if !ok {
			t.Fatalf("uncategorized public Go package %q: add it to the DAG layer table", rel)
		}

		seen := make(map[string]bool)
		for _, gf := range srcFiles {
			af, err := parser.ParseFile(fset, gf, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("ParseFile(%s) failed: %v", gf, err)
			}
			for _, imp := range af.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("Unquote(%s) failed: %v", imp.Path.Value, err)
				}
				if p == modulePath {
					if rel != "." {
						t.Errorf("layer violation: subpackage %q imports root package %q in %s", rel, modulePath, filepath.Base(gf))
					}
					continue
				}
				subPkg, isInternal := strings.CutPrefix(p, modulePath+"/")
				if !isInternal {
					continue
				}
				dstLayer, ok := layers[subPkg]
				if !ok {
					t.Errorf("package %q imports non-public or unlayered internal package %q in %s", rel, p, filepath.Base(gf))
					continue
				}
				if dstLayer > srcLayer {
					t.Errorf("layer violation: %q (layer %d) imports %q (layer %d) in %s", rel, srcLayer, subPkg, dstLayer, filepath.Base(gf))
				}
				if !seen[subPkg] {
					seen[subPkg] = true
					adj[rel] = append(adj[rel], subPkg)
				}
			}
		}
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(adj))
	var visit func(pkg string)
	visit = func(pkg string) {
		state[pkg] = visiting
		for _, next := range adj[pkg] {
			switch state[next] {
			case visiting:
				t.Errorf("circular dependency detected involving %q -> %q", pkg, next)
			case unvisited:
				visit(next)
			}
		}
		state[pkg] = visited
	}
	for pkg := range adj {
		if state[pkg] == unvisited {
			visit(pkg)
		}
	}
}
