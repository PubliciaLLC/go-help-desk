package server

// docs/api/openapi.yaml is hand-written. These tests are what keep it honest:
// they build the real router, walk it, and fail when the spec and the code
// disagree about which routes exist, which handler serves each one, or who may
// call it. When they disagree the code is right and the spec is what changes,
// unless the code is the bug, in which case the test has done its job anyway.
//
// No database: the router is built by New with nil for almost every service.
// Building it touches only the two collaborators routeOnlyServer supplies, and
// nothing here serves a request through a handler: the auth probe runs each
// route's own middleware in front of a sentinel instead.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"go.yaml.in/yaml/v3"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/version"
)

// specFile is relative to this package's directory, which is where go test
// runs it.
var specFile = filepath.Join("..", "..", "..", "docs", "api", "openapi.yaml")

// specExcludedRoutes are routes the router serves that the spec deliberately
// does not describe, each with the reason. A stale entry fails the test.
var specExcludedRoutes = map[string]string{}

// specOnlyRoutes are operations the spec describes that this router does not
// serve because they are mounted elsewhere (cmd/server's ServeMux), each with
// the reason. A stale entry fails the test.
var specOnlyRoutes = map[string]string{
	"GET /.well-known/oauth-protected-resource":         specOAuthRoot,
	"GET /.well-known/oauth-protected-resource/mcp":     specOAuthRoot,
	"GET /.well-known/oauth-protected-resource/mcp/sse": specOAuthRoot,
	"GET /.well-known/oauth-authorization-server":       specOAuthRoot,
	"POST /oauth/register":                              specOAuthRoot,
	"GET /oauth/authorize":                              specOAuthRoot,
	"POST /oauth/token":                                 specOAuthRoot,
	"POST /oauth/revoke":                                specOAuthRoot,
}

// specOAuthRoot is why the MCP connection endpoints are specOnlyRoutes: they are
// served by OAuthHandler on the root mux (NewRootMux), beside /api and /mcp, and
// answer in the RFC 6749 error shape. TestOAuthHandler_RoutesAreTheSpec holds the two
// lists to each other.
const specOAuthRoot = "served by OAuthHandler on the root mux, outside /api"

var specMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// specRoles is every session role, in the order x-ghd-roles lists them.
var specRoles = []string{string(user.RoleAdmin), string(user.RoleStaff), string(user.RoleUser)}

// The Authorization prefixes the security schemes document. The probe sends
// the first two, so a wrong one fails test 3; the guest one is checked by
// TestOpenAPISpec_FrameMatchesCode.
const (
	apiKeyPrefix = "ApiKey "
	bearerPrefix = "Bearer "
	guestPrefix  = "Guest "
)

// ── loading ────────────────────────────────────────────────────────────────

type specDoc struct {
	root map[string]any
	ops  map[string]specOp // "GET /api/v1/x"
}

type specOp struct {
	path, method string
	item, op     map[string]any
	line         int
}

// String names the operation in a failure message: where it is, what it
// is, and its operationId.
func (o specOp) String() string {
	id, _ := o.op["operationId"].(string)
	return fmt.Sprintf("line %d %s %s (%s)", o.line, o.method, o.path, id)
}

func loadSpec(t *testing.T) specDoc {
	t.Helper()
	raw, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatalf("reading the API spec: %v", err)
	}
	var root map[string]any
	// Unmarshal into a map refuses a duplicated key, which is the merge
	// mistake most likely to lose an operation silently.
	if err := yaml.Unmarshal(raw, &root); err != nil {
		t.Fatalf("%s does not parse: %v", specFile, err)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		t.Fatalf("%s does not parse: %v", specFile, err)
	}
	lines := pathLines(&node)

	doc := specDoc{root: root, ops: map[string]specOp{}}
	paths, _ := root["paths"].(map[string]any)
	for p, v := range paths {
		item, _ := v.(map[string]any)
		for _, m := range specMethods {
			op, ok := item[m].(map[string]any)
			if !ok {
				continue
			}
			key := strings.ToUpper(m) + " " + p
			line := lines[key]
			if line == 0 {
				line = lines[p]
			}
			doc.ops[key] = specOp{path: p, method: strings.ToUpper(m), item: item, op: op, line: line}
		}
	}
	return doc
}

// pathLines maps each key under paths: to its line, and each operation,
// "GET /api/v1/x", to the line of its method key, for messages.
func pathLines(n *yaml.Node) map[string]int {
	out := map[string]int{}
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "paths" {
			continue
		}
		ps := n.Content[i+1]
		for j := 0; j+1 < len(ps.Content); j += 2 {
			p := ps.Content[j].Value
			out[p] = ps.Content[j].Line
			item := ps.Content[j+1]
			for k := 0; k+1 < len(item.Content); k += 2 {
				out[strings.ToUpper(item.Content[k].Value)+" "+p] = item.Content[k].Line
			}
		}
	}
	return out
}

// ── the router ─────────────────────────────────────────────────────────────

type walkedRoute struct {
	method, path, handler string
	mws                   []func(http.Handler) http.Handler
}

// probeSessionStore answers Get from the X-Probe-Session header, "role:mfa"
// or "role:nomfa", so the auth probe can present any session it likes. A third
// part, "role:mfa:stale", is a session whose proof of identity is older than
// the step-up window (C-02); without it the proof is fresh, so a route behind
// RequireRecentAuth is admitted like any other and the probe measures who may
// call it, not whether this session is recent.
type probeSessionStore struct{ SessionStore }

func (probeSessionStore) Get(r *http.Request, name string) (*sessions.Session, error) {
	s := sessions.NewSession(nil, name)
	parts := strings.Split(r.Header.Get("X-Probe-Session"), ":")
	if len(parts) < 2 {
		return s, nil // IsNew: no session
	}
	role, mfa := parts[0], parts[1]
	provedAt := time.Now()
	if len(parts) > 2 && parts[2] == "stale" {
		provedAt = provedAt.Add(-2 * auth.RecentAuthWindow)
	}
	s.IsNew = false
	// A half-signed-in session needs a live deadline: without one it counts as
	// saved before the upgrade and is expired (#452), which would turn every
	// "nomfa" probe into "no session".
	s.Values[auth.SessionDataKey] = auth.SessionData{
		UserID: uuid.New(), Role: user.Role(role), MFAPassed: mfa == "mfa",
		PendingUntil: time.Now().Add(time.Hour),
		ProvedAt:     provedAt,
	}
	return s, nil
}

type probeOAuthClients struct{}

// GetWithUser is what BearerAuth calls (#420): the client and the staff-role
// service user it acts as.
func (probeOAuthClients) GetWithUser(_ context.Context, id string) (auth.OAuthClient, user.User, error) {
	if id != "probe" {
		return auth.OAuthClient{}, user.User{}, auth.ErrNotFound
	}
	return auth.OAuthClient{ClientID: id}, user.User{ID: uuid.New(), DisplayName: "probe", Role: user.RoleStaff, ServiceAccount: true}, nil
}

type probeKey struct {
	role   user.Role
	scopes []string
}

const probeJWTSecret = "openapi-probe-secret"

// routeOnlyServer is New with no database. New dereferences exactly two of
// its collaborators while building: tickets (SetClosedReopenPolicy) and the
// OAuth client lookup (a method value). Everything else is captured, not
// called, until a request reaches it.
func routeOnlyServer(keys map[string]probeKey) *Server {
	lookup := authmw.APIKeyAuthFunc(func(_ context.Context, hashed string) (auth.APIKey, user.User, bool, error) {
		k, ok := keys[hashed]
		if !ok {
			return auth.APIKey{}, user.User{}, false, nil
		}
		return auth.APIKey{Scopes: k.scopes}, user.User{ID: uuid.New(), Role: k.role}, true, nil
	})
	return New(&config.Config{JWTSecret: probeJWTSecret}, probeSessionStore{}, nil, &ticket.Service{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, lookup, probeOAuthClients{}, nil, nil, nil, nil)
}

var chiParamRegexp = regexp.MustCompile(`\{([^}:]+):[^}]*\}`)

// canonicalPath is how a chi pattern is spelled in the spec: no trailing
// slash (a sub-router's "/" root answers both ways) and no regexp in a param.
func canonicalPath(p string) string {
	p = chiParamRegexp.ReplaceAllString(p, "{$1}")
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

func funcName(f any) string {
	return runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
}

var handlerName = regexp.MustCompile(`\.\(\*Server\)\.(\w+)-fm$`)

func walkRouter(t *testing.T, s *Server) map[string]walkedRoute {
	t.Helper()
	out := map[string]walkedRoute{}
	err := chi.Walk(s.router, func(method, route string, h http.Handler, mws ...func(http.Handler) http.Handler) error {
		p := canonicalPath(route)
		key := method + " " + p
		if _, dup := out[key]; dup {
			return fmt.Errorf("%s is registered twice once trailing slashes are ignored", key)
		}
		name := funcName(h)
		if m := handlerName.FindStringSubmatch(name); m != nil {
			name = m[1]
		}
		out[key] = walkedRoute{method: method, path: p, handler: name, mws: mws}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// ── test 1: the route sets agree ───────────────────────────────────────────

// anyParam reduces a route key to its shape, so a renamed parameter can be
// suggested as the closest match.
var anyParam = regexp.MustCompile(`\{[^}]*\}`)

// diffRoutes is the comparison, separate so its own behaviour is tested
// without editing the spec file (TestDiffRoutes).
func diffRoutes(router map[string]string, spec map[string]string, excluded, specOnly map[string]string) []string {
	var problems []string
	shape := func(k string) string { return anyParam.ReplaceAllString(k, "{}") }
	near := func(k string, in map[string]string) string {
		var hits []string
		for o := range in {
			if o != k && (shape(o) == shape(k) || strings.SplitN(o, " ", 2)[1] == strings.SplitN(k, " ", 2)[1]) {
				hits = append(hits, o)
			}
		}
		sort.Strings(hits)
		if len(hits) == 0 {
			return ""
		}
		return " (closest: " + strings.Join(hits, ", ") + ")"
	}
	for k, handler := range router {
		_, inSpec := spec[k]
		_, isExcluded := excluded[k]
		switch {
		case inSpec && isExcluded:
			problems = append(problems, fmt.Sprintf("%s is in specExcludedRoutes but the spec documents it; remove the exclusion", k))
		case !inSpec && !isExcluded:
			problems = append(problems, fmt.Sprintf("%s is served by %s but the spec has no operation for it; document it, or add it to specExcludedRoutes with the reason%s", k, handler, near(k, spec)))
		case inSpec && spec[k] != handler:
			problems = append(problems, fmt.Sprintf("%s: x-ghd-handler is %q but the router serves it with %s", k, spec[k], handler))
		}
	}
	for k := range spec {
		_, inRouter := router[k]
		_, isSpecOnly := specOnly[k]
		switch {
		case inRouter && isSpecOnly:
			problems = append(problems, fmt.Sprintf("%s is in specOnlyRoutes but the router serves it; remove that entry", k))
		case !inRouter && !isSpecOnly:
			problems = append(problems, fmt.Sprintf("the spec documents %s, which the router does not serve; remove it or fix the method or path (path parameters use the chi names)%s", k, near(k, router)))
		}
	}
	for k := range excluded {
		if _, ok := router[k]; !ok {
			problems = append(problems, fmt.Sprintf("specExcludedRoutes lists %s, which the router no longer serves; remove the entry", k))
		}
	}
	for k := range specOnly {
		if _, ok := spec[k]; !ok {
			problems = append(problems, fmt.Sprintf("specOnlyRoutes lists %s, which the spec does not document; remove the entry", k))
		}
	}
	sort.Strings(problems)
	return problems
}

func TestOpenAPISpec_CoversEveryRoute(t *testing.T) {
	doc := loadSpec(t)
	routes := walkRouter(t, routeOnlyServer(nil))

	router := map[string]string{}
	for k, r := range routes {
		if strings.Contains(r.path, "*") {
			if _, ok := specExcludedRoutes[k]; !ok {
				t.Errorf("%s is a wildcard route; the spec cannot describe it as written, so add it to specExcludedRoutes with the reason", k)
			}
		}
		// cmd/server/main.go mounts this router at /api/ and /health and
		// nowhere else; a route outside them is documented but unreachable.
		if !strings.HasPrefix(r.path, "/api/") && r.path != "/health" {
			t.Errorf("%s is on the router but cmd/server mounts it only at /api/ and /health, so nothing can reach it", k)
		}
		router[k] = r.handler
	}
	spec := map[string]string{}
	for k, o := range doc.ops {
		h, _ := o.op["x-ghd-handler"].(string)
		spec[k] = h
	}
	for _, p := range diffRoutes(router, spec, specExcludedRoutes, specOnlyRoutes) {
		t.Errorf("%s: %s", specFile, p)
	}
}

// The endpoints the spec documents outside /api are the ones OAuthHandler serves,
// no more and no fewer: specOnlyRoutes would otherwise let the spec describe a
// route that does not exist. The /mcp/ form of the protected resource metadata
// differs from /mcp's only in its "resource", which ends in the slash. A path of
// the spec (no trailing slash) cannot spell that form, so both walk to one key.
func TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes(t *testing.T) {
	r, ok := routeOnlyServer(nil).OAuthHandler().(chi.Routes)
	if !ok {
		t.Fatal("OAuthHandler is no longer a chi router: walk what it serves some other way")
	}
	served := map[string]bool{}
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		served[method+" "+canonicalPath(route)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for k := range specOnlyRoutes {
		if !served[k] {
			t.Errorf("specOnlyRoutes lists %s, which OAuthHandler does not serve", k)
		}
	}
	for k := range served {
		if _, ok := specOnlyRoutes[k]; !ok {
			t.Errorf("OAuthHandler serves %s and the spec does not document it: add the operation and a specOnlyRoutes entry", k)
		}
	}
}

func TestDiffRoutes(t *testing.T) {
	router := map[string]string{
		"GET /api/v1/a":                    "handleA",
		"POST /api/v1/a":                   "handleCreateA",
		"GET /api/v1/b/{id}/c/{typeId}":    "handleC",
		"DELETE /api/v1/x/{id}":            "handleX",
		"GET /api/v1/excluded":             "handleEx",
		"PATCH /api/v1/served-not-in-spec": "handleS",
	}
	cases := []struct {
		name     string
		mutate   func(spec map[string]string)
		excluded map[string]string
		specOnly map[string]string
		want     []string // substrings, one per expected problem
	}{
		{name: "in agreement", want: nil},
		{name: "operation dropped from spec", mutate: func(s map[string]string) { delete(s, "POST /api/v1/a") },
			want: []string{"POST /api/v1/a is served by handleCreateA"}},
		{name: "dead path in spec", mutate: func(s map[string]string) { s["GET /api/v1/gone"] = "handleGone" },
			want: []string{"documents GET /api/v1/gone"}},
		{name: "wrong method", mutate: func(s map[string]string) { delete(s, "DELETE /api/v1/x/{id}"); s["PUT /api/v1/x/{id}"] = "handleX" },
			want: []string{"documents PUT /api/v1/x/{id}", "DELETE /api/v1/x/{id} is served"}},
		{name: "renamed path parameter", mutate: func(s map[string]string) {
			delete(s, "GET /api/v1/b/{id}/c/{typeId}")
			s["GET /api/v1/b/{id}/c/{typeID}"] = "handleC"
		}, want: []string{"closest: GET /api/v1/b/{id}/c/{typeId}", "closest: GET /api/v1/b/{id}/c/{typeID}"}},
		{name: "wrong handler", mutate: func(s map[string]string) { s["GET /api/v1/a"] = "handleOther" },
			want: []string{`x-ghd-handler is "handleOther"`}},
		{name: "stale exclusion", excluded: map[string]string{"GET /api/v1/excluded": "x", "GET /api/v1/never": "y"},
			want: []string{"specExcludedRoutes lists GET /api/v1/never"}},
		{name: "excluded yet documented", mutate: func(s map[string]string) { s["GET /api/v1/excluded"] = "handleEx" },
			excluded: map[string]string{"GET /api/v1/excluded": "x"},
			want:     []string{"in specExcludedRoutes but the spec documents it"}},
		{name: "stale spec-only entry", specOnly: map[string]string{"GET /mcp/sse": "mounted on the ServeMux"},
			want: []string{"specOnlyRoutes lists GET /mcp/sse"}},
		{name: "spec-only yet served", specOnly: map[string]string{"GET /api/v1/a": "mounted on the ServeMux"},
			want: []string{"GET /api/v1/a is in specOnlyRoutes but the router serves it"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := map[string]string{}
			for k, v := range router {
				spec[k] = v
			}
			excluded := tc.excluded
			if excluded == nil {
				excluded = map[string]string{}
			}
			if _, ok := excluded["GET /api/v1/excluded"]; ok {
				delete(spec, "GET /api/v1/excluded")
			}
			if tc.mutate != nil {
				tc.mutate(spec)
			}
			specOnly := tc.specOnly
			if specOnly == nil {
				specOnly = map[string]string{}
			}
			got := diffRoutes(router, spec, excluded, specOnly)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d problems, want %d:\n%s", len(got), len(tc.want), strings.Join(got, "\n"))
			}
			for _, w := range tc.want {
				if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
					t.Errorf("no problem mentions %q:\n%s", w, strings.Join(got, "\n"))
				}
			}
		})
	}
}

// ── test 2: the document is well formed ────────────────────────────────────

var (
	opIDPattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	// A segment may carry one file extension (manifest.webmanifest, #708); not
	// a bare dot, so "." and ".." are still not paths.
	pathPattern    = regexp.MustCompile(`^/(?:\.?[a-z0-9-]+(?:\.[a-z0-9]+)?|\{[A-Za-z][A-Za-z0-9]*\})(?:/(?:\.?[a-z0-9-]+(?:\.[a-z0-9]+)?|\{[A-Za-z][A-Za-z0-9]*\}))*$`)
	statusPattern  = regexp.MustCompile(`^[1-5][0-9][0-9]$`)
	templateParams = regexp.MustCompile(`\{([^}]+)\}`)
	pathItemKeys   = []string{"summary", "description", "parameters"}
)

const (
	responsesPrefix = "#/components/responses/"
	ticketRefParam  = "#/components/parameters/TicketRef"
)

// refsIn lists every $ref under v.
func refsIn(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok {
			out = append(out, ref)
		}
		for _, c := range x {
			out = append(out, refsIn(c)...)
		}
	case []any:
		for _, c := range x {
			out = append(out, refsIn(c)...)
		}
	}
	return out
}

// reachableRefs is every $ref reachable from outside components, following
// each one into the component it names. A component that only refers to
// itself, or to another unused one, is not reachable.
func reachableRefs(root map[string]any) map[string]bool {
	var queue []string
	for k, v := range root {
		if k != "components" {
			queue = append(queue, refsIn(v)...)
		}
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if target, ok := resolvePointer(root, ref); ok {
			queue = append(queue, refsIn(target)...)
		}
	}
	return seen
}

// callerSentence is the first sentence of a role-restricted operation's
// description, generated from what the router measurably admits (the roles,
// whether a second factor is required, and whether a machine credential gets
// in), so the prose cannot drift from the code.
func callerSentence(roles []string, mfa, machine bool) string {
	noun := map[string]string{"admin": "administrators", "staff": "staff", "user": "reporting users"}
	var who []string
	for i := len(roles) - 1; i >= 0; i-- {
		w, ok := noun[roles[i]]
		if !ok {
			w = fmt.Sprintf("%q", roles[i]) // not a role; the caller reports it
		}
		who = append(who, w)
	}
	if len(who) == 0 {
		return ""
	}
	s := who[len(who)-1]
	if len(who) > 1 {
		s = strings.Join(who[:len(who)-1], ", ") + " and " + s
	}
	s = strings.ToUpper(s[:1]) + s[1:] + " only"
	if !machine {
		s += ", in a signed-in session"
	}
	if mfa {
		s += " (second factor required)"
	}
	return s + "."
}

func TestCallerSentence(t *testing.T) {
	cases := []struct {
		roles        []string
		mfa, machine bool
		want         string
	}{
		{[]string{"admin"}, true, true, "Administrators only (second factor required)."},
		{[]string{"admin", "staff"}, true, true, "Staff and administrators only (second factor required)."},
		{[]string{"admin"}, true, false, "Administrators only, in a signed-in session (second factor required)."},
		{[]string{"admin", "user"}, false, true, "Reporting users and administrators only."},
		// Not a role: no panic, and nothing a real description would match.
		{[]string{"admins"}, true, true, `"admins" only (second factor required).`},
		{nil, true, true, ""},
	}
	for _, tc := range cases {
		if got := callerSentence(tc.roles, tc.mfa, tc.machine); got != tc.want {
			t.Errorf("callerSentence(%v, %v, %v) = %q, want %q", tc.roles, tc.mfa, tc.machine, got, tc.want)
		}
	}
}

// plainTextOps are the operations that answer in text/plain, by design: the
// SAML library's own refusals (the hand-over read, the login request that could
// not be built) and the two files' 404s. The assertion consumer redirects.
// Every other error is the JSON envelope.
var plainTextOps = map[string]bool{
	"GET /api/v1/auth/saml/complete":    true,
	"GET /api/v1/auth/saml/login":       true,
	"GET /api/v1/logo":                  true,
	"GET /api/v1/branding/icons/{file}": true,
}

func TestOpenAPISpec_IsWellFormed(t *testing.T) {
	doc := loadSpec(t)
	root := doc.root
	fail := func(format string, args ...any) { t.Errorf("%s: "+format, append([]any{specFile}, args...)...) }

	if v, _ := root["openapi"].(string); !strings.HasPrefix(v, "3.1.") {
		fail("openapi is %q, want 3.1.x", root["openapi"])
	}
	info, _ := root["info"].(map[string]any)
	if s, _ := info["title"].(string); s == "" {
		fail("info.title is empty")
	}
	if s, _ := info["version"].(string); s == "" {
		fail("info.version is empty")
	}
	if _, ok := root["security"]; ok {
		fail("top-level security is not used; every operation states its own")
	}

	paths, _ := root["paths"].(map[string]any)

	// Every $ref is local and resolves, and every key is a string.
	var walk func(v any, at string)
	walk = func(v any, at string) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				if !strings.HasPrefix(ref, "#/") {
					fail("%s: $ref %q is not local", at, ref)
				} else if _, ok := resolvePointer(root, ref); !ok {
					fail("%s: $ref %q does not resolve", at, ref)
				}
				// Beside a Reference Object (anything but a schema) OpenAPI
				// 3.1 ignores every key except summary and description.
				if !strings.HasPrefix(ref, "#/components/schemas/") {
					for k := range x {
						if k != "$ref" && k != "summary" && k != "description" {
							fail("%s: %q beside $ref %q is ignored by OpenAPI 3.1", at, k, ref)
						}
					}
				}
			}
			if _, ok := x["nullable"].(bool); ok {
				fail("%s: nullable is OpenAPI 3.0; in 3.1 write type: [<type>, 'null']", at)
			}
			// C-11: an error is the envelope, as application/json. A
			// text/plain content key is for the few answers that are plain
			// text (plainTextOps), and those are not the Error schema.
			if tp, ok := x["text/plain"].(map[string]any); ok {
				if sc, _ := tp["schema"].(map[string]any); sc["$ref"] == "#/components/schemas/Error" {
					fail("%s: text/plain with the Error schema: the envelope is application/json", at)
				}
			}
			for k, c := range x {
				walk(c, at+"/"+k)
			}
		case map[any]any:
			for k, c := range x {
				if _, ok := k.(string); !ok {
					fail("%s: key %v is a %T, not a string; quote it (a status code is written '200')", at, k, k)
				}
				walk(c, fmt.Sprintf("%s/%v", at, k))
			}
		case []any:
			for i, c := range x {
				walk(c, fmt.Sprintf("%s/%d", at, i))
			}
		}
	}
	for k, v := range root {
		if k != "paths" {
			walk(v, "#/"+k)
		}
	}
	for p, v := range paths {
		item, _ := v.(map[string]any)
		for k, c := range item {
			if o, ok := doc.ops[strings.ToUpper(k)+" "+p]; ok {
				walk(c, o.String())
			} else {
				walk(c, p+" "+k)
			}
		}
	}

	// "text/plain" in prose only where an operation really answers in plain
	// text. Everywhere else it is a stale sentence about the old middleware.
	var mentions func(v any, at string)
	mentions = func(v any, at string) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				if str, ok := c.(string); ok && (k == "description" || k == "summary") && strings.Contains(str, "text/plain") {
					fail("%s: %s says text/plain; every error is the JSON envelope (only %s answer in plain text)", at, k, "the operations in plainTextOps")
				}
				mentions(c, at+"/"+k)
			}
		case map[any]any:
			for k, c := range x {
				mentions(c, fmt.Sprintf("%s/%v", at, k))
			}
		case []any:
			for i, c := range x {
				mentions(c, fmt.Sprintf("%s/%d", at, i))
			}
		}
	}
	for k, v := range root {
		if k != "paths" {
			mentions(v, "#/"+k)
		}
	}
	for key, o := range doc.ops {
		if !plainTextOps[key] {
			mentions(o.op, o.String())
		}
	}

	// Nothing defined and never used, so merged fragments leave no litter.
	reachable := reachableRefs(root)
	comps, _ := root["components"].(map[string]any)
	for kind, v := range comps {
		if kind == "securitySchemes" {
			continue // used by name, not by $ref: checked below
		}
		defs, _ := v.(map[string]any)
		for name := range defs {
			if !reachable["#/components/"+kind+"/"+name] {
				fail("components.%s.%s is never referenced from an operation", kind, name)
			}
		}
	}

	schemes, _ := comps["securitySchemes"].(map[string]any)
	usedSchemes := map[string]bool{}
	declaredTags := map[string]bool{}
	tags, _ := root["tags"].([]any)
	for _, tg := range tags {
		m, _ := tg.(map[string]any)
		name, _ := m["name"].(string)
		if declaredTags[name] {
			fail("tag %q is declared twice", name)
		}
		declaredTags[name] = true
		if d, _ := m["description"].(string); strings.TrimSpace(d) == "" {
			fail("tag %q has no description", name)
		}
	}
	usedTags := map[string]bool{}
	opIDs := map[string]string{}

	for p, v := range paths {
		if !pathPattern.MatchString(p) {
			fail("path %q is not canonical (lowercase segments, {param} names, no trailing slash)", p)
		}
		item, _ := v.(map[string]any)
		for k := range item {
			if !slices.Contains(specMethods, k) && !slices.Contains(pathItemKeys, k) {
				fail("%s: path item key %q is not allowed (no $ref, servers or extensions on path items)", p, k)
			}
		}
	}

	for key, o := range doc.ops {
		where := o.String()
		id, _ := o.op["operationId"].(string)
		switch {
		case !opIDPattern.MatchString(id):
			fail("%s: operationId %q is missing or not lowerCamelCase", where, id)
		case opIDs[id] != "":
			fail("%s: operationId %q is also used by %s", where, id, opIDs[id])
		default:
			opIDs[id] = key
		}
		if s, _ := o.op["summary"].(string); strings.TrimSpace(s) == "" || strings.HasPrefix(s, "TODO") {
			fail("%s: summary is missing", where)
		} else if !strings.HasSuffix(s, ".") {
			fail("%s: summary %q does not end with a period, as every other summary does", where, s)
		}
		for _, role := range stringList(o.op["x-ghd-roles"]) {
			if !slices.Contains(specRoles, role) {
				fail("%s: x-ghd-roles has %q, which is not a role (%s)", where, role, strings.Join(specRoles, ", "))
			}
		}
		ts, _ := o.op["tags"].([]any)
		if len(ts) != 1 {
			fail("%s: wants exactly one tag, has %d", where, len(ts))
		}
		for _, tg := range ts {
			name, _ := tg.(string)
			if !declaredTags[name] {
				fail("%s: tag %q is not declared in tags", where, name)
			}
			usedTags[name] = true
		}
		if h, _ := o.op["x-ghd-handler"].(string); h == "" {
			fail("%s: x-ghd-handler is missing", where)
		}
		sec, ok := o.op["security"].([]any)
		if !ok {
			fail("%s: security must be stated, [] for a public operation", where)
		}
		for i, req := range sec {
			m, ok := req.(map[string]any)
			if !ok {
				fail("%s: security[%d] is %v, want a map from scheme to scopes such as {sessionCookie: []}", where, i, req)
				continue
			}
			if len(m) > 1 {
				fail("%s: security[%d] names %d schemes in one requirement, which means a caller needs all of them at once; the router never requires two credentials together, so give each its own entry", where, i, len(m))
			}
			for name, scopes := range m {
				if _, ok := schemes[name]; !ok {
					fail("%s: security scheme %q is not declared", where, name)
				}
				if _, ok := scopes.([]any); !ok {
					fail("%s: security scheme %q has %v for scopes, want a list", where, name, scopes)
				}
				usedSchemes[name] = true
			}
		}

		rv, present := o.op["responses"]
		resps, isMap := rv.(map[string]any)
		if !present || (isMap && len(resps) == 0) {
			fail("%s: no responses", where)
		}
		hasSuccess := false
		for code, r := range resps {
			if !statusPattern.MatchString(code) {
				fail("%s: response %q is not a status code (no default, no ranges)", where, code)
			}
			if code < "400" {
				hasSuccess = true
			}
			rm, _ := r.(map[string]any)
			if ref, isRef := rm["$ref"].(string); isRef {
				if !strings.HasPrefix(ref, responsesPrefix) {
					fail("%s: response %s is $ref %q; a response refers to %s", where, code, ref, responsesPrefix)
				}
				if code == "401" && ref != responsesPrefix+"Unauthorized" {
					fail("%s: response 401 is $ref %q; a 401 that refers to a component refers to Unauthorized", where, ref)
				}
			} else if d, _ := rm["description"].(string); strings.TrimSpace(d) == "" || strings.HasPrefix(d, "TODO") {
				fail("%s: response %s has no description", where, code)
			}
		}
		// A stub (handler answers 501 not_implemented and nothing else) says
		// so with x-ghd-stub, and is the only operation allowed no success.
		if stub, _ := o.op["x-ghd-stub"].(bool); stub {
			if hasSuccess || resps["501"] == nil {
				fail("%s: x-ghd-stub operations document 501 and no success response", where)
			}
		} else if isMap && !hasSuccess {
			fail("%s: no 1xx/2xx/3xx response (a 501 stub says x-ghd-stub: true)", where)
		}

		// Each parameter is declared once, and template parameters and
		// declared path parameters are the same set, each required.
		want := map[string]bool{}
		for _, m := range templateParams.FindAllStringSubmatch(o.path, -1) {
			want[m[1]] = true
		}
		got := map[string]bool{}
		declared := map[string]int{}
		for _, pm := range operationParams(root, o) {
			name, _ := pm["name"].(string)
			in, _ := pm["in"].(string)
			declared[in+" "+name]++
			if in != "path" {
				continue
			}
			got[name] = true
			if pm["required"] != true {
				fail("%s: path parameter %q must be required: true", where, name)
			}
		}
		for k, c := range declared {
			if c > 1 {
				fail("%s: parameter %s is declared %d times", where, k, c)
			}
		}
		for n := range want {
			if !got[n] {
				fail("%s: path parameter {%s} is not declared", where, n)
			}
		}
		for n := range got {
			if !want[n] {
				fail("%s: declares path parameter %q that is not in the path", where, n)
			}
		}
	}
	for name := range declaredTags {
		if !usedTags[name] {
			fail("tag %q is declared but no operation uses it", name)
		}
	}
	for name := range schemes {
		if !usedSchemes[name] {
			fail("components.securitySchemes.%s is never used by an operation", name)
		}
	}
}

// operationParams is every parameter that applies to an operation, path
// item's and operation's own, with $refs resolved.
func operationParams(root map[string]any, o specOp) []map[string]any {
	var out []map[string]any
	for _, list := range []any{o.item["parameters"], o.op["parameters"]} {
		ps, _ := list.([]any)
		for _, pv := range ps {
			pm, _ := pv.(map[string]any)
			if ref, ok := pm["$ref"].(string); ok {
				r, _ := resolvePointer(root, ref)
				pm, _ = r.(map[string]any)
			}
			if pm != nil {
				out = append(out, pm)
			}
		}
	}
	return out
}

// declaresParamRef reports whether the operation takes the parameter as a
// $ref to target, at the path item or on the operation.
func declaresParamRef(o specOp, target string) bool {
	for _, list := range []any{o.item["parameters"], o.op["parameters"]} {
		ps, _ := list.([]any)
		for _, pv := range ps {
			if pm, _ := pv.(map[string]any); pm["$ref"] == target {
				return true
			}
		}
	}
	return false
}

func resolvePointer(root any, ref string) (any, bool) {
	cur := root
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// ── the frame: what the shared components say about the code ──────────────

func TestOpenAPISpec_FrameMatchesCode(t *testing.T) {
	doc := loadSpec(t)
	info, _ := doc.root["info"].(map[string]any)
	if v, _ := info["version"].(string); v != version.Version {
		t.Errorf("%s: info.version is %q, but the server reports %q", specFile, v, version.Version)
	}

	comps, _ := doc.root["components"].(map[string]any)
	schemes, _ := comps["securitySchemes"].(map[string]any)
	cases := []struct {
		name     string
		fields   map[string]string
		mentions string // the description shows the caller this
	}{
		{"sessionCookie", map[string]string{"type": "apiKey", "in": "cookie", "name": auth.SessionName}, ""},
		{"apiKey", map[string]string{"type": "apiKey", "in": "header", "name": "Authorization"}, "Authorization: " + apiKeyPrefix},
		{"oauthClient", map[string]string{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}, "Authorization: " + bearerPrefix},
		{"guestToken", map[string]string{"type": "apiKey", "in": "header", "name": "Authorization"}, "Authorization: " + guestPrefix},
	}
	if len(schemes) != len(cases) {
		t.Errorf("%s: %d security schemes are declared, want the %d the auth middleware implements", specFile, len(schemes), len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, ok := schemes[tc.name].(map[string]any)
			if !ok {
				t.Fatalf("%s: components.securitySchemes.%s is missing", specFile, tc.name)
			}
			for k, want := range tc.fields {
				if got, _ := s[k].(string); got != want {
					t.Errorf("%s: securitySchemes.%s.%s is %q, want %q", specFile, tc.name, k, got, want)
				}
			}
			if d, _ := s["description"].(string); !strings.Contains(d, tc.mentions) {
				t.Errorf("%s: securitySchemes.%s.description does not show %q", specFile, tc.name, tc.mentions)
			}
		})
	}

	// The guest prefix is the one the auth probe never sends.
	reached := false
	h := authmw.GuestAuth(func(context.Context, string) (string, uuid.UUID, bool, error) {
		return "5b0f3c2e-8d41-4c6a-9f27-0a1b2c3d4e5f", uuid.Nil, true, nil
	}, nil)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", guestPrefix+"token")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !reached {
		t.Errorf("GuestAuth refuses %q, which securitySchemes.guestToken documents", guestPrefix+"<token>")
	}
}

// ── test 3: who may call each route ────────────────────────────────────────

// routeAuth is what the router's own middleware admits, measured.
type routeAuth struct {
	public, guest, anonymousWhenGuests, ticketAccess bool
	roles                                            []string
	mfa                                              bool
	apiKey, oauth                                    bool
	keyScopes, oauthScopes                           []string // a smallest set that is admitted
	anonStatus                                       int      // what a caller with no credential got
	// stepUp: a fresh session is admitted and one whose proof is stale is not
	// (RequireRecentAuth). Measured from the router, for x-ghd-step-up.
	stepUp   bool
	refusals map[int]bool
	// stepUpAnswer is what the stale session was answered with: its status and
	// the envelope's code. Empty when nothing was refused.
	stepUpAnswer string
}

// Middleware the probe does not need to run: not authentication.
var probeIgnored = []string{
	"chi/v5/middleware.RequestID", "server.jsonRecoverer",
	"server.requestLogger", "server.securityHeaders", "server.reputationDeadline",
	// The request policy (H1): none of these decides who may call a route. The
	// guard refuses another origin, ClientAddress records an address, and
	// ActorLimit counts a write once the credential layers have run.
	"server.(*originGuard).wrap", "internal/middleware.ClientAddress", "internal/middleware.ActorLimit",
	// Answers 503 when the instance has no passkey service (#494); says
	// nothing about who may call the route.
	"Server).requirePasskeys",
	// Builds the request's viewer (H3). It reads settings and groups through a
	// closure the probe's service-less server cannot run, and decides nobody's
	// access: the checks it feeds are the handlers' own.
	"internal/middleware.BuildViewer",
}

// minimalScopes shrinks all to a smallest set that admits still accepts,
// dropping later scopes first: auth.All lists read before write, so write,
// which implies read, goes before the read it would otherwise shadow.
func minimalScopes(all []string, admits func([]string) bool) []string {
	cur := slices.Clone(all)
	for i := len(all) - 1; i >= 0; i-- {
		drop := all[i]
		trial := slices.DeleteFunc(slices.Clone(cur), func(s string) bool { return s == drop })
		if admits(trial) {
			cur = trial
		}
	}
	sort.Strings(cur)
	return cur
}

func probeRoute(t *testing.T, r walkedRoute, keys map[string]probeKey) routeAuth {
	t.Helper()
	ra := routeAuth{refusals: map[int]bool{}}
	var chain []func(http.Handler) http.Handler
	for _, m := range r.mws {
		name := funcName(m)
		switch {
		case slices.ContainsFunc(probeIgnored, func(s string) bool { return strings.Contains(name, s) }):
		// Recognised by name and not run: each reaches a service the
		// route-only server does not have.
		case strings.Contains(name, ".requireTicketAccess"):
			ra.ticketAccess = true
		case strings.Contains(name, ".requireSignedInOrGuestsEnabled"):
			ra.anonymousWhenGuests = true
		// Runs: it asks a key for tickets:read and nobody else for anything
		// (C-06), and uses nothing of the server it is a method of.
		case strings.Contains(name, ".catalogueScope"):
			chain = append(chain, m)
		case strings.Contains(name, "internal/middleware.GuestAuth"):
			ra.guest = true
		case strings.Contains(name, "internal/middleware."):
			chain = append(chain, m)
		default:
			t.Fatalf("%s %s: the probe does not know middleware %s; teach probeRoute what it means for authentication", r.method, r.path, name)
		}
	}
	if ra.guest {
		return ra
	}
	// reach runs the chain and reports whether the sentinel was reached and,
	// when it was not, the status the router answered with instead.
	var lastAnswer string
	reach := func(header, value string) (bool, int) {
		reached := false
		var h http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
		for i := len(chain) - 1; i >= 0; i-- {
			h = chain[i](h)
		}
		req := httptest.NewRequest(r.method, "/", nil)
		if header != "" {
			req.Header.Set(header, value)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		// C-11: a refusal from the authentication chain is the envelope,
		// whatever the route and whatever the credential.
		if !reached && (rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden) {
			var env struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("%s %s: a %d from the middleware is served as %q, not application/json: %q", r.method, r.path, rec.Code, ct, rec.Body.String())
			} else if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code == "" {
				t.Errorf("%s %s: a %d from the middleware is not the envelope: %q", r.method, r.path, rec.Code, rec.Body.String())
			}
		}
		lastAnswer = fmt.Sprintf("%d %s", rec.Code, envelopeCode(rec.Body.Bytes()))
		return reached, rec.Code
	}
	admits := func(header, value string) bool {
		ok, code := reach(header, value)
		if !ok {
			ra.refusals[code] = true
		}
		return ok
	}
	n := len(keys)
	apiKey := func(role user.Role, scopes []string) string {
		n++
		raw := fmt.Sprintf("probe-key-%d", n)
		keys[auth.HashToken(raw)] = probeKey{role, scopes}
		return apiKeyPrefix + raw
	}
	bearer := func(scopes []string) string {
		tok, err := auth.IssueAccessToken(auth.OAuthClient{ID: uuid.New(), ClientID: "probe", Scopes: scopes}, scopes, probeJWTSecret)
		if err != nil {
			t.Fatal(err)
		}
		return bearerPrefix + tok
	}
	var all []string
	for _, sc := range auth.All() {
		all = append(all, sc.String())
	}

	if ok, code := reach("", ""); !ok {
		ra.anonStatus = code
		ra.refusals[code] = true
	} else if !ra.anonymousWhenGuests {
		ra.public = true
		return ra
	}
	var owner user.Role
	for _, role := range []user.Role{user.RoleAdmin, user.RoleStaff, user.RoleUser} {
		if admits("X-Probe-Session", string(role)+":mfa") {
			ra.roles = append(ra.roles, string(role))
			if owner == "" {
				owner = role
			}
			if !admits("X-Probe-Session", string(role)+":nomfa") {
				ra.mfa = true
			}
			// Admitted fresh, refused stale: only a recency rule can tell them apart.
			// Not through admits, which would file the refusal as a status the
			// spec has to document before R says which routes ask.
			if ok, _ := reach("X-Probe-Session", string(role)+":mfa:stale"); !ok {
				ra.stepUp = true
				ra.stepUpAnswer = lastAnswer
			}
		}
	}
	if owner == "" {
		return ra
	}
	if ra.apiKey = admits("Authorization", apiKey(owner, all)); ra.apiKey {
		ra.keyScopes = minimalScopes(all, func(sc []string) bool { return admits("Authorization", apiKey(owner, sc)) })
	}
	if ra.oauth = admits("Authorization", bearer(all)); ra.oauth {
		ra.oauthScopes = minimalScopes(all, func(sc []string) bool { return admits("Authorization", bearer(sc)) })
	}
	return ra
}

// The WebhookEvent enum is the list a hook may subscribe to: "*" and every
// name notification.WebhookEvents holds, in its order, and nothing else. The
// SLA names (#670) are in both.
func TestOpenAPISpec_WebhookEventEnumMatchesCode(t *testing.T) {
	doc := loadSpec(t)
	comps, _ := doc.root["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	ev, _ := schemas["WebhookEvent"].(map[string]any)
	var got []string
	for _, v := range ev["enum"].([]any) {
		got = append(got, fmt.Sprint(v))
	}
	want := []string{"*"}
	for _, e := range notification.WebhookEvents {
		want = append(want, string(e))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: components.schemas.WebhookEvent.enum is\n  %v\nwant\n  %v", specFile, got, want)
	}
	for _, n := range []notification.EventType{notification.EventSLABreached, notification.EventSLAAtRisk} {
		if !slices.Contains(got, string(n)) {
			t.Errorf("%s: WebhookEvent.enum does not list %s", specFile, n)
		}
	}
}

func TestOpenAPISpec_AuthMatchesRouter(t *testing.T) {
	doc := loadSpec(t)
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))

	var problems []string
	for key, r := range routes {
		o, ok := doc.ops[key]
		if !ok {
			continue // TestOpenAPISpec_CoversEveryRoute reports it
		}
		ra := probeRoute(t, r, keys)
		bad := func(format string, args ...any) {
			problems = append(problems, o.String()+": "+fmt.Sprintf(format, args...))
		}
		authAgrees := true
		got := securityOf(o.op)
		want := expectedSecurity(ra)
		if !slices.Equal(got, want) {
			bad("security is %v; the router admits %v", got, want)
			authAgrees = false
		}
		gotRoles := stringList(o.op["x-ghd-roles"])
		if !slices.Equal(gotRoles, ra.roles) {
			bad("x-ghd-roles is %v; the router admits sessions with roles %v", gotRoles, ra.roles)
			authAgrees = false
		}
		gotMFA, _ := o.op["x-ghd-mfa"].(bool)
		if _, present := o.op["x-ghd-mfa"]; present != (len(ra.roles) > 0) || gotMFA != ra.mfa {
			bad("x-ghd-mfa is %v; the router requires a passed second factor: %v", o.op["x-ghd-mfa"], ra.mfa)
			authAgrees = false
		}
		// Who may call it, in the first sentence, where not everyone may.
		// Only once the flags above agree with the router: when they do not,
		// that is the cause to report, and the sentence follows from them.
		if authAgrees && len(ra.roles) > 0 && len(ra.roles) < len(specRoles) {
			want := callerSentence(ra.roles, ra.mfa, ra.apiKey || ra.oauth)
			if d, _ := o.op["description"].(string); !strings.HasPrefix(strings.TrimSpace(d), want) {
				bad("the description of an operation open to some roles only starts by saying so: %q", want)
			}
		}
		when, _ := o.op["x-ghd-anonymous-when"].(string)
		if (when == "guest_submission_enabled") != ra.anonymousWhenGuests || (when != "" && !ra.anonymousWhenGuests) {
			bad("x-ghd-anonymous-when is %q; the router admits anonymous callers when guests are enabled: %v", when, ra.anonymousWhenGuests)
		}
		resps, _ := o.op["responses"].(map[string]any)
		has := func(code string) bool { _, ok := resps[code]; return ok }
		refIs := func(code, name string) bool {
			m, _ := resps[code].(map[string]any)
			return m["$ref"] == responsesPrefix+name
		}
		// x-ghd-step-up (C-02): "always" where the router asks every session
		// whose proof is stale (measured), "conditional" where the handler asks
		// for some bodies (the table's mark; nothing in a middleware chain can
		// see it), absent everywhere else. Both kinds say, in the 403, what the
		// refusal is called.
		gotStep, _ := o.op["x-ghd-step-up"].(string)
		wantStep := ""
		if rule, listed := routePolicy[key]; listed && rule.stepUp != stepUpNone {
			wantStep = rule.stepUp.String()
		}
		if ra.stepUp {
			wantStep = "always"
		}
		if gotStep != wantStep {
			bad("x-ghd-step-up is %q; the router asks for a fresh proof: %q (always where a stale session is refused, conditional where the handler asks for some bodies, absent otherwise)", gotStep, wantStep)
		}
		if wantStep != "" {
			r403, _ := resps["403"].(map[string]any)
			if d, _ := r403["description"].(string); !strings.Contains(d, "reauth_required") {
				bad("an operation that asks for a fresh proof must say in its 403 that the answer is reauth_required")
			}
		}
		gated := !ra.public && !ra.guest
		if gated && !has("401") {
			bad("an authenticated operation must document 401")
		}
		if ra.anonStatus != 0 && ra.anonStatus != http.StatusUnauthorized {
			bad("a caller with no credential is answered %d, not 401; the role check has to run before RequireMFA and the other gates", ra.anonStatus)
		}
		var refused []int
		for code := range ra.refusals {
			if code != http.StatusUnauthorized && !has(fmt.Sprint(code)) { // 401: reported above
				refused = append(refused, code)
			}
		}
		sort.Ints(refused)
		for _, code := range refused {
			bad("the router refuses some callers with %d (role, MFA, scope or machine credential); document it", code)
		}
		if ra.ticketAccess && !refIs("404", "TicketNotFound") {
			bad("routes under /tickets/{id} answer 404 for a ticket the caller may not see; 404 must be $ref TicketNotFound")
		}
		if ra.ticketAccess && !declaresParamRef(o, ticketRefParam) {
			bad("routes under /tickets/{id} take {id} as $ref TicketRef, which says what the router does with a UUID and with a tracking number")
		}
		if ra.guest && !refIs("404", "GuestNotFound") {
			bad("guest-token routes refuse with the single guest 404; 404 must be $ref GuestNotFound")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Errorf("%s: %s", specFile, p)
	}
}

// securityOf renders an operation's security requirements as sorted strings,
// one per requirement object, such as "apiKey:tickets:read", "sessionCookie",
// "anonymous". An object naming two schemes, which would mean a caller needs
// both, renders as "apiKey:tickets:read+sessionCookie" and so never matches.
func securityOf(op map[string]any) []string {
	var out []string
	reqs, _ := op["security"].([]any)
	for _, req := range reqs {
		m, ok := req.(map[string]any)
		if !ok {
			out = append(out, fmt.Sprintf("invalid(%v)", req))
			continue
		}
		var parts []string
		for name, v := range m {
			s := name
			if vals := stringList(v); len(vals) > 0 {
				sort.Strings(vals)
				s += ":" + strings.Join(vals, ",")
			}
			parts = append(parts, s)
		}
		if len(parts) == 0 {
			parts = []string{"anonymous"}
		}
		sort.Strings(parts)
		out = append(out, strings.Join(parts, "+"))
	}
	sort.Strings(out)
	return out
}

func expectedSecurity(ra routeAuth) []string {
	var out []string
	switch {
	case ra.public:
		return nil
	case ra.guest:
		return []string{"guestToken"}
	}
	withScopes := func(name string, scopes []string) string {
		if len(scopes) == 0 {
			return name
		}
		return name + ":" + strings.Join(scopes, ",")
	}
	if ra.anonymousWhenGuests {
		out = append(out, "anonymous")
	}
	if len(ra.roles) > 0 {
		out = append(out, "sessionCookie")
	}
	if ra.apiKey {
		out = append(out, withScopes("apiKey", ra.keyScopes))
	}
	if ra.oauth {
		out = append(out, withScopes("oauthClient", ra.oauthScopes))
	}
	sort.Strings(out)
	return out
}

func stringList(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, x := range l {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// The three passkey routes that requirePasskeyNotHeld guards answer 403
// passkey_required (#616c). The tests above cannot see a refusal a handler
// makes, so pin that the spec says so.
func TestOpenAPISpec_PasskeyRequiredIsDocumented(t *testing.T) {
	doc := loadSpec(t)
	for _, key := range []string{
		"POST /api/v1/me/passkeys/register/start",
		"POST /api/v1/me/passkeys/register/finish",
		"DELETE /api/v1/me/passkeys/{id}",
	} {
		t.Run(key, func(t *testing.T) {
			o, ok := doc.ops[key]
			if !ok {
				t.Fatalf("%s is not in the spec", key)
			}
			resps, _ := o.op["responses"].(map[string]any)
			r403, _ := resps["403"].(map[string]any)
			desc, _ := r403["description"].(string)
			if !strings.Contains(desc, "passkey_required") {
				t.Errorf("403 does not document passkey_required; description: %q", desc)
			}
		})
	}
}

// TestOpenAPISpec_SLAAlertsDocumented pins the places the SLA alerts change
// (#670) reaches the API: the fourth staff-email switch on the account and on
// its PATCH, and the two settings keys. Each is a name a client can send or
// read, so each must be in the spec.
func TestOpenAPISpec_SLAAlertsDocumented(t *testing.T) {
	doc := loadSpec(t)
	comps, _ := doc.root["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	userSchema, _ := schemas["User"].(map[string]any)
	userProps, _ := userSchema["properties"].(map[string]any)
	// email_notifications lives on MeUser's extension (#676), not on User.
	meSchema, _ := schemas["MeUser"].(map[string]any)
	meAll, _ := meSchema["allOf"].([]any)
	var meProps map[string]any
	if len(meAll) == 2 {
		meExt, _ := meAll[1].(map[string]any)
		meProps, _ = meExt["properties"].(map[string]any)
	}
	emailNotes, _ := meProps["email_notifications"].(map[string]any)
	emailNotesProps, _ := emailNotes["properties"].(map[string]any)
	settings, _ := schemas["SettingsValues"].(map[string]any)
	settingsProps, _ := settings["properties"].(map[string]any)

	patch := doc.ops["PATCH /api/v1/me/email-preferences"]
	reqBody, _ := patch.op["requestBody"].(map[string]any)
	reqContent, _ := reqBody["content"].(map[string]any)
	reqMedia, _ := reqContent["application/json"].(map[string]any)
	reqSchema, _ := reqMedia["schema"].(map[string]any)
	reqProps, _ := reqSchema["properties"].(map[string]any)

	cases := []struct {
		name  string
		found bool
	}{
		{"schemas.User.required lists email_notify_sla", slices.Contains(stringList(userSchema["required"]), "email_notify_sla")},
		{"schemas.User.properties.email_notify_sla", userProps["email_notify_sla"] != nil},
		{"schemas.MeUser.email_notifications.properties.sla", emailNotesProps["sla"] != nil},
		{"schemas.MeUser.email_notifications.required lists sla", slices.Contains(stringList(emailNotes["required"]), "sla")},
		{"PATCH /me/email-preferences requestBody.email_notify_sla", reqProps["email_notify_sla"] != nil},
		{"schemas.SettingsValues.properties.sla_alerts_enabled", settingsProps["sla_alerts_enabled"] != nil},
		{"schemas.SettingsValues.properties.staff_email_sla_override", settingsProps["staff_email_sla_override"] != nil},
	}
	for _, c := range cases {
		if !c.found {
			t.Errorf("%s: %s is not documented", specFile, c.name)
		}
	}
}

// TestOpenAPISpec_SAMLRequiredNotLoadedDocumented pins the field the server
// problems bar and the health card read to tell an administrator that staff and
// users cannot sign in: an optional object of GET /admin/security-warnings with
// one required string, reason. It is not in the response's required list (it is
// absent, not null, while all is well) and is not nullable.
func TestOpenAPISpec_SAMLRequiredNotLoadedDocumented(t *testing.T) {
	doc := loadSpec(t)
	o, ok := doc.ops["GET /api/v1/admin/security-warnings"]
	if !ok {
		t.Fatal("GET /api/v1/admin/security-warnings is not in the spec")
	}
	resp := specResponse200(o)
	props, _ := resp["properties"].(map[string]any)
	field, _ := props["saml_required_not_loaded"].(map[string]any)
	if field == nil {
		t.Fatalf("%s: GET /admin/security-warnings does not document saml_required_not_loaded", specFile)
	}
	if slices.Contains(stringList(resp["required"]), "saml_required_not_loaded") {
		t.Error("saml_required_not_loaded is listed as required, but it is absent while all is well")
	}
	if field["type"] != "object" || field["nullable"] != nil {
		t.Errorf("saml_required_not_loaded must be a plain object (absent, never null); got type %v nullable %v", field["type"], field["nullable"])
	}
	if got := stringList(field["required"]); !slices.Equal(got, []string{"reason"}) {
		t.Errorf("saml_required_not_loaded.required = %v, want [reason]", got)
	}
	fieldProps, _ := field["properties"].(map[string]any)
	reason, _ := fieldProps["reason"].(map[string]any)
	if reason == nil || reason["type"] != "string" {
		t.Fatalf("saml_required_not_loaded.reason is not a documented string: %v", reason)
	}
	got := specEnum(reason)
	if len(got) != 2 || !got["incomplete"] || !got["not_loaded"] {
		t.Errorf("saml_required_not_loaded.reason enum = %v, want incomplete and not_loaded", got)
	}
}

// ── ticket list views (#676) ───────────────────────────────────────────────

// specParam returns the named query parameter of an operation, or nil.
func specParam(root map[string]any, o specOp, name string) map[string]any {
	for _, p := range operationParams(root, o) {
		if p["name"] == name && p["in"] == "query" {
			return p
		}
	}
	return nil
}

// specEnum returns the enum of a schema as a set of strings.
func specEnum(v any) map[string]bool {
	out := map[string]bool{}
	m, _ := v.(map[string]any)
	list, _ := m["enum"].([]any)
	for _, x := range list {
		s, _ := x.(string)
		out[s] = true
	}
	return out
}

// specSchema resolves a JSON pointer to a schema map, failing the test if it
// does not resolve.
func specSchema(t *testing.T, root map[string]any, ptr string) map[string]any {
	t.Helper()
	v, ok := resolvePointer(root, ptr)
	m, _ := v.(map[string]any)
	if !ok || m == nil {
		t.Fatalf("%s does not resolve", ptr)
	}
	return m
}

// specResponse200 returns the application/json schema of an operation's 200.
func specResponse200(o specOp) map[string]any {
	resp, _ := o.op["responses"].(map[string]any)
	r, _ := resp["200"].(map[string]any)
	content, _ := r["content"].(map[string]any)
	j, _ := content["application/json"].(map[string]any)
	s, _ := j["schema"].(map[string]any)
	return s
}

func TestOpenAPISpec_TicketListViews(t *testing.T) {
	doc := loadSpec(t)
	root := doc.root
	fail := func(format string, args ...any) { t.Errorf(format, args...) }

	t.Run("scope names the six queues and has no closed enum", func(t *testing.T) {
		op := doc.ops["GET /api/v1/tickets"]
		p := specParam(root, op, "scope")
		if p == nil {
			t.Fatalf("%s has no scope query parameter", op)
		}
		// The server answers an unknown value as mine, so a closed enum would
		// make generated clients refuse what it accepts.
		if got := specEnum(p["schema"]); len(got) != 0 {
			t.Errorf("scope has an enum %v; the server tolerates other values", got)
		}
		d, _ := p["description"].(string)
		for _, q := range []string{"mine", "assigned_to_me", "my_groups", "unassigned", "all", "visible"} {
			if !strings.Contains(d, q) {
				t.Errorf("scope description does not name %q", q)
			}
		}
		if !strings.Contains(d, "only admins can use this scope") {
			t.Errorf("scope description does not carry the unchanged 403 text: %q", d)
		}
	})

	t.Run("held_by is a query parameter with three values", func(t *testing.T) {
		op := doc.ops["GET /api/v1/tickets"]
		p := specParam(root, op, "held_by")
		if p == nil {
			t.Fatalf("%s has no held_by query parameter", op)
		}
		want := map[string]bool{"nobody": true, "me": true, "others": true}
		if got := specEnum(p["schema"]); !reflect.DeepEqual(got, want) {
			fail("held_by enum is %v, want %v", got, want)
		}
	})

	t.Run("me and email-preferences answer with MeUser", func(t *testing.T) {
		oneOf, _ := specResponse200(doc.ops["GET /api/v1/me"])["oneOf"].([]any)
		if len(oneOf) != 2 {
			t.Fatalf("GET /me 200 is not oneOf two schemas")
		}
		if ref, _ := oneOf[0].(map[string]any); ref["$ref"] != "#/components/schemas/MeUser" {
			fail("GET /me 200 user branch is %v, want $ref MeUser", oneOf[0])
		}
		if ref := specResponse200(doc.ops["PATCH /api/v1/me/email-preferences"])["$ref"]; ref != "#/components/schemas/MeUser" {
			fail("PATCH /me/email-preferences 200 is %v, want $ref MeUser", ref)
		}
	})

	t.Run("MeUser is User plus the /me fields, with can_use_available_queue required", func(t *testing.T) {
		me := specSchema(t, root, "#/components/schemas/MeUser")
		all, _ := me["allOf"].([]any)
		if len(all) != 2 {
			t.Fatalf("MeUser is not allOf User and an extension: %v", me)
		}
		if ref, _ := all[0].(map[string]any); ref["$ref"] != "#/components/schemas/User" {
			fail("MeUser allOf[0] is %v, want $ref User", all[0])
		}
		ext, _ := all[1].(map[string]any)
		props, _ := ext["properties"].(map[string]any)
		for _, name := range []string{"can_create_api_keys", "api_key_max_lifetime_years", "sla_enabled", "email_notifications", "can_use_available_queue"} {
			if _, ok := props[name]; !ok {
				fail("MeUser does not declare %s", name)
			}
		}
		if cuaq, _ := props["can_use_available_queue"].(map[string]any); cuaq["type"] != "boolean" {
			fail("can_use_available_queue is %v, want type boolean", cuaq["type"])
		}
		if !slices.Contains(stringList(ext["required"]), "can_use_available_queue") {
			fail("MeUser does not require can_use_available_queue")
		}
	})

	t.Run("the shared User schema does not carry the new field", func(t *testing.T) {
		u := specSchema(t, root, "#/components/schemas/User")
		props, _ := u["properties"].(map[string]any)
		if _, ok := props["can_use_available_queue"]; ok {
			fail("User declares can_use_available_queue; it belongs on MeUser only")
		}
		if slices.Contains(stringList(u["required"]), "can_use_available_queue") {
			fail("User requires can_use_available_queue")
		}
		if _, ok := props["email_notifications"]; ok {
			fail("User declares email_notifications; it belongs on MeUser only")
		}
	})

	t.Run("the machine answer of /me has no can_use_available_queue", func(t *testing.T) {
		oneOf, _ := specResponse200(doc.ops["GET /api/v1/me"])["oneOf"].([]any)
		if len(oneOf) != 2 {
			t.Fatalf("GET /me 200 is not oneOf two schemas")
		}
		machine, _ := oneOf[1].(map[string]any)
		props, _ := machine["properties"].(map[string]any)
		if _, ok := props["can_use_available_queue"]; ok {
			fail("the machine object declares can_use_available_queue; an OAuth client has no sidebar")
		}
	})

	t.Run("available_queue_roles is an admin or staff list, session only", func(t *testing.T) {
		s := specSchema(t, root, "#/components/schemas/SettingsValues")
		props, _ := s["properties"].(map[string]any)
		p, _ := props["available_queue_roles"].(map[string]any)
		if p == nil {
			t.Fatalf("SettingsValues does not declare available_queue_roles")
		}
		if p["type"] != "array" {
			fail("available_queue_roles type is %v, want array", p["type"])
		}
		items, _ := p["items"].(map[string]any)
		if want := map[string]bool{"admin": true, "staff": true}; !reflect.DeepEqual(specEnum(items), want) {
			fail("available_queue_roles items enum is %v, want admin and staff", specEnum(items))
		}
		// No "Session only" marker on a key: since 1.3.0 every setting is session only,
		// said once on updateSettings and in SettingsValues, and a marker per key
		// would claim a difference there is not.
		if d, _ := p["description"].(string); strings.Contains(d, "Session only") {
			fail("available_queue_roles description carries a per-key Session only marker, which is true of every key: %q", d)
		}
		if op := doc.ops["PATCH /api/v1/admin/settings"]; !strings.Contains(fmt.Sprint(op.op["description"]), "available_queue_roles") {
			fail("%s does not describe available_queue_roles", op)
		}
	})
}

// Every JSON request body goes through decodeJSON, which answers 413 over
// 1 MiB and 415 unless the body is application/json (C-12), so every operation
// with one lists both, by reference to the shared responses. A route added
// without them fails here and not in a client's surprise.
func TestOpenAPISpec_JSONBodiesListTheDecodersRefusals(t *testing.T) {
	doc := loadSpec(t)
	want := map[string]string{
		"413": "#/components/responses/PayloadTooLarge",
		"415": "#/components/responses/UnsupportedMediaType",
	}
	// The WebAuthn library reads these two itself: 64 KiB, answered 413 too_large
	// (documented on the operation), and no media type is checked.
	ownReader := map[string]bool{
		"POST /api/v1/me/passkeys/register/finish": true,
		"POST /api/v1/auth/local/passkey/finish":   true,
		// The token endpoint reads a form as well as JSON: 64 KiB for a form, 415
		// for neither, so the shared responses (which name the JSON cap and
		// application/json alone) would be wrong here. Its 413 and 415 are
		// written inline and say so (H, review; R).
		"POST /api/v1/auth/oauth/token": true,
		// The root OAuth endpoints answer in RFC 6749 and 7591's shape, not the house
		// envelope: register says 400 invalid_client_metadata for a body that is too
		// large and for one that is not JSON, and documents that inline.
		"POST /oauth/register": true,
	}
	checked := 0
	for key, o := range doc.ops {
		if ownReader[key] {
			continue
		}
		body, _ := o.op["requestBody"].(map[string]any)
		content, _ := body["content"].(map[string]any)
		if _, ok := content["application/json"]; !ok {
			continue
		}
		checked++
		resp, _ := o.op["responses"].(map[string]any)
		for code, ref := range want {
			r, _ := resp[code].(map[string]any)
			if r["$ref"] != ref {
				t.Errorf("%s: responses %s must be {$ref: %s}, got %v", o, code, ref, resp[code])
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d operations with a JSON request body; the spec did not load as expected", checked)
	}
}

// A request body is required on every operation but those whose handler reads
// an empty body as {} (decodeOptionalJSON): there, and only there, it is
// optional. The list below is every such operation.
func TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes(t *testing.T) {
	doc := loadSpec(t)
	optional := map[string]bool{
		"PATCH /api/v1/tickets/{id}":              true,
		"POST /api/v1/tickets/{id}/resolve":       true,
		"POST /api/v1/guest/resend":               true,
		"POST /api/v1/me/sessions/revoke":         true, // its "Also disconnect connected apps" box
		"POST /api/v1/me/sessions/end-unverified": true, // its "Also disconnect connected apps" box
	}
	for key, o := range doc.ops {
		body, ok := o.op["requestBody"].(map[string]any)
		if !ok {
			continue
		}
		content, _ := body["content"].(map[string]any)
		if _, isJSON := content["application/json"]; !isJSON {
			continue
		}
		required, _ := body["required"].(bool)
		if optional[key] && required {
			t.Errorf("%s: its body is optional (an empty body is {})", o)
		}
		if !optional[key] && !required {
			t.Errorf("%s: its body is required (an empty body is 400)", o)
		}
		delete(optional, key)
	}
	for key := range optional {
		t.Errorf("%s is not an operation with a JSON body", key)
	}
}

// envelopeCode is the code of an API error envelope, or "" for anything else.
func envelopeCode(body []byte) string {
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil {
		return ""
	}
	return env.Error.Code
}

// The frame says what x-ghd-step-up means and what the refusals are called, so
// a client author does not have to read the operations to learn the rule.
func TestOpenAPISpec_StepUpAndOriginAreInTheFrame(t *testing.T) {
	doc := loadSpec(t)
	info, _ := doc.root["info"].(map[string]any)
	d, _ := info["description"].(string)
	for _, want := range []string{
		"x-ghd-step-up", "reauth_required", "session_required", "POST /me/reauth",
		"origin_not_allowed", "Retry-After", "user:<id>",
	} {
		if !strings.Contains(d, want) {
			t.Errorf("%s: info.description does not mention %q", specFile, want)
		}
	}
	// x-ghd-step-up takes two values and an operation carries it only on a route in the table.
	for key, o := range doc.ops {
		v, present := o.op["x-ghd-step-up"]
		if !present {
			continue
		}
		if s, _ := v.(string); s != "always" && s != "conditional" {
			t.Errorf("%s: x-ghd-step-up is %v, not always or conditional", o, v)
		}
		if rule, ok := routePolicy[key]; ok && rule.stepUp == stepUpNone {
			t.Errorf("%s: x-ghd-step-up is set but routePolicy has no step-up for it", o)
		}
	}
}

// B-01: the administrator's view of an account carries no appearance choice
// (TestAdminUserView_HasNoTheme holds the handler); the spec must not promise
// one either, as a required field or a property.
func TestOpenAPISpec_AdminUserSummaryHasNoTheme(t *testing.T) {
	doc := loadSpec(t)
	comps, _ := doc.root["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	sum, _ := schemas["AdminUserSummary"].(map[string]any)
	if sum == nil {
		t.Fatal("components.schemas.AdminUserSummary is missing")
	}
	props, _ := sum["properties"].(map[string]any)
	if _, ok := props["theme"]; ok {
		t.Error("AdminUserSummary declares theme: the handler does not return it")
	}
	req, _ := sum["required"].([]any)
	for _, r := range req {
		if r == "theme" {
			t.Error("AdminUserSummary requires theme: the handler does not return it")
		}
	}
}

// GET /admin/settings is read by a session and by a machine credential, and a
// machine credential is not sent the SSO secret flags. A flag listed as required
// is one every reader is promised, so no SSO flag may be required there.
func TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent(t *testing.T) {
	doc := loadSpec(t)
	o, ok := doc.ops["GET /api/v1/admin/settings"]
	if !ok {
		t.Fatal("GET /api/v1/admin/settings is not in the spec")
	}
	var required []string
	parts, _ := specResponse200(o)["allOf"].([]any)
	for _, p := range parts {
		m, _ := p.(map[string]any)
		required = append(required, stringList(m["required"])...)
	}
	for _, k := range admin.SecretKeys() {
		if p, _ := admin.Policy(k); p.SessionRead && slices.Contains(required, k+"_set") {
			t.Errorf("GET /admin/settings requires %s_set, but a machine credential is not sent it", k)
		}
	}
}

// TestOpenAPISpec_IdempotencyKeyOnTheKeyedRoutesOnly pins where the
// Idempotency-Key header is documented: the two routes that read it, through
// one shared parameter, with the replay header on their 201 and the two codes it
// adds. No other operation lists it, because no other route reads it.
func TestOpenAPISpec_IdempotencyKeyOnTheKeyedRoutesOnly(t *testing.T) {
	doc := loadSpec(t)
	comps, _ := doc.root["components"].(map[string]any)
	params, _ := comps["parameters"].(map[string]any)
	headers, _ := comps["headers"].(map[string]any)

	p, _ := params["IdempotencyKey"].(map[string]any)
	if p == nil {
		t.Fatalf("%s: components.parameters.IdempotencyKey is not documented", specFile)
	}
	if p["name"] != "Idempotency-Key" || p["in"] != "header" || p["required"] != false {
		t.Errorf("%s: IdempotencyKey is %v, want an optional header named Idempotency-Key", specFile, p)
	}
	schema, _ := p["schema"].(map[string]any)
	if schema["maxLength"] != 128 || schema["pattern"] != `^[\x21-\x7E]{1,128}$` {
		t.Errorf("%s: IdempotencyKey schema is %v, want maxLength 128 and the visible ASCII pattern", specFile, schema)
	}
	if headers["IdempotentReplayed"] == nil {
		t.Errorf("%s: components.headers.IdempotentReplayed is not documented", specFile)
	}

	keyed := map[string]bool{"POST /api/v1/tickets": true, "POST /api/v1/tickets/{id}/replies": true}
	const ref = "#/components/parameters/IdempotencyKey"
	for name, o := range doc.ops {
		uses := false
		for _, raw := range anySlice(o.op["parameters"]) {
			if m, _ := raw.(map[string]any); m["$ref"] == ref {
				uses = true
			}
		}
		if uses != keyed[name] {
			t.Errorf("%s: %s lists the Idempotency-Key parameter = %v, want %v", specFile, name, uses, keyed[name])
		}
	}
	for name := range keyed {
		o, ok := doc.ops[name]
		if !ok {
			t.Errorf("%s: %s is not in the spec", specFile, name)
			continue
		}
		resp, _ := o.op["responses"].(map[string]any)
		created, _ := resp["201"].(map[string]any)
		hdrs, _ := created["headers"].(map[string]any)
		replayed, _ := hdrs["Idempotent-Replayed"].(map[string]any)
		if replayed["$ref"] != "#/components/headers/IdempotentReplayed" {
			t.Errorf("%s: %s 201 does not carry the Idempotent-Replayed header", specFile, name)
		}
		bad, _ := resp["400"].(map[string]any)
		if d, _ := bad["description"].(string); !strings.Contains(d, "invalid_idempotency_key") {
			t.Errorf("%s: %s 400 does not name invalid_idempotency_key", specFile, name)
		}
		reused, _ := resp["422"].(map[string]any)
		if d, _ := reused["description"].(string); !strings.Contains(d, "idempotency_key_reused") {
			t.Errorf("%s: %s 422 does not name idempotency_key_reused", specFile, name)
		}
	}
}

func anySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// YAML 1.1 readers take a bare on, off, yes or no for a boolean, so an enum of
// strings has to quote them.
func TestOpenAPIEnumsQuoteYAMLBooleanWords(t *testing.T) {
	raw, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		for i, child := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 1 && n.Content[i-1].Value == "enum" {
				for _, v := range child.Content {
					switch strings.ToLower(v.Value) {
					case "on", "off", "yes", "no":
						if v.Style == 0 {
							t.Errorf("line %d: enum value %s is not quoted", v.Line, v.Value)
						}
					}
				}
			}
			walk(child)
		}
	}
	walk(&doc)
}
