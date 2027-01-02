package notify

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Chat golden parity (#697). Before a webhook's message could be laid out per
// event, every Slack, Teams and Discord message (and the JIRA body, which the
// layout work must not touch) was written to testdata/chat_golden by the code
// as it stood BEFORE the layout renderer existed. The files are the exact bytes
// bodyFor returns, so one changed character, key order or escape fails here.
//
// The layout refactor must leave every file unchanged: a hook with no layout
// sends today's message byte for byte. Regenerate deliberately with
// GHD_UPDATE_GOLDEN=1, and only when a message is meant to change.

// chatGoldenCase is one event shape sent to every format. Applies decides which
// events it is made for: a "created" case is only meaningful for
// ticket.created, a reply case for ticket.replied.
type chatGoldenCase struct {
	name    string
	applies func(notification.EventType) bool
	mod     func(*notification.Event)
}

func every(notification.EventType) bool { return true }

func only(ts ...notification.EventType) func(notification.EventType) bool {
	return func(t notification.EventType) bool { return slices.Contains(ts, t) }
}

// hostileText is every control character a chat renderer cares about: a Slack
// channel mention, a masked link, markdown emphasis, a heading, a Discord
// mention, a line break and the Unicode line separator.
const hostileText = "<!channel> [x](http://e.example) *b* \n # h @everyone   end"

var (
	chatGoldenGroup = uuid.MustParse("aaaaaaaa-0000-0000-0000-0000000000a1")
	chatGoldenUser  = uuid.MustParse("aaaaaaaa-0000-0000-0000-0000000000a2")
	chatGoldenCat   = uuid.MustParse("aaaaaaaa-0000-0000-0000-0000000000c1")
)

// chatGoldenEvent is the plain event of type t: a tracking number, a subject, a
// ticket held by a group and a user whose names were read, and the payload keys
// that event type carries. Every event carries a Placement and a Ticket, so the
// goldens also pin which events show them (only ticket.created, only Slack and
// Teams).
func chatGoldenEvent(t notification.EventType) notification.Event {
	ev := notification.Event{
		Type:           t,
		TicketID:       fixtureTicketID,
		OccurredAt:     fixtureOccurred,
		TrackingNumber: "GHD-2026-000042",
		Subject:        "Printer jammed",
		Payload:        map[string]any{},
		Kinds:          []notification.EventType{t},
		Ticket: &notification.TicketState{
			StatusID:        uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000001"),
			AssigneeUserID:  &chatGoldenUser,
			AssigneeGroupID: &chatGoldenGroup,
			Priority:        "high",
			CategoryID:      chatGoldenCat,
		},
		Placement: &notification.Placement{
			Category: "Hardware", Type: "Printer", Item: "Toner",
			Group: "IT Support", Assignee: "Jordan Blake",
		},
	}
	switch t {
	case notification.EventTicketCreated:
		ev.Payload["Priority"] = "high"
	case notification.EventTicketReplied:
		ev.Payload["internal"] = false
		ev.Payload["ReplyBody"] = "Paper tray 2 was empty."
	case notification.EventTicketNoteAdded:
		ev.Payload["internal"] = true
	case notification.EventTicketStatusChanged, notification.EventTicketResolved,
		notification.EventTicketClosed, notification.EventTicketReopened:
		ev.StatusName = "In Progress"
	case notification.EventTicketLinked, notification.EventTicketUnlinked:
		ev.Payload["target_id"] = uuid.MustParse("cccccccc-0000-0000-0000-000000000001")
		ev.Payload["link_type"] = "related"
	}
	return ev
}

func chatGoldenCases() []chatGoldenCase {
	created := only(notification.EventTicketCreated)
	replied := only(notification.EventTicketReplied)
	breached := only(notification.EventSLABreached)
	// The kinds that sort before ticket.replied in KindOrder, except created.
	underReply := only(notification.EventTicketReopened, notification.EventTicketResolved, notification.EventTicketClosed,
		notification.EventTicketStatusChanged, notification.EventTicketAssigned, notification.EventTicketPriorityChanged,
		notification.EventTicketClassified)
	return []chatGoldenCase{
		{"plain", every, nil},
		{"hostile_subject", every, func(e *notification.Event) { e.Subject = hostileText }},
		{"no_tracking", every, func(e *notification.Event) { e.TrackingNumber = "" }},
		{"no_subject", every, func(e *notification.Event) { e.Subject = "" }},
		// A change of several kinds: the event goes out under the hook's own
		// name with the other kinds on the Also line. The kinds are the ones the
		// hook is subscribed to (already cut down), in KindOrder.
		{"multi_kind", every, func(e *notification.Event) {
			others := []notification.EventType{
				notification.EventTicketAssigned, notification.EventTicketPriorityChanged, notification.EventTicketClassified,
			}
			e.Kinds = []notification.EventType{e.Type}
			for _, k := range others {
				if k != e.Type {
					e.Kinds = append(e.Kinds, k)
				}
			}
		}},
		// A status kind among the kinds: the status name is carried (statusFor).
		{"multi_kind_with_status", only(notification.EventTicketAssigned, notification.EventTicketReplied, notification.EventTicketPriorityChanged),
			func(e *notification.Event) {
				e.Kinds = []notification.EventType{e.Type, notification.EventTicketStatusChanged}
				e.StatusName = "Waiting <!here>"
			}},
		{"hostile_status", only(notification.EventTicketStatusChanged), func(e *notification.Event) {
			e.StatusName = hostileText
		}},
		{"no_status_name", only(notification.EventTicketStatusChanged), func(e *notification.Event) { e.StatusName = "" }},
		{"no_ticket_state", every, func(e *notification.Event) { e.Ticket, e.Placement = nil, nil }},

		// ticket.created: where the ticket landed.
		{"unassigned", created, func(e *notification.Event) {
			e.Ticket.AssigneeUserID, e.Ticket.AssigneeGroupID = nil, nil
			e.Placement.Group, e.Placement.Assignee = "", ""
		}},
		{"group_only", created, func(e *notification.Event) {
			e.Ticket.AssigneeUserID = nil
			e.Placement.Assignee = ""
		}},
		{"assignee_only", created, func(e *notification.Event) {
			e.Ticket.AssigneeGroupID = nil
			e.Placement.Group = ""
		}},
		{"assignee_name_missing", created, func(e *notification.Event) { e.Placement.Assignee = "" }},
		{"category_only", created, func(e *notification.Event) { e.Placement.Type, e.Placement.Item = "", "" }},
		{"no_category_name", created, func(e *notification.Event) {
			e.Placement.Category, e.Placement.Type, e.Placement.Item = "", "", ""
		}},
		{"hostile_names", created, func(e *notification.Event) {
			e.Placement = &notification.Placement{
				Category: hostileText, Type: "[t](http://e.example)", Item: "<!here> " + strings.Repeat("long", 40),
				Group: "*g* @everyone", Assignee: "Ann\r\nBob Cy " + strings.Repeat("n", 120),
			}
		}},
		{"placement_not_read", created, func(e *notification.Event) { e.Placement = nil }},
		{"long_subject", created, func(e *notification.Event) { e.Subject = strings.Repeat("subject ", 400) }},

		// ticket.replied
		{"reply_markdown", replied, func(e *notification.Event) {
			e.Payload["ReplyBody"] = "Try **this**:\n> quoted\n- [link](http://e.example) <!channel> & `code` #1\n\nthanks"
		}},
		{"reply_internal_flag", replied, func(e *notification.Event) {
			e.Payload["internal"] = true
			e.Payload["ReplyBody"] = "secret note text"
		}},
		{"reply_not_subscribed", replied, func(e *notification.Event) {
			// A hook on ticket.reopened alone: the kinds no longer include a reply.
			e.Kinds = []notification.EventType{notification.EventTicketReopened}
			e.StatusName = "Reopened"
		}},
		{"reply_long", replied, func(e *notification.Event) {
			e.Payload["ReplyBody"] = strings.Repeat("A long line of reply text. ", 80)
		}},
		{"reply_cut_for_discord", replied, func(e *notification.Event) {
			e.Subject = strings.Repeat("s", 300)
			e.Payload["ReplyBody"] = strings.Repeat("😀 wide text ", 90)
		}},
		{"reply_empty", replied, func(e *notification.Event) { e.Payload["ReplyBody"] = "" }},

		// A reply that also did something else is announced under the hook's
		// first subscribed kind, which sorts before ticket.replied. Its text still
		// goes to the hook that subscribes to replies. This is how a hook on
		// [ticket.assigned, ticket.replied] sees a reply that also reassigned.
		{"reply_under_other_kind", underReply, func(e *notification.Event) {
			e.Kinds = []notification.EventType{e.Type, notification.EventTicketReplied}
			e.Payload["internal"] = false
			e.Payload["ReplyBody"] = "Reassigned, and: **try** <!here> this"
		}},
		{"internal_reply_under_other_kind", underReply, func(e *notification.Event) {
			e.Kinds = []notification.EventType{e.Type, notification.EventTicketReplied}
			e.Payload["internal"] = true
			e.Payload["ReplyBody"] = "secret note text"
		}},

		// ticket.linked and ticket.unlinked carry the other ticket.
		{"hostile_link_type", only(notification.EventTicketLinked, notification.EventTicketUnlinked), func(e *notification.Event) {
			e.Payload["link_type"] = "*x* <!channel>"
		}},

		// sla.breached with a target at risk (#670): the headline says so. The
		// list is a []string as raised and a []any once it has been queued.
		{"at_risk_target", breached, func(e *notification.Event) {
			e.Payload["at_risk_targets"] = []string{"resolution"}
		}},
		{"at_risk_target_queued", breached, func(e *notification.Event) {
			e.Payload["at_risk_targets"] = []any{"resolution"}
		}},
	}
}

// chatGoldenFormats are the formats whose bytes are pinned. Raw has its own
// byte-for-byte test (TestBodyFor_RawIsByteIdenticalRegression); JIRA is here
// because the layout renderer shares summarize with it and must not move it.
var chatGoldenFormats = []Format{FormatSlack, FormatTeams, FormatDiscord, FormatJIRA}

func chatGoldenName(t notification.EventType, c chatGoldenCase) string {
	if c.name == "plain" {
		return string(t) + ".json"
	}
	return string(t) + "_" + c.name + ".json"
}

func TestChatGolden_EveryFormatEveryEvent(t *testing.T) {
	update := os.Getenv("GHD_UPDATE_GOLDEN") != ""
	root := filepath.Join("testdata", "chat_golden")
	want := map[string]bool{}
	for _, f := range chatGoldenFormats {
		hook := authstore.WebhookConfig{PayloadFormat: string(f)}
		for _, ev0 := range notification.WebhookEvents {
			for _, c := range chatGoldenCases() {
				if !c.applies(ev0) {
					continue
				}
				name := chatGoldenName(ev0, c)
				rel := filepath.Join(string(f), name)
				want[rel] = true
				t.Run(string(f)+"/"+strings.TrimSuffix(name, ".json"), func(t *testing.T) {
					ev := chatGoldenEvent(ev0)
					if c.mod != nil {
						c.mod(&ev)
					}
					got, err := bodyFor(hook, ev, nil, fixtureBaseURL)
					require.NoError(t, err)
					path := filepath.Join(root, rel)
					if update {
						require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
						require.NoError(t, os.WriteFile(path, append(got, '\n'), 0o644))
						return
					}
					wantBytes, err := os.ReadFile(path)
					require.NoError(t, err, "no golden file; run with GHD_UPDATE_GOLDEN=1 against unmodified renderers")
					require.Equal(t, string(wantBytes), string(got)+"\n")
				})
			}
		}
	}

	// No stale file: a golden nobody reads would pin nothing.
	if update {
		return
	}
	var have []string
	require.NoError(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		have = append(have, rel)
		return nil
	}))
	sort.Strings(have)
	for _, rel := range have {
		require.True(t, want[rel], "stale golden file %s", rel)
	}
}

// Every webhook event is sent in every pinned format with at least the plain
// shape: a new event added to WebhookEvents gets a golden or this fails.
func TestChatGolden_CoversEveryWebhookEvent(t *testing.T) {
	for _, ev := range notification.WebhookEvents {
		n := 0
		for _, c := range chatGoldenCases() {
			if c.applies(ev) {
				n++
			}
		}
		require.GreaterOrEqual(t, n, 6, "%s has too few golden cases", ev)
	}
	require.Len(t, notification.WebhookEvents, 17, "an event was added: give it cases above, and review the layout catalogue")
}
