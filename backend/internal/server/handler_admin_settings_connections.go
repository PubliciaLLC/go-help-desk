package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// refuseConnectionSettings validates the two MCP connection settings (H6) in a
// PATCH /admin/settings body, before anything is written. It answers and returns
// true when it refuses.
//
// mcp_connections_enabled is a JSON boolean, and turning it on needs a BASE_URL
// an assistant can be sent to (https_required, naming why). The check is of a
// change from off to on, as email_required is: the settings page sends the whole
// object back, so an install that has it on and whose address became unusable
// is warned (security-warnings), not refused on every unrelated save.
//
// mcp_connection_redirect_hosts is a list of at most 50 entries, each one of the
// forms connection.ParseAllowList reads: an exact redirect URI, a URI prefix
// ending in "/", a bare host (any port), or "localhost". The list is judged by
// the same parser that enforces it at register, authorize and approve, so what
// is saved here is what those read; an entry it would refuse there is refused
// here, by name, instead of making the whole feature unavailable later.
func (s *Server) refuseConnectionSettings(w http.ResponseWriter, r *http.Request, body map[string]json.RawMessage) bool {
	if raw, ok := body[admin.KeyMCPConnectionsEnabled]; ok {
		var want bool
		if err := unmarshalSetting(raw, admin.KeyMCPConnectionsEnabled, &want); err != nil {
			handleError(w, err)
			return true
		}
		if want && !s.adminSvc.MCPConnectionsEnabled(r.Context()) {
			if usable, reason := usableBaseURL(s.cfg.BaseURL); !usable {
				Error(w, http.StatusBadRequest, "https_required",
					admin.KeyMCPConnectionsEnabled+" cannot be turned on: "+reason)
				return true
			}
		}
	}
	if raw, ok := body[admin.KeyMCPConnectionRedirectHosts]; ok {
		var entries []string
		if err := unmarshalSetting(raw, admin.KeyMCPConnectionRedirectHosts, &entries); err != nil {
			handleError(w, err)
			return true
		}
		if err := checkRedirectHosts(entries); err != nil {
			Error(w, http.StatusBadRequest, "bad_request", err.Error())
			return true
		}
	}
	return false
}

// checkRedirectHosts names the first entry the allow-list parser refuses. Each
// entry is parsed alone, so the entry named is the one at fault.
func checkRedirectHosts(entries []string) error {
	if len(entries) > connection.MaxAllowListEntries {
		return fmt.Errorf("%s may hold at most %d entries; it was sent %d",
			admin.KeyMCPConnectionRedirectHosts, connection.MaxAllowListEntries, len(entries))
	}
	for _, e := range entries {
		one, err := json.Marshal([]string{e})
		if err != nil {
			return fmt.Errorf("%s: %q cannot be stored", admin.KeyMCPConnectionRedirectHosts, e)
		}
		if _, err := connection.ParseAllowList(one, true); errors.Is(err, connection.ErrAllowListUnreadable) {
			return fmt.Errorf("%s: %q is not a place an app may return to. Use a full callback address "+
				"(https://claude.ai/api/mcp/auth_callback), an address ending in / to allow everything under it, "+
				"a host name (claude.ai), or localhost", admin.KeyMCPConnectionRedirectHosts, e)
		}
	}
	return nil
}
