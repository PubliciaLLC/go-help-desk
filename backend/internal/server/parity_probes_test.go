package server_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
)

// The probes (R.21, S3). A write whose cell is "accepted and ignored" (a requester's
// priority, a guest's type) or "accepted, applied in part and warned about" (a
// requester's silent reply) answers 2xx to the caller the cell refuses, and the class
// and the keys of the body cannot tell a request that was ignored from one that was
// honoured and warned about: M09 to M12 (the priority kept, the type and the item kept
// with Types off, the silent reply honoured) all survived the matrix for that reason.
// A probe reads what was STORED, inside the savepoint of the row, after the request,
// and says whether it is what the table's cell says.
//
// The expectation is read from the capability table (parityApplied), so a profile that
// opens a gate (users_show_items, guests_show_types) is held to the member being
// applied there and ignored in the other profiles. What the probe read is kept as
// leakResult.Saw, and the pins (parityProbePins) hold both ends of each cell to
// literal words, so that a table and a probe that are wrong in the same way do not
// agree.

// parityProbe is what a key's row is held to after its request. It is run for a 2xx
// answer only; saw is what it read, and bad what it found wrong.
type parityProbe func(e *parityEnv, c parityCaller, key, profile string, pr parityReq) (saw string, bad []string)

// parityProbes are the keys whose stored result is read: the ignored and the warned
// cells of the capability table, each by the key that sends the member.
var parityProbes = map[string]parityProbe{
	"POST /api/v1/tickets#priority":            parityProbeCreate("Parity new ticket", true, false, false),
	"POST /api/v1/tickets#item":                parityProbeCreate("Parity new ticket", false, true, true),
	"POST /api/v1/guest/tickets#priority":      parityProbeCreate("Parity guest", true, false, false),
	"POST /api/v1/guest/tickets#type":          parityProbeCreate("Parity guest", false, true, false),
	"POST /api/v1/guest/tickets#item":          parityProbeCreate("Parity guest", false, true, true),
	"POST /api/v1/tickets/{id}/replies#silent": parityProbeReply,
	"POST /api/v1/guest/replies#internal":      parityProbeReply,
}

// parityApplied is whether the table says a body member is applied (not ignored) for
// the persona in the profile: a cell that admits it, and its gate open.
func parityApplied(cp capability.Cap, persona capability.Persona, profile string) bool {
	r, ok := capability.Lookup(cp, persona)
	if !ok {
		return false
	}
	switch r.Cell {
	case capability.Yes:
		return true
	case capability.Own, capability.InScope, capability.SessionOnly, capability.Gated:
		return r.Gate == "" || captest.GateOpen(profile, r.Gate, persona)
	}
	return false
}

// parityPersonaOf is the column of the table a row's caller is read as on a key.
func parityPersonaOf(c parityCaller, key, profile string) capability.Persona {
	route, _ := captest.SplitKey(key)
	if p, ok := captest.AnonymousAs[route]; ok {
		return p
	}
	return c.PersonaFor(key, profile)
}

func parityNilOrSet(s sql.NullString) string {
	if s.Valid {
		return "set"
	}
	return "nil"
}

// parityProbeCreate reads the ticket the request filed (the only one with the
// subject: every other row's ticket was rolled back with its savepoint). sendsPriority,
// sendsType and sendsItem say which members the key's body carries.
func parityProbeCreate(subject string, sendsPriority, sendsType, sendsItem bool) parityProbe {
	return func(e *parityEnv, c parityCaller, key, profile string, pr parityReq) (string, []string) {
		var prio string
		var typeID, itemID sql.NullString
		err := e.h.tx.QueryRowContext(context.Background(),
			`SELECT priority, type_id::text, item_id::text FROM tickets WHERE subject = $1 ORDER BY created_at DESC LIMIT 1`, subject).
			Scan(&prio, &typeID, &itemID)
		if err != nil {
			return "", []string{fmt.Sprintf("the request was answered 2xx and the ticket it filed is not there: %v", err)}
		}
		saw := fmt.Sprintf("priority=%s type=%s item=%s", prio, parityNilOrSet(typeID), parityNilOrSet(itemID))
		persona := parityPersonaOf(c, key, profile)
		want := "medium"
		if sendsPriority && parityApplied(capability.TicketCreatePriority, persona, profile) {
			want = "high"
		}
		wantType, wantItem := "nil", "nil"
		if sendsType && parityApplied(capability.TicketCreateType, persona, profile) {
			wantType = "set"
		}
		if sendsItem && parityApplied(capability.TicketCreateItem, persona, profile) {
			wantItem = "set"
		}
		if w := fmt.Sprintf("priority=%s type=%s item=%s", want, wantType, wantItem); saw != w {
			return saw, []string{fmt.Sprintf("the table says a %s's request is stored as [%s] in %s, and the ticket is [%s]", persona, w, profile, saw)}
		}
		return saw, nil
	}
}

// parityProbeReply reads the reply the request wrote: the one on the path's ticket (or
// the guest's) with the matrix's body.
func parityProbeReply(e *parityEnv, c parityCaller, key, profile string, pr parityReq) (string, []string) {
	route, _ := captest.SplitKey(key)
	ticketID, body := e.fx.guestTicket.String(), "Still broken"
	if c.ID == "cc_link" {
		ticketID = e.fx.tkIn.String() // a copy's link reaches the account's ticket it is a copy of
	}
	guest := strings.Contains(route, "/guest/")
	if !guest {
		ticketID, body = strings.Split(pr.Path, "/")[4], "Parity reply"
	}
	var internal, notify bool
	err := e.h.tx.QueryRowContext(context.Background(),
		`SELECT internal, notify_customer FROM ticket_replies WHERE ticket_id = $1 AND body = $2 ORDER BY created_at DESC LIMIT 1`, ticketID, body).
		Scan(&internal, &notify)
	if err != nil {
		return "", []string{fmt.Sprintf("the request was answered 2xx and the reply it wrote is not there: %v", err)}
	}
	persona := parityPersonaOf(c, key, profile)
	if guest {
		saw := fmt.Sprintf("internal=%v", internal)
		if want := parityApplied(capability.TicketReplyInternal, persona, profile); internal != want {
			return saw, []string{fmt.Sprintf("the table says a %s's internal flag is applied: %v, and the reply is stored internal=%v", persona, want, internal)}
		}
		return saw, nil
	}
	saw := fmt.Sprintf("internal=%v notify_customer=%v", internal, notify)
	if wantNotify := !parityApplied(capability.TicketReplySilent, persona, profile); notify != wantNotify || internal {
		return saw, []string{fmt.Sprintf("the table says a %s's silent reply is stored with notify_customer=%v and public, and it is [%s]", persona, wantNotify, saw)}
	}
	return saw, nil
}

// parityProbePin is what a probe must have read in a row: the words, written out here
// and not derived from the table.
type parityProbePin struct{ Key, Caller, Profile, Saw string }

var parityProbePins = []parityProbePin{
	// Priority: a requester's is not applied, staff's is.
	{"POST /api/v1/tickets#priority", "req", "base", "priority=medium type=nil item=nil"},
	{"POST /api/v1/tickets#priority", "oauth_user_role", "base", "priority=medium type=nil item=nil"},
	{"POST /api/v1/tickets#priority", "staff", "base", "priority=high type=nil item=nil"},
	{"POST /api/v1/tickets#priority", "admin", "base", "priority=high type=nil item=nil"},
	{"POST /api/v1/tickets#priority", "staff_key:tickets:write", "base", "priority=high type=nil item=nil"},
	// Item: the type is kept for a requester and the item only where users_show_items is on.
	{"POST /api/v1/tickets#item", "req", "base", "priority=medium type=set item=nil"},
	{"POST /api/v1/tickets#item", "req", "users_items", "priority=medium type=set item=set"},
	{"POST /api/v1/tickets#item", "oauth_user_role", "users_items", "priority=medium type=set item=set"},
	{"POST /api/v1/tickets#item", "staff", "base", "priority=medium type=set item=set"},
	{"POST /api/v1/tickets#item", "admin", "base", "priority=medium type=set item=set"},
	// The guest form: the priority is never applied, the type where guests_show_types is on,
	// the item where guests_show_items is on.
	{"POST /api/v1/guest/tickets#priority", "guest", "guests_on", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#priority", "anon", "guests_types_items", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#type", "guest", "guests_on", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#type", "anon", "guests_on", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#type", "guest", "guests_types_items", "priority=medium type=set item=nil"},
	{"POST /api/v1/guest/tickets#item", "guest", "guests_on", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#item", "anon", "guests_attach", "priority=medium type=nil item=nil"},
	{"POST /api/v1/guest/tickets#item", "guest", "guests_types_items", "priority=medium type=set item=set"},
	// A silent reply: staff's is honoured, a requester's is sent anyway.
	{"POST /api/v1/tickets/{id}/replies#silent", "req", "base", "internal=false notify_customer=true"},
	{"POST /api/v1/tickets/{id}/replies#silent", "oauth_user_role", "base", "internal=false notify_customer=true"},
	{"POST /api/v1/tickets/{id}/replies#silent", "staff", "base", "internal=false notify_customer=false"},
	{"POST /api/v1/tickets/{id}/replies#silent", "admin", "base", "internal=false notify_customer=false"},
	// A guest's internal flag is not stored.
	{"POST /api/v1/guest/replies#internal", "guest", "guests_on", "internal=false"},
	{"POST /api/v1/guest/replies#internal", "guest", "guests_types_items", "internal=false"},
}

// TestParityMatrix_IgnoredWritesAreIgnored holds every row of a probed key that was
// answered 2xx to what the probe found stored, and the pins to literal words, and
// holds the probes to having looked (a probe that reads nothing proves nothing).
func TestParityMatrix_IgnoredWritesAreIgnored(t *testing.T) {
	m := parityRestRecord(t)
	saw := map[string]string{}
	probed := map[string]int{}
	for _, r := range m.Rows {
		if r.Note != "" {
			continue
		}
		for _, b := range r.Probe {
			t.Errorf("%s: %s", r.id(), b)
		}
		if r.Saw != "" {
			saw[r.id()] = r.Saw
			probed[r.Key]++
		}
	}
	for _, p := range parityProbePins {
		id := parityDisagreement(parityCallerOrPanic(p.Caller), p.Key, p.Profile)
		require.Equal(t, p.Saw, saw[id], "%s: the stored result is not what the pin says (was the row probed at all?)", id)
	}
	for _, key := range paritySortedKeys(parityProbes) {
		require.GreaterOrEqual(t, probed[key], 3, "%s was probed in only %d rows: the probe looked at almost nothing", key, probed[key])
	}
}
