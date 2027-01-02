package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A stored list that cannot be decoded is an error, not an empty list.
var unreadableLists = map[string]string{
	"not json":              "not json",
	"a string":              `"example.com"`,
	"an object":             `{"0":"example.com"}`,
	"a number":              `5`,
	"a number in the list":  `["example.com",5]`,
	"an unfinished list":    `["example.com"`,
	"a list of lists":       `[["example.com"]]`,
	"a boolean in the list": `[true]`,
}

func TestUnreadableDomainListIsAnError(t *testing.T) {
	ctx := context.Background()
	for name, raw := range unreadableLists {
		t.Run(name, func(t *testing.T) {
			f := seeded(map[string]string{admin.KeyAllowedEmailDomains: raw, admin.KeyTrustedNetworks: raw})
			svc := admin.NewService(f)

			got, err := svc.ReadAllowedEmailDomains(ctx)
			require.ErrorIs(t, err, admin.ErrSettingUnreadable)
			require.Contains(t, err.Error(), admin.KeyAllowedEmailDomains, "the error names the setting")
			require.Nil(t, got)

			nets, err := svc.ReadTrustedNetworks(ctx)
			require.ErrorIs(t, err, admin.ErrSettingUnreadable)
			require.Nil(t, nets, "no address is exempt")
		})
	}

	for name, raw := range map[string]string{"empty": `[]`, "null": `null`} {
		t.Run(name+" is an empty list", func(t *testing.T) {
			svc := admin.NewService(seeded(map[string]string{admin.KeyAllowedEmailDomains: raw}))
			got, err := svc.ReadAllowedEmailDomains(ctx)
			require.NoError(t, err)
			require.Empty(t, got)
		})
	}
}

// For the MFA lists "refuse" cannot mean "refuse the sign-in": that would lock
// out every administrator, who could then never save the list again. Every role
// owes a second factor instead, and can enrol one.
func TestUnreadableMFAListRequiresASecondFactorFromEveryRole(t *testing.T) {
	ctx := context.Background()
	for _, key := range []string{admin.KeyMFAEnforcedRoles, admin.KeyPasskeyRequiredRoles} {
		for _, role := range []string{"admin", "staff", "user"} {
			t.Run(key+" "+role, func(t *testing.T) {
				svc := admin.NewService(seeded(map[string]string{admin.KeyMFAEnabled: "true", key: `"admin"`}))
				got, err := svc.MFARequiredFor(ctx, role)
				require.NoError(t, err)
				require.True(t, got)

				// Which roles need a passkey is unknown, and demanding one from
				// everybody would strand people who have none.
				got, err = svc.PasskeyRequiredFor(ctx, role)
				require.NoError(t, err)
				require.False(t, got)
			})
		}
		t.Run(key+" with MFA off", func(t *testing.T) {
			svc := admin.NewService(seeded(map[string]string{admin.KeyMFAEnabled: "false", key: `"admin"`}))
			got, err := svc.MFARequiredFor(ctx, "admin")
			require.NoError(t, err)
			require.False(t, got)
		})
	}
}
