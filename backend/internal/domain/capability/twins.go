package capability

// A Twin is an MCP tool and the REST route or routes that answer the same
// question. The parity matrix compares them (the key sets, and the values where
// the Twin says they are comparable), so a tool and its twin cannot disagree
// about who may see what. Each difference that is on purpose is declared here
// with its reason; one that is not declared is a defect the matrix finds.
type Twin struct {
	Tool   string
	Routes []string // RouteCaps keys; the tool mirrors the capability one of them has as its door
	// Differs is every declared difference between the tool's answer and its
	// twin's. Every twin has UntrustedText.
	Differs []Difference
}

// Difference is one way a tool's answer departs from its twin's, and why.
type Difference struct {
	What string
	Why  string
}

// UntrustedText is the difference every tool has: the wrapper MCP puts around
// text a person or an administrator wrote (D12). REST's answer is unchanged.
var UntrustedText = Difference{
	What: "untrusted_text",
	Why: `every string in a tool's answer is {"untrusted_text": "..."} unless its key is a structural one; ` +
		"a key whose value the server chooses (id and *_id as a UUID, *_at as a time, color, reason, field and the enum keys) is a string or a wrapper by value, " +
		"so the matrix unwraps block 0 before it compares values and collapses a one-member wrapper to a leaf before it computes key paths (R.9, R.10)",
}

// Twins is one row per tool, the eleven the server registers.
var Twins = []Twin{
	{
		Tool: "get_ticket",
		Routes: []string{
			"GET /api/v1/tickets/{id}", "GET /api/v1/tickets/{id}/replies",
			"GET /api/v1/tickets/{id}/links", "GET /api/v1/tickets/{id}/custom-fields",
		},
		Differs: []Difference{
			UntrustedText,
			{"include_replies", "include_replies: false removes the replies and the links from the answer and keeps custom_fields; REST has one route for each and no argument (R.7)"},
		},
	},
	{
		Tool:   "list_tickets",
		Routes: []string{"GET /api/v1/tickets#?scope=visible"},
		Differs: []Difference{
			UntrustedText,
			{"default scope", "the tool's default scope is visible and REST's is mine (D9: a surface default, not a rule)"},
			{"description", "a row has no description unless include_description is true: a summary is the default over MCP"},
			{"paging", "the page size is 20 by default and 100 at most over MCP, 100 and 200 over REST; the refusals are the same (DC1)"},
			{"row keys", "a row has no sla, can_reopen or has_quarantined_attachment: the tool answers FilterForViewer(ticket), not the REST list's view (R.9)"},
			{"reply_match", "a reply search adds reply_match to the rows and a second text block, fixed server text and not JSON, saying what the search could not do"},
		},
	},
	{
		Tool:   "list_attachments",
		Routes: []string{"GET /api/v1/tickets/{id}/attachments"},
		Differs: []Difference{
			UntrustedText,
			{"reputation", "a staff row's reputation and reputation_url are always null over MCP: no lookup is made and no link is built (the keys are present and the values differ; R.9)"},
		},
	},
	{
		Tool:   "list_categories",
		Routes: []string{"GET /api/v1/categories", "GET /api/v1/categories/{id}/types", "GET /api/v1/categories/{id}/types/{typeId}/items"},
		Differs: []Difference{
			UntrustedText,
			{"include_inactive", "REST always gives a staff member or an administrator the retired entries (handleListPublicCategories asks for them, and TreeFor honours it for staff only); the tool gives them only when asked with include_inactive: true and the active entries otherwise, so the two id sets for staff differ by default. A requester gets the active entries from both, whatever the tool is asked"},
			{"shape", "the tool answers the whole tree the caller may see, nested, in one call (Category, with its Types, with their Items); REST answers one level per route and the matrix compares the id sets level by level"},
		},
	},
	{
		Tool:   "list_statuses",
		Routes: []string{"GET /api/v1/statuses"},
		Differs: []Difference{
			UntrustedText,
		},
	},
	{
		Tool:   "list_ticket_fields",
		Routes: []string{"GET /api/v1/tickets/fields"},
		Differs: []Difference{
			UntrustedText,
			{"shape", "the tool's field list is its own shape (level where REST has scope_type) and is compared by field-id sets; it also drops a field that is not shown on the new-ticket form or is inactive, so it is narrower than REST for staff (R.4, R.10)"},
		},
	},
	{
		Tool:   "create_ticket",
		Routes: []string{"POST /api/v1/tickets"},
		Differs: []Difference{
			UntrustedText,
			{"text format", "description is Markdown by default over MCP and plain over REST (#443; D9)"},
			{"source_channel", "the tool has no source_channel: it is refused as an unknown argument, and the ticket's channel is mcp, recorded from how the request arrived (R.9)"},
		},
	},
	{
		Tool:   "add_reply",
		Routes: []string{"POST /api/v1/tickets/{id}/replies"},
		Differs: []Difference{
			UntrustedText,
			{"text format", "the body is Markdown by default over MCP and plain over REST (#443; D9)"},
			{"notify_customer", "the tool has no notify_customer argument, so a silent reply cannot be asked for over MCP and its warning cannot arise (R.7)"},
			{"refusal order", "a requester who asks for an internal note on a ticket that is not theirs is told by the tool that the action is forbidden (the capability check comes first, before the ticket is looked up, and answers the same sentence for any id) and by REST that it is not found (requireTicketAccess looks the ticket up before the route's role check and the internal-note check). REST stays 404-first by design, as on every /tickets/{id} route. Neither says anything of this ticket. Who is refused is the same; the class of the refusal is not (R.21, S1)"},
		},
	},
	{
		Tool:   "assign_ticket",
		Routes: []string{"PATCH /api/v1/tickets/{id}#assignee"},
		Differs: []Difference{
			UntrustedText,
			{"refusal order", "a requester who cannot open the ticket is told by REST that it is not found (requireTicketAccess looks the ticket up before the route's role check) and by the tool that the action is forbidden (the capability check comes first, for a persona the cell refuses, and answers the same sentence for any id): neither says anything of this ticket. Who is refused is the same; the class of the refusal is not (R.21, S1)"},
		},
	},
	{
		Tool: "update_ticket_status",
		// The tool moves a ticket into any status the caller's role may: the
		// patch's status part, and the resolve, close and reopen routes, each of
		// which is a status change with a rule of its own.
		Routes: []string{
			"PATCH /api/v1/tickets/{id}#status",
			"POST /api/v1/tickets/{id}/resolve", "POST /api/v1/tickets/{id}/close", "POST /api/v1/tickets/{id}/reopen",
		},
		Differs: []Difference{
			UntrustedText,
			{"refusal order", "a requester who cannot open the ticket is told by REST that it is not found (requireTicketAccess looks the ticket up before the route's role check) and by the tool that the action is forbidden (the capability check comes first, for a persona the cell refuses, and answers the same sentence for any id): neither says anything of this ticket. Who is refused is the same; the class of the refusal is not (R.21, S1)"},
			{"refusal words", "the tool asks ticket.status and then the service's transition rule (CanTransitionStatus), and never asks ticket.close or ticket.reopen_closed: a staff member who moves a ticket to Closed is refused by the same people as POST /close, but in the generic sentence 'you do not have permission to perform this action', where /close says 'only admins can close tickets'; a requester is refused in the generic sentence by ticket.status where /reopen says 'users cannot directly reopen tickets'. Who is refused is the same; the words are not"},
		},
	},
	{
		Tool:   "create_follow_up",
		Routes: []string{"POST /api/v1/tickets/{id}/follow-up"},
		Differs: []Difference{
			UntrustedText,
			{"source_channel", "the follow-up's channel is mcp, recorded from how the request arrived (R.7)"},
		},
	},
}
