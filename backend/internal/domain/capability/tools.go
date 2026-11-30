package capability

import "github.com/publiciallc/go-help-desk/backend/internal/domain/auth"

// ToolCaps is the capability each MCP tool mirrors, by tool name: the row of the
// table whose MCP column names it. What a tool list shows a caller is exactly
// the tools whose capability the caller's persona reaches (Allowed) and whose
// scope a machine credential carries (ToolScopes). A test in package mcp holds
// this map and the registered tools to each other, name for name.
//
// The routes' half is RouteCaps (routes.go) and the tools' REST twins are Twins
// (twins.go). A tool is named here and in ToolScopes, in the table's MCP column,
// in the server's registration and annotations, and by a Twin; tests hold every
// one of them to this map (TestCapability_EveryRouteAndToolHasACap,
// TestTwins_*, and in package mcp TestToolCaps_*), so adding a tool is a row
// here and the failing test says where else.
var ToolCaps = map[string]Cap{
	"get_ticket":           TicketRead,
	"list_tickets":         ListOwn,
	"list_attachments":     TicketAttachmentsRead,
	"list_categories":      CatalogueCategories,
	"list_statuses":        StatusesCounts,
	"list_ticket_fields":   FieldsForm,
	"create_ticket":        TicketCreate,
	"add_reply":            TicketReplyPublic,
	"create_follow_up":     TicketFollowUp,
	"assign_ticket":        TicketAssign,
	"update_ticket_status": TicketStatus,
}

var (
	scopeTicketsRead  = auth.Scope{Resource: auth.ResourceTickets, Action: auth.ActionRead}
	scopeTicketsWrite = auth.Scope{Resource: auth.ResourceTickets, Action: auth.ActionWrite}
)

// ToolScopes is the scope a machine credential must carry to use each tool. The
// MCP surface is a ticket surface: the reference-data tools (list_categories,
// list_statuses, list_ticket_fields) are open to every role and sit under
// tickets:read, not under the administrative scopes of the same data. A session
// carries no scopes and is not asked.
var ToolScopes = map[string]auth.Scope{
	"get_ticket":           scopeTicketsRead,
	"list_tickets":         scopeTicketsRead,
	"list_attachments":     scopeTicketsRead,
	"list_categories":      scopeTicketsRead,
	"list_statuses":        scopeTicketsRead,
	"list_ticket_fields":   scopeTicketsRead,
	"create_ticket":        scopeTicketsWrite,
	"add_reply":            scopeTicketsWrite,
	"create_follow_up":     scopeTicketsWrite,
	"assign_ticket":        scopeTicketsWrite,
	"update_ticket_status": scopeTicketsWrite,
}
