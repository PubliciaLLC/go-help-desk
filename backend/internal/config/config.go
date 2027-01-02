package config

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/kelseyhightower/envconfig"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	// Database
	DatabaseURL string `envconfig:"DATABASE_URL" required:"true"`

	// Server
	HTTPPort int    `envconfig:"HTTP_PORT" default:"8080"`
	BaseURL  string `envconfig:"BASE_URL" required:"true"`

	// Auth
	// AuthRateLimitPerMinute is the per-minute figure for the sign-in and form
	// budgets. 0 turns off: the sign-in failure count and its tarpit, the
	// wrong-current-password count (change form and /me/reauth), and every
	// per-address budget that shares this figure (signup, verify-email GET and
	// POST, guest form, guest field lookup, guest follow-up, guest resend,
	// forgot-password with the sign-in mail, reset-password). The test harness
	// uses 0: a suite logging in hundreds of times a second is not an attack.
	// A negative value is refused at start.
	//
	// Failures only: a correct password is always honoured, so this cannot be
	// used to lock someone out of their own account. It is not TOTP: those are
	// counted durably on the user row (see user.MFAMaxFailedAttempts).
	//
	// It caps the status code, not the guessing: see AuthThrottleDelay, which
	// is what actually limits throughput.
	AuthRateLimitPerMinute int `envconfig:"AUTH_RATE_LIMIT_PER_MINUTE" default:"10"`

	// OAuthRateLimitPerMinute is how many requests a minute the MCP connection
	// endpoint /oauth/token takes from one address (an IPv6 address counts as
	// its /64). /api/v1/auth/oauth/token has no limit by design (DESIGN.md,
	// "OAuth token endpoint (C-09)"). Looser than AuthRateLimitPerMinute on
	// purpose: a connected app refreshes its token in the background, and every
	// app behind one office address shares the count. The other OAuth endpoints
	// (register, authorize, revoke) have fixed budgets. 0 turns the limit off.
	OAuthRateLimitPerMinute int `envconfig:"OAUTH_RATE_LIMIT_PER_MINUTE" default:"600"`

	// AuthThrottleDelay is how long a login for an account that has spent its
	// budget waits before the password is checked.
	//
	// The counter above could not limit guessing on its own, and measuring it
	// showed exactly that: with a limit of three, eight wrong guesses answered
	// 401 401 401 429 429 429 429 429 — and every one of those 429s had still
	// run the password check. An attacker who ignores the status code had
	// unlimited online guesses, bounded only by this server's bcrypt
	// throughput, around ten to fifteen a second per core. MFA is off by
	// default, so on most instances that was the only online defence.
	//
	// The delay is taken one request at a time per account, so it bounds
	// guesses per second rather than just slowing each one down. A legitimate
	// user is never refused — their correct password still works, one second
	// later — which is the property the ordering of this handler exists to
	// protect.
	//
	// 0 is refused at startup for safety; Load() returns an error unless
	// GHD_ALLOW_ZERO_AUTH_THROTTLE=1 (test-only, undocumented).
	AuthThrottleDelay time.Duration `envconfig:"AUTH_THROTTLE_DELAY" default:"1s"`

	// TrustedProxies are the addresses of the reverse proxies in front of this
	// server, as IPs or CIDR ranges. Only a request that arrives from one of
	// them has its X-Forwarded-For read, to find the client behind it; from
	// anyone else the header is ignored. List only your own proxies: a range
	// broad enough to include clients lets those clients name any address they
	// like. Empty (the default) trusts no header.
	TrustedProxies PrefixList `envconfig:"TRUSTED_PROXIES"`

	// ActorRateLimitPerMinute caps authenticated writes (every method but GET,
	// HEAD and OPTIONS) and MCP calls per account per minute, whatever mix of
	// session, keys and OAuth connections they arrive on. 0 turns it off.
	ActorRateLimitPerMinute int `envconfig:"ACTOR_RATE_LIMIT_PER_MINUTE" default:"300"`

	// SetupToken, when set, is required by POST /setup. Read by the setup
	// handler; unset leaves first-run setup open to whoever reaches the port
	// first. Load refuses one shorter than 16 characters.
	SetupToken string `envconfig:"SETUP_TOKEN"`

	SessionSecret string `envconfig:"SESSION_SECRET" required:"true"`
	// JWTSecret is the JWT signing key. If unset or under 32 bytes, a random
	// 32-byte key is generated once and stored in the database. A long env
	// value still wins. After resolution in main.go, this field holds the
	// effective key from that point on.
	JWTSecret string `envconfig:"JWT_SECRET"`

	// Email (optional — notifications disabled if not set)
	SMTPHost     string `envconfig:"SMTP_HOST"`
	SMTPPort     int    `envconfig:"SMTP_PORT" default:"587"`
	SMTPUser     string `envconfig:"SMTP_USER"`
	SMTPPassword string `envconfig:"SMTP_PASSWORD"`
	SMTPFrom     string `envconfig:"SMTP_FROM"`
	SLAEnabled   bool   `envconfig:"SLA_ENABLED" default:"false"`

	// Storage
	AttachmentDir string `envconfig:"ATTACHMENT_DIR" default:"/data/attachments"`

	// Antivirus — optional ClamAV daemon address (e.g. "tcp://localhost:3310").
	// When empty, virus scanning is skipped.
	ClamAVAddr string `envconfig:"CLAMAV_ADDR"`

	// Environment
	AppEnv   string `envconfig:"APP_ENV" default:"production"`
	LogLevel string `envconfig:"LOG_LEVEL" default:"info"`
}

// PrefixList is a comma-separated list of IP addresses and CIDR ranges, parsed
// when the configuration loads so that a bad entry stops the server at start,
// naming it. A bare address is a range of one. An IPv4-mapped IPv6 address is
// the IPv4 address it maps, because the server compares unmapped addresses.
type PrefixList []netip.Prefix

// Decode implements envconfig.Decoder.
func (l *PrefixList) Decode(value string) error {
	var out PrefixList
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		p, err := ParsePrefix(entry)
		if err != nil {
			return fmt.Errorf("%q is not an IP address or CIDR range", entry)
		}
		out = append(out, p)
	}
	*l = out
	return nil
}

// ParsePrefix reads one entry of such a list. The trusted_networks setting reads
// its entries with it too, so both lists spell an address the same way.
func ParsePrefix(s string) (netip.Prefix, error) {
	if !strings.Contains(s, "/") {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	if p.Addr().Is4In6() {
		if p.Bits() < 96 {
			return netip.Prefix{}, fmt.Errorf("a range wider than the IPv4-mapped block")
		}
		return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96), nil
	}
	return p.Masked(), nil
}

// Load reads configuration from environment variables.
func Load() (*Config, error) {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		return nil, err
	}

	// Validate AUTH_THROTTLE_DELAY: must be > 0 unless the test-only switch is set.
	if cfg.AuthThrottleDelay <= 0 {
		allowZero := os.Getenv("GHD_ALLOW_ZERO_AUTH_THROTTLE") == "1"
		if !allowZero {
			return nil, fmt.Errorf("AUTH_THROTTLE_DELAY must be a positive duration such as 1s; 0 removes the sign-in delay for accounts that have used up their failed-attempt budget, which makes online password guessing much faster")
		}
	}

	// 0 is the documented off; a negative number is a typo, not a choice.
	if cfg.AuthRateLimitPerMinute < 0 {
		return nil, fmt.Errorf("AUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number a minute, got %d; 0 turns off the sign-in count and tarpit and every per-address form budget", cfg.AuthRateLimitPerMinute)
	}

	if cfg.ActorRateLimitPerMinute < 0 {
		return nil, fmt.Errorf("ACTOR_RATE_LIMIT_PER_MINUTE must be 0 or more, not %d; 0 turns it off", cfg.ActorRateLimitPerMinute)
	}

	// A guess at the setup token costs nothing and setup has no rate limit, so
	// a short one is a lock that opens to a loop.
	if n := len(cfg.SetupToken); n > 0 && n < minSetupTokenLen {
		return nil, fmt.Errorf("SETUP_TOKEN must be at least %d characters, not %d; use a long random value (for example `openssl rand -hex 24`)", minSetupTokenLen, n)
	}

	// Validate OAUTH_RATE_LIMIT_PER_MINUTE: 0 is the documented "off"; a negative
	// number would also switch the limit off (the limiter treats any limit at or
	// below zero as unlimited), which is a typo and not a choice.
	if cfg.OAuthRateLimitPerMinute < 0 {
		return nil, fmt.Errorf("OAUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number of requests a minute, got %d", cfg.OAuthRateLimitPerMinute)
	}

	return &cfg, nil
}

// minSetupTokenLen is the shortest SETUP_TOKEN Load accepts.
const minSetupTokenLen = 16

// IsDevelopment returns true when running in development mode.
func (c *Config) IsDevelopment() bool {
	return c.AppEnv == "development"
}

// EmailEnabled returns true when SMTP is configured in the environment.
// Environment only: the server asks Server.emailOn, which also reads the
// saved settings and the Send email switch. Only the startup line uses this.
func (c *Config) EmailEnabled() bool {
	return c.SMTPHost != "" && c.SMTPFrom != ""
}

// EmailStatus says in one line whether email is on and, if not, what is
// missing. Environment only: the server asks Server.emailOn; only the startup
// line uses this. misconfigured is true when exactly one of SMTP_HOST and SMTP_FROM is
// set: that is a mistake, where neither set is a choice.
func (c *Config) EmailStatus() (msg string, misconfigured bool) {
	switch {
	case c.EmailEnabled():
		return "email enabled", false
	case c.SMTPHost != "":
		return "email disabled: SMTP_HOST is set but SMTP_FROM is not", true
	case c.SMTPFrom != "":
		return "email disabled: SMTP_FROM is set but SMTP_HOST is not", true
	}
	return "email disabled: SMTP_HOST and SMTP_FROM are not set", false
}
