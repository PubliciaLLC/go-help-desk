package connection

import (
	"fmt"
	"log/slog"
	"strings"
)

// The inputs below carry secrets as plain fields: a code, a verifier, a refresh
// token, a handle, a binding, a challenge, a state. A stray slog.Any("in", in)
// or %v in a handler must not write them into a log, so each input says how it
// is logged: what a reader needs (ids, addresses, shapes) and "[redacted]" for
// what must never be written. The value receiver covers both in and &in.

const redacted = "[redacted]"

func logAttrs(attrs ...slog.Attr) slog.Value { return slog.GroupValue(attrs...) }

func logString(name string, v slog.Value) string {
	var b strings.Builder
	b.WriteString(name + "{")
	for i, a := range v.Group() {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s=%v", a.Key, a.Value)
	}
	b.WriteString("}")
	return b.String()
}

// LogValue is how an ExchangeInput is logged: never the code or the verifier.
func (in ExchangeInput) LogValue() slog.Value {
	return logAttrs(slog.String("client_id", in.ClientID), slog.String("redirect_uri", in.RedirectURI),
		slog.String("resource", in.Resource), slog.String("code", redacted), slog.String("code_verifier", redacted))
}

func (in ExchangeInput) String() string { return logString("ExchangeInput", in.LogValue()) }

// LogValue is how a RefreshInput is logged: never the refresh token.
func (in RefreshInput) LogValue() slog.Value {
	return logAttrs(slog.String("client_id", in.ClientID), slog.String("resource", in.Resource),
		slog.String("scope", in.Scope), slog.String("refresh_token", redacted))
}

func (in RefreshInput) String() string { return logString("RefreshInput", in.LogValue()) }

// LogValue is how an ApproveInput is logged: never the handle or the binding.
func (in ApproveInput) LogValue() slog.Value {
	return logAttrs(slog.String("user_id", in.UserID.String()), slog.String("shown_role", string(in.ShownRole)),
		slog.Any("scopes", in.Scopes), slog.Bool("disconnect_older", in.DisconnectOlder),
		slog.String("handle", redacted), slog.String("binding", redacted))
}

func (in ApproveInput) String() string { return logString("ApproveInput", in.LogValue()) }

// LogValue is how an AuthorizeInput is logged: never the challenge or the state.
func (in AuthorizeInput) LogValue() slog.Value {
	return logAttrs(slog.String("client_id", in.ClientID), slog.String("redirect_uri", in.RedirectURI),
		slog.String("response_type", in.ResponseType), slog.String("code_challenge_method", in.CodeChallengeMethod),
		slog.String("scope", in.Scope), slog.String("resource", in.Resource), slog.String("origin_key", in.OriginKey),
		slog.String("code_challenge", redacted), slog.String("state", redacted))
}

func (in AuthorizeInput) String() string { return logString("AuthorizeInput", in.LogValue()) }

// The two results that carry a secret out are held to the same rule.

// LogValue is how a TokenPair is logged: never either token.
func (p TokenPair) LogValue() slog.Value {
	return logAttrs(slog.Any("scopes", p.Scopes), slog.Int("expires_in", p.ExpiresIn),
		slog.String("access", redacted), slog.String("refresh", redacted))
}

func (p TokenPair) String() string { return logString("TokenPair", p.LogValue()) }

// LogValue is how an AuthorizeResult is logged: never the handle or the binding.
func (r AuthorizeResult) LogValue() slog.Value {
	return logAttrs(slog.Int("kind", int(r.Kind)), slog.String("page_error", r.PageError),
		slog.String("handle", redacted), slog.String("binding", redacted))
}

func (r AuthorizeResult) String() string { return logString("AuthorizeResult", r.LogValue()) }
