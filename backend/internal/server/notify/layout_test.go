package notify

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// The defaults are today's messages, written as data (#697). This table is the
// whole of what a message carried before layouts existed; the goldens prove the
// bytes, and this pins the data they are built from.
func TestDefaultLayout_ReproducesToday(t *testing.T) {
	cls, hold, chg, rep := notification.FieldClassification, notification.FieldHolder, notification.FieldChanges, notification.FieldReply
	lay := func(lines ...notification.MessageField) notification.MessageLayout {
		return notification.MessageLayout{Subject: true, Lines: lines}
	}
	cases := []struct {
		name   string
		format Format
		event  notification.EventType
		want   notification.MessageLayout
	}{
		{"slack created", FormatSlack, notification.EventTicketCreated, lay(cls, hold, chg)},
		{"teams created", FormatTeams, notification.EventTicketCreated, lay(cls, hold, chg)},
		{"discord created has no placement lines", FormatDiscord, notification.EventTicketCreated, lay(chg)},
		{"slack replied", FormatSlack, notification.EventTicketReplied, lay(chg, rep)},
		{"teams replied", FormatTeams, notification.EventTicketReplied, lay(chg, rep)},
		{"discord replied", FormatDiscord, notification.EventTicketReplied, lay(chg, rep)},
		// A reply that also did something else is announced under the first kind.
		{"slack assigned carries a reply that rode along", FormatSlack, notification.EventTicketAssigned, lay(chg, rep)},
		{"discord status_changed", FormatDiscord, notification.EventTicketStatusChanged, lay(chg, rep)},
		{"teams reopened", FormatTeams, notification.EventTicketReopened, lay(chg, rep)},
		{"slack note_added", FormatSlack, notification.EventTicketNoteAdded, lay(chg)},
		{"teams linked", FormatTeams, notification.EventTicketLinked, lay(chg)},
		{"discord sla.breached", FormatDiscord, notification.EventSLABreached, lay(chg)},
		{"slack followed", FormatSlack, notification.EventTicketFollowed, lay(chg)},
		{"raw has no layout", FormatRaw, notification.EventTicketCreated, notification.MessageLayout{}},
		{"jira has no layout", FormatJIRA, notification.EventTicketCreated, notification.MessageLayout{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, DefaultLayout(tc.format, tc.event))
		})
	}
}

// A default only names lines its event offers, so the editor that starts from a
// default (and the validator that checks what it saves) never disagree.
func TestDefaultLayout_StaysWithinOfferedFields(t *testing.T) {
	for _, f := range []Format{FormatSlack, FormatTeams, FormatDiscord} {
		for _, e := range notification.WebhookEvents {
			offered := notification.OfferedFields(e)
			for _, l := range DefaultLayout(f, e).Lines {
				require.Contains(t, offered, l, "%s %s", f, e)
			}
		}
	}
}

// A caller may edit the layout it is handed (an editor prefilled from the
// default does); that must not change the next default.
func TestDefaultLayout_ReturnsACopy(t *testing.T) {
	a := DefaultLayout(FormatSlack, notification.EventTicketCreated)
	a.Lines[0] = notification.FieldReply
	b := DefaultLayout(FormatSlack, notification.EventTicketCreated)
	require.Equal(t, notification.FieldClassification, b.Lines[0])
}

// The renderers read the lines and their order from the layout, not from the
// event type: a summary carrying a layout is rendered with it. The subject is
// off, the lines are in the layout's order, and the header and link stay.
func TestRender_LayoutDrivesLinesAndOrder(t *testing.T) {
	ev := createdWith(&notification.Placement{Category: "Hardware", Group: "IT Support"}, heldBy(true, false))
	ev.Payload = map[string]any{"internal": false, "ReplyBody": "hello"}
	ev.Kinds = []notification.EventType{notification.EventTicketCreated, notification.EventTicketAssigned, notification.EventTicketReplied}
	layout := &notification.MessageLayout{Lines: []notification.MessageField{
		notification.FieldChanges, notification.FieldHolder,
	}}
	with := func() summary {
		s := summarize(ev, fixtureBaseURL)
		s.Layout = layout
		return s
	}

	got, err := renderSlack(with())
	require.NoError(t, err)
	require.JSONEq(t, `{"text": "*[GHD-2026-000003]* New ticket\nAlso: assigned, replied\nGroup: IT Support\n<`+fixtureTicketURL+`|Open ticket>", "unfurl_links": false, "unfurl_media": false}`, string(got))

	got, err = renderDiscord(with())
	require.NoError(t, err)
	require.JSONEq(t, `{"content": "**[GHD-2026-000003]** New ticket\nAlso: assigned, replied\nGroup: IT Support\n`+fixtureTicketURL+`", "allowed_mentions": {"parse": []}, "flags": 4}`, string(got))

	got, err = renderTeams(with())
	require.NoError(t, err)
	var env struct {
		Attachments []struct {
			Content struct {
				Body []struct {
					Text string `json:"text"`
				} `json:"body"`
			} `json:"content"`
		} `json:"attachments"`
	}
	require.NoError(t, json.Unmarshal(got, &env))
	var texts []string
	for _, b := range env.Attachments[0].Content.Body {
		texts = append(texts, b.Text)
	}
	require.Equal(t, []string{"[GHD-2026-000003] New ticket", "Also: assigned, replied", "Group: IT Support"}, texts)
}

// An empty layout is a message with its header and its link and nothing else.
func TestRender_EmptyLayoutIsHeaderAndLink(t *testing.T) {
	s := summarize(createdWith(&notification.Placement{Category: "Hardware"}, heldBy(false, false)), fixtureBaseURL)
	s.Layout = &notification.MessageLayout{}
	got, err := renderSlack(s)
	require.NoError(t, err)
	require.JSONEq(t, `{"text": "*[GHD-2026-000003]* New ticket\n<`+fixtureTicketURL+`|Open ticket>", "unfurl_links": false, "unfurl_media": false}`, string(got))
}
