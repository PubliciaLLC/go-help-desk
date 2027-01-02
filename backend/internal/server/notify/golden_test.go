package notify

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Golden parity (#158): with no override stored, every mail is byte-identical
// to what the release before the template editor sent. The files under
// testdata/golden were captured from the code as it stood BEFORE the editor
// was written; they are the whole MIME message as it went over the wire, so a
// changed header, subject, encoding or body fails here.
//
// Regenerate deliberately with GHD_UPDATE_GOLDEN=1, and only when a mail is
// meant to change.

var goldenTicketID = uuid.MustParse("11111111-2222-3333-4444-555555555555")

// copyGolden is a copy's mail. Its notice follows the shared footer, which the
// wrap tests do not model; TestCCMail_EveryCopyMailEndsWithTheNotice pins it.
func copyGolden(file string) bool { return file == "ticket_cc_added" }

const copyNoticeSkip = "a copy's notice follows the footer: see TestCCMail_EveryCopyMailEndsWithTheNotice"

type goldenCase struct {
	file string
	send func(d *EmailDispatcher) error
}

func goldenEvent(typ notification.EventType, mod func(*notification.Event)) func(*EmailDispatcher) error {
	return func(d *EmailDispatcher) error {
		ev := notification.Event{
			Type: typ, TicketID: goldenTicketID, TrackingNumber: "GHD-2026-000042",
			Recipient: "to@example.com",
		}
		if mod != nil {
			mod(&ev)
		}
		return d.Dispatch(context.Background(), ev)
	}
}

func goldenCases() []goldenCase {
	guest := func(e *notification.Event) { e.GuestToken = "guest-token-abc" }
	reason := func(r notification.StaffSwitch) func(*notification.Event) {
		return func(e *notification.Event) { e.StaffReason = r }
	}
	cases := []goldenCase{
		{"ticket_created", goldenEvent(notification.EventTicketCreated, nil)},
		{"ticket_created_no_tracking", goldenEvent(notification.EventTicketCreated, func(e *notification.Event) { e.TrackingNumber = "" })},
		{"ticket_created_guest", goldenEvent(notification.EventTicketCreated, guest)},
		{"ticket_follow_up_created_guest", goldenEvent(notification.EventTicketCreated, func(e *notification.Event) { guest(e); e.FollowUp = true })},
		{"ticket_replied", goldenEvent(notification.EventTicketReplied, nil)},
		{"ticket_status_changed", goldenEvent(notification.EventTicketStatusChanged, guest)},
		{"ticket_resolved", goldenEvent(notification.EventTicketResolved, guest)},
		{"ticket_reopened", goldenEvent(notification.EventTicketReopened, guest)},
		{"guest_link", goldenEvent(notification.EventGuestLinkResent, guest)},
		// The copy mails (#696): a copy's "you were copied", the requester's notice
		// that a copy was added, and the guest requester's variant of it. All carry
		// the copy fields, so the copy header is in the first and not in the others.
		{"ticket_cc_added", goldenEvent(notification.EventTicketCCAdded, func(e *notification.Event) {
			guest(e)
			e.CCAdded = []uuid.UUID{uuid.Nil}
		})},
		// The new requester of a ticket (#1124), and the guest variant of it.
		{"ticket_requester_changed", goldenEvent(notification.EventTicketRequesterChanged, nil)},
		{"ticket_requester_changed_guest", goldenEvent(notification.EventTicketRequesterChanged, guest)},
		{"ticket_cc_added_notice", goldenEvent(notification.EventTicketCCAdded, func(e *notification.Event) {
			e.CCNotifyRequester, e.CCAdded = true, []uuid.UUID{uuid.Nil}
		})},
		{"ticket_cc_added_notice_guest", goldenEvent(notification.EventTicketCCAdded, func(e *notification.Event) {
			e.CCNotifyRequester, e.CCAdded, e.CCRequesterGuest = true, []uuid.UUID{uuid.Nil}, true
		})},
		{"email_verification", func(d *EmailDispatcher) error {
			return sendVerification(d, "to@example.com", "verify-token", "https://help.example.com")
		}},
		{"password_reset", func(d *EmailDispatcher) error {
			return sendReset(d, "to@example.com", "reset-token", "https://help.example.com")
		}},
		{"account_created", func(d *EmailDispatcher) error {
			return d.SendAccountCreatedEmail(context.Background(), "to@example.com", false)
		}},
		{"account_created_sso", func(d *EmailDispatcher) error {
			return d.SendAccountCreatedEmail(context.Background(), "to@example.com", true)
		}},
		{"account_created_password", func(d *EmailDispatcher) error {
			return d.SendAccountPasswordEmail(context.Background(), "to@example.com", "sample-temporary-password",
				time.Date(2027, 1, 15, 14, 5, 0, 0, time.UTC))
		}},
	}
	for _, ev := range []struct {
		prefix string
		typ    notification.EventType
	}{
		{"staff_assigned", notification.EventStaffAssigned},
		{"staff_requester_replied", notification.EventStaffRequesterReplied},
		{"staff_reopened", notification.EventStaffReopened},
	} {
		cases = append(cases,
			goldenCase{ev.prefix, goldenEvent(ev.typ, reason(notification.SwitchAssigned))},
			goldenCase{ev.prefix + "_group", goldenEvent(ev.typ, reason(notification.SwitchGroup))},
			goldenCase{ev.prefix + "_follow", goldenEvent(ev.typ, reason(notification.SwitchFollow))},
		)
	}
	// The six SLA mails (#670). The breached three are the mixed case, the one
	// the design words out in full; one more breached mail is a pure breach; the
	// at-risk three are pure at-risk.
	alert := func(a notification.SLAAlert) func(*notification.Event) {
		return func(e *notification.Event) { e.SLA = &a }
	}
	both := func(fs ...func(*notification.Event)) func(*notification.Event) {
		return func(e *notification.Event) {
			for _, f := range fs {
				f(e)
			}
		}
	}
	mixed := alert(notification.SLAAlert{
		Breached: []notification.SLATarget{notification.SLATargetResponse},
		AtRisk:   []notification.SLATarget{notification.SLATargetResolution},
	})
	pureBreach := alert(notification.SLAAlert{Breached: []notification.SLATarget{notification.SLATargetResolution}})
	pureAtRisk := alert(notification.SLAAlert{AtRisk: []notification.SLATarget{notification.SLATargetResponse, notification.SLATargetResolution}})
	for _, v := range []struct {
		suffix string
		reason notification.StaffSwitch
	}{
		{"", notification.SwitchActivity}, {"_group", notification.SwitchGroup}, {"_follow", notification.SwitchFollow},
	} {
		cases = append(cases,
			goldenCase{"staff_sla_breached" + v.suffix, goldenEvent(notification.EventStaffSLABreached, both(reason(v.reason), mixed))},
			goldenCase{"staff_sla_at_risk" + v.suffix, goldenEvent(notification.EventStaffSLAAtRisk, both(reason(v.reason), pureAtRisk))},
		)
	}
	cases = append(cases, goldenCase{"staff_sla_breached_pure_breach",
		goldenEvent(notification.EventStaffSLABreached, both(reason(notification.SwitchActivity), pureBreach))})
	return cases
}

func sendVerification(d *EmailDispatcher, to, token, baseURL string) error {
	return d.SendVerificationEmail(context.Background(), to, token, baseURL)
}

func sendReset(d *EmailDispatcher, to, token, baseURL string) error {
	return d.SendPasswordResetEmail(context.Background(), to, token, baseURL)
}

// captureMessage sends through a real dispatcher to a real listener and
// returns the whole message. wire, when set, attaches overrides first.
func captureMessage(t *testing.T, send func(d *EmailDispatcher) error, wire func(*EmailDispatcher)) string {
	t.Helper()
	addr, received := captureSMTP(t)
	d := dispatcherFor(t, addr)
	d.cfg.BaseURL = "https://help.example.com"
	if wire != nil {
		wire(d)
	}
	require.NoError(t, send(d))
	return perMessageHeaders.ReplaceAllString(<-received, "")
}

// perMessageHeaders are different on every send, so no golden file holds them.
var perMessageHeaders = regexp.MustCompile(`(?m)^(Date|Message-ID): .*\r\n`)

func TestGolden_EveryMailIsByteIdenticalWithNoOverride(t *testing.T) {
	update := os.Getenv("GHD_UPDATE_GOLDEN") != ""
	dir := filepath.Join("testdata", "golden")
	for _, c := range goldenCases() {
		t.Run(c.file, func(t *testing.T) {
			got := captureMessage(t, c.send, nil)
			path := filepath.Join(dir, c.file+".eml")
			if update {
				require.NoError(t, os.MkdirAll(dir, 0o755))
				require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
				return
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, string(want), got)
		})
	}
}

// The 31 templates are all reached by the cases above.
func TestGolden_CoversEveryTemplate(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range goldenCases() {
		seen[c.file] = true
		seen[strings.TrimSuffix(strings.TrimSuffix(c.file, "_no_tracking"), "_guest")] = true
	}
	files, err := templateFS.ReadDir("templates")
	require.NoError(t, err)
	require.Len(t, files, 31)
	for _, f := range files {
		name := strings.TrimSuffix(f.Name(), ".tmpl")
		require.True(t, seen[name], "no golden case for %s", name)
	}
}
