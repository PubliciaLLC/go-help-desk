package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// TicketRoutes lists "METHOD pattern" for every route under /tickets/{id}, as
// the router was built. The access tests walk them, so a route added later is
// walked too.
func TicketRoutes(s *Server) []string {
	var out []string
	_ = chi.Walk(s.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.Contains(route, "/tickets/{id}") {
			out = append(out, fmt.Sprintf("%s %s", method, route))
		}
		return nil
	})
	return out
}
