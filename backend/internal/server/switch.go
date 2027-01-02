package server

import (
	"net/http"
	"sync/atomic"
)

// Switch is an http.Handler that serves whatever handler was last set. A
// process that starts in maintenance mode listens with the maintenance handler
// and, when the secrets are ready, sets the application's mux on the same
// listener, so the port never closes.
type Switch struct {
	h atomic.Pointer[http.Handler]
}

// NewSwitch returns a Switch serving h.
func NewSwitch(h http.Handler) *Switch {
	s := &Switch{}
	s.Set(h)
	return s
}

// Set makes h the handler for requests that start after it returns.
func (s *Switch) Set(h http.Handler) {
	s.h.Store(&h)
}

// ServeHTTP passes the request to the handler set at the time it began.
func (s *Switch) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(*s.h.Load()).ServeHTTP(w, r)
}
