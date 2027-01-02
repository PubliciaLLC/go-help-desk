package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/setupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// GET /api/v1/setup/status
// Returns {"needed": true|false, "token_required": true|false}: whether the
// instance has no users yet, and whether POST /setup will want a setup_token.
// Always accessible without authentication.
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.users.HasUsers(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]bool{
		"needed":         !hasUsers,
		"token_required": s.cfg.SetupToken != "",
	})
}

// setupTokenMatches compares the token the request carried with SETUP_TOKEN.
// Both are hashed first, so the comparison is constant time whatever their
// lengths.
func setupTokenMatches(got, want string) bool {
	g, w := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(g[:], w[:]) == 1
}

// POST /api/v1/setup
// Creates the first admin account. Returns 409 Conflict once any user exists.
// Always accessible without authentication.
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.users.HasUsers(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if hasUsers {
		Error(w, http.StatusConflict, "already_configured", "setup has already been completed")
		return
	}
	var body struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		// The first category, because a ticket cannot be filed without one
		// and setup is the only moment anybody is being asked to configure
		// anything. Optional in the request so an existing caller does not
		// break; the wizard supplies it. See #323.
		Category string `json:"category"`
		// Whether the new administrator ticked "Check weekly for new
		// releases" (#170). A pointer is not needed: absent is false, and an
		// older client that never asks must never turn a request to a third
		// party on.
		UpdateCheck bool `json:"update_check"`
		// SetupToken is the SETUP_TOKEN the server was started with, when it
		// was started with one. Declared whether or not one is set, so a
		// client that always sends it is not refused.
		SetupToken string `json:"setup_token"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// Right after the 409: an instance that is already set up never says
	// whether it wanted a token.
	if s.cfg.SetupToken != "" && !setupTokenMatches(body.SetupToken, s.cfg.SetupToken) {
		Error(w, http.StatusForbidden, "setup_token_invalid",
			"the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with")
		return
	}
	if strings.TrimSpace(body.Email) == "" || strings.TrimSpace(body.DisplayName) == "" || body.Password == "" {
		Error(w, http.StatusBadRequest, "bad_request", "email, display_name, and password are required")
		return
	}

	// Everything that can be refused is refused, and the slow hash made, BEFORE
	// the transaction: the lock below is held for as short a time as the writes.
	now := time.Now()
	u := user.User{
		ID:          uuid.New(),
		Email:       strings.TrimSpace(body.Email),
		DisplayName: strings.TrimSpace(body.DisplayName),
		Role:        user.RoleAdmin,
		// What the column's default gives the row (#709).
		Theme: user.ThemeDevice,
		// Likewise: the insert leaves these to the columns, which default to
		// on, and this struct is what the 201 answers with (#1106).
		EmailNotifyAssigned: true,
		EmailNotifyActivity: true,
		EmailNotifyGroup:    true,
		EmailNotifySLA:      true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := u.Validate(); err != nil {
		handleError(w, err)
		return
	}
	if err := ticket.CheckFreeText("category", strings.TrimSpace(body.Category)); err != nil {
		handleError(w, err)
		return
	}
	if err := user.ValidatePassword(body.Password); err != nil {
		handleError(w, fmt.Errorf("%w: %w", user.ErrValidation, err))
		return
	}
	if u.PasswordHash, err = s.users.HashPassword(body.Password); err != nil {
		handleError(w, err)
		return
	}

	// One transaction under one lock: the test that no user exists, the first
	// category (only when there is none, so a retry cannot stack duplicates),
	// the settings and the administrator. Two requests at the same moment
	// make one administrator; the other waits for the lock, finds a user and is
	// told 409. A failure leaves nothing behind that cannot simply be retried,
	// because it leaves nothing.
	//
	// A fresh install starts with MCP connections on when BASE_URL is one an
	// assistant can be sent to, and off otherwise; GET /admin/settings/policy
	// says why (connections_base_url.reason).
	usable, _ := usableBaseURL(s.cfg.BaseURL)
	// Copy recipients are on for a fresh install only where they can be mailed
	// (1.3.0, N3). A failed read is a 500 and nothing is set up: setup runs once,
	// so a guess here would stay.
	mailOn, err := s.emailOn(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	err = s.setup.Run(r.Context(), setupstore.FirstAdmin{
		User:           u,
		CategoryName:   strings.TrimSpace(body.Category),
		UpdateCheck:    body.UpdateCheck,
		MCPConnections: usable,
		CCSwitches:     mailOn,
	})
	if errors.Is(err, setupstore.ErrAlreadyConfigured) {
		Error(w, http.StatusConflict, "already_configured", "setup has already been completed")
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}

	// Never expose the password hash.
	u.PasswordHash = ""
	JSON(w, http.StatusCreated, u)
}
