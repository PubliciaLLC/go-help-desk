package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// catchAllOf reports whether id is the catch-all group (the routing setting
// that takes tickets no group matches). A setting that cannot be read is an
// error: the caller fails closed rather than treat the group as ordinary.
func catchAllOf(ctx context.Context, get func(context.Context, string) (string, error), id uuid.UUID) (bool, error) {
	v, err := get(ctx, admin.KeyAutoAssignGroupID)
	if errors.Is(err, admin.ErrSettingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the catch-all group: %w", err)
	}
	if v == "" {
		return false, nil
	}
	cur, err := uuid.Parse(v)
	if err != nil {
		return false, nil
	}
	return cur == id, nil
}

// refuseCatchAllGroup answers 409 group_is_auto_assign when id is the catch-all
// group and returns true; the caller stops. A read failure is a 500.
func (s *Server) refuseCatchAllGroup(w http.ResponseWriter, r *http.Request, id uuid.UUID) bool {
	isCatchAll, err := catchAllOf(r.Context(), s.adminSvc.GetString, id)
	if err != nil {
		handleError(w, err)
		return true
	}
	if !isCatchAll {
		return false
	}
	Error(w, http.StatusConflict, "group_is_auto_assign", "This group is the catch-all for new tickets (Admin → Routing). Choose another group there, or clear it, first.")
	return true
}
