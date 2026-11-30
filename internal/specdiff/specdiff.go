// Package specdiff inspects the discordgox workspace using go/ast and compares
// implemented REST v10 routes, client methods, Discord JSON error codes, and
// Gateway v10 dispatch events against either an OpenAPI v10 JSON specification
// or the built-in Discord API v10 reference catalog.
package specdiff

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
)

// EndpointSpec describes a single Discord REST API v10 endpoint in the catalog.
type EndpointSpec struct {
	Domain      string `json:"domain"`
	Name        string `json:"name"`
	Method      string `json:"method"`
	BucketRoute string `json:"bucket_route"`
}

// ErrorCodeSpec describes a documented Discord API v10 JSON error code.
type ErrorCodeSpec struct {
	Code int    `json:"code"`
	Name string `json:"name"`
}

// Catalog holds the reference Discord API v10 endpoints, error codes, and Gateway events.
type Catalog struct {
	Endpoints     []EndpointSpec  `json:"endpoints"`
	ErrorCodes    []ErrorCodeSpec `json:"error_codes"`
	GatewayEvents []string        `json:"gateway_events"`
}

// WorkspaceInventory contains the symbols extracted via AST from the discordgox repository.
type WorkspaceInventory struct {
	RESTMethods       []string        `json:"rest_methods"`
	RouteBuilders     []string        `json:"route_builders"`
	ImplementedRoutes map[string]bool `json:"implemented_routes"` // "METHOD /normalized/path"
	ErrorCodes        map[int]string  `json:"error_codes"`        // code -> constant name
	GatewayEvents     map[string]bool `json:"gateway_events"`     // "GUILD_CREATE" -> true
}

// DiffReport summarizes the coverage and missing items between WorkspaceInventory and Catalog.
type DiffReport struct {
	TotalSpecEndpoints     int            `json:"total_spec_endpoints"`
	MatchedSpecEndpoints   int            `json:"matched_spec_endpoints"`
	TotalRESTClientMethods int            `json:"total_rest_client_methods"`
	MissingEndpoints       []EndpointSpec `json:"missing_endpoints,omitzero"`

	TotalSpecErrorCodes   int             `json:"total_spec_error_codes"`
	MatchedSpecErrorCodes int             `json:"matched_spec_error_codes"`
	MissingErrorCodes     []ErrorCodeSpec `json:"missing_error_codes,omitzero"`

	TotalSpecGatewayEvents   int      `json:"total_spec_gateway_events"`
	MatchedSpecGatewayEvents int      `json:"matched_spec_gateway_events"`
	MissingGatewayEvents     []string `json:"missing_gateway_events,omitzero"`
}

// ParseOpenAPISpec parses a Discord OpenAPI v10 JSON specification bytes into a Catalog.
// OpenAPI path parameters like `/channels/{channel_id}/messages/{message_id}` are normalized
// via rest.ParseRoute so they match discordgox's canonical bucket routes.
func ParseOpenAPISpec(raw []byte) (*Catalog, error) {
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := jsonv2.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("specdiff: unmarshal openapi json: %w", err)
	}

	var endpoints []EndpointSpec
	for rawPath, methods := range doc.Paths {
		normPath := normalizeOpenAPIPath(rawPath)
		for m := range methods {
			upper := strings.ToUpper(m)
			switch upper {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
				r := rest.ParseRoute(upper, normPath)
				endpoints = append(endpoints, EndpointSpec{
					Domain:      domainFromPath(r.BucketRoute),
					Name:        upper + " " + rawPath,
					Method:      upper,
					BucketRoute: r.BucketRoute,
				})
			}
		}
	}
	slices.SortFunc(endpoints, func(a, b EndpointSpec) int {
		if c := strings.Compare(a.BucketRoute, b.BucketRoute); c != 0 {
			return c
		}
		return strings.Compare(a.Method, b.Method)
	})
	return &Catalog{
		Endpoints:     endpoints,
		ErrorCodes:    DefaultV10ErrorCodes(),
		GatewayEvents: DefaultV10GatewayEvents(),
	}, nil
}

func normalizePlaceholderSegment(parts []string, i int, freshID string) string {
	switch {
	case i > 0 && parts[i-1] == "reactions":
		return ":reaction"
	case i > 0 && (parts[i-1] == "invites" || parts[i-1] == "templates"):
		return ":code"
	case (parts[0] == "webhooks" || parts[0] == "interactions") && i == 2:
		return ":token"
	default:
		return freshID
	}
}

func normalizeOpenAPIPath(p string) string {
	freshID := snowflake.FromTime(time.Now().UTC()).String()
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for i, seg := range parts {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			parts[i] = normalizePlaceholderSegment(parts, i, freshID)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func domainFromPath(bucketRoute string) string {
	trimmed := strings.TrimPrefix(bucketRoute, "/")
	if idx := strings.IndexByte(trimmed, '/'); idx > 0 {
		return trimmed[:idx]
	}
	if trimmed == "" {
		return "root"
	}
	return trimmed
}

// ScanWorkspace parses the Go files in workspaceRoot to build a WorkspaceInventory.
func ScanWorkspace(workspaceRoot string) (*WorkspaceInventory, error) {
	inv := &WorkspaceInventory{
		ImplementedRoutes: make(map[string]bool),
		ErrorCodes:        make(map[int]string),
		GatewayEvents:     make(map[string]bool),
	}

	if err := scanRESTPackage(filepath.Join(workspaceRoot, "rest"), inv); err != nil {
		return nil, err
	}
	if err := scanTypesErrorCodes(filepath.Join(workspaceRoot, "types", "errors.go"), inv); err != nil {
		return nil, err
	}
	if err := scanGatewayEvents(workspaceRoot, inv); err != nil {
		return nil, err
	}

	slices.Sort(inv.RESTMethods)
	slices.Sort(inv.RouteBuilders)
	return inv, nil
}

func scanRESTPackage(restDir string, inv *WorkspaceInventory) error {
	entries, err := os.ReadDir(restDir)
	if err != nil {
		return fmt.Errorf("specdiff: read rest dir: %w", err)
	}

	fset := token.NewFileSet()
	// Map of Route* helper name -> sample path template
	routeBuilderPaths := make(map[string]string)
	// Map of Route* helper name -> fixed HTTP method (or "" if method is a param)
	routeBuilderMethods := make(map[string]string)

	var parsedFiles []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fullPath := filepath.Join(restDir, name)
		af, err := parser.ParseFile(fset, fullPath, nil, 0)
		if err != nil {
			return fmt.Errorf("specdiff: parse %s: %w", fullPath, err)
		}
		parsedFiles = append(parsedFiles, af)
	}

	// Pass 1: discover Route* functions and their path templates.
	for _, af := range parsedFiles {
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name == nil {
				continue
			}
			fname := fn.Name.Name
			if !strings.HasPrefix(fname, "Route") {
				continue
			}
			inv.RouteBuilders = append(inv.RouteBuilders, fname)
			method, samplePath := extractParseRouteCall(fn)
			if samplePath != "" {
				routeBuilderPaths[fname] = samplePath
				routeBuilderMethods[fname] = method
				if method != "" {
					r := rest.ParseRoute(method, samplePath)
					inv.ImplementedRoutes[r.Method+" "+r.BucketRoute] = true
				}
			}
		}
	}

	// Pass 2: discover exported methods on *Client in endpoints*.go and the Route* calls they make.
	for _, af := range parsedFiles {
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name == nil || !fn.Name.IsExported() {
				continue
			}
			if !isClientReceiver(fn.Recv) {
				continue
			}
			mname := fn.Name.Name
			if mname == "Do" || mname == "Limiter" {
				continue
			}
			inv.RESTMethods = append(inv.RESTMethods, mname)

			if fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					if strings.HasPrefix(fun.Name, "Route") {
						samplePath := routeBuilderPaths[fun.Name]
						method := routeBuilderMethods[fun.Name]
						if method == "" && len(call.Args) > 0 {
							method = resolveHTTPMethodExpr(call.Args[0])
						}
						if method != "" && samplePath != "" {
							r := rest.ParseRoute(method, samplePath)
							inv.ImplementedRoutes[r.Method+" "+r.BucketRoute] = true
						}
					} else if fun.Name == "ParseRoute" && len(call.Args) >= 2 {
						method := resolveHTTPMethodExpr(call.Args[0])
						samplePath := resolvePathTemplateExpr(call.Args[1])
						if method != "" && samplePath != "" {
							r := rest.ParseRoute(method, samplePath)
							inv.ImplementedRoutes[r.Method+" "+r.BucketRoute] = true
						}
					}
				}
				return true
			})
		}
	}

	return nil
}

func isClientReceiver(recv *ast.FieldList) bool {
	if recv == nil || len(recv.List) == 0 {
		return false
	}
	t := recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	ident, ok := t.(*ast.Ident)
	return ok && ident.Name == "Client"
}

func extractParseRouteCall(fn *ast.FuncDecl) (method, samplePath string) {
	if fn.Body == nil {
		return "", ""
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if !ok || ident.Name != "ParseRoute" || len(call.Args) < 2 {
			return true
		}
		method = resolveHTTPMethodExpr(call.Args[0])
		samplePath = resolvePathTemplateExpr(call.Args[1])
		return false
	})
	return method, samplePath
}

func resolveHTTPMethodExpr(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, _ := strconv.Unquote(e.Value)
			return strings.ToUpper(s)
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "http" {
			switch e.Sel.Name {
			case "MethodGet":
				return "GET"
			case "MethodPost":
				return "POST"
			case "MethodPut":
				return "PUT"
			case "MethodPatch":
				return "PATCH"
			case "MethodDelete":
				return "DELETE"
			}
		}
	}
	return ""
}

func resolvePathTemplateExpr(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, _ := strconv.Unquote(e.Value)
			return replaceFmtVerbs(s)
		}
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(e.Args) >= 1 {
				if lit, ok := e.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, _ := strconv.Unquote(lit.Value)
					return replaceFmtVerbs(s)
				}
			}
		}
	}
	return ""
}

func replaceFmtVerbs(format string) string {
	freshID := snowflake.FromTime(time.Now().UTC()).String()
	parts := strings.Split(strings.TrimPrefix(format, "/"), "/")
	for i, seg := range parts {
		if strings.Contains(seg, "%") {
			parts[i] = normalizePlaceholderSegment(parts, i, freshID)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func scanTypesErrorCodes(errorsFile string, inv *WorkspaceInventory) error {
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, errorsFile, nil, 0)
	if err != nil {
		return fmt.Errorf("specdiff: parse %s: %w", errorsFile, err)
	}

	for _, decl := range af.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, nameIdent := range vs.Names {
				if !strings.HasPrefix(nameIdent.Name, "ErrCode") || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.INT {
					v, err := strconv.Atoi(lit.Value)
					if err == nil {
						inv.ErrorCodes[v] = nameIdent.Name
					}
				} else if kv, ok := evalIntExpr(vs.Values[i]); ok {
					inv.ErrorCodes[kv] = nameIdent.Name
				}
			}
		}
	}
	return nil
}

func evalIntExpr(expr ast.Expr) (int, bool) {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		v := constant.MakeFromLiteral(lit.Value, lit.Kind, 0)
		if i, ok := constant.Int64Val(v); ok {
			return int(i), true
		}
	}
	return 0, false
}

func scanGatewayEvents(workspaceRoot string, inv *WorkspaceInventory) error {
	var filesToScan []string
	rootEntries, err := os.ReadDir(workspaceRoot)
	if err != nil {
		return err
	}
	for _, e := range rootEntries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "events") && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			filesToScan = append(filesToScan, filepath.Join(workspaceRoot, e.Name()))
		}
	}
	stateFile := filepath.Join(workspaceRoot, "cache", "state.go")
	if _, err := os.Stat(stateFile); err == nil {
		filesToScan = append(filesToScan, stateFile)
	}

	fset := token.NewFileSet()
	for _, fpath := range filesToScan {
		af, err := parser.ParseFile(fset, fpath, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(af, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, expr := range cc.List {
				if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, err := strconv.Unquote(lit.Value)
					if err == nil && isUpperSnakeEvent(s) {
						inv.GatewayEvents[s] = true
					}
				}
			}
			return true
		})
	}
	return nil
}

func isUpperSnakeEvent(s string) bool {
	if len(s) < 4 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// Compare compares a WorkspaceInventory against a reference Catalog.
func Compare(inv *WorkspaceInventory, cat *Catalog) *DiffReport {
	if cat == nil {
		cat = DefaultV10Catalog()
	}
	rep := &DiffReport{
		TotalSpecEndpoints:     len(cat.Endpoints),
		TotalRESTClientMethods: len(inv.RESTMethods),
		TotalSpecErrorCodes:    len(cat.ErrorCodes),
		TotalSpecGatewayEvents: len(cat.GatewayEvents),
	}

	for _, ep := range cat.Endpoints {
		key := ep.Method + " " + ep.BucketRoute
		if inv.ImplementedRoutes[key] {
			rep.MatchedSpecEndpoints++
		} else {
			rep.MissingEndpoints = append(rep.MissingEndpoints, ep)
		}
	}

	for _, ec := range cat.ErrorCodes {
		if _, ok := inv.ErrorCodes[ec.Code]; ok {
			rep.MatchedSpecErrorCodes++
		} else {
			rep.MissingErrorCodes = append(rep.MissingErrorCodes, ec)
		}
	}

	for _, ev := range cat.GatewayEvents {
		if inv.GatewayEvents[ev] {
			rep.MatchedSpecGatewayEvents++
		} else {
			rep.MissingGatewayEvents = append(rep.MissingGatewayEvents, ev)
		}
	}

	return rep
}

// DefaultV10Catalog returns the built-in Discord API v10 reference catalog.
func DefaultV10Catalog() *Catalog {
	return &Catalog{
		Endpoints:     DefaultV10Endpoints(),
		ErrorCodes:    DefaultV10ErrorCodes(),
		GatewayEvents: DefaultV10GatewayEvents(),
	}
}

// DefaultV10Endpoints returns the reference list of Discord REST API v10 endpoints.
func DefaultV10Endpoints() []EndpointSpec {
	raw := []struct {
		domain, name, method, path string
	}{
		// Gateway
		{"gateway", "GetGateway", "GET", "/gateway"},
		{"gateway", "GetGatewayBot", "GET", "/gateway/bot"},
		// Users
		{"users", "GetCurrentUser", "GET", "/users/@me"},
		{"users", "ModifyCurrentUser", "PATCH", "/users/@me"},
		{"users", "GetUser", "GET", "/users/:id"},
		{"users", "GetCurrentUserGuilds", "GET", "/users/@me/guilds"},
		{"users", "GetCurrentUserGuildMember", "GET", "/users/@me/guilds/:id/member"},
		{"users", "LeaveGuild", "DELETE", "/users/@me/guilds/:id"},
		{"users", "CreateDM", "POST", "/users/@me/channels"},
		// Guilds
		{"guilds", "GetGuild", "GET", "/guilds/:id"},
		{"guilds", "ModifyGuild", "PATCH", "/guilds/:id"},
		{"guilds", "DeleteGuild", "DELETE", "/guilds/:id"},
		{"guilds", "GetGuildPreview", "GET", "/guilds/:id/preview"},
		{"guilds", "GetGuildChannels", "GET", "/guilds/:id/channels"},
		{"guilds", "CreateGuildChannel", "POST", "/guilds/:id/channels"},
		{"guilds", "ModifyGuildChannelPositions", "PATCH", "/guilds/:id/channels"},
		{"guilds", "ListActiveGuildThreads", "GET", "/guilds/:id/threads/active"},
		{"guilds", "GetGuildMember", "GET", "/guilds/:id/members/:id"},
		{"guilds", "ListGuildMembers", "GET", "/guilds/:id/members"},
		{"guilds", "SearchGuildMembers", "GET", "/guilds/:id/members/search"},
		{"guilds", "AddGuildMember", "PUT", "/guilds/:id/members/:id"},
		{"guilds", "ModifyGuildMember", "PATCH", "/guilds/:id/members/:id"},
		{"guilds", "ModifyCurrentMember", "PATCH", "/guilds/:id/members/@me"},
		{"guilds", "AddGuildMemberRole", "PUT", "/guilds/:id/members/:id/roles/:id"},
		{"guilds", "RemoveGuildMemberRole", "DELETE", "/guilds/:id/members/:id/roles/:id"},
		{"guilds", "RemoveGuildMember", "DELETE", "/guilds/:id/members/:id"},
		{"guilds", "GetGuildBans", "GET", "/guilds/:id/bans"},
		{"guilds", "GetGuildBan", "GET", "/guilds/:id/bans/:id"},
		{"guilds", "CreateGuildBan", "PUT", "/guilds/:id/bans/:id"},
		{"guilds", "RemoveGuildBan", "DELETE", "/guilds/:id/bans/:id"},
		{"guilds", "BulkGuildBan", "POST", "/guilds/:id/bulk-ban"},
		{"guilds", "GetGuildRoles", "GET", "/guilds/:id/roles"},
		{"guilds", "GetGuildRole", "GET", "/guilds/:id/roles/:id"},
		{"guilds", "CreateGuildRole", "POST", "/guilds/:id/roles"},
		{"guilds", "ModifyGuildRolePositions", "PATCH", "/guilds/:id/roles"},
		{"guilds", "ModifyGuildRole", "PATCH", "/guilds/:id/roles/:id"},
		{"guilds", "DeleteGuildRole", "DELETE", "/guilds/:id/roles/:id"},
		{"guilds", "GetGuildRoleMemberCounts", "GET", "/guilds/:id/roles/member-counts"},
		{"guilds", "GetGuildPruneCount", "GET", "/guilds/:id/prune"},
		{"guilds", "BeginGuildPrune", "POST", "/guilds/:id/prune"},
		{"guilds", "GetGuildVoiceRegions", "GET", "/guilds/:id/regions"},
		{"guilds", "GetGuildInvites", "GET", "/guilds/:id/invites"},
		{"guilds", "GetGuildIntegrations", "GET", "/guilds/:id/integrations"},
		{"guilds", "DeleteGuildIntegration", "DELETE", "/guilds/:id/integrations/:id"},
		{"guilds", "GetGuildWidgetSettings", "GET", "/guilds/:id/widget"},
		{"guilds", "ModifyGuildWidget", "PATCH", "/guilds/:id/widget"},
		{"guilds", "GetGuildWidget", "GET", "/guilds/:id/widget.json"},
		{"guilds", "GetGuildVanityURL", "GET", "/guilds/:id/vanity-url"},
		{"guilds", "GetGuildWelcomeScreen", "GET", "/guilds/:id/welcome-screen"},
		{"guilds", "ModifyGuildWelcomeScreen", "PATCH", "/guilds/:id/welcome-screen"},
		{"guilds", "GetGuildOnboarding", "GET", "/guilds/:id/onboarding"},
		{"guilds", "ModifyGuildOnboarding", "PUT", "/guilds/:id/onboarding"},
		{"guilds", "ModifyCurrentUserVoiceState", "PATCH", "/guilds/:id/voice-states/@me"},
		{"guilds", "ModifyUserVoiceState", "PATCH", "/guilds/:id/voice-states/:id"},
		// Guild Templates
		{"guilds", "GetGuildTemplate", "GET", "/guilds/templates/:code"},
		{"guilds", "CreateGuildFromTemplate", "POST", "/guilds/templates/:code"},
		{"guilds", "GetGuildTemplates", "GET", "/guilds/:id/templates"},
		{"guilds", "CreateGuildTemplate", "POST", "/guilds/:id/templates"},
		{"guilds", "SyncGuildTemplate", "PUT", "/guilds/:id/templates/:code"},
		{"guilds", "ModifyGuildTemplate", "PATCH", "/guilds/:id/templates/:code"},
		{"guilds", "DeleteGuildTemplate", "DELETE", "/guilds/:id/templates/:code"},
		// Channels & Threads
		{"channels", "GetChannel", "GET", "/channels/:id"},
		{"channels", "ModifyChannel", "PATCH", "/channels/:id"},
		{"channels", "DeleteChannel", "DELETE", "/channels/:id"},
		{"channels", "EditChannelPermissions", "PUT", "/channels/:id/permissions/:id"},
		{"channels", "DeleteChannelPermission", "DELETE", "/channels/:id/permissions/:id"},
		{"channels", "GetChannelInvites", "GET", "/channels/:id/invites"},
		{"channels", "CreateChannelInvite", "POST", "/channels/:id/invites"},
		{"channels", "FollowAnnouncementChannel", "POST", "/channels/:id/followers"},
		{"channels", "TriggerTyping", "POST", "/channels/:id/typing"},
		{"channels", "GetPinnedMessages", "GET", "/channels/:id/pins"},
		{"channels", "PinMessage", "PUT", "/channels/:id/pins/:id"},
		{"channels", "UnpinMessage", "DELETE", "/channels/:id/pins/:id"},
		{"channels", "StartThreadFromMessage", "POST", "/channels/:id/messages/:id/threads"},
		{"channels", "StartThreadWithoutMessage", "POST", "/channels/:id/threads"},
		{"channels", "JoinThread", "PUT", "/channels/:id/thread-members/@me"},
		{"channels", "AddThreadMember", "PUT", "/channels/:id/thread-members/:id"},
		{"channels", "LeaveThread", "DELETE", "/channels/:id/thread-members/@me"},
		{"channels", "RemoveThreadMember", "DELETE", "/channels/:id/thread-members/:id"},
		{"channels", "GetThreadMember", "GET", "/channels/:id/thread-members/:id"},
		{"channels", "ListThreadMembers", "GET", "/channels/:id/thread-members"},
		{"channels", "ListPublicArchivedThreads", "GET", "/channels/:id/threads/archived/public"},
		{"channels", "ListPrivateArchivedThreads", "GET", "/channels/:id/threads/archived/private"},
		{"channels", "ListJoinedPrivateArchivedThreads", "GET", "/channels/:id/users/@me/threads/archived/private"},
		// Messages, Reactions & Polls
		{"channels", "GetMessages", "GET", "/channels/:id/messages"},
		{"channels", "GetMessage", "GET", "/channels/:id/messages/:id"},
		{"channels", "CreateMessage", "POST", "/channels/:id/messages"},
		{"channels", "CrosspostMessage", "POST", "/channels/:id/messages/:id/crosspost"},
		{"channels", "EditMessage", "PATCH", "/channels/:id/messages/:id"},
		{"channels", "DeleteMessage", "DELETE", "/channels/:id/messages/:id"},
		{"channels", "BulkDeleteMessages", "POST", "/channels/:id/messages/bulk-delete"},
		{"channels", "CreateReaction", "PUT", "/channels/:id/messages/:id/reactions/:reaction/@me"},
		{"channels", "DeleteOwnReaction", "DELETE", "/channels/:id/messages/:id/reactions/:reaction/@me"},
		{"channels", "DeleteUserReaction", "DELETE", "/channels/:id/messages/:id/reactions/:reaction/:id"},
		{"channels", "DeleteAllReactionsForEmoji", "DELETE", "/channels/:id/messages/:id/reactions/:reaction"},
		{"channels", "GetReactions", "GET", "/channels/:id/messages/:id/reactions/:reaction"},
		{"channels", "DeleteAllReactions", "DELETE", "/channels/:id/messages/:id/reactions"},
		{"channels", "EndPoll", "POST", "/channels/:id/polls/:id/expire"},
		{"channels", "GetPollAnswerVoters", "GET", "/channels/:id/polls/:id/answers/:id"},
		// Webhooks & Invites
		{"webhooks", "CreateWebhook", "POST", "/channels/:id/webhooks"},
		{"webhooks", "GetChannelWebhooks", "GET", "/channels/:id/webhooks"},
		{"webhooks", "GetGuildWebhooks", "GET", "/guilds/:id/webhooks"},
		{"webhooks", "GetWebhook", "GET", "/webhooks/:id"},
		{"webhooks", "GetWebhookWithToken", "GET", "/webhooks/:id/:token"},
		{"webhooks", "ModifyWebhook", "PATCH", "/webhooks/:id"},
		{"webhooks", "ModifyWebhookWithToken", "PATCH", "/webhooks/:id/:token"},
		{"webhooks", "DeleteWebhook", "DELETE", "/webhooks/:id"},
		{"webhooks", "DeleteWebhookWithToken", "DELETE", "/webhooks/:id/:token"},
		{"webhooks", "ExecuteWebhook", "POST", "/webhooks/:id/:token"},
		{"webhooks", "GetWebhookMessage", "GET", "/webhooks/:id/:token/messages/:id"},
		{"webhooks", "EditWebhookMessage", "PATCH", "/webhooks/:id/:token/messages/:id"},
		{"webhooks", "DeleteWebhookMessage", "DELETE", "/webhooks/:id/:token/messages/:id"},
		{"invites", "GetInvite", "GET", "/invites/:code"},
		{"invites", "DeleteInvite", "DELETE", "/invites/:code"},
		// Audit Log, AutoMod, Scheduled Events, Stage Instances
		{"moderation", "GetGuildAuditLog", "GET", "/guilds/:id/audit-logs"},
		{"moderation", "ListAutoModRules", "GET", "/guilds/:id/auto-moderation/rules"},
		{"moderation", "GetAutoModRule", "GET", "/guilds/:id/auto-moderation/rules/:id"},
		{"moderation", "CreateAutoModRule", "POST", "/guilds/:id/auto-moderation/rules"},
		{"moderation", "ModifyAutoModRule", "PATCH", "/guilds/:id/auto-moderation/rules/:id"},
		{"moderation", "DeleteAutoModRule", "DELETE", "/guilds/:id/auto-moderation/rules/:id"},
		{"events", "ListScheduledEvents", "GET", "/guilds/:id/scheduled-events"},
		{"events", "CreateScheduledEvent", "POST", "/guilds/:id/scheduled-events"},
		{"events", "GetScheduledEvent", "GET", "/guilds/:id/scheduled-events/:id"},
		{"events", "ModifyScheduledEvent", "PATCH", "/guilds/:id/scheduled-events/:id"},
		{"events", "DeleteScheduledEvent", "DELETE", "/guilds/:id/scheduled-events/:id"},
		{"events", "GetScheduledEventUsers", "GET", "/guilds/:id/scheduled-events/:id/users"},
		{"stage", "CreateStageInstance", "POST", "/stage-instances"},
		{"stage", "GetStageInstance", "GET", "/stage-instances/:id"},
		{"stage", "ModifyStageInstance", "PATCH", "/stage-instances/:id"},
		{"stage", "DeleteStageInstance", "DELETE", "/stage-instances/:id"},
		// Expressions: Emojis, Stickers, Soundboard
		{"expressions", "ListGuildEmojis", "GET", "/guilds/:id/emojis"},
		{"expressions", "GetGuildEmoji", "GET", "/guilds/:id/emojis/:id"},
		{"expressions", "CreateGuildEmoji", "POST", "/guilds/:id/emojis"},
		{"expressions", "ModifyGuildEmoji", "PATCH", "/guilds/:id/emojis/:id"},
		{"expressions", "DeleteGuildEmoji", "DELETE", "/guilds/:id/emojis/:id"},
		{"expressions", "ListApplicationEmojis", "GET", "/applications/:id/emojis"},
		{"expressions", "GetApplicationEmoji", "GET", "/applications/:id/emojis/:id"},
		{"expressions", "CreateApplicationEmoji", "POST", "/applications/:id/emojis"},
		{"expressions", "ModifyApplicationEmoji", "PATCH", "/applications/:id/emojis/:id"},
		{"expressions", "DeleteApplicationEmoji", "DELETE", "/applications/:id/emojis/:id"},
		{"expressions", "GetSticker", "GET", "/stickers/:id"},
		{"expressions", "ListStickerPacks", "GET", "/sticker-packs"},
		{"expressions", "ListGuildStickers", "GET", "/guilds/:id/stickers"},
		{"expressions", "GetGuildSticker", "GET", "/guilds/:id/stickers/:id"},
		{"expressions", "CreateGuildSticker", "POST", "/guilds/:id/stickers"},
		{"expressions", "ModifyGuildSticker", "PATCH", "/guilds/:id/stickers/:id"},
		{"expressions", "DeleteGuildSticker", "DELETE", "/guilds/:id/stickers/:id"},
		{"expressions", "SendSoundboardSound", "POST", "/channels/:id/send-soundboard-sound"},
		{"expressions", "ListDefaultSoundboardSounds", "GET", "/soundboard-default-sounds"},
		{"expressions", "ListGuildSoundboardSounds", "GET", "/guilds/:id/soundboard-sounds"},
		{"expressions", "GetGuildSoundboardSound", "GET", "/guilds/:id/soundboard-sounds/:id"},
		{"expressions", "CreateGuildSoundboardSound", "POST", "/guilds/:id/soundboard-sounds"},
		{"expressions", "ModifyGuildSoundboardSound", "PATCH", "/guilds/:id/soundboard-sounds/:id"},
		{"expressions", "DeleteGuildSoundboardSound", "DELETE", "/guilds/:id/soundboard-sounds/:id"},
		// Application Commands, Interactions, Applications & Monetization
		{"applications", "GetGlobalCommands", "GET", "/applications/:id/commands"},
		{"applications", "CreateGlobalCommand", "POST", "/applications/:id/commands"},
		{"applications", "GetGlobalCommand", "GET", "/applications/:id/commands/:id"},
		{"applications", "EditGlobalCommand", "PATCH", "/applications/:id/commands/:id"},
		{"applications", "DeleteGlobalCommand", "DELETE", "/applications/:id/commands/:id"},
		{"applications", "BulkOverwriteGlobalCommands", "PUT", "/applications/:id/commands"},
		{"applications", "GetGuildCommands", "GET", "/applications/:id/guilds/:id/commands"},
		{"applications", "CreateGuildCommand", "POST", "/applications/:id/guilds/:id/commands"},
		{"applications", "GetGuildCommand", "GET", "/applications/:id/guilds/:id/commands/:id"},
		{"applications", "EditGuildCommand", "PATCH", "/applications/:id/guilds/:id/commands/:id"},
		{"applications", "DeleteGuildCommand", "DELETE", "/applications/:id/guilds/:id/commands/:id"},
		{"applications", "BulkOverwriteGuildCommands", "PUT", "/applications/:id/guilds/:id/commands"},
		{"applications", "ListGuildCommandPermissions", "GET", "/applications/:id/guilds/:id/commands/permissions"},
		{"applications", "GetGuildCommandPermissions", "GET", "/applications/:id/guilds/:id/commands/:id/permissions"},
		{"applications", "EditGuildCommandPermissions", "PUT", "/applications/:id/guilds/:id/commands/:id/permissions"},
		{"interactions", "CreateInteractionResponse", "POST", "/interactions/:id/:token/callback"},
		{"applications", "GetCurrentApplication", "GET", "/applications/@me"},
		{"applications", "EditCurrentApplication", "PATCH", "/applications/@me"},
		{"applications", "GetApplicationRoleConnectionMetadata", "GET", "/applications/:id/role-connections/metadata"},
		{"applications", "UpdateApplicationRoleConnectionMetadata", "PUT", "/applications/:id/role-connections/metadata"},
		{"monetization", "ListSKUs", "GET", "/applications/:id/skus"},
		{"monetization", "ListEntitlements", "GET", "/applications/:id/entitlements"},
		{"monetization", "GetEntitlement", "GET", "/applications/:id/entitlements/:id"},
		{"monetization", "ConsumeEntitlement", "POST", "/applications/:id/entitlements/:id/consume"},
		{"monetization", "CreateTestEntitlement", "POST", "/applications/:id/entitlements"},
		{"monetization", "DeleteTestEntitlement", "DELETE", "/applications/:id/entitlements/:id"},
		{"monetization", "ListSKUSubscriptions", "GET", "/skus/:id/subscriptions"},
		{"monetization", "GetSKUSubscription", "GET", "/skus/:id/subscriptions/:id"},
		{"voice", "ListVoiceRegions", "GET", "/voice/regions"},
	}

	out := make([]EndpointSpec, len(raw))
	for i, item := range raw {
		out[i] = EndpointSpec{
			Domain:      item.domain,
			Name:        item.name,
			Method:      item.method,
			BucketRoute: item.path,
		}
	}
	return out
}

// DefaultV10ErrorCodes returns the reference Discord API v10 JSON error codes.
func DefaultV10ErrorCodes() []ErrorCodeSpec {
	return []ErrorCodeSpec{
		{0, "ErrCodeGeneralError"},
		{10001, "ErrCodeUnknownAccount"},
		{10002, "ErrCodeUnknownApplication"},
		{10003, "ErrCodeUnknownChannel"},
		{10004, "ErrCodeUnknownGuild"},
		{10005, "ErrCodeUnknownIntegration"},
		{10006, "ErrCodeUnknownInvite"},
		{10007, "ErrCodeUnknownMember"},
		{10008, "ErrCodeUnknownMessage"},
		{10009, "ErrCodeUnknownOverwrite"},
		{10011, "ErrCodeUnknownRole"},
		{10012, "ErrCodeUnknownToken"},
		{10013, "ErrCodeUnknownUser"},
		{10014, "ErrCodeUnknownEmoji"},
		{10015, "ErrCodeUnknownWebhook"},
		{10020, "ErrCodeUnknownSession"},
		{10026, "ErrCodeUnknownBan"},
		{10027, "ErrCodeUnknownSKU"},
		{10029, "ErrCodeUnknownEntitlement"},
		{10057, "ErrCodeUnknownGuildTemplate"},
		{10060, "ErrCodeUnknownSticker"},
		{10061, "ErrCodeUnknownStickerPack"},
		{10062, "ErrCodeUnknownInteraction"},
		{10063, "ErrCodeUnknownApplicationCommand"},
		{10065, "ErrCodeUnknownVoiceState"},
		{10066, "ErrCodeUnknownApplicationCommandPermissions"},
		{10067, "ErrCodeUnknownStageInstance"},
		{10069, "ErrCodeUnknownGuildWelcomeScreen"},
		{10070, "ErrCodeUnknownGuildScheduledEvent"},
		{10071, "ErrCodeUnknownGuildScheduledEventUser"},
		{10087, "ErrCodeUnknownTag"},
		{10097, "ErrCodeUnknownSound"},
		{20001, "ErrCodeBotsCannotUseEndpoint"},
		{20002, "ErrCodeOnlyBotsCanUseEndpoint"},
		{20016, "ErrCodeSlowmodeRateLimit"},
		{20028, "ErrCodeChannelWriteRateLimit"},
		{20029, "ErrCodeServerWriteRateLimit"},
		{30001, "ErrCodeMaximumGuildsReached"},
		{30003, "ErrCodeMaximumPinsReached"},
		{30005, "ErrCodeMaximumGuildRolesReached"},
		{30007, "ErrCodeMaximumWebhooksReached"},
		{30008, "ErrCodeMaximumEmojisReached"},
		{30010, "ErrCodeTooManyReactions"},
		{30013, "ErrCodeMaximumGuildChannelsReached"},
		{30015, "ErrCodeMaximumAttachmentsReached"},
		{30016, "ErrCodeMaximumInvitesReached"},
		{30032, "ErrCodeMaximumApplicationCommandsReached"},
		{30033, "ErrCodeMaximumThreadParticipantsReached"},
		{30038, "ErrCodeMaximumUncompletedGuildScheduledEventsReached"},
		{30039, "ErrCodeMaximumStickersReached"},
		{30045, "ErrCodeMaximumSoundboardSoundsReached"},
		{40001, "ErrCodeUnauthorized"},
		{40005, "ErrCodeRequestEntityTooLarge"},
		{40007, "ErrCodeUserBannedFromGuild"},
		{40032, "ErrCodeTargetUserNotConnectedToVoice"},
		{40033, "ErrCodeMessageAlreadyCrossposted"},
		{40060, "ErrCodeInteractionAlreadyAcknowledged"},
		{40062, "ErrCodeServiceResourceRateLimited"},
		{40094, "ErrCodeInteractionMaxFollowUpMessagesReached"},
		{50001, "ErrCodeMissingAccess"},
		{50002, "ErrCodeInvalidAccountType"},
		{50003, "ErrCodeCannotExecuteActionOnDMChannel"},
		{50005, "ErrCodeCannotEditFromAnotherUser"},
		{50006, "ErrCodeCannotSendEmptyMessage"},
		{50007, "ErrCodeCannotSendMessagesToUser"},
		{50008, "ErrCodeCannotSendMessagesInNonTextChannel"},
		{50013, "ErrCodeMissingPermissions"},
		{50014, "ErrCodeInvalidAuthenticationToken"},
		{50016, "ErrCodeTooFewOrTooManyMessagesToDelete"},
		{50020, "ErrCodeInviteCodeInvalidOrTaken"},
		{50027, "ErrCodeInvalidWebhookToken"},
		{50028, "ErrCodeInvalidRole"},
		{50034, "ErrCodeMessageTooOldForBulkDelete"},
		{50035, "ErrCodeInvalidFormBody"},
		{50041, "ErrCodeInvalidAPIVersion"},
		{50045, "ErrCodeFileTooLarge"},
		{50046, "ErrCodeInvalidFileUploaded"},
		{50074, "ErrCodeCannotDeleteCommunityRequiredChannel"},
		{50081, "ErrCodeInvalidStickerSent"},
		{50083, "ErrCodeOperationOnArchivedThread"},
		{50109, "ErrCodeInvalidRequestBodyJSON"},
		{90001, "ErrCodeReactionBlocked"},
		{90002, "ErrCodeUserCannotUseBurstReactions"},
		{130000, "ErrCodeAPIResourceOverloaded"},
		{150006, "ErrCodeStageAlreadyOpen"},
		{160004, "ErrCodeThreadAlreadyCreatedForMessage"},
		{160005, "ErrCodeThreadLocked"},
		{160006, "ErrCodeMaximumActiveThreadsReached"},
		{200000, "ErrCodeMessageBlockedByAutoMod"},
		{200001, "ErrCodeTitleBlockedByAutoMod"},
		{500000, "ErrCodeFailedToBanUsers"},
		{520000, "ErrCodePollVotingBlocked"},
		{520001, "ErrCodePollExpired"},
		{520002, "ErrCodeInvalidChannelTypeForPollCreation"},
		{520003, "ErrCodeCannotEditPollMessage"},
		{520006, "ErrCodeCannotExpireNonPollMessage"},
	}
}

// DefaultV10GatewayEvents returns the Discord Gateway v10 dispatch event names.
func DefaultV10GatewayEvents() []string {
	return []string{
		"READY",
		"RESUMED",
		"APPLICATION_COMMAND_PERMISSIONS_UPDATE",
		"AUTO_MODERATION_RULE_CREATE",
		"AUTO_MODERATION_RULE_UPDATE",
		"AUTO_MODERATION_RULE_DELETE",
		"AUTO_MODERATION_ACTION_EXECUTION",
		"CHANNEL_CREATE",
		"CHANNEL_UPDATE",
		"CHANNEL_DELETE",
		"CHANNEL_PINS_UPDATE",
		"THREAD_CREATE",
		"THREAD_UPDATE",
		"THREAD_DELETE",
		"THREAD_LIST_SYNC",
		"THREAD_MEMBER_UPDATE",
		"THREAD_MEMBERS_UPDATE",
		"ENTITLEMENT_CREATE",
		"ENTITLEMENT_UPDATE",
		"ENTITLEMENT_DELETE",
		"GUILD_CREATE",
		"GUILD_UPDATE",
		"GUILD_DELETE",
		"GUILD_AUDIT_LOG_ENTRY_CREATE",
		"GUILD_BAN_ADD",
		"GUILD_BAN_REMOVE",
		"GUILD_EMOJIS_UPDATE",
		"GUILD_STICKERS_UPDATE",
		"GUILD_INTEGRATIONS_UPDATE",
		"GUILD_MEMBER_ADD",
		"GUILD_MEMBER_REMOVE",
		"GUILD_MEMBER_UPDATE",
		"GUILD_MEMBERS_CHUNK",
		"GUILD_ROLE_CREATE",
		"GUILD_ROLE_UPDATE",
		"GUILD_ROLE_DELETE",
		"GUILD_SCHEDULED_EVENT_CREATE",
		"GUILD_SCHEDULED_EVENT_UPDATE",
		"GUILD_SCHEDULED_EVENT_DELETE",
		"GUILD_SCHEDULED_EVENT_USER_ADD",
		"GUILD_SCHEDULED_EVENT_USER_REMOVE",
		"GUILD_SOUNDBOARD_SOUND_CREATE",
		"GUILD_SOUNDBOARD_SOUND_UPDATE",
		"GUILD_SOUNDBOARD_SOUND_DELETE",
		"GUILD_SOUNDBOARD_SOUNDS_UPDATE",
		"SOUNDBOARD_SOUNDS",
		"INTEGRATION_CREATE",
		"INTEGRATION_UPDATE",
		"INTEGRATION_DELETE",
		"INTERACTION_CREATE",
		"INVITE_CREATE",
		"INVITE_DELETE",
		"MESSAGE_CREATE",
		"MESSAGE_UPDATE",
		"MESSAGE_DELETE",
		"MESSAGE_DELETE_BULK",
		"MESSAGE_REACTION_ADD",
		"MESSAGE_REACTION_REMOVE",
		"MESSAGE_REACTION_REMOVE_ALL",
		"MESSAGE_REACTION_REMOVE_EMOJI",
		"MESSAGE_POLL_VOTE_ADD",
		"MESSAGE_POLL_VOTE_REMOVE",
		"PRESENCE_UPDATE",
		"STAGE_INSTANCE_CREATE",
		"STAGE_INSTANCE_UPDATE",
		"STAGE_INSTANCE_DELETE",
		"SUBSCRIPTION_CREATE",
		"SUBSCRIPTION_UPDATE",
		"SUBSCRIPTION_DELETE",
		"TYPING_START",
		"USER_UPDATE",
		"VOICE_CHANNEL_EFFECT_SEND",
		"VOICE_STATE_UPDATE",
		"VOICE_SERVER_UPDATE",
		"WEBHOOKS_UPDATE",
	}
}
