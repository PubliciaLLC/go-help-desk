package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/userimport"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// CSV user import (#876): preview a file, then confirm its rows in chunks.
// Both routes are a signed-in administrator's with a fresh proof (routes.go).
// Nothing is kept between the calls: confirm applies every rule again to what
// the browser sends back. The file, the rows and what a store says about a row
// are never logged or echoed in an error.

// One generate chunk runs at a time per process, and each administrator has one
// place, running or waiting: parallel requests of one person leave the queue to
// the others. The turn was made for the bcrypt hash each row then cost; no row
// hashes now (#876). The wait, the chunk's 15 s budget and its last row (5 s at
// most) fit the 30 s write timeout.
const (
	importHashWaiting = 4
	importHashWait    = 10 * time.Second
)

// importDeps is what the import service reads. The settings are read through
// s.adminSvc at the time of the call.
func (s *Server) importDeps() userimport.Deps {
	return userimport.Deps{
		Accounts:     s.users,
		Audit:        s.auditStore,
		Log:          slog.Default(),
		EmailOn:      s.emailOn,
		SAMLRequired: func(ctx context.Context) (bool, error) { return s.adminSvc.ReadSAMLEnabled(ctx) },
		SSOAvailable: s.importSSOAvailable,
	}
}

// importTurn takes actor's turn to run a generate chunk. With a nil error the
// caller must call release. errNoTurn: this administrator already has a chunk
// running or waiting, or the queue was full, or the wait ran out.
func (s *Server) importTurn(ctx context.Context, actor uuid.UUID) (release func(), err error) {
	leave, err := s.importActorTurns.take(ctx, actor)
	if err != nil {
		return nil, err
	}
	done, err := s.importHashTurns.take(ctx, uuid.Nil)
	if err != nil {
		leave()
		return nil, err
	}
	return func() { done(); leave() }, nil
}

// importSSOAvailable says whether an account without a password could sign in.
// Under Require SAML an OIDC provider does not count: it is refused to staff
// and users, who are the only accounts an import creates.
func (s *Server) importSSOAvailable(ctx context.Context) (bool, error) {
	required, err := s.adminSvc.ReadSAMLEnabled(ctx)
	if err != nil {
		return false, err
	}
	return s.samlReachableNow() || (!required && s.oidcReachableNow()), nil
}

type importModeJSON struct {
	Available bool   `json:"available"`
	Why       string `json:"why"`
}

type importCountsJSON struct {
	Created int               `json:"created"`
	Exists  int               `json:"exists"`
	Error   int               `json:"error"`
	ByRole  map[user.Role]int `json:"by_role"`
}

func toImportCounts(c userimport.Counts) importCountsJSON {
	return importCountsJSON{
		Created: c.Created, Exists: c.Exists, Error: c.Errors,
		ByRole: map[user.Role]int{user.RoleUser: c.ByRole[user.RoleUser], user.RoleStaff: c.ByRole[user.RoleStaff]},
	}
}

type importPreviewRowJSON struct {
	Line            int                   `json:"line"`
	Email           string                `json:"email"`
	DisplayName     string                `json:"display_name"`
	Role            user.Role             `json:"role"`
	Result          userimport.Result     `json:"result"`
	ReasonCode      userimport.ReasonCode `json:"reason_code"`
	Reason          string                `json:"reason"`
	ReplacesDeleted bool                  `json:"replaces_deleted"`
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	switch mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt {
	// The last is what Windows browsers call a .csv file when Excel is installed.
	case "text/csv", "text/plain", "application/vnd.ms-excel":
	default:
		Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send the file as text/csv")
		return
	}
	q := r.URL.Query()
	def := user.Role(q.Get("default_role"))
	if def == "" {
		def = user.RoleUser
	}
	// The mode changes nothing in a preview, which is what tells the screen the
	// modes it can offer; only a value that is not a mode is refused.
	switch user.PasswordMode(q.Get("password_mode")) {
	case "", user.PasswordGenerated, user.PasswordNone:
	default:
		Error(w, http.StatusBadRequest, "bad_request", "password_mode must be generate or none")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, userimport.MaxFileBytes))
	if err != nil {
		if isTooLarge(err) {
			Error(w, http.StatusRequestEntityTooLarge, "request_too_large", "the file is larger than 256 KiB")
			return
		}
		Error(w, http.StatusBadRequest, "bad_request", "the file could not be read")
		return
	}
	// A list that cannot be read refuses the call: it must not become an empty
	// list, which admits every domain.
	domains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	parsed, err := userimport.Parse(bytes.NewReader(data), def, domains)
	switch {
	case errors.Is(err, userimport.ErrBadDefaultRole):
		Error(w, http.StatusBadRequest, "bad_request", "default_role must be user or staff")
		return
	case errors.Is(err, userimport.ErrInvalidFile):
		Error(w, http.StatusBadRequest, "invalid_file", strings.TrimPrefix(err.Error(), userimport.ErrInvalidFile.Error()+": "))
		return
	case err != nil:
		handleError(w, err)
		return
	}
	opts, err := s.imports.Options(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	preview, err := s.imports.Preview(r.Context(), parsed)
	if err != nil {
		// Preview's error names a line and a SQLSTATE, nothing from the file.
		slog.ErrorContext(r.Context(), "import preview failed", "error", err)
		Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return
	}
	rows := make([]importPreviewRowJSON, len(preview.Rows))
	for i, p := range preview.Rows {
		rows[i] = importPreviewRowJSON{
			Line: p.Line, Email: p.Email, DisplayName: p.DisplayName, Role: p.Role,
			Result: p.Result, ReasonCode: p.Code, Reason: p.Reason, ReplacesDeleted: p.ReplacesDeleted,
		}
	}
	JSON(w, http.StatusOK, map[string]any{
		"import_id": uuid.New(),
		"header":    parsed.Header,
		"delimiter": string(parsed.Delimiter),
		"rows":      rows,
		"counts":    toImportCounts(preview.Counts),
		"password_modes": map[user.PasswordMode]importModeJSON{
			user.PasswordGenerated: {opts.Generate.Available, opts.Generate.Why},
			user.PasswordNone:      {opts.None.Available, opts.None.Why},
		},
		"email_enabled": opts.EmailEnabled,
	})
}

type importRowJSON struct {
	Line       int                   `json:"line"`
	Result     userimport.Result     `json:"result"`
	ReasonCode userimport.ReasonCode `json:"reason_code"`
	Reason     string                `json:"reason"`
	UserID     *uuid.UUID            `json:"user_id,omitempty"`
	// ReplacesDeleted: the account took over a deleted account's address.
	ReplacesDeleted bool `json:"replaces_deleted"`
}

// handleImportConfirm creates one chunk of rows. A chunk that stops at its time
// budget answers 200 with the rows that ran; the browser sends the rest again.
// The 1,000-row file cap is preview's alone: confirm keeps no state, so it
// cannot know how many chunks a file had.
func (s *Server) handleImportConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ImportID     string `json:"import_id"`
		PasswordMode string `json:"password_mode"`
		Notify       bool   `json:"notify"`
		Rows         []struct {
			Line        int    `json:"line"`
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"rows"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	importID, err := uuid.Parse(body.ImportID)
	if err != nil || importID == uuid.Nil {
		Error(w, http.StatusBadRequest, "bad_request", "import_id must be the id the preview gave")
		return
	}
	mode := user.PasswordMode(body.PasswordMode)
	if mode != user.PasswordGenerated && mode != user.PasswordNone {
		Error(w, http.StatusBadRequest, "bad_request", "password_mode must be generate or none")
		return
	}
	if n := len(body.Rows); n < 1 || n > userimport.MaxChunkRows {
		Error(w, http.StatusBadRequest, "bad_request", userimport.ErrChunkSize.Error())
		return
	}
	domains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	in := userimport.ChunkInput{
		ImportID: importID,
		ActorID:  authmw.GetActor(r).UserID, // the session's, never the body's
		Mode:     mode,
		Notify:   body.Notify,
		// The preview resolved every role, so a blank one here is a client's
		// own, and gets the lesser role.
		DefaultRole:    user.RoleUser,
		AllowedDomains: domains,
		Rows:           make([]userimport.Submitted, len(body.Rows)),
	}
	for i, row := range body.Rows {
		in.Rows[i] = userimport.Submitted{Line: row.Line, Email: row.Email, DisplayName: row.DisplayName, Role: row.Role}
	}
	if mode == user.PasswordGenerated {
		done, err := s.importTurn(r.Context(), in.ActorID)
		if errors.Is(err, errNoTurn) {
			tooManyAttempts(w, importHashWait)
			return
		}
		if err != nil {
			return // the caller hung up while waiting
		}
		defer done()
	}
	res, err := s.imports.Chunk(r.Context(), in)
	switch {
	case errors.Is(err, userimport.ErrModeUnavailable):
		Error(w, http.StatusConflict, "password_mode_unavailable", err.Error())
		return
	case errors.Is(err, userimport.ErrEmailDisabled):
		Error(w, http.StatusConflict, "email_disabled", "email is off, so nobody can be notified")
		return
	case err != nil && !errors.Is(err, userimport.ErrTimeBudget):
		handleError(w, err)
		return
	}
	rows := make([]importRowJSON, len(res.Rows))
	for i, c := range res.Rows {
		rows[i] = importRowJSON{Line: c.Line, Result: c.Result, ReasonCode: c.Reason, Reason: c.Message, ReplacesDeleted: c.Released}
		if c.UserID != uuid.Nil {
			rows[i].UserID = &c.UserID
		}
	}
	JSON(w, http.StatusOK, map[string]any{"rows": rows, "counts": toImportCounts(res.Counts)})
}
