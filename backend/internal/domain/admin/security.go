package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

// Every security setting is read through here, so a stored value that cannot be
// decoded has one outcome: the strict one below, never the default. A setting
// with an empty strict value has none and is refused (ErrSettingUnreadable).
// Administrators locked out by a strict value recover with "server unlock" and
// save the setting again.
//
// A new security setting is a row here.
var securitySettings = map[string]struct {
	readable func(raw []byte) bool
	strict   string
}{
	KeyMFAEnabled:              {isBool, `true`},
	KeySAMLEnabled:             {isBool, `true`},
	KeySAMLSignRequests:        {isBool, `true`},
	KeySelfSignupEnabled:       {isBool, `false`},
	KeyOpenRegistrationEnabled: {isBool, `false`},
	KeyTicketScopeEnforced:     {isBool, `true`},
	KeyMFAEnforcedRoles:        {isStringList, `["admin","staff","user"]`},
	KeyPasskeyRequiredRoles:    {isStringList, `["admin","staff","user"]`},
	KeyAllowedEmailDomains:     {isStringList, ""},
	KeyTrustedNetworks:         {isStringList, `[]`},
	KeyAttachmentAllowedTypes:  {isStringList, `[]`},
	KeyAttachmentScanPolicy:    {isScanPolicy, `"required"`},
	KeyAttachmentScanAddress:   {isString, ""},
	KeyAPIKeyMaxLifetimeYears:  {isInt, `1`},
	KeyPasswordRehashGraceDays: {isInt, fmt.Sprint(PasswordRehashGraceMin)},
	// A date long past: the grace period has ended.
	KeyPasswordRehashStartedAt: {isTime, `"1970-01-01T00:00:00Z"`},
}

// decodes reports whether raw is a T. null is not: Unmarshal accepts it and
// leaves the zero value, which is the permissive one.
func decodes[T any](raw []byte) bool {
	var v *T
	return json.Unmarshal(raw, &v) == nil && v != nil
}

func isBool(raw []byte) bool   { return decodes[bool](raw) }
func isInt(raw []byte) bool    { return decodes[int](raw) }
func isString(raw []byte) bool { return decodes[string](raw) }

func isStringList(raw []byte) bool {
	var v []*string
	return json.Unmarshal(raw, &v) == nil && v != nil && !slices.Contains(v, nil)
}

func isScanPolicy(raw []byte) bool {
	var v string
	return json.Unmarshal(raw, &v) == nil && attachment.ValidScanPolicy(v)
}

func isTime(raw []byte) bool {
	var v string
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	_, err := time.Parse(time.RFC3339, v)
	return err == nil
}

// switchFromText is the boolean a security switch stored as the text "true" or
// "false" says, and raw for anything else. Releases before 1.3.0 saved whatever
// JSON the settings API was sent, so these are old values, not damaged ones.
// Except "true" where on is the looser side (sign-up): those releases read it
// as off and an upgrade must not turn it on, so it stays unreadable, which
// reads off and is reported.
func switchFromText(key string, raw []byte) []byte {
	// Every switch in the table, and only those, has a boolean strict value.
	strict := securitySettings[key].strict
	switch {
	case string(raw) == `"true"` && strict == `true`:
		return []byte(`true`)
	case string(raw) == `"false"` && (strict == `true` || strict == `false`):
		return []byte(`false`)
	}
	return raw
}

// InForce is what the stored value of key means. A security setting that cannot
// be decoded answers its strict value with unreadable true, and nil where no
// value stands for "refuse". Any other key answers raw.
func InForce(key string, raw []byte) (value []byte, unreadable bool) {
	raw = switchFromText(key, raw)
	s, ok := securitySettings[key]
	if !ok || s.readable(raw) {
		return raw, false
	}
	if s.strict == "" {
		return nil, true
	}
	return []byte(s.strict), true
}

// readSecurity reads a security setting. No row is absent. A read that FAILS is
// an error, never a default: an unreadable restriction must not become no
// restriction.
func readSecurity[T any](ctx context.Context, s *Service, key string, absent T) (T, error) {
	var v T
	raw, err := s.get(ctx, key)
	if errors.Is(err, ErrSettingNotFound) {
		return absent, nil
	}
	if err != nil {
		return v, fmt.Errorf("reading %s: %w", key, err)
	}
	value, _ := InForce(key, raw)
	if value == nil {
		return v, fmt.Errorf("reading %s: %w", key, ErrSettingUnreadable)
	}
	if err := json.Unmarshal(value, &v); err != nil {
		return v, fmt.Errorf("reading %s: %w", key, err)
	}
	return v, nil
}

// readFlag and readList are readSecurity for a switch (no row is off) and a
// list (no row is none).
func (s *Service) readFlag(ctx context.Context, key string) (bool, error) {
	return readSecurity(ctx, s, key, false)
}

func (s *Service) readList(ctx context.Context, key string) ([]string, error) {
	return readSecurity[[]string](ctx, s, key, nil)
}
