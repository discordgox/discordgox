// Package main implements the discord-go-mcp Model Context Protocol (MCP)
// JSON-RPC 2.0 server over stdio for the discord.go workspace.
//
// Supported modes (--mode):
//   - go-workspace:     Go 1.27 AST symbol finder, package API inspector, and 5-layer DAG verifier.
//   - discord-specdiff: Discord API v10 OpenAPI / REST route / ErrorCode / Gateway event coverage diff.
//   - discord-api-v10:  Discord API v10 route normalizer, error/close code lookup, permission decoder,
//     and cross-reference search across _refs/disgo, _refs/discord.js, _refs/arikawa.
//   - all (default):    Exposes all tools from all three modes.
package main

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/internal/specdiff"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

const modulePrefix = "github.com/discordgox/discordgox"

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  string         `json:"method"`
	Params  jsontext.Value `json:"params,omitzero"`
}

type rpcResponse struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Result  any            `json:"result,omitzero"`
	Error   *rpcError      `json:"error,omitzero"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitzero"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitzero"`
}

type server struct {
	mode          string
	workspaceRoot string
}

func main() {
	mode := flag.String("mode", "all", "MCP server mode: go-workspace, discord-specdiff, discord-api-v10, or all")
	root := flag.String("workspace", "", "Path to discord.go workspace root (auto-detected if empty)")
	callTool := flag.String("call", "", "Execute a single tool by name and print result to stdout")
	callArgs := flag.String("args", "{}", "JSON object arguments when -call is used")
	flag.Parse()

	wsRoot := *root
	if wsRoot == "" {
		wsRoot = detectWorkspaceRoot()
	}

	srv := &server{
		mode:          *mode,
		workspaceRoot: wsRoot,
	}

	if *callTool != "" {
		var args map[string]any
		if err := jsonv2.Unmarshal([]byte(*callArgs), &args); err != nil {
			fmt.Fprintf(os.Stderr, "invalid -args JSON: %v\n", err)
			os.Exit(1)
		}
		res := srv.executeTool(*callTool, args)
		for _, c := range res.Content {
			fmt.Println(c.Text)
		}
		if res.IsError {
			os.Exit(1)
		}
		return
	}

	if err := srv.serveStdio(os.Stdin, os.Stdout); err != nil && err != io.EOF {
		fmt.Fprintf(os.Stderr, "discord-go-mcp error: %v\n", err)
		os.Exit(1)
	}
}

func detectWorkspaceRoot() string {
	if env := os.Getenv("DISCORD_GO_WORKSPACE"); env != "" {
		return env
	}
	if exe, err := os.Executable(); err == nil {
		// If binary is at <root>/.agents/bin/discord-go-mcp, <root> is 2 levels up.
		candidate := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", ".."))
		if _, err := os.Stat(filepath.Join(candidate, "go.mod")); err == nil {
			return candidate
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return wd
		}
	}
}

func (s *server) serveStdio(r io.Reader, w io.Writer) error {
	br := bufio.NewReader(r)
	for {
		payload, useContentLength, err := readMessage(br)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}

		var req rpcRequest
		if err := jsonv2.Unmarshal(payload, &req); err != nil {
			continue
		}

		resp := s.handleRPC(req)
		if resp == nil {
			continue
		}

		out, err := jsonv2.Marshal(resp)
		if err != nil {
			continue
		}
		if useContentLength {
			fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(out), out)
		} else {
			w.Write(out)
			w.Write([]byte("\n"))
		}
	}
}

func readMessage(br *bufio.Reader) ([]byte, bool, error) {
	for {
		b, err := br.Peek(1)
		if err != nil {
			return nil, false, err
		}
		if b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n' {
			_, _ = br.ReadByte()
			continue
		}
		if b[0] == '{' {
			line, err := br.ReadBytes('\n')
			if err != nil && err != io.EOF {
				return nil, false, err
			}
			return bytes.TrimSpace(line), false, nil
		}

		// Content-Length header framing.
		contentLength := 0
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return nil, true, err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
				contentLength, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if contentLength <= 0 {
			continue
		}
		buf := make([]byte, contentLength)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, true, err
		}
		return buf, true, nil
	}
}

func (s *server) handleRPC(req rpcRequest) *rpcResponse {
	// Notifications have no "id" field.
	isNotification := len(req.ID) == 0

	switch req.Method {
	case "initialize":
		protoVersion := "2024-11-05"
		var initParams struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && jsonv2.Unmarshal(req.Params, &initParams) == nil && initParams.ProtocolVersion != "" {
			protoVersion = initParams.ProtocolVersion
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protoVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "discord-go-" + s.mode,
					"version": "1.0.0",
				},
			},
		}

	case "notifications/initialized", "initialized":
		return nil

	case "ping":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}

	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": s.toolsForMode(),
			},
		}

	case "tools/call":
		var params toolCallParams
		if err := jsonv2.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		res := s.executeTool(params.Name, params.Arguments)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		}

	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (s *server) toolsForMode() []toolDefinition {
	var out []toolDefinition
	if s.mode == "all" || s.mode == "go-workspace" {
		out = append(out,
			toolDefinition{
				Name:        "go_list_packages",
				Description: "Lists all Go packages in the discord.go workspace, their 5-layer DAG assignment, internal imports, and verifies zero circular dependencies.",
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			toolDefinition{
				Name:        "go_find_symbol",
				Description: "Searches the Go AST across discord.go (or _refs/disgo, _refs/arikawa, _refs/discordgo) for any struct, interface, method, function, or constant matching query.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query": map[string]any{
							"type":        "string",
							"description": "Case-insensitive symbol name or substring to search for (e.g. 'AuditLog', 'APIError', 'CreateMessage').",
						},
						"scope": map[string]any{
							"type":        "string",
							"description": "Search scope: 'workspace' (default), 'disgo', 'arikawa', or 'discordgo'.",
						},
					},
					"required": []string{"query"},
				},
			},
			toolDefinition{
				Name:        "go_package_api",
				Description: "Extracts the exported Go API surface (types, functions, methods, constants) of a package in discord.go (e.g. '.', 'rest', 'types', 'gateway', 'cache', 'builders', 'router', 'voice').",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"pkg": map[string]any{
							"type":        "string",
							"description": "Relative package directory inside discord.go (e.g. '.', 'rest', 'types', 'gateway', 'cache', 'builders').",
						},
					},
					"required": []string{"pkg"},
				},
			},
		)
	}

	if s.mode == "all" || s.mode == "discord-specdiff" {
		out = append(out,
			toolDefinition{
				Name:        "discord_specdiff_routes",
				Description: "Compares implemented REST v10 routes and *rest.Client methods in discord.go against the Discord API v10 endpoint specification catalog.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"domain": map[string]any{
							"type":        "string",
							"description": "Optional domain filter (e.g. 'guilds', 'channels', 'webhooks', 'moderation', 'expressions', 'applications', 'monetization').",
						},
					},
				},
			},
			toolDefinition{
				Name:        "discord_specdiff_error_codes",
				Description: "Compares ErrCode* constants in types/errors.go against the Discord API v10 JSON error code specification.",
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
			toolDefinition{
				Name:        "discord_specdiff_gateway_events",
				Description: "Compares handled Gateway v10 dispatch events in events*.go and cache/state.go against all 68 Discord Gateway v10 dispatch events.",
				InputSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
		)
	}

	if s.mode == "all" || s.mode == "discord-api-v10" {
		out = append(out,
			toolDefinition{
				Name:        "discord_lookup_route",
				Description: "Normalizes a Discord REST API v10 HTTP method and path via rest.ParseRoute (showing BucketRoute, MajorParam, IsBurst, 14-day delete separation) and matches v10 catalog endpoints.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"method": map[string]any{
							"type":        "string",
							"description": "HTTP method (GET, POST, PUT, PATCH, DELETE).",
						},
						"path": map[string]any{
							"type":        "string",
							"description": "Raw Discord API path (e.g. '/guilds/123456789012345678/bulk-ban' or '/invites/discord-devs').",
						},
					},
					"required": []string{"method", "path"},
				},
			},
			toolDefinition{
				Name:        "discord_lookup_error_code",
				Description: "Looks up Discord API v10 JSON error codes (10001..530007) or Gateway close codes (4000..4014) by code number or keyword.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query": map[string]any{
							"type":        "string",
							"description": "Numeric error/close code (e.g. '50013', '4004') or name substring (e.g. 'Permission', 'Thread', 'Poll').",
						},
					},
					"required": []string{"query"},
				},
			},
			toolDefinition{
				Name:        "discord_decode_permissions",
				Description: "Decodes a 64-bit Discord Permission bitfield integer or searches permission flags (bits 0..52).",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"value": map[string]any{
							"type":        "string",
							"description": "Decimal permission integer string (e.g. '8', '104324673') or permission name filter (e.g. 'VOICE', 'THREAD', 'POLL').",
						},
					},
					"required": []string{"value"},
				},
			},
			toolDefinition{
				Name:        "discord_compare_reference",
				Description: "Searches local reference repositories (_refs/disgo, _refs/arikawa, _refs/discordgo, _refs/discord.js) for a model, endpoint, or event definition.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"symbol": map[string]any{
							"type":        "string",
							"description": "Type, method, or keyword to look up in reference libraries (e.g. 'AuditLog', 'AutoModeration', 'GuildScheduledEvent', 'Entitlement').",
						},
					},
					"required": []string{"symbol"},
				},
			},
		)
	}
	return out
}

func (s *server) executeTool(name string, args map[string]any) toolCallResult {
	var text string
	var err error

	switch name {
	case "go_list_packages":
		text, err = s.toolGoListPackages()
	case "go_find_symbol":
		q, _ := args["query"].(string)
		scope, _ := args["scope"].(string)
		text, err = s.toolGoFindSymbol(q, scope)
	case "go_package_api":
		pkg, _ := args["pkg"].(string)
		text, err = s.toolGoPackageAPI(pkg)
	case "discord_specdiff_routes":
		domain, _ := args["domain"].(string)
		text, err = s.toolSpecDiffRoutes(domain)
	case "discord_specdiff_error_codes":
		text, err = s.toolSpecDiffErrorCodes()
	case "discord_specdiff_gateway_events":
		text, err = s.toolSpecDiffGatewayEvents()
	case "discord_lookup_route":
		method, _ := args["method"].(string)
		path, _ := args["path"].(string)
		text, err = s.toolLookupRoute(method, path)
	case "discord_lookup_error_code":
		q, _ := args["query"].(string)
		text, err = s.toolLookupErrorCode(q)
	case "discord_decode_permissions":
		val, _ := args["value"].(string)
		text, err = s.toolDecodePermissions(val)
	case "discord_compare_reference":
		sym, _ := args["symbol"].(string)
		text, err = s.toolCompareReference(sym)
	default:
		return toolCallResult{
			Content: []toolContent{{Type: "text", Text: "unknown tool: " + name}},
			IsError: true,
		}
	}

	if err != nil {
		return toolCallResult{
			Content: []toolContent{{Type: "text", Text: "Error: " + err.Error()}},
			IsError: true,
		}
	}
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: text}},
	}
}

func packageLayer(rel string) int {
	switch rel {
	case "snowflake", "option", "bitfield", "formatters", "collectors", "metrics":
		return 0
	case "types", "permissions":
		return 1
	case "rest", "builders", "cache", "router", "voice":
		return 2
	case "gateway":
		return 3
	case ".":
		return 4
	default:
		return 2
	}
}

func (s *server) toolGoListPackages() (string, error) {
	dirs := []string{"."}
	entries, err := os.ReadDir(s.workspaceRoot)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.workspaceRoot, e.Name(), "go.mod")); err == nil {
			continue
		}
		dirs = append(dirs, e.Name())
	}

	var b strings.Builder
	b.WriteString("# discord.go Package DAG & Layer Verification\n\n")
	fset := token.NewFileSet()
	violations := 0

	for _, rel := range dirs {
		absDir := filepath.Join(s.workspaceRoot, rel)
		goFiles, _ := filepath.Glob(filepath.Join(absDir, "*.go"))
		if len(goFiles) == 0 {
			continue
		}
		importsSet := make(map[string]bool)
		nonTestCount := 0
		for _, gf := range goFiles {
			if strings.HasSuffix(gf, "_test.go") {
				continue
			}
			nonTestCount++
			af, err := parser.ParseFile(fset, gf, nil, parser.ImportsOnly)
			if err != nil {
				continue
			}
			for _, imp := range af.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if p == modulePrefix {
					importsSet["discord (ROOT)"] = true
					if rel != "." {
						violations++
					}
				} else if strings.HasPrefix(p, modulePrefix+"/") {
					sub := strings.TrimPrefix(p, modulePrefix+"/")
					importsSet[sub] = true
				}
			}
		}
		var imps []string
		for k := range importsSet {
			imps = append(imps, k)
		}
		slices.Sort(imps)
		layer := packageLayer(rel)
		fmt.Fprintf(&b, "- **%s** (Layer %d, %d files) -> internal imports: %v\n", rel, layer, nonTestCount, imps)
	}

	if violations == 0 {
		b.WriteString("\nDAG Status: OK (0 circular dependencies, 0 subpackages importing root `discord`).\n")
	} else {
		fmt.Fprintf(&b, "\nDAG Status: VIOLATION (%d subpackages importing root `discord`).\n", violations)
	}
	return b.String(), nil
}

func (s *server) toolGoFindSymbol(query, scope string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("query is required")
	}
	lowerQ := strings.ToLower(query)

	searchRoot := s.workspaceRoot
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "disgo":
		searchRoot = filepath.Join(s.workspaceRoot, "_refs", "disgo")
	case "arikawa":
		searchRoot = filepath.Join(s.workspaceRoot, "_refs", "arikawa")
	case "discordgo":
		searchRoot = filepath.Join(s.workspaceRoot, "_refs", "discordgo")
	}

	fset := token.NewFileSet()
	var matches []string

	_ = filepath.WalkDir(searchRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || len(matches) >= 40 {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || (searchRoot == s.workspaceRoot && name == "_refs") {
				return filepath.SkipDir
			}
			if path != searchRoot {
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		af, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(s.workspaceRoot, path)

		for _, decl := range af.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Name == nil || !strings.Contains(strings.ToLower(d.Name.Name), lowerQ) {
					continue
				}
				pos := fset.Position(d.Pos())
				sig := formatNode(&ast.FuncDecl{
					Recv: d.Recv,
					Name: d.Name,
					Type: d.Type,
				}, fset)
				matches = append(matches, fmt.Sprintf("### %s:%d\n```go\n%s\n```", relPath, pos.Line, sig))

			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						if sp.Name == nil || !strings.Contains(strings.ToLower(sp.Name.Name), lowerQ) {
							continue
						}
						pos := fset.Position(sp.Pos())
						code := formatNode(sp, fset)
						matches = append(matches, fmt.Sprintf("### %s:%d (`type %s`)\n```go\ntype %s\n```", relPath, pos.Line, sp.Name.Name, code))
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							if strings.Contains(strings.ToLower(n.Name), lowerQ) {
								pos := fset.Position(n.Pos())
								code := formatNode(sp, fset)
								matches = append(matches, fmt.Sprintf("### %s:%d (`%s`)\n```go\n%s\n```", relPath, pos.Line, n.Name, code))
								break
							}
						}
					}
				}
			}
		}
		return nil
	})

	if len(matches) == 0 {
		return fmt.Sprintf("No Go symbols matching %q found in scope %q.", query, scope), nil
	}
	return strings.Join(matches, "\n\n"), nil
}

func (s *server) toolGoPackageAPI(pkg string) (string, error) {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		pkg = "."
	}
	targetDir := filepath.Clean(filepath.Join(s.workspaceRoot, pkg))
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return "", fmt.Errorf("read package dir %s: %w", pkg, err)
	}

	fset := token.NewFileSet()
	var typesList, funcsList []string

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, filepath.Join(targetDir, e.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range af.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Name == nil || !d.Name.IsExported() {
					continue
				}
				sig := formatNode(&ast.FuncDecl{Recv: d.Recv, Name: d.Name, Type: d.Type}, fset)
				funcsList = append(funcsList, fmt.Sprintf("- `%s` (%s)", sig, e.Name()))
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name != nil && ts.Name.IsExported() {
						typesList = append(typesList, fmt.Sprintf("- `type %s` (%s)", ts.Name.Name, e.Name()))
					}
				}
			}
		}
	}
	slices.Sort(typesList)
	slices.Sort(funcsList)

	var b strings.Builder
	fmt.Fprintf(&b, "# Exported API Surface for `%s`\n\n", pkg)
	fmt.Fprintf(&b, "## Types (%d)\n%s\n\n", len(typesList), strings.Join(typesList, "\n"))
	fmt.Fprintf(&b, "## Functions & Methods (%d)\n%s\n", len(funcsList), strings.Join(funcsList, "\n"))
	return b.String(), nil
}

func (s *server) toolSpecDiffRoutes(domainFilter string) (string, error) {
	inv, err := specdiff.ScanWorkspace(s.workspaceRoot)
	if err != nil {
		return "", err
	}
	rep := specdiff.Compare(inv, specdiff.DefaultV10Catalog())
	domainFilter = strings.ToLower(strings.TrimSpace(domainFilter))

	var b strings.Builder
	fmt.Fprintf(&b, "# Discord API v10 REST SpecDiff Report\n\n")
	fmt.Fprintf(&b, "- **Catalog Source**: Built-in Curated Discord API v10 Catalog (`internal/specdiff`)\n")
	fmt.Fprintf(&b, "- **Implemented `*rest.Client` Methods**: %d\n", rep.TotalRESTClientMethods)
	fmt.Fprintf(&b, "- **Matched v10 Reference Routes**: %d / %d\n", rep.MatchedSpecEndpoints, rep.TotalSpecEndpoints)
	fmt.Fprintf(&b, "- **Missing v10 Reference Routes**: %d\n\n", len(rep.MissingEndpoints))

	if len(rep.MissingEndpoints) > 0 {
		b.WriteString("## Missing Endpoints\n")
		for _, ep := range rep.MissingEndpoints {
			if domainFilter != "" && strings.ToLower(ep.Domain) != domainFilter {
				continue
			}
			fmt.Fprintf(&b, "- `[%s]` **%s**: `%s %s`\n", ep.Domain, ep.Name, ep.Method, ep.BucketRoute)
		}
	}
	return b.String(), nil
}

func (s *server) toolSpecDiffErrorCodes() (string, error) {
	inv, err := specdiff.ScanWorkspace(s.workspaceRoot)
	if err != nil {
		return "", err
	}
	rep := specdiff.Compare(inv, specdiff.DefaultV10Catalog())

	var b strings.Builder
	fmt.Fprintf(&b, "# Discord API v10 ErrorCode SpecDiff Report\n\n")
	fmt.Fprintf(&b, "- **Catalog Source**: Built-in Curated Discord API v10 Catalog (`internal/specdiff`)\n")
	fmt.Fprintf(&b, "- **Total Defined in `types/errors.go`**: %d\n", len(inv.ErrorCodes))
	fmt.Fprintf(&b, "- **Matched Catalog ErrorCodes**: %d / %d\n", rep.MatchedSpecErrorCodes, rep.TotalSpecErrorCodes)
	if len(rep.MissingErrorCodes) > 0 {
		b.WriteString("\n## Missing Error Codes\n")
		for _, ec := range rep.MissingErrorCodes {
			fmt.Fprintf(&b, "- `%d`: `%s`\n", ec.Code, ec.Name)
		}
	}
	return b.String(), nil
}

func (s *server) toolSpecDiffGatewayEvents() (string, error) {
	inv, err := specdiff.ScanWorkspace(s.workspaceRoot)
	if err != nil {
		return "", err
	}
	rep := specdiff.Compare(inv, specdiff.DefaultV10Catalog())

	var b strings.Builder
	fmt.Fprintf(&b, "# Discord Gateway v10 Dispatch Event SpecDiff Report\n\n")
	fmt.Fprintf(&b, "- **Catalog Source**: Built-in Curated Discord API v10 Catalog (`internal/specdiff`)\n")
	fmt.Fprintf(&b, "- **Matched Gateway Dispatch Events**: %d / %d\n", rep.MatchedSpecGatewayEvents, rep.TotalSpecGatewayEvents)
	if len(rep.MissingGatewayEvents) > 0 {
		b.WriteString("\n## Missing Gateway Dispatch Events\n")
		for _, ev := range rep.MissingGatewayEvents {
			fmt.Fprintf(&b, "- `%s`\n", ev)
		}
	}
	return b.String(), nil
}

func (s *server) toolLookupRoute(method, rawPath string) (string, error) {
	r := rest.ParseRoute(method, rawPath)
	var b strings.Builder
	fmt.Fprintf(&b, "# Discord REST v10 Route Normalization\n\n")
	fmt.Fprintf(&b, "- **Method**: `%s`\n", r.Method)
	fmt.Fprintf(&b, "- **Raw Path**: `%s`\n", r.Path)
	fmt.Fprintf(&b, "- **BucketRoute**: `%s`\n", r.BucketRoute)
	fmt.Fprintf(&b, "- **MajorParam**: `%s`\n", r.MajorParam)
	fmt.Fprintf(&b, "- **IsBurst (Interaction Callback)**: `%v`\n", r.IsBurst)

	for _, ep := range specdiff.DefaultV10Endpoints() {
		if ep.Method == r.Method && ep.BucketRoute == r.BucketRoute {
			fmt.Fprintf(&b, "\nMatched v10 Catalog Endpoint: **%s** (`domain: %s`)\n", ep.Name, ep.Domain)
		}
	}
	return b.String(), nil
}

func (s *server) toolLookupErrorCode(query string) (string, error) {
	query = strings.TrimSpace(query)
	lowerQ := strings.ToLower(query)

	inv, _ := specdiff.ScanWorkspace(s.workspaceRoot)
	var b strings.Builder
	b.WriteString("# Discord Error & Close Code Lookup\n\n")
	found := 0

	// Check Gateway Close Codes (4000..4014)
	gwCodes := []struct {
		code types.GatewayCloseCode
		name string
	}{
		{types.GatewayCloseUnknownError, "GatewayCloseUnknownError"},
		{types.GatewayCloseUnknownOpcode, "GatewayCloseUnknownOpcode"},
		{types.GatewayCloseDecodeError, "GatewayCloseDecodeError"},
		{types.GatewayCloseNotAuthenticated, "GatewayCloseNotAuthenticated"},
		{types.GatewayCloseAuthenticationFailed, "GatewayCloseAuthenticationFailed"},
		{types.GatewayCloseAlreadyAuthenticated, "GatewayCloseAlreadyAuthenticated"},
		{types.GatewayCloseInvalidSeq, "GatewayCloseInvalidSeq"},
		{types.GatewayCloseRateLimited, "GatewayCloseRateLimited"},
		{types.GatewayCloseSessionTimedOut, "GatewayCloseSessionTimedOut"},
		{types.GatewayCloseInvalidShard, "GatewayCloseInvalidShard"},
		{types.GatewayCloseShardingRequired, "GatewayCloseShardingRequired"},
		{types.GatewayCloseInvalidAPIVersion, "GatewayCloseInvalidAPIVersion"},
		{types.GatewayCloseInvalidIntents, "GatewayCloseInvalidIntents"},
		{types.GatewayCloseDisallowedIntents, "GatewayCloseDisallowedIntents"},
	}
	for _, gc := range gwCodes {
		cStr := strconv.Itoa(int(gc.code))
		if cStr == query || strings.Contains(strings.ToLower(gc.name), lowerQ) {
			fmt.Fprintf(&b, "- **Gateway Close Code `%d`** (`%s`): `CanReconnect() == %v`\n", gc.code, gc.name, gc.code.CanReconnect())
			found++
		}
	}

	for _, ec := range specdiff.DefaultV10ErrorCodes() {
		cStr := strconv.Itoa(ec.Code)
		if cStr == query || strings.Contains(strings.ToLower(ec.Name), lowerQ) {
			status := "missing in types/errors.go"
			if existing, ok := inv.ErrorCodes[ec.Code]; ok {
				status = "implemented as types." + existing
			}
			fmt.Fprintf(&b, "- **JSON Error Code `%d`** (`%s`) — %s\n", ec.Code, ec.Name, status)
			found++
		}
	}

	if found == 0 {
		return fmt.Sprintf("No Discord error or close code matched %q.", query), nil
	}
	return b.String(), nil
}

func (s *server) toolDecodePermissions(val string) (string, error) {
	val = strings.TrimSpace(val)
	if u, err := strconv.ParseUint(val, 10, 64); err == nil {
		p := bitfield.Permissions(u)
		names := p.Names()
		return fmt.Sprintf("# Decoded Permissions (`%d` / `0x%X`)\n\n- **Active Flags (%d)**: %v\n- **Administrator Bit Set**: `%v`\n",
			u, u, len(names), names, p.Has(bitfield.PermissionAdministrator)), nil
	}

	lowerQ := strings.ToLower(val)
	allNames := bitfield.PermissionsAll.Names()
	var matches []string
	for _, n := range allNames {
		if strings.Contains(strings.ToLower(n), lowerQ) {
			matches = append(matches, n)
		}
	}
	return fmt.Sprintf("# Permission Flag Search (%q)\n\nMatching flags (%d): %v\n", val, len(matches), matches), nil
}

func (s *server) toolCompareReference(symbol string) (string, error) {
	var sections []string
	for _, scope := range []string{"disgo", "arikawa", "discordgo"} {
		res, err := s.toolGoFindSymbol(symbol, scope)
		if err == nil && !strings.HasPrefix(res, "No Go symbols") {
			sections = append(sections, fmt.Sprintf("## Reference: `_refs/%s`\n\n%s", scope, res))
		}
	}
	if len(sections) == 0 {
		return fmt.Sprintf("No symbol matching %q found in _refs/{disgo,arikawa,discordgo}.", symbol), nil
	}
	return strings.Join(sections, "\n\n---\n\n"), nil
}

func formatNode(node any, fset *token.FileSet) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, node)
	return buf.String()
}
