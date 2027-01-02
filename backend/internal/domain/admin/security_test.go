package admin_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

var unreadableLists = []string{
	"not json", `null`, `"example.com"`, `{"0":"example.com"}`, `5`,
	`["example.com",5]`, `["example.com",null]`, `["example.com"`, `[["example.com"]]`,
}

var unreadableSwitches = []string{"not json", `null`, `"False"`, `" true"`, `""`, `0`, `[]`, `{}`}

func TestUnreadableDomainListIsRefused(t *testing.T) {
	ctx := context.Background()
	for _, raw := range unreadableLists {
		t.Run(raw, func(t *testing.T) {
			svc := admin.NewService(seeded(map[string]string{admin.KeyAllowedEmailDomains: raw}))
			got, err := svc.ReadAllowedEmailDomains(ctx)
			require.ErrorIs(t, err, admin.ErrSettingUnreadable)
			require.Contains(t, err.Error(), admin.KeyAllowedEmailDomains, "the error names the setting")
			require.Nil(t, got)
		})
	}
	got, err := admin.NewService(seeded(map[string]string{admin.KeyAllowedEmailDomains: `[]`})).ReadAllowedEmailDomains(ctx)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestUnreadableSwitchesReadStrict(t *testing.T) {
	ctx := context.Background()
	for _, raw := range unreadableSwitches {
		t.Run(raw, func(t *testing.T) {
			svc := admin.NewService(seeded(map[string]string{
				admin.KeyMFAEnabled: raw, admin.KeySAMLEnabled: raw, admin.KeySAMLSignRequests: raw,
				admin.KeySelfSignupEnabled: raw, admin.KeyOpenRegistrationEnabled: raw,
				admin.KeyTicketScopeEnforced: raw,
			}))
			require.True(t, svc.TicketScopeEnforced(ctx))
			require.True(t, svc.MFAEnabled(ctx))
			require.True(t, svc.SAMLEnabled(ctx))
			for name, read := range map[string]func(context.Context) (bool, error){
				"saml": svc.ReadSAMLEnabled, "signing": svc.ReadSAMLSignRequests,
			} {
				got, err := read(ctx)
				require.NoError(t, err)
				require.True(t, got, name)
			}
			require.False(t, svc.SelfSignupEnabled(ctx))
			require.False(t, svc.OpenRegistrationEnabled(ctx))
		})
	}
}

// Releases before 1.3.0 saved whatever JSON they were sent, so a switch stored
// as the text "true" or "false" says what it says; it is not damaged.
func TestSwitchesStoredAsTextReadAsTheySay(t *testing.T) {
	ctx := context.Background()
	for raw, want := range map[string]bool{`"true"`: true, `"false"`: false} {
		t.Run(raw, func(t *testing.T) {
			keys := []string{
				admin.KeyMFAEnabled, admin.KeySAMLEnabled, admin.KeySAMLSignRequests, admin.KeySelfSignupEnabled,
				admin.KeyOpenRegistrationEnabled, admin.KeyTicketScopeEnforced,
			}
			stored := map[string]string{}
			for _, k := range keys {
				stored[k] = raw
				value, unreadable := admin.InForce(k, []byte(raw))
				require.False(t, unreadable, k)
				require.Equal(t, strings.Trim(raw, `"`), string(value), k)
			}
			svc := admin.NewService(seeded(stored))
			require.Equal(t, want, svc.MFAEnabled(ctx))
			require.Equal(t, want, svc.SAMLEnabled(ctx))
			signing, err := svc.ReadSAMLSignRequests(ctx)
			require.NoError(t, err)
			require.Equal(t, want, signing)
			require.Equal(t, want, svc.SelfSignupEnabled(ctx))
			require.Equal(t, want, svc.OpenRegistrationEnabled(ctx))
			require.Equal(t, want, svc.TicketScopeEnforced(ctx))
			for _, k := range []string{admin.KeySelfSignupEnabled, admin.KeyOpenRegistrationEnabled} {
				got, err := svc.GetBool(ctx, k)
				require.NoError(t, err, k)
				require.Equal(t, want, got, k)
			}
		})
	}
}

func TestUnreadableRoleListsMeanEveryRole(t *testing.T) {
	ctx := context.Background()
	for _, raw := range unreadableLists {
		t.Run(raw, func(t *testing.T) {
			enforced := admin.NewService(seeded(map[string]string{admin.KeyMFAEnabled: "true", admin.KeyMFAEnforcedRoles: raw}))
			passkey := admin.NewService(seeded(map[string]string{admin.KeyMFAEnabled: "true", admin.KeyPasskeyRequiredRoles: raw}))
			for _, role := range []string{"admin", "staff", "user"} {
				for _, svc := range []*admin.Service{enforced, passkey} {
					got, err := svc.MFARequiredFor(ctx, role)
					require.NoError(t, err)
					require.True(t, got, role)
				}
				got, err := passkey.PasskeyRequiredFor(ctx, role)
				require.NoError(t, err)
				require.True(t, got, role)
			}
			require.Equal(t, []string{"admin", "staff", "user"}, passkey.PasskeyRequiredRoles(ctx))
		})
	}
	nets, err := admin.NewService(seeded(map[string]string{admin.KeyTrustedNetworks: `"0.0.0.0/0"`})).ReadTrustedNetworks(ctx)
	require.NoError(t, err)
	require.Empty(t, nets, "no address is exempt")
}

func TestOtherUnreadableSecuritySettingsReadStrict(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{"not json", `null`, `{}`} {
		t.Run(raw, func(t *testing.T) {
			svc := admin.NewService(seeded(map[string]string{
				admin.KeyAttachmentAllowedTypes: raw, admin.KeyAttachmentScanPolicy: raw,
				admin.KeyAttachmentScanAddress: raw, admin.KeyAPIKeyMaxLifetimeYears: raw,
				admin.KeyPasswordRehashGraceDays: raw, admin.KeyPasswordRehashStartedAt: raw,
			}))
			require.Empty(t, svc.AllowedTypes(ctx))
			policy, err := svc.ReadAttachmentScanPolicy(ctx, false)
			require.NoError(t, err)
			require.Equal(t, attachment.ScanPolicyRequired, policy)
			_, err = svc.ReadAttachmentScanAddress(ctx)
			require.ErrorIs(t, err, admin.ErrSettingUnreadable)
			years, err := svc.ReadAPIKeyMaxLifetimeYears(ctx)
			require.NoError(t, err)
			require.Equal(t, 1, years)
			require.Equal(t, admin.PasswordRehashGraceMin, svc.PasswordRehashGraceDays(ctx))
			deadline, ok := svc.PasswordRehashDeadline(ctx)
			require.True(t, ok)
			require.Less(t, deadline.Year(), 2000, "the grace period has ended")
		})
	}
}

func TestInForce(t *testing.T) {
	v, bad := admin.InForce(admin.KeyMFAEnabled, []byte(`"no"`))
	require.True(t, bad)
	require.JSONEq(t, `true`, string(v))
	v, bad = admin.InForce(admin.KeyMFAEnabled, []byte(`false`))
	require.False(t, bad)
	require.Equal(t, `false`, string(v))
	v, bad = admin.InForce(admin.KeyAllowedEmailDomains, []byte(`5`))
	require.True(t, bad)
	require.Nil(t, v, "no value stands for refusing everyone")
	v, bad = admin.InForce(admin.KeySiteName, []byte(`5`))
	require.False(t, bad, "not a security setting")
	require.Equal(t, `5`, string(v))
}
