package notification

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// What an administrator may save (#697): every key is a webhook event, every
// line is one that event offers, none twice.
func TestMessageLayouts_Validate(t *testing.T) {
	lay := func(subject bool, lines ...MessageField) MessageLayout {
		return MessageLayout{Subject: subject, Lines: lines}
	}
	cases := []struct {
		name    string
		in      MessageLayouts
		wantErr string // "" is valid; else a substring naming the event and the field
	}{
		{"nil is valid", nil, ""},
		{"empty is valid", MessageLayouts{}, ""},
		{"empty lines is valid", MessageLayouts{EventTicketCreated: lay(true)}, ""},
		{"subject only is valid", MessageLayouts{EventTicketAssigned: lay(true, FieldChanges)}, ""},
		{"no subject is valid", MessageLayouts{EventTicketAssigned: lay(false, FieldHolder, FieldPriority)}, ""},
		{"every offered field, any order", MessageLayouts{
			EventTicketStatusChanged: lay(true, FieldChanges, FieldStatus, FieldPriority, FieldHolder, FieldClassification, FieldReply),
		}, ""},
		{"unknown event", MessageLayouts{"ticket.exploded": lay(true)}, `"ticket.exploded"`},
		{"mail-only event", MessageLayouts{EventGuestLinkResent: lay(true)}, `"guest.link_resent"`},
		{"empty event name", MessageLayouts{"": lay(true)}, "event"},
		{"unknown field", MessageLayouts{EventTicketCreated: lay(true, "requester_email")}, `"requester_email"`},
		{"field not offered: reply on created", MessageLayouts{EventTicketCreated: lay(true, FieldReply)}, `"reply"`},
		{"field not offered: reply on followed", MessageLayouts{EventTicketFollowed: lay(true, FieldReply)}, `"reply"`},
		{"field not offered: status on assigned", MessageLayouts{EventTicketAssigned: lay(true, FieldStatus)}, `"status"`},
		{"duplicate line", MessageLayouts{EventTicketCreated: lay(true, FieldHolder, FieldChanges, FieldHolder)}, `"holder"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

// The error names the event as well as the field, so an administrator knows
// which of their layouts to fix.
func TestMessageLayouts_ValidateNamesTheEvent(t *testing.T) {
	err := MessageLayouts{EventTicketAssigned: {Lines: []MessageField{FieldReply}}}.Validate()
	require.ErrorContains(t, err, "ticket.assigned")
	require.ErrorContains(t, err, `"reply"`)
}

// Nothing a layout can name is outside the catalogue: every field a layout may
// hold has to be offered for its event, whatever the field is called.
func TestMessageLayouts_ValidateRefusesTheForbidden(t *testing.T) {
	for _, f := range []MessageField{
		"email", "requester_name", "actor", "note", "description", "attachment", "custom_field", "guest_link", "url", "sla_policy",
	} {
		for _, e := range WebhookEvents {
			require.Error(t, MessageLayouts{e: {Lines: []MessageField{f}}}.Validate(), "%s on %s", f, e)
		}
	}
}

// The API never sends null for the map or for a layout's lines: the admin page
// maps over them.
func TestMessageLayouts_MarshalNilAsEmptyObject(t *testing.T) {
	b, err := json.Marshal(MessageLayouts(nil))
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(b))

	b, err = json.Marshal(struct {
		L MessageLayouts `json:"message_layouts"`
	}{})
	require.NoError(t, err)
	require.JSONEq(t, `{"message_layouts":{}}`, string(b))

	b, err = json.Marshal(MessageLayouts{EventTicketCreated: {Subject: true}})
	require.NoError(t, err)
	require.JSONEq(t, `{"ticket.created":{"subject":true,"lines":[]}}`, string(b))
}

// A layout reads back as it was written, in order.
func TestMessageLayouts_JSONRoundTrip(t *testing.T) {
	in := MessageLayouts{
		EventTicketCreated: {Subject: false, Lines: []MessageField{FieldPriority, FieldHolder}},
		EventTicketReplied: {Subject: true, Lines: []MessageField{FieldReply}},
	}
	b, err := json.Marshal(in)
	require.NoError(t, err)
	var out MessageLayouts
	require.NoError(t, json.Unmarshal(b, &out))
	require.Equal(t, in, out)
}
