package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// A registration's charge is given back only when no row was certainly
// created (DESIGN: a refusal, a validation error or identical metadata costs
// nothing). An error whose outcome is unknown keeps the charge.
func TestRegistrationWroteNothing(t *testing.T) {
	cases := []struct {
		name    string
		created bool
		err     error
		want    bool
	}{
		{name: "created", created: true, want: false},
		{name: "identical metadata", created: false, want: true},
		{name: "redirect not allowed", err: connection.ErrRedirectNotAllowed, want: true},
		{name: "invalid redirect, wrapped", err: fmt.Errorf("%w: x", connection.ErrInvalidRedirect), want: true},
		{name: "invalid metadata, wrapped", err: fmt.Errorf("%w: x", connection.ErrInvalidClientMetadata), want: true},
		{name: "insert outcome unknown", err: fmt.Errorf("registering client: %w", errors.New("conn reset")), want: false},
		{name: "read-back failed after insert", err: fmt.Errorf("reading registered client: %w", connection.ErrNotFound), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := registrationWroteNothing(tc.created, tc.err); got != tc.want {
				t.Fatalf("registrationWroteNothing(%v, %v) = %v, want %v", tc.created, tc.err, got, tc.want)
			}
		})
	}
}
