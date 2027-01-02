package ticket_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// copyRow is a stored copy row as the send step reads it.
func copyRow(linked bool, addedBy string, canReply, staffGrant bool) ticket.CCRecord {
	r := ticket.CCRecord{ID: uuid.New(), Email: "copy@example.test", AddedBy: addedBy, CanReply: canReply, StaffGrant: staffGrant}
	if linked {
		r.UserID = uuid.NullUUID{UUID: uuid.New(), Valid: true}
	}
	return r
}

func TestCCMail_DeletedOrDisabledSkipped(t *testing.T) {
	now := time.Now()
	live := &user.User{ID: uuid.New(), Email: "live@example.test", Role: user.RoleUser}
	disabled := &user.User{ID: uuid.New(), Email: "off@example.test", Role: user.RoleUser, Disabled: true}
	deleted := &user.User{ID: uuid.New(), Email: "gone@example.test", Role: user.RoleUser, DeletedAt: &now}
	service := &user.User{ID: uuid.New(), Email: "svc@example.test", Role: user.RoleUser, ServiceAccount: true}

	cases := []struct {
		name    string
		account *user.User
		linked  bool
		want    bool
		email   string
	}{
		{name: "live account is mailed at its current address", account: live, linked: true, want: true, email: "live@example.test"},
		{name: "disabled account is skipped", account: disabled, linked: true},
		{name: "deleted account is skipped", account: deleted, linked: true},
		{name: "service account is skipped", account: service, linked: true},
		{name: "a linked row whose account is gone is skipped", account: nil, linked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := copyRow(tc.linked, "requester", true, false)
			got, ok := ticket.DecideCopyMail(r, tc.account, true, "")
			require.Equal(t, tc.want, ok)
			if tc.want {
				require.Equal(t, tc.email, got.Email)
				require.False(t, got.Own, "a linked copy signs in; it is not sent its own link")
			}
		})
	}
}

func TestCCMail_PositionPausesEveryCopy(t *testing.T) {
	acct := &user.User{ID: uuid.New(), Email: "a@example.test", Role: user.RoleUser}
	cases := []struct {
		name    string
		row     ticket.CCRecord
		account *user.User
		reaches bool
		want    bool
		own     bool
	}{
		{"email-only, does not reach", copyRow(false, "requester", true, false), nil, false, false, false},
		{"email-only, reaches", copyRow(false, "requester", true, false), nil, true, true, true},
		{"linked account, does not reach", copyRow(true, "requester", true, false), acct, false, false, false},
		{"linked account, reaches", copyRow(true, "requester", true, false), acct, true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ticket.DecideCopyMail(tc.row, tc.account, tc.reaches, "")
			require.Equal(t, tc.want, ok)
			if tc.want {
				require.Equal(t, tc.own, got.Own, "an email-only copy is mailed its own link; a linked one signs in")
			}
		})
	}
}

func TestCCMail_Dedupe(t *testing.T) {
	const requester = "req@example.test"
	acct := &user.User{ID: uuid.New(), Email: requester, Role: user.RoleUser}
	_, ok := ticket.DecideCopyMail(copyRow(true, "requester", true, false), acct, true, requester)
	require.False(t, ok, "a copy at the requester's own address is not mailed twice")

	guestCopy := copyRow(false, "requester", true, false)
	guestCopy.Email = "REQ@example.test"
	_, ok = ticket.DecideCopyMail(guestCopy, nil, true, requester)
	require.False(t, ok, "the comparison ignores case")

	_, ok = ticket.DecideCopyMail(copyRow(false, "requester", true, false), nil, true, requester)
	require.True(t, ok, "a different address is mailed")

	// Staff mail wins (S3): a copy at the address of a staff member the change
	// mails is not mailed, whether the copy is email-only or a linked account.
	const staffAddr = "staff@example.test"
	staffCopy := copyRow(false, "requester", true, false)
	staffCopy.Email = staffAddr
	_, ok = ticket.DecideCopyMail(staffCopy, nil, true, requester, "STAFF@example.test")
	require.False(t, ok, "a copy at a staff member's address is not mailed twice")

	staffAcct := &user.User{ID: uuid.New(), Email: staffAddr, Role: user.RoleUser}
	_, ok = ticket.DecideCopyMail(copyRow(true, "requester", true, false), staffAcct, true, requester, staffAddr)
	require.False(t, ok, "a linked copy whose account the change mails to staff is not mailed twice")

	_, ok = ticket.DecideCopyMail(copyRow(false, "requester", true, false), nil, true, requester, staffAddr)
	require.True(t, ok, "a copy at another address is still mailed")
}

func TestCCMail_ReadOnlyNotice(t *testing.T) {
	ro, ok := ticket.DecideCopyMail(copyRow(false, "staff", false, true), nil, true, "")
	require.True(t, ok)
	require.True(t, ro.ReadOnly, "a read-only copy's mail carries the read-only notice")

	rep, ok := ticket.DecideCopyMail(copyRow(false, "requester", true, false), nil, true, "")
	require.True(t, ok)
	require.False(t, rep.ReadOnly)

	// A staff-granted account that is staff now reads internal notes, so it
	// is not read-only and is mailed as a copy who can reply.
	staffAcct := &user.User{ID: uuid.New(), Email: "s@example.test", Role: user.RoleStaff}
	row := copyRow(true, "staff", false, true)
	got, ok := ticket.DecideCopyMail(row, staffAcct, true, "")
	require.True(t, ok)
	require.False(t, got.ReadOnly)
	require.Equal(t, ticket.EffectiveCCAccess(ticket.CCRow{Linked: true, AddedBy: ticket.AddedByStaff, CanReply: false, StaffGrant: true}, viewer.Staff), ticket.CCReplyNotes)
}
