// Package capability is the one table of what each kind of caller may do:
// every capability against every persona, with the setting that gates it, the
// MCP tool that mirrors it and the words a refusal uses. DESIGN.md, "The
// capability table and the parity matrix".
//
// Require answers the role question only. It does not read a setting and it
// does not look at an object: Own, InScope and Gated cells return nil and leave
// the rest to the object check (ticket.CanView) and to the setting reader the
// caller already has. RequireWith is Require for a caller that has a reader: it
// asks the gate a cell carries (a Gated cell, or a SessionOnly, InScope or Own
// cell that is open only while a setting is on) and refuses while the gate is off.
// Where the table and a door disagree, the parity matrix fails.
//
// The route and tool maps are beside the table: RouteCaps and the declared
// exceptions and profiles (routes.go), ToolCaps and ToolScopes (tools.go) and the
// tools' REST twins (twins.go). Tests hold them to the table, to the router and
// to routePolicy, which owns the machine scope of a REST route.
package capability

import (
	"errors"
	"sort"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Persona is a column of the table. CC is a party on one ticket, not a kind of
// viewer (see Party).
type Persona int

const (
	Anonymous Persona = iota
	Guest
	Requester
	CC
	Staff
	Admin
)

func (p Persona) String() string {
	switch p {
	case Anonymous:
		return "anonymous"
	case Guest:
		return "guest"
	case Requester:
		return "requester"
	case CC:
		return "cc"
	case Staff:
		return "staff"
	case Admin:
		return "admin"
	}
	return "persona(?)"
}

// Party is a viewer's relation to one ticket, answered by the ticket service
// (the CC build, #696). Outside that, PartyNone.
type Party int

const (
	PartyNone Party = iota
	PartyCC         // copied on the ticket
)

// Cap names one thing a caller may be able to do, as the table's rows do.
type Cap string

// Cell is what a persona gets for a capability.
type Cell int

const (
	Refused     Cell = iota // no (also the zero value: an unfilled cell refuses)
	Yes                     // yes (the cell; the function Allowed asks Require)
	Own                     // the caller's own ticket: the object check decides
	InScope                 // what ticket.CanView admits: the object check decides
	SessionOnly             // yes to a web session; a machine credential is told to use one
	Gated                   // yes while a setting says so: the caller's reader decides
	NoSuchDoor              // there is no such door for this persona
)

func (c Cell) String() string {
	switch c {
	case Refused:
		return "refused"
	case Yes:
		return "allowed"
	case Own:
		return "own"
	case InScope:
		return "in_scope"
	case SessionOnly:
		return "session_only"
	case Gated:
		return "gated"
	case NoSuchDoor:
		return "no_such_door"
	}
	return "cell(?)"
}

// Rule is one cell with what the matrix needs to know about it.
type Rule struct {
	Cell Cell
	// Gate is the one settings key that opens the cell, "" for none. A Gated cell
	// always has one; a SessionOnly, InScope or Own cell may (a session-only
	// action, or an object check, that is on offer only while the setting is on);
	// no other cell has one.
	Gate string
	// MCP is the tool that mirrors this capability for this persona, or "" for
	// none: a refused cell has none, and a reachable cell with none is a
	// declared narrowing that says why.
	MCP string
	// Why is required for a Refused or SessionOnly cell of staff or admin, for
	// every Gated cell, and for every reachable cell with no tool.
	Why string
	// Msg is the refusal's words for the caller, "" for the generic text. The
	// words are ours and say nothing about the caller's data.
	Msg string
}

var (
	ErrForbidden       = errors.New("forbidden")
	ErrSessionRequired = errors.New("session required")
)

// Refusal is what Require returns. errors.Is(r, ErrForbidden) or
// errors.Is(r, ErrSessionRequired) says which, and Msg carries the table
// cell's own words when it has any.
type Refusal struct {
	Cap Cap
	Err error
	Msg string
}

func (r Refusal) Error() string { return "capability " + string(r.Cap) + ": " + r.Err.Error() }
func (r Refusal) Unwrap() error { return r.Err }

// PersonaOf is the table column a viewer reads. A requester or a staff member
// reads the CC column when the party was answered for their ticket as a CC: the
// party is passed only when access chose the CC persona, so a staff member in
// scope is never given it. An administrator is always Admin, and a guest is not
// promoted by a party. Anonymous is the answer for a kind nobody defined, so a
// forgotten case reads the least.
func PersonaOf(v viewer.Viewer, party Party) Persona {
	switch v.Kind {
	case viewer.Guest:
		return Guest
	case viewer.Requester:
		if party == PartyCC {
			return CC
		}
		return Requester
	case viewer.Staff:
		if party == PartyCC {
			return CC
		}
		return Staff
	case viewer.Admin:
		return Admin
	}
	return Anonymous
}

// Require answers whether the viewer's persona may reach the capability at all.
//
//	Refused, NoSuchDoor        a Refusal wrapping ErrForbidden
//	SessionOnly                a Refusal wrapping ErrSessionRequired when v.Machine, else nil
//	Yes, Own, InScope          nil: the object check (ticket.CanView) decides
//	Gated                      nil: the caller's own setting reader decides
//
// A capability that is not in the table is refused, as is a cell nobody
// defined. A gate on a cell is not read here; RequireWith reads it.
func Require(v viewer.Viewer, c Cap) error { return RequireWith(v, c, nil) }

// RequireWith is Require for a caller that can answer a setting: open reports
// whether the setting named by a cell's gate admits the caller. A cell with a
// gate that open says is off is refused (ErrForbidden, the cell's words), before
// the cell's own answer is given, so a machine credential is not told to "use a
// session" for something the persona may not do at all. A nil open asks nothing
// and is Require.
//
// open gets the gate's key and answers for it. Most gates are booleans; for the
// two that are not (closed_reopen_policy, available_queue_roles) the caller's
// open decides what "admits this caller" means.
func RequireWith(v viewer.Viewer, c Cap, open func(gate string) bool) error {
	rules, ok := table[c]
	if !ok {
		return Refusal{Cap: c, Err: ErrForbidden}
	}
	r := rules[PersonaOf(v, PartyNone)]
	if open != nil && r.Gate != "" && !open(r.Gate) {
		return Refusal{Cap: c, Err: ErrForbidden, Msg: r.Msg}
	}
	switch r.Cell {
	case Yes, Own, InScope, Gated:
		return nil
	case SessionOnly:
		if v.Machine {
			return Refusal{Cap: c, Err: ErrSessionRequired, Msg: r.Msg}
		}
		return nil
	}
	return Refusal{Cap: c, Err: ErrForbidden, Msg: r.Msg}
}

// Allowed is whether Require would let the viewer through: the question a
// listing (the MCP tool filter) asks, with no refusal to say.
func Allowed(v viewer.Viewer, c Cap) bool { return Require(v, c) == nil }

// Lookup is the table's rule for one capability and persona. It is false for a
// capability that is not in the table and for a persona that is not a column.
func Lookup(c Cap, p Persona) (Rule, bool) {
	rules, ok := table[c]
	if !ok || p < 0 || int(p) >= len(rules) {
		return Rule{}, false
	}
	return rules[p], true
}

// Caps is every capability in the table, sorted.
func Caps() []Cap {
	out := make([]Cap, 0, len(table))
	for c := range table {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Rows is a copy of the table: what a test or a golden reads. Changing the copy
// changes nothing; there is no way to write the table itself.
func Rows() map[Cap][6]Rule {
	out := make(map[Cap][6]Rule, len(table))
	for c, rules := range table {
		out[c] = rules
	}
	return out
}
