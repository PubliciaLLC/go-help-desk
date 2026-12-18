package notify

import (
	"encoding/json"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Adaptive Card schema version 1.4: the highest version both the classic
// Office 365 "Incoming Webhook" connector and its Power Automate replacement
// ("When a Teams webhook request is received") render reliably.
const teamsAdaptiveCardVersion = "1.4"

type teamsEnvelope struct {
	Type        string            `json:"type"`
	Attachments []teamsAttachment `json:"attachments"`
}

type teamsAttachment struct {
	ContentType string    `json:"contentType"`
	ContentURL  *string   `json:"contentUrl"`
	Content     teamsCard `json:"content"`
}

type teamsCard struct {
	Schema  string            `json:"$schema"`
	Type    string            `json:"type"`
	Version string            `json:"version"`
	MSTeams map[string]string `json:"msteams"`
	Body    []teamsTextBlock  `json:"body"`
	Actions []teamsAction     `json:"actions"`
}

type teamsTextBlock struct {
	Type   string `json:"type"`
	Size   string `json:"size,omitempty"`
	Weight string `json:"weight,omitempty"`
	Wrap   bool   `json:"wrap"`
	Text   string `json:"text"`
	// IsSubtle and Spacing are for the placement lines, quieter than the
	// subject above them. Both are absent from every other block.
	IsSubtle bool   `json:"isSubtle,omitempty"`
	Spacing  string `json:"spacing,omitempty"`
}

type teamsAction struct {
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// renderTeams builds a message envelope carrying one Adaptive Card.
//
// body[0] is always "[Ref] Headline". Then, each only when the message's
// layout has it and it has something to say: the Subject, and one block per line
// of the layout, in its order (by default, for a new ticket, the category path
// and the group and assignee as subtle blocks, then the "Also" line naming the
// change's other kinds, and the reply for a public reply only: an internal note
// has no block for it, not an empty one). actions is always the single
// Action.OpenUrl back to the ticket. No mention entities are emitted, so
// user-chosen text cannot page anyone through this format.
//
// Subject and Body are reporter-controlled, and Headline carries an
// admin-defined StatusName on ticket.status_changed — all three pass through
// escapeChatMarkdown before they reach the card: Adaptive Cards' TextBlock
// renders a markdown subset that includes masked links ("[text](url)"), and
// without escaping, any of them containing one becomes a live, clickable
// link posted under the operator's own webhook identity.
func renderTeams(s summary) ([]byte, error) {
	body := []teamsTextBlock{
		{Type: "TextBlock", Size: "Medium", Weight: "Bolder", Wrap: true,
			Text: fmt.Sprintf("[%s] %s", s.Ref, escapeChatMarkdown(s.Headline))},
	}
	l := s.layout(FormatTeams)
	if l.Subject && s.Subject != "" {
		body = append(body, teamsTextBlock{Type: "TextBlock", Wrap: true, Text: escapeChatMarkdown(s.Subject)})
	}
	// One block per line of the layout, wrapping. Where a new ticket landed is
	// set quietly, under the subject. All of it passes through escapeChatMarkdown
	// like the subject, so a "[name](url)" or "*" in a category or group name is
	// literal.
	for _, ln := range s.lines(l) {
		blk := teamsTextBlock{Type: "TextBlock", Wrap: true, Text: escapeChatMarkdown(ln.Text)}
		if ln.Field == notification.FieldClassification || ln.Field == notification.FieldHolder {
			blk.IsSubtle, blk.Spacing = true, "Small"
		}
		body = append(body, blk)
	}

	env := teamsEnvelope{
		Type: "message",
		Attachments: []teamsAttachment{{
			ContentType: "application/vnd.microsoft.card.adaptive",
			ContentURL:  nil,
			Content: teamsCard{
				Schema:  "http://adaptivecards.io/schemas/adaptive-card.json",
				Type:    "AdaptiveCard",
				Version: teamsAdaptiveCardVersion,
				MSTeams: map[string]string{"width": "Full"},
				Body:    body,
				Actions: []teamsAction{{Type: "Action.OpenUrl", Title: "Open ticket", URL: s.URL}},
			},
		}},
	}
	return json.Marshal(env)
}
