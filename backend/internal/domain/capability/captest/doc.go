// Package captest is the half of the capability model that only tests read: which
// capabilities each route exercises (RouteCaps), when a gated cell is open
// (GateOpen), the declared departures from the table (Exceptions, Quirks) and the
// MCP tools' REST twins (Twins). The server does not import it; the table and the
// rules it enforces stay in package capability.
package captest
