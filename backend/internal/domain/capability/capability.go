// Package capability is the one table of what each kind of caller may do:
// every capability against every persona, with the setting that gates it, the
// MCP tool that mirrors it and the words a refusal uses. DESIGN.md, "The
// capability table and the parity matrix".
//
// Require answers the role question only. It does not read a setting and it
// does not look at an object: Own, InScope and Gated cells return nil and leave
// the rest to the object check (ticket.CanView) and to the setting reader the
// caller already has. Where the table and a door disagree, the parity matrix
// fails.
//
// The route and tool maps (RouteCaps, ToolCaps, Twins) are not here yet; they
// are a separate piece of the same work.
package capability

import (
	"errors"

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
	Allowed                 // yes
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
	case Allowed:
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
	// Gate is the one settings key behind a Gated cell, "" otherwise.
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

// PersonaOf is the table column a viewer reads. Only a requester can be a CC,
// and only on the ticket the party was answered for; Anonymous is the answer for
// a kind nobody defined, so a forgotten case reads the least.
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
//	Allowed, Own, InScope      nil: the object check (ticket.CanView) decides
//	Gated                      nil: the caller's own setting reader decides
//
// A capability that is not in the table is refused, as is a cell nobody
// defined.
func Require(v viewer.Viewer, c Cap) error {
	rules, ok := Table[c]
	if !ok {
		return Refusal{Cap: c, Err: ErrForbidden}
	}
	r := rules[PersonaOf(v, PartyNone)]
	switch r.Cell {
	case Allowed, Own, InScope, Gated:
		return nil
	case SessionOnly:
		if v.Machine {
			return Refusal{Cap: c, Err: ErrSessionRequired, Msg: r.Msg}
		}
		return nil
	}
	return Refusal{Cap: c, Err: ErrForbidden, Msg: r.Msg}
}
