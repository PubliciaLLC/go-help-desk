package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A decision reader answers a read that fails as an error: never the default,
// which can be longer than the limit an administrator set.
func TestReadAPIKeyMaxLifetimeYears(t *testing.T) {
	cases := []struct {
		name string
		raw  any // nil: no row
		want int
	}{
		{"no row reads as the default", nil, 2},
		{"a value that does not parse reads as the default", "not json", 2},
		{"zero is out of range and reads as the default", 0, 2},
		{"six is out of range and reads as the default", 6, 2},
		{"minus two is out of range and reads as the default", -2, 2},
		{"one is the limit", 1, 1},
		{"minus one is no limit", -1, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			if tc.raw != nil {
				seed(t, f, map[string]any{admin.KeyAPIKeyMaxLifetimeYears: tc.raw})
			}
			got, err := admin.NewService(f).ReadAPIKeyMaxLifetimeYears(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("a read that fails is an error that names the setting", func(t *testing.T) {
		f := newFakeAdminStore()
		fault := errors.New("pq: the database is down")
		svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyAPIKeyMaxLifetimeYears, err: fault})
		got, err := svc.ReadAPIKeyMaxLifetimeYears(context.Background())
		require.ErrorIs(t, err, fault)
		require.Contains(t, err.Error(), admin.KeyAPIKeyMaxLifetimeYears)
		require.Zero(t, got)
	})
}

// The scanner address decides whether an upload is scanned at all: with no
// address the default policy is off. A read that fails is therefore an error,
// never "no address".
func TestReadAttachmentScanAddress(t *testing.T) {
	cases := []struct {
		name string
		raw  any // nil: no row
		want string
	}{
		{"no row is no address", nil, ""},
		{"a value that does not parse is no address", "not json", ""},
		{"a value that is not a string is no address", 5, ""},
		{"the address is trimmed", "  tcp://scan:3310 ", "tcp://scan:3310"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			if tc.raw != nil {
				seed(t, f, map[string]any{admin.KeyAttachmentScanAddress: tc.raw})
			}
			got, err := admin.NewService(f).ReadAttachmentScanAddress(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("a read that fails is an error that names the setting", func(t *testing.T) {
		f := newFakeAdminStore()
		fault := errors.New("pq: the database is down")
		svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyAttachmentScanAddress, err: fault})
		got, err := svc.ReadAttachmentScanAddress(context.Background())
		require.ErrorIs(t, err, fault)
		require.Contains(t, err.Error(), admin.KeyAttachmentScanAddress)
		require.Empty(t, got)
	})
}

// The scan policy decides whether an unscannable upload is refused or stored.
// With no scanner address the derived policy is off, so a read that fails must
// be an error: taken as the derived default it would store the file unscanned
// when the administrator saved "required".
func TestReadAttachmentScanPolicy(t *testing.T) {
	cases := []struct {
		name           string
		raw            any // nil: no row
		addrConfigured bool
		want           string
	}{
		{"no row and no address is off", nil, false, "off"},
		{"no row and an address is required", nil, true, "required"},
		{"a saved policy is kept", "permissive", false, "permissive"},
		{"an invalid value derives the default", "bogus", false, "off"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			if tc.raw != nil {
				seed(t, f, map[string]any{admin.KeyAttachmentScanPolicy: tc.raw})
			}
			got, err := admin.NewService(f).ReadAttachmentScanPolicy(context.Background(), tc.addrConfigured)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}

	t.Run("a read that fails is an error that names the setting", func(t *testing.T) {
		f := newFakeAdminStore()
		fault := errors.New("pq: the database is down")
		svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyAttachmentScanPolicy, err: fault})
		_, err := svc.ReadAttachmentScanPolicy(context.Background(), false)
		require.ErrorIs(t, err, fault)
		require.Contains(t, err.Error(), admin.KeyAttachmentScanPolicy)
	})
}

// The display wrapper keeps the derived default on a fault: the scan status
// switches on the policy, and "" falls to a branch that says uploads are
// accepted unscanned, which is false while uploads are refused.
func TestAttachmentScanPolicyDisplayOnFault(t *testing.T) {
	cases := []struct {
		name           string
		addrConfigured bool
		want           antivirus.Policy
	}{
		{"no address derives off", false, antivirus.PolicyOff},
		{"an address derives required", true, antivirus.PolicyRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyAttachmentScanPolicy, err: errors.New("pq: the database is down")})
			require.Equal(t, tc.want, svc.AttachmentScanPolicy(context.Background(), tc.addrConfigured))
		})
	}
}
