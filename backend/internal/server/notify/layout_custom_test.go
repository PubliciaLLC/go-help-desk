package notify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// A hook's own layouts, read by the renderers (#697). The goldens
// (chat_golden_test.go) pin a hook with no layout; these pin one that has them.

func chatHook(f Format, l notification.MessageLayouts) authstore.WebhookConfig {
	return authstore.WebhookConfig{PayloadFormat: string(f), MessageLayouts: l}
}

// messageLines is a chat body split into its lines: for Slack and Discord the
// text split at newlines, for Teams the text of each block. The ticket link is
// the last line for Slack and Discord and is not a block for Teams (it is the
// card's action), so it is returned apart.
func messageLines(t *testing.T, f Format, body []byte) (lines []string, link string) {
	t.Helper()
	require.True(t, json.Valid(body), "valid JSON: %s", body)
	switch f {
	case FormatSlack:
		var m struct {
			Text string `json:"text"`
		}
		require.NoError(t, json.Unmarshal(body, &m))
		all := strings.Split(m.Text, "\n")
		last := all[len(all)-1]
		require.True(t, strings.HasPrefix(last, "<") && strings.HasSuffix(last, "|Open ticket>"), "ends with the link: %q", last)
		return all[:len(all)-1], strings.TrimSuffix(strings.TrimPrefix(last, "<"), "|Open ticket>")
	case FormatDiscord:
		var m struct {
			Content string `json:"content"`
		}
		require.NoError(t, json.Unmarshal(body, &m))
		all := strings.Split(m.Content, "\n")
		return all[:len(all)-1], all[len(all)-1]
	}
	var m struct {
		Attachments []struct {
			Content struct {
				Body []struct {
					Text string `json:"text"`
				} `json:"body"`
				Actions []struct {
					Type  string `json:"type"`
					Title string `json:"title"`
					URL   string `json:"url"`
				} `json:"actions"`
			} `json:"content"`
		} `json:"attachments"`
	}
	require.NoError(t, json.Unmarshal(body, &m))
	c := m.Attachments[0].Content
	for _, b := range c.Body {
		lines = append(lines, b.Text)
	}
	require.Len(t, c.Actions, 1)
	require.Equal(t, "Action.OpenUrl", c.Actions[0].Type)
	return lines, c.Actions[0].URL
}

var chatFormats = []Format{FormatSlack, FormatTeams, FormatDiscord}

func headerFor(f Format, rest string) string {
	switch f {
	case FormatSlack:
		return "*[GHD-2026-000042]* " + rest
	case FormatDiscord:
		return "**[GHD-2026-000042]** " + rest
	}
	return "[GHD-2026-000042] " + rest
}

// gt is how a classification's ">" separator reads in a format: Slack escapes
// it, the others keep it in the middle of a line.
func gt(f Format) string {
	if f == FormatSlack {
		return "&gt;"
	}
	return ">"
}

func TestRender_CustomLayoutOrderAndOmission(t *testing.T) {
	P, H, C := notification.FieldPriority, notification.FieldHolder, notification.FieldClassification
	S, Ch := notification.FieldStatus, notification.FieldChanges

	multi := func(e *notification.Event) {
		e.Kinds = []notification.EventType{e.Type, notification.EventTicketPriorityChanged}
	}
	cases := []struct {
		name   string
		event  notification.EventType
		mod    func(*notification.Event)
		layout notification.MessageLayout
		want   func(f Format) []string // every line but the link
	}{
		{"order is the layout's, subject off", notification.EventTicketCreated, nil,
			notification.MessageLayout{Lines: []notification.MessageField{P, H, C}},
			func(f Format) []string {
				return []string{headerFor(f, "New ticket"), "Priority: High",
					"Group: IT Support · Assignee: Jordan Blake", "Hardware " + gt(f) + " Printer " + gt(f) + " Toner"}
			}},
		{"subject on, lines reversed", notification.EventTicketCreated, nil,
			notification.MessageLayout{Subject: true, Lines: []notification.MessageField{C, P}},
			func(f Format) []string {
				first := headerFor(f, "New ticket — Printer jammed")
				if f == FormatTeams { // Teams puts the subject in its own block
					return []string{headerFor(f, "New ticket"), "Printer jammed", "Hardware " + gt(f) + " Printer " + gt(f) + " Toner", "Priority: High"}
				}
				return []string{first, "Hardware " + gt(f) + " Printer " + gt(f) + " Toner", "Priority: High"}
			}},
		{"holder and priority on an event that never showed them", notification.EventTicketAssigned, multi,
			notification.MessageLayout{Subject: true, Lines: []notification.MessageField{H, Ch, P}},
			func(f Format) []string {
				head := []string{headerFor(f, "Assigned — Printer jammed")}
				if f == FormatTeams {
					head = []string{headerFor(f, "Assigned"), "Printer jammed"}
				}
				return append(head, "Group: IT Support · Assignee: Jordan Blake", "Also: priority changed", "Priority: High")
			}},
		{"status on a status event", notification.EventTicketStatusChanged, nil,
			notification.MessageLayout{Lines: []notification.MessageField{S}},
			func(f Format) []string {
				return []string{headerFor(f, "Status changed to In Progress"), "Status: In Progress"}
			}},
		{"a line with nothing to say is no line", notification.EventTicketAssigned, nil,
			notification.MessageLayout{Lines: []notification.MessageField{Ch, S, P}}, // no other kinds, no status kind
			func(f Format) []string { return []string{headerFor(f, "Assigned"), "Priority: High"} }},
		{"no lines, no subject: the header and the link", notification.EventTicketReopened, nil,
			notification.MessageLayout{},
			func(f Format) []string { return []string{headerFor(f, "Reopened")} }},
	}
	for _, f := range chatFormats {
		for _, tc := range cases {
			t.Run(string(f)+"/"+tc.name, func(t *testing.T) {
				ev := chatGoldenEvent(tc.event)
				if tc.mod != nil {
					tc.mod(&ev)
				}
				body, err := bodyFor(chatHook(f, notification.MessageLayouts{tc.event: tc.layout}), ev, nil, fixtureBaseURL)
				require.NoError(t, err)
				lines, link := messageLines(t, f, body)
				require.Equal(t, tc.want(f), lines)
				require.Equal(t, fixtureTicketURL, link)
			})
		}
	}
}

// A layout is for one event: the others are the format's default.
func TestRender_ALayoutOnlyChangesItsOwnEvent(t *testing.T) {
	layouts := notification.MessageLayouts{notification.EventTicketCreated: {Lines: []notification.MessageField{notification.FieldPriority}}}
	for _, f := range chatFormats {
		ev := chatGoldenEvent(notification.EventTicketAssigned)
		with, err := bodyFor(chatHook(f, layouts), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		without, err := bodyFor(chatHook(f, nil), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		require.Equal(t, string(without), string(with), string(f))
	}
}

// A stored default is the same message as no layout at all: the shape of the
// data does not change the bytes, for every event and every golden case.
func TestRender_StoredDefaultEqualsAbsent(t *testing.T) {
	for _, f := range chatFormats {
		for _, e := range notification.WebhookEvents {
			stored := chatHook(f, notification.MessageLayouts{e: DefaultLayout(f, e)})
			absent := chatHook(f, nil)
			for _, c := range chatGoldenCases() {
				if !c.applies(e) {
					continue
				}
				ev := chatGoldenEvent(e)
				if c.mod != nil {
					c.mod(&ev)
				}
				a, err := bodyFor(stored, ev, nil, fixtureBaseURL)
				require.NoError(t, err)
				b, err := bodyFor(absent, ev, nil, fixtureBaseURL)
				require.NoError(t, err)
				require.Equal(t, string(b), string(a), "%s %s %s", f, e, c.name)
			}
		}
	}
}

// Priority and holder are on offer for every event, not only a new ticket.
func TestRender_PriorityAndHolderOnAnyEvent(t *testing.T) {
	layouts := func(e notification.EventType) notification.MessageLayouts {
		return notification.MessageLayouts{e: {Lines: []notification.MessageField{
			notification.FieldPriority, notification.FieldHolder, notification.FieldClassification}}}
	}
	for _, f := range chatFormats {
		for _, e := range notification.WebhookEvents {
			t.Run(string(f)+"/"+string(e), func(t *testing.T) {
				body, err := bodyFor(chatHook(f, layouts(e)), chatGoldenEvent(e), nil, fixtureBaseURL)
				require.NoError(t, err)
				lines, _ := messageLines(t, f, body)
				require.Contains(t, lines, "Priority: High")
				require.Contains(t, lines, "Group: IT Support · Assignee: Jordan Blake")
				require.Contains(t, lines, "Hardware "+gt(f)+" Printer "+gt(f)+" Toner")
			})
		}
	}
}

// A row from before this beta has no ticket state: priority, classification and
// holder are left out, and a missing state is never shown as "Unassigned".
func TestRender_NoTicketStateOmitsTheLines(t *testing.T) {
	for _, f := range chatFormats {
		ev := chatGoldenEvent(notification.EventTicketAssigned)
		ev.Ticket, ev.Placement = nil, nil
		l := notification.MessageLayouts{ev.Type: {Lines: []notification.MessageField{
			notification.FieldPriority, notification.FieldHolder, notification.FieldClassification}}}
		body, err := bodyFor(chatHook(f, l), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		lines, _ := messageLines(t, f, body)
		require.Equal(t, []string{headerFor(f, "Assigned")}, lines, string(f))
	}
}

// The status of a change is told only to a hook that subscribes to a status
// kind (#506), whatever its layout says. A layout is validated on the way in;
// this is the renderer not trusting that.
func TestRender_StatusLineKeepsTheStatusKindRule(t *testing.T) {
	ev := chatGoldenEvent(notification.EventTicketAssigned)
	ev.StatusName = "Secret Status"
	l := notification.MessageLayouts{ev.Type: {Lines: []notification.MessageField{notification.FieldStatus}}}
	for _, f := range chatFormats {
		body, err := bodyFor(chatHook(f, l), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		require.NotContains(t, string(body), "Secret Status", string(f))
	}
}

// The reply line carries a public reply and nothing else: a note's text is not
// in the summary, so no layout can ask for it.
func TestRender_ReplyFieldNeverCarriesNote(t *testing.T) {
	reply := notification.MessageLayout{Subject: true, Lines: []notification.MessageField{notification.FieldReply}}
	for _, f := range chatFormats {
		t.Run(string(f), func(t *testing.T) {
			note := chatGoldenEvent(notification.EventTicketNoteAdded)
			note.Payload["ReplyBody"] = "SECRET NOTE TEXT"
			internalReply := chatGoldenEvent(notification.EventTicketReplied)
			internalReply.Payload["internal"] = true
			internalReply.Payload["ReplyBody"] = "SECRET NOTE TEXT"
			for _, ev := range []notification.Event{note, internalReply} {
				body, err := bodyFor(chatHook(f, notification.MessageLayouts{ev.Type: reply}), ev, nil, fixtureBaseURL)
				require.NoError(t, err)
				require.NotContains(t, string(body), "SECRET NOTE TEXT", string(ev.Type))
			}
			pub := chatGoldenEvent(notification.EventTicketReplied)
			body, err := bodyFor(chatHook(f, notification.MessageLayouts{pub.Type: reply}), pub, nil, fixtureBaseURL)
			require.NoError(t, err)
			require.Contains(t, string(body), "Paper tray 2 was empty.")
		})
	}
}

// What an administrator wrote into a name, a subject or a status cannot add a
// line, a mention or a link, in any layout.
func TestRender_HostileValuesStayInert(t *testing.T) {
	all := []notification.MessageField{
		notification.FieldClassification, notification.FieldHolder, notification.FieldPriority,
		notification.FieldStatus, notification.FieldChanges, notification.FieldReply,
	}
	// ticket.resolved: its headline does not embed the status name, so the status
	// line is the only place the hostile status is shown.
	layouts := notification.MessageLayouts{notification.EventTicketResolved: {Subject: true, Lines: all}}
	ev := chatGoldenEvent(notification.EventTicketResolved)
	ev.Subject = hostileText
	ev.StatusName = hostileText
	ev.Kinds = []notification.EventType{ev.Type, notification.EventTicketReplied, notification.EventTicketPriorityChanged}
	ev.Payload["ReplyBody"] = "line one <!channel>\nline two [x](http://e.example) @everyone"
	ev.Ticket.Priority = "<!channel>\r\n[x](http://e.example)"
	ev.Placement = &notification.Placement{
		Category: hostileText, Type: "[t](http://e.example)", Item: "<!here>",
		Group: "*g* @everyone\n\nfake line", Assignee: "Ann\r\nBob",
	}

	t.Run("slack", func(t *testing.T) {
		body, err := bodyFor(chatHook(FormatSlack, layouts), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		lines, link := messageLines(t, FormatSlack, body)
		require.Equal(t, fixtureTicketURL, link)
		// No "<" anywhere but the link: no channel mention, no link of its own.
		require.NotContains(t, strings.Join(lines, "\n"), "<")
		// Header, subject on it, classification, holder, priority, status, also:
		// the reply's two lines are both quoted.
		var plain, quoted int
		for _, l := range lines {
			if strings.HasPrefix(l, "> ") {
				quoted++
			} else {
				plain++
			}
		}
		require.Equal(t, 2, quoted)
		require.Equal(t, 6, plain, "%q", lines)
	})
	t.Run("teams", func(t *testing.T) {
		body, err := bodyFor(chatHook(FormatTeams, layouts), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		lines, link := messageLines(t, FormatTeams, body)
		require.Equal(t, fixtureTicketURL, link)
		// A header, the subject, and one block per line: no value adds a block.
		require.Len(t, lines, 1+1+6, "%q", lines)
		require.NotContains(t, strings.Join(lines, "\n"), "](http")
	})
	t.Run("discord", func(t *testing.T) {
		body, err := bodyFor(chatHook(FormatDiscord, layouts), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		var m struct {
			Content string `json:"content"`
			Allowed struct {
				Parse []string `json:"parse"`
			} `json:"allowed_mentions"`
		}
		require.NoError(t, json.Unmarshal(body, &m))
		require.Empty(t, m.Allowed.Parse, "no mention can fire")
		require.NotContains(t, m.Content, "](http", "a masked link is escaped")
		lines, link := messageLines(t, FormatDiscord, body)
		require.Equal(t, fixtureTicketURL, link)
		var plain, quoted int
		for _, l := range lines {
			if strings.HasPrefix(l, "> ") {
				quoted++
			} else {
				plain++
			}
		}
		require.Equal(t, 2, quoted)
		require.Equal(t, 6, plain, "%q", lines)
	})
}

// Any values with any valid layout still make valid JSON that ends in the
// ticket link, and no value adds a line of its own.
func FuzzRenderChatLayouts(f *testing.F) {
	f.Add("Printer jammed", "Hardware", "In Progress", "thanks\nbye", uint8(0b00111111), uint8(0), true)
	f.Add(hostileText, hostileText, hostileText, hostileText, uint8(0b00101010), uint8(3), false)
	f.Add("😀 x", "\u0085\v\t", "\x00", strings.Repeat("😀 wide text ", 200), uint8(0b00110011), uint8(5), true)
	catalogue := []notification.MessageField{
		notification.FieldClassification, notification.FieldHolder, notification.FieldPriority,
		notification.FieldStatus, notification.FieldChanges, notification.FieldReply,
	}
	f.Fuzz(func(t *testing.T, subject, name, status, reply string, picked, rot uint8, withSubject bool) {
		var lines []notification.MessageField
		for i := range catalogue {
			c := catalogue[(i+int(rot))%len(catalogue)]
			if picked&(1<<uint(slicesIndex(catalogue, c))) != 0 {
				lines = append(lines, c)
			}
		}
		layout := notification.MessageLayout{Subject: withSubject, Lines: lines}
		ev := chatGoldenEvent(notification.EventTicketResolved)
		ev.Subject, ev.StatusName = "S"+subject, "S"+status
		ev.Kinds = []notification.EventType{ev.Type, notification.EventTicketReplied, notification.EventTicketPriorityChanged}
		ev.Payload["ReplyBody"] = "R" + reply
		ev.Placement = &notification.Placement{Category: "C" + name, Type: "T" + name, Item: "I" + name, Group: "G" + name, Assignee: "A" + name}
		require.NoError(t, notification.MessageLayouts{ev.Type: layout}.Validate())

		for _, format := range chatFormats {
			body, err := bodyFor(chatHook(format, notification.MessageLayouts{ev.Type: layout}), ev, nil, fixtureBaseURL)
			require.NoError(t, err)
			require.True(t, json.Valid(body))
			got, link := messageLines(t, format, body)
			require.Equal(t, fixtureTicketURL, link)

			switch format {
			case FormatTeams:
				want := 1
				if withSubject {
					want++
				}
				want += len(lines)
				require.Len(t, got, want, "a block per line: %q", got)
			default:
				// Plain lines are the header and one per line but the reply,
				// whose lines are all quoted.
				var plain int
				for _, l := range got {
					if !strings.HasPrefix(l, "> ") {
						plain++
					}
				}
				want := 1
				for _, l := range lines {
					if l != notification.FieldReply {
						want++
					}
				}
				require.Equal(t, want, plain, "%q", got)
			}
			if format == FormatDiscord {
				var m struct {
					Content string `json:"content"`
				}
				require.NoError(t, json.Unmarshal(body, &m))
				require.LessOrEqual(t, utf16Len(m.Content), 2000)
				require.True(t, utf8.ValidString(m.Content))
			}
		}
	})
}

func slicesIndex(s []notification.MessageField, v notification.MessageField) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// Raw and JIRA read no layout: a hook with layouts set sends exactly the bytes
// the goldens pin for one without.
func TestWebhook_RawAndJiraIgnoreLayouts(t *testing.T) {
	everything := notification.MessageLayouts{}
	for _, e := range notification.WebhookEvents {
		everything[e] = notification.MessageLayout{Lines: []notification.MessageField{notification.FieldPriority, notification.FieldHolder}}
	}
	for _, e := range notification.WebhookEvents {
		ev := chatGoldenEvent(e)
		raw, err := rawBody(ev)
		require.NoError(t, err)

		got, err := bodyFor(authstore.WebhookConfig{PayloadFormat: "raw", MessageLayouts: everything}, ev, raw, fixtureBaseURL)
		require.NoError(t, err)
		require.Equal(t, string(raw), string(got), "raw %s", e)

		got, err = bodyFor(chatHook(FormatJIRA, everything), ev, nil, fixtureBaseURL)
		require.NoError(t, err)
		want, err := os.ReadFile(filepath.Join("testdata", "chat_golden", "jira", string(e)+".json"))
		require.NoError(t, err)
		require.Equal(t, string(want), string(got)+"\n", "jira %s", e)
	}
}

// A layout is not stored in the outbox: what a chat hook's row keeps is the
// same whatever the hook's layout, and a raw hook's row is untouched.
func TestWebhookRow_LayoutAddsNothingToRow(t *testing.T) {
	everything := notification.MessageLayouts{}
	for _, e := range notification.WebhookEvents {
		everything[e] = notification.MessageLayout{Subject: true, Lines: []notification.MessageField{notification.FieldPriority, notification.FieldHolder}}
	}
	for _, format := range []string{"raw", "slack", "teams", "discord", "jira"} {
		for _, e := range notification.WebhookEvents {
			ev := chatGoldenEvent(e)
			ev.Placement = nil // names are read at send; an event being queued has none
			a := rowFor(ev, authstore.WebhookConfig{PayloadFormat: format, Events: []string{"*"}})
			b := rowFor(ev, authstore.WebhookConfig{PayloadFormat: format, Events: []string{"*"}, MessageLayouts: everything})
			ja, err := json.Marshal(a)
			require.NoError(t, err)
			jb, err := json.Marshal(b)
			require.NoError(t, err)
			require.Equal(t, string(ja), string(jb), "%s %s", format, e)
			require.Nil(t, b.Placement, "names are never stored in a row")
		}
	}
}
