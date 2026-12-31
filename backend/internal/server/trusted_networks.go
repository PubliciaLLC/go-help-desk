package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Trusted networks: the addresses whose sign-ins take no turn (user.SignInClient).

const maxTrustedNetworks = 50

// trustedNetworks checks the setting. A list that holds the whole Internet, or a
// large part of it, would turn the limit off without saying so, so a range is at
// most a /8 (IPv4) or a /32 (IPv6), or any part of the private fc00::/7.
func trustedNetworks(key string, raw json.RawMessage) error {
	var list []string
	if err := unmarshalSetting(raw, key, &list); err != nil {
		return err
	}
	refuse := func(format string, args ...any) error {
		return ssoRefusal{"invalid_trusted_networks", fmt.Sprintf(format, args...)}
	}
	if len(list) > maxTrustedNetworks {
		return refuse("at most %d trusted networks", maxTrustedNetworks)
	}
	private := netip.MustParsePrefix("fc00::/7")
	for _, e := range list {
		p, err := config.ParsePrefix(e)
		if err != nil {
			return refuse("%q is not an address or a range such as 192.0.2.0/24", e)
		}
		least := 8
		if p.Addr().Is6() {
			least = 32
			if private.Contains(p.Addr()) {
				least = private.Bits()
			}
		}
		if p.Bits() < least {
			return refuse("%q is too wide: list only your own networks, /%d or narrower", e, least)
		}
	}
	return nil
}

// refuseTrustedProxy refuses a list that holds the address this very request
// came from when that looks like a reverse proxy: everybody behind it has that
// address, so trusting it would trust everybody. signInClient withholds the
// exemption in that case whatever is saved; this is to say so.
func (s *Server) refuseTrustedProxy(w http.ResponseWriter, r *http.Request, body map[string]json.RawMessage) bool {
	raw, ok := body[admin.KeyTrustedNetworks]
	if !ok || authmw.AddrIsClient(s.cfg.TrustedProxies, r) {
		return false
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil || !inNetworks(list, authmw.ClientAddr(r)) {
		return false // a wrong type is trustedNetworks' to refuse
	}
	Error(w, http.StatusBadRequest, "trusted_network_is_proxy",
		"the list includes "+authmw.ClientAddr(r)+", which looks like your reverse proxy: every visitor has that address here. "+
			"Set TRUSTED_PROXIES to your proxy first, so the server can see each visitor's own address")
	return true
}

// signInClient is where a sign-in comes from. It is exempt only when its address
// is on the list and is the client's own, not a proxy's.
func (s *Server) signInClient(r *http.Request) user.SignInClient {
	addr := authmw.ClientAddr(r)
	c := user.SignInClient{Key: ticket.ClientPrefix(addr)}
	if !authmw.AddrIsClient(s.cfg.TrustedProxies, r) {
		if a, err := netip.ParseAddr(addr); err == nil {
			s.noteUnlistedProxy(a.Unmap())
		}
		return c
	}
	list, err := s.adminSvc.ReadTrustedNetworks(r.Context())
	if err != nil {
		// Not a reason to refuse a sign-in: it takes its turn like any other.
		slog.WarnContext(r.Context(), "reading trusted networks failed; none is exempt", "error", err)
	}
	c.Exempt = inNetworks(list, addr)
	return c
}

func inNetworks(list []string, addr string) bool {
	a, err := netip.ParseAddr(addr)
	return err == nil && slices.ContainsFunc(list, func(e string) bool {
		p, err := config.ParsePrefix(e)
		return err == nil && p.Contains(a.Unmap())
	})
}

// callerAddress is what the settings page shows beside the list: the address
// this server sees the administrator at.
type callerAddress struct {
	Address        string `json:"address"`
	LooksLikeProxy bool   `json:"looks_like_proxy"`
}

func (s *Server) callerAddress(r *http.Request) callerAddress {
	return callerAddress{authmw.ClientAddr(r), !authmw.AddrIsClient(s.cfg.TrustedProxies, r)}
}
