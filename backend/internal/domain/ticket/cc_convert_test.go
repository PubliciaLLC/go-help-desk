package ticket

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// convertAccount is a live user-role account whose current address is pat@.
func convertAccount() user.User {
	return user.User{ID: uuid.New(), Email: "pat@example.test", Role: user.RoleUser}
}

func TestConvert_OnlyUserRole(t *testing.T) {
	cases := []struct {
		name   string
		addr   string // "" means the account's own address
		mutate func(*user.User)
		want   bool
	}{
		{name: "a live user-role account converts", want: true},
		{name: "a staff account stays email-only", mutate: func(u *user.User) { u.Role = user.RoleStaff }},
		{name: "an admin account stays email-only", mutate: func(u *user.User) { u.Role = user.RoleAdmin }},
		{name: "an unrecognised role stays email-only", mutate: func(u *user.User) { u.Role = user.Role("guest") }},
		{name: "a disabled account stays email-only", mutate: func(u *user.User) { u.Disabled = true }},
		{name: "a deleted account stays email-only", mutate: func(u *user.User) {
			now := time.Now()
			u.DeletedAt = &now
		}},
		{name: "an address that is not the account's current one stays email-only", addr: "old@example.test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := convertAccount()
			if tc.mutate != nil {
				tc.mutate(&u)
			}
			addr := tc.addr
			if addr == "" {
				addr = u.Email
			}
			if got := ccConvertible(addr, u, nil); got != tc.want {
				t.Fatalf("ccConvertible = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConvert_NeverServiceAccount(t *testing.T) {
	u := convertAccount()
	u.ServiceAccount = true
	if ccConvertible(u.Email, u, nil) {
		t.Fatal("a service account converted a copy row")
	}
}

func TestConvert_DomainListWhenSet(t *testing.T) {
	cases := []struct {
		name    string
		domains []string
		addr    string
		want    bool
	}{
		{name: "an empty list is unrestricted", domains: nil, addr: "pat@example.test", want: true},
		{name: "an address in the list converts", domains: []string{"example.test"}, addr: "pat@example.test", want: true},
		{name: "the list is matched without regard to case", domains: []string{"Example.TEST"}, addr: "pat@example.test", want: true},
		{name: "an address outside the list stays email-only", domains: []string{"corp.test"}, addr: "pat@example.test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := user.User{ID: uuid.New(), Email: tc.addr, Role: user.RoleUser}
			if got := ccConvertible(tc.addr, u, tc.domains); got != tc.want {
				t.Fatalf("ccConvertible = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestConvert_TierUnchanged: converting a row changes nothing that was granted.
// The tier of an email-only row, seen by the guest it was sent to, is the tier
// the same row has once an ordinary user account holds it (T2).
func TestConvert_TierUnchanged(t *testing.T) {
	cases := []struct {
		name string
		row  CCRow
	}{
		{name: "read only", row: CCRow{AddedBy: AddedByRequester}},
		{name: "can reply", row: CCRow{AddedBy: AddedByRequester, CanReply: true}},
		{name: "staff read only", row: CCRow{AddedBy: AddedByStaff, StaffGrant: true}},
		{name: "staff can reply", row: CCRow{AddedBy: AddedByStaff, CanReply: true, StaffGrant: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.row
			after := tc.row
			after.Linked = true
			if got, want := EffectiveCCAccess(after, viewer.Requester), EffectiveCCAccess(before, viewer.Guest); got != want {
				t.Fatalf("tier after conversion = %v, want %v", got, want)
			}
		})
	}
}
