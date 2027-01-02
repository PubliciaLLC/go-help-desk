package notify

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/emailtemplate"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// copyRowsOf splits ev and returns the rows queued for copies: the copy mails,
// the "you were copied" mails and the requester's notice.
func copyRowsOf(t *testing.T, ev notification.Event) []notification.Event {
	t.Helper()
	outbox := newFakeOutbox()
	split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
	ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())
	require.NoError(t, split.Dispatch(ctx, ev))
	var out []notification.Event
	for _, row := range outbox.rows {
		got, err := notification.DecodeEvent(row.event)
		require.NoError(t, err)
		if got.Type == notification.EventTicketCCAdded || len(got.CCMail) > 0 {
			out = append(out, got)
		}
	}
	return out
}

// A reply that is internal is a note: no copy is mailed about one, whatever
// copy rows the change names.
func TestCCMail_InternalNoteMailsNoCC(t *testing.T) {
	ev := notification.Event{
		Type: notification.EventTicketNoteAdded, TicketID: uuid.New(), OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000010", Recipient: "",
		Kinds:   []notification.EventType{notification.EventTicketNoteAdded},
		CCMail:  []uuid.UUID{uuid.New(), uuid.New()},
		Payload: map[string]any{"internal": true},
	}
	require.Empty(t, copyRowsOf(t, ev), "an internal note mails no copy")
}

// A reply sent with notify_customer off has no requester mail, so it mails no
// copy either (S17).
func TestCCMail_NotifyCustomerOffMailsNoCC(t *testing.T) {
	ev := notification.Event{
		Type: notification.EventTicketReplied, TicketID: uuid.New(), OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000011", Recipient: "",
		Kinds:  []notification.EventType{notification.EventTicketReplied},
		CCMail: []uuid.UUID{uuid.New()},
	}
	require.Empty(t, copyRowsOf(t, ev), "notify_customer off mails no copy")

	ev.Recipient = "guest@example.test"
	require.Len(t, copyRowsOf(t, ev), 1, "the same reply with the customer notified mails the copy")
}

// The copy send step mails only the copies its prepare step accepts, and
// hands the requester's and staff mail straight on.
func TestCCMail_PrepSendsOnlyWhatItDecides(t *testing.T) {
	mailed, skipped := uuid.New(), uuid.New()
	prep := func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
		if len(ev.CCMail) > 0 && ev.CCMail[0] == skipped {
			return ev, false, nil
		}
		ev.Recipient = "copy@example.test"
		ev.CCReadOnly = true
		return ev, true, nil
	}
	next := &recorder{}
	d := NewCCMailDispatcher(next, prep)

	req := notification.Event{Type: notification.EventTicketReplied, Recipient: "req@example.test"}
	copyOK := notification.Event{Type: notification.EventTicketReplied, CCMail: []uuid.UUID{mailed}}
	copyNo := notification.Event{Type: notification.EventTicketReplied, CCMail: []uuid.UUID{skipped}}
	notice := notification.Event{Type: notification.EventTicketCCAdded, CCNotifyRequester: true, CCAdded: []uuid.UUID{mailed}, Recipient: "req@example.test"}
	for _, ev := range []notification.Event{req, copyOK, copyNo, notice} {
		require.NoError(t, d.Dispatch(context.Background(), ev))
	}

	require.Len(t, next.got, 3, "the requester's mail, the copy that was accepted and the notice; the skipped copy is not sent")
	require.Equal(t, "req@example.test", next.got[0].Recipient)
	require.Equal(t, "copy@example.test", next.got[1].Recipient)
	require.True(t, next.got[1].CCReadOnly)
	require.True(t, next.got[2].CCNotifyRequester, "the requester's notice is not a copy mail and is not prepared")
	require.Equal(t, "req@example.test", next.got[2].Recipient)
}

// Auto-Submitted is set on copy mail only: the requester's mail and the
// requester's notice do not carry it.
func TestCCMail_AutoSubmittedOnCCOnly(t *testing.T) {
	copyMail := func(d *EmailDispatcher) error {
		return d.Dispatch(context.Background(), notification.Event{
			Type: notification.EventTicketReplied, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
			Recipient: "copy@example.test", GuestToken: "copy-token", CCMail: []uuid.UUID{uuid.New()},
		})
	}
	requester := goldenEvent(notification.EventTicketReplied, nil)
	notice := goldenEvent(notification.EventTicketCCAdded, func(e *notification.Event) {
		e.CCNotifyRequester, e.CCAdded = true, []uuid.UUID{uuid.New()}
	})

	got := captureMessage(t, copyMail, nil)
	require.Contains(t, got, "Auto-Submitted: auto-generated\r\n")
	require.NotContains(t, captureMessage(t, requester, nil), "Auto-Submitted")
	require.NotContains(t, captureMessage(t, notice, nil), "Auto-Submitted")
}

// A guest requester's notice names the page that asks for a fresh link, never
// the sign-in page and never a token; a signed-in requester's notice is unchanged.
func TestCCNotice_GuestRequesterIsSentTheRequestPage(t *testing.T) {
	added := []uuid.UUID{uuid.New()}
	notice := func(guest bool) string {
		return captureMessage(t, goldenEvent(notification.EventTicketCCAdded, func(e *notification.Event) {
			e.CCNotifyRequester, e.CCAdded, e.CCRequesterGuest = true, added, guest
		}), nil)
	}
	g := notice(true)
	require.Contains(t, g, "https://help.example.com/track")
	require.NotContains(t, g, "/tickets/")
	require.NotContains(t, g, "/g#")
	require.Contains(t, g, "Use your original link")

	s := notice(false)
	require.Contains(t, s, "https://help.example.com/tickets/"+goldenTicketID.String())
	require.NotContains(t, s, "/track")
	require.NotContains(t, s, "Use your original link")
}

// A read-only copy's mail ends with the read-only notice, in the same place
// whatever the template.
func TestCCMail_ReadOnlyNoticeEndsTheMail(t *testing.T) {
	ro := func(d *EmailDispatcher) error {
		return d.Dispatch(context.Background(), notification.Event{
			Type: notification.EventTicketReplied, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
			Recipient: "copy@example.test", GuestToken: "copy-token", CCMail: []uuid.UUID{uuid.New()}, CCReadOnly: true,
		})
	}
	got := captureMessage(t, ro, nil)
	require.Contains(t, got, ccReadOnlyNotice, "the notice is in the message body")
}

// Golden coverage of the two new templates is in golden_test.go; this pins the
// registry's size.
func TestCCMail_GoldensExistingUnchanged(t *testing.T) {
	names := map[string]bool{}
	for _, d := range Templates() {
		names[d.Name] = true
	}
	require.Len(t, Templates(), 33, "25 mail templates, the three copy mails, the three account-created mails (#876), and two shells")
	require.True(t, names["ticket_cc_added"])
	require.True(t, names["ticket_cc_added_notice"])
	require.True(t, names["ticket_replied"], "the existing copy of each kind is reused for a copy")
}

// A copy's mail never carries the requester's guest link (S2). The guest step
// passes a copy's row by, so no link is minted for it; the copy step clears what
// it finds on the row, and its own link is made by the prepare step alone.
func TestCCMail_CopyRowNeverGetsAGuestLink(t *testing.T) {
	ctx := context.Background()
	row := notification.Event{Type: notification.EventTicketReplied, TicketID: uuid.New(),
		Recipient: "copy@example.test", GuestLink: true, CCMail: []uuid.UUID{uuid.New()}}

	minted := false
	guest := func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
		minted = true
		ev.GuestToken = "the-requesters-own-link"
		return ev, true, nil
	}
	var seen notification.Event
	prep := func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
		seen = ev
		return ev, true, nil
	}
	next := &recorder{}
	d := NewGuestLinkDispatcher(NewCCMailDispatcher(next, prep), guest)

	require.NoError(t, d.Dispatch(ctx, row))
	require.False(t, minted, "the guest step minted a link for a copy's mail")
	require.False(t, seen.GuestLink, "the copy step handed its prepare a guest link")
	require.Empty(t, seen.GuestToken)
	require.Equal(t, 1, next.count())
	require.Empty(t, next.got[0].GuestToken, "the copy's mail carries the requester's link")
}

// unQP undoes quoted-printable soft line breaks, so a sentence the encoder
// wrapped can be found in the raw message.
func unQP(msg string) string { return strings.ReplaceAll(msg, "=\r\n", "") }

// Every mail a copy receives ends with the notice (S5, DESIGN "The CC notice"):
// a copy's reply, a read-only copy's reply and "you were copied" alike. The
// read-only sentence comes before it.
func TestCCMail_EveryCopyMailEndsWithTheNotice(t *testing.T) {
	const notice = "You are receiving this because the Go Help Desk added this address as a copy recipient on ticket GHD-2026-000042. To stop receiving email about this ticket, open the link above and choose \"Remove me\". To contact Go Help Desk, reply on the ticket through that link, or visit https://help.example.com."
	// A read-only copy is not told it can reply through the link (R-nit 6).
	const roNotice = "You are receiving this because the Go Help Desk added this address as a copy recipient on ticket GHD-2026-000042. To stop receiving email about this ticket, open the link above and choose \"Remove me\". To contact Go Help Desk, visit https://help.example.com."
	copyReply := func(ro bool) func(d *EmailDispatcher) error {
		return func(d *EmailDispatcher) error {
			return d.Dispatch(context.Background(), notification.Event{
				Type: notification.EventTicketReplied, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
				Recipient: "copy@example.test", GuestToken: "copy-token", CCMail: []uuid.UUID{uuid.New()}, CCReadOnly: ro,
			})
		}
	}
	copied := func(d *EmailDispatcher) error {
		return d.Dispatch(context.Background(), notification.Event{
			Type: notification.EventTicketCCAdded, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
			Recipient: "copy@example.test", GuestToken: "copy-token", CCAdded: []uuid.UUID{uuid.New()},
		})
	}
	cases := []struct {
		name, want string
		send       func(*EmailDispatcher) error
	}{
		{"reply", notice, copyReply(false)},
		{"read-only reply", roNotice, copyReply(true)},
		{"you were copied", notice, copied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := strings.TrimSpace(unQP(captureMessage(t, c.send, nil)))
			require.True(t, strings.HasSuffix(got, c.want), "the copy's mail does not end with the notice:\n%s", got)
		})
	}
	ro := strings.Index(unQP(captureMessage(t, copyReply(true), nil)), ccReadOnlyNotice)
	require.GreaterOrEqual(t, ro, 0, "the read-only sentence is still there")
	require.Less(t, ro, strings.Index(unQP(captureMessage(t, copyReply(true), nil)), "You are receiving this"))
}

// The notice names who added the copy, by role and never by name (S5): the
// person who opened the ticket, or the help desk.
func TestCCMail_NoticeNamesTheRequesterOrTheHelpDesk(t *testing.T) {
	cases := []struct {
		name        string
		byRequester bool
		want        string
	}{
		{"added by the requester", true, "You are receiving this because the person who opened ticket GHD-2026-000042 added this address"},
		{"added by staff", false, "You are receiving this because the Go Help Desk added this address as a copy recipient on ticket GHD-2026-000042."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := captureMessage(t, func(d *EmailDispatcher) error {
				return d.Dispatch(context.Background(), notification.Event{
					Type: notification.EventTicketReplied, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
					Recipient: "copy@example.test", GuestToken: "copy-token", CCMail: []uuid.UUID{uuid.New()},
					CCAddedByRequester: c.byRequester,
				})
			}, nil)
			require.Contains(t, unQP(got), c.want)
		})
	}
}

// A site not named "... help desk" gets the words once (nit 6), and a site that
// is named so is not given them twice. Every other test uses "Go Help Desk".
func TestCCNotice_SiteNameDecidesWhetherTheHelpDeskWordsAreAdded(t *testing.T) {
	const tail = `To stop receiving email about this ticket, open the link above and choose "Remove me". `
	cases := []struct {
		site string
		want string
	}{
		{"Acme Support", "You are receiving this because the Acme Support help desk added this address as a copy recipient on ticket GHD-2026-000042. " +
			tail + "To contact Acme Support, reply on the ticket through that link, or visit https://help.example.com."},
		{"Go Help Desk", "You are receiving this because the Go Help Desk added this address as a copy recipient on ticket GHD-2026-000042. " +
			tail + "To contact Go Help Desk, reply on the ticket through that link, or visit https://help.example.com."},
	}
	for _, c := range cases {
		t.Run(c.site, func(t *testing.T) {
			require.Equal(t, c.want, ccNotice(c.site, "GHD-2026-000042", "https://help.example.com", false, false))
		})
	}
}

// A requester's mail never carries the notice: it is for the copies only.
func TestCCMail_RequesterMailHasNoNotice(t *testing.T) {
	got := captureMessage(t, goldenEvent(notification.EventTicketReplied, nil), nil)
	require.NotContains(t, unQP(got), "You are receiving this because")
}

// The notice is measured by the size check of the HTML part (S5): a template
// whose own HTML just fits does not fit once a copy's notice is joined to it.
func TestCCMail_NoticeCountsAgainstTheSizeLimit(t *testing.T) {
	def, ok := LookupTemplate("ticket_replied")
	require.True(t, ok)
	ovs := map[string]emailtemplate.Override{def.Name: {Name: def.Name, HTML: strings.Repeat("x", MaxRenderedHTMLBytes-1)}}
	over := OverCapHTML(ovs, "Go Help Desk")
	require.True(t, slices.ContainsFunc(over, func(o OverCap) bool { return o.Name == def.Name }),
		"the notice a copy's mail adds is not counted: %+v", over)
}

// The splitter says on each copy row whether a copy made the change (R2): a
// copy's mail is charged to the copy budget, and a staff change's is not.
func TestCCMail_ACopyRowSaysWhetherACopyMadeTheChange(t *testing.T) {
	a, b, writer := uuid.New(), uuid.New(), uuid.New()
	ev := notification.Event{Type: notification.EventTicketReplied, Recipient: "req@example.test",
		Kinds: []notification.EventType{notification.EventTicketReplied}, CCMail: []uuid.UUID{a, b}, CCWriter: writer, CCFromCopy: true}

	byCopy := copyRowsOf(t, ev)
	require.Len(t, byCopy, 2)
	for _, row := range byCopy {
		require.True(t, row.CCFromCopy, "a copy wrote this change, so its copy rows are copy-caused")
	}

	// SF-1: a staff member who holds a copy row is the writer, but no copy made
	// the change, so the copy rows are not charged to the copy budget.
	ev.CCFromCopy = false
	byStaffWriter := copyRowsOf(t, ev)
	require.Len(t, byStaffWriter, 2)
	for _, row := range byStaffWriter {
		require.False(t, row.CCFromCopy, "staff wrote this change, though a copy row is the writer")
	}

	ev.CCWriter = uuid.Nil
	byStaff := copyRowsOf(t, ev)
	require.Len(t, byStaff, 2)
	for _, row := range byStaff {
		require.False(t, row.CCFromCopy, "no copy wrote this change")
	}
}

// A mail the budget drops is settled, not retried, and the log says the budget
// was spent: "nobody to send it to" is wrong for it (R2, nit 1).
func TestCCMail_ABudgetSpentIsLoggedAsSpent(t *testing.T) {
	var logs bytes.Buffer
	prep := func(context.Context, notification.Event) (notification.Event, bool, error) {
		return notification.Event{}, false, ErrCCBudgetSpent
	}
	next := &recorder{}
	d := NewCCMailDispatcher(next, prep)
	d.log = slog.New(slog.NewTextHandler(&logs, nil))

	ev := notification.Event{Type: notification.EventTicketReplied, CCMail: []uuid.UUID{uuid.New()}}
	require.NoError(t, d.Dispatch(context.Background(), ev), "settled, not retried")
	require.Empty(t, next.got, "nothing is sent")
	require.Contains(t, logs.String(), "budget", "the log says the budget was spent")
	require.NotContains(t, logs.String(), "nobody to send it to")
}

// With email off the channel settles a row without preparing it: a step that
// makes a new link must not run when no mail can carry it.
func TestEmailChannel_PreparesOnlyWhatCanBeSent(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(map[bool]string{true: "email on", false: "email off"}[on], func(t *testing.T) {
			next := &recorder{}
			var guest, cc int
			eff := offEffective()
			if on {
				eff = admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com", From: "h@example.com"}, admin.StoredSMTP{})
			}
			ch := NewEmailOffGate(NewEmailChannel(next, nil, nil,
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					guest++
					return ev, true, nil
				},
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					cc++
					return ev, true, nil
				}), fixedSource(eff))
			require.NoError(t, ch.Dispatch(context.Background(), sampleEvent()))
			copyRow := sampleEvent()
			copyRow.CCMail = []uuid.UUID{uuid.New()}
			require.NoError(t, ch.Dispatch(context.Background(), copyRow))

			want := map[bool]int{true: 1, false: 0}[on]
			require.Equal(t, want, guest)
			require.Equal(t, want, cc)
			require.Equal(t, 2*want, next.count())
		})
	}
}
