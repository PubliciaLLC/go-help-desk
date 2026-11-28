package config_test

import (
	"net/netip"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

// loadWith loads the configuration with the three required variables and the
// given extras, and unsets them all afterwards.
func loadWith(t *testing.T, extra map[string]string) (*config.Config, error) {
	t.Helper()
	env := map[string]string{
		"DATABASE_URL":   "postgres://user:pass@localhost/db",
		"BASE_URL":       "https://helpdesk.example.com",
		"SESSION_SECRET": "s",
		"JWT_SECRET":     "j",
	}
	for k, v := range extra {
		env[k] = v
	}
	all := []string{"TRUSTED_PROXIES", "ACTOR_RATE_LIMIT_PER_MINUTE", "SETUP_TOKEN"}
	for k := range env {
		all = append(all, k)
	}
	for _, k := range all {
		os.Unsetenv(k)
	}
	for k, v := range env {
		os.Setenv(k, v)
	}
	t.Cleanup(func() {
		for _, k := range all {
			os.Unsetenv(k)
		}
	})
	return config.Load()
}

func TestLoad_TrustedProxies(t *testing.T) {
	p := netip.MustParsePrefix
	cases := []struct {
		name    string
		value   string
		want    []netip.Prefix
		wantErr string
	}{
		{name: "unset", value: "", want: nil},
		{name: "one address", value: "10.0.0.1", want: []netip.Prefix{p("10.0.0.1/32")}},
		{name: "an address and a range", value: "10.0.0.1, 172.16.0.0/12", want: []netip.Prefix{p("10.0.0.1/32"), p("172.16.0.0/12")}},
		{name: "IPv6", value: "fd00::1,fd00:1::/32", want: []netip.Prefix{p("fd00::1/128"), p("fd00:1::/32")}},
		{name: "a trailing comma is tolerated", value: "10.0.0.1,", want: []netip.Prefix{p("10.0.0.1/32")}},
		{name: "an IPv4-mapped entry is the IPv4 one", value: "::ffff:10.0.0.1", want: []netip.Prefix{p("10.0.0.1/32")}},
		{name: "an IPv4-mapped range is the IPv4 one", value: "::ffff:10.0.0.0/104", want: []netip.Prefix{p("10.0.0.0/8")}},
		{name: "a name is refused and named", value: "10.0.0.1,proxy.internal", wantErr: "proxy.internal"},
		{name: "a bad prefix length is refused and named", value: "10.0.0.0/33", wantErr: "10.0.0.0/33"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadWith(t, map[string]string{"TRUSTED_PROXIES": tc.value})
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, []netip.Prefix(cfg.TrustedProxies))
		})
	}
}

func TestLoad_ActorRateLimitAndSetupToken(t *testing.T) {
	cfg, err := loadWith(t, nil)
	require.NoError(t, err)
	require.Equal(t, 300, cfg.ActorRateLimitPerMinute, "the default")
	require.Empty(t, cfg.SetupToken)

	cfg, err = loadWith(t, map[string]string{"ACTOR_RATE_LIMIT_PER_MINUTE": "0", "SETUP_TOKEN": "a-long-setup-token"})
	require.NoError(t, err)
	require.Equal(t, 0, cfg.ActorRateLimitPerMinute)
	require.Equal(t, "a-long-setup-token", cfg.SetupToken)
}

// A negative limit would read as "off" to the limiter, silently; 0 is the one
// way to turn it off, so anything below it is a mistake and stops the start.
func TestLoad_NegativeActorRateLimitIsRefused(t *testing.T) {
	_, err := loadWith(t, map[string]string{"ACTOR_RATE_LIMIT_PER_MINUTE": "-1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "ACTOR_RATE_LIMIT_PER_MINUTE")
	require.Contains(t, err.Error(), "0 turns it off")
}
