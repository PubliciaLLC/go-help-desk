package connection

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// An input that holds a secret must not give it away to a stray
// slog.Any("in", in) or %v: the secrets are redacted, the rest is still useful
// to a person reading a log.
func TestInputsRedactTheirSecrets(t *testing.T) {
	const (
		code, verifier, token = "SECRET-code-9f3a", "SECRET-verifier-71bc", "SECRET-refresh-token-5d2e"
		handle, binding       = "SECRET-handle-0c4d", "SECRET-binding-e8a1"
		challenge, state      = "SECRET-challenge-3b7f", "SECRET-state-66aa"
	)
	cid := "ghd_pc_" + strings.Repeat("a", 32)
	for name, in := range map[string]slog.LogValuer{
		"exchange":         ExchangeInput{Code: code, ClientID: cid, CodeVerifier: verifier, RedirectURI: webRedirect, Resource: testIssuer + "/mcp"},
		"refresh":          RefreshInput{RefreshToken: token, ClientID: cid, Resource: testIssuer + "/mcp", Scope: "tickets:read"},
		"approve":          ApproveInput{Handle: handle, Binding: binding, UserID: uuid.New(), ShownRole: "staff", Scopes: []string{"tickets:read"}},
		"token pair":       TokenPair{Access: "SECRET-access-token-4e9c", Refresh: token, Scopes: []string{"tickets:read"}, ExpiresIn: 3600},
		"authorize result": AuthorizeResult{Kind: ResultPending, Handle: handle, Binding: binding},
		"authorize":        AuthorizeInput{ClientID: cid, RedirectURI: webRedirect, ResponseType: "code", CodeChallenge: challenge, CodeChallengeMethod: "S256", State: state, OriginKey: "203.0.113.9"},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			slog.New(slog.NewJSONHandler(&buf, nil)).Info("request", "in", in)
			slog.New(slog.NewTextHandler(&buf, nil)).Info("request", slog.Any("in", in))
			buf.WriteString(fmt.Sprintf("%v|%+v|%s", in, in, in))
			out := buf.String()
			for _, secret := range []string{"SECRET-access-token-4e9c", code, verifier, token, handle, binding, challenge, state} {
				if strings.Contains(out, secret) {
					t.Errorf("the log holds %q: %s", secret, out)
				}
			}
			if !strings.Contains(out, "[redacted]") {
				t.Errorf("nothing says a field was held back: %s", out)
			}
			if name != "approve" && name != "token pair" && name != "authorize result" && !strings.Contains(out, cid) {
				t.Errorf("the client id is not secret and is what a reader needs: %s", out)
			}
		})
	}
}
