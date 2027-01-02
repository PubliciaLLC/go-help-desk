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

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/userimport"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// CSV user import (#876): preview a file, then confirm it. Both routes take the
// file itself and are a signed-in administrator's with a fresh proof
// (routes.go). Nothing is kept between the calls: confirm reads the file again
// and applies every rule again. The file, the rows and what a store says about a
// row are never logged or echoed in an error.

// importDeps is what the import service reads. The settings are read through
// s.adminSvc at the time of the call.
func (s *Server) importDeps() userimport.Deps {
	return userimport.Deps{
		Accounts:     s.users,
		Log:          slog.Default(),
		EmailOn:      s.emailOn,
		SAMLRequired: func(ctx context.Context) (bool, error) { return s.adminSvc.ReadSAMLEnabled(ctx) },
		SSOAvailable: s.importSSOAvailable,
	}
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

const badPasswordMode = "password_mode must be choose, none or generate"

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

// readImportFile reads and parses the CSV body both calls send, with the query's
// default_role and the server's allowed domains. False means the response has
// been written.
func (s *Server) readImportFile(w http.ResponseWriter, r *http.Request) (userimport.Parsed, bool) {
	var none userimport.Parsed
	switch mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt {
	// The last is what Windows browsers call a .csv file when Excel is installed.
	case "text/csv", "text/plain", "application/vnd.ms-excel":
	default:
		Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send the file as text/csv")
		return none, false
	}
	def := user.Role(r.URL.Query().Get("default_role"))
	if def == "" {
		def = user.RoleUser
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, userimport.MaxFileBytes))
	if err != nil {
		if isTooLarge(err) {
			Error(w, http.StatusRequestEntityTooLarge, "request_too_large", "the file is larger than 1 MiB")
			return none, false
		}
		Error(w, http.StatusBadRequest, "bad_request", "the file could not be read")
		return none, false
	}
	// A list that cannot be read refuses the call: it must not become an empty
	// list, which admits every domain.
	domains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		handleError(w, err)
		return none, false
	}
	parsed, err := userimport.Parse(bytes.NewReader(data), def, domains)
	switch {
	case errors.Is(err, userimport.ErrBadDefaultRole):
		Error(w, http.StatusBadRequest, "bad_request", "default_role must be user or staff")
		return none, false
	case errors.Is(err, userimport.ErrInvalidFile):
		Error(w, http.StatusBadRequest, "invalid_file", strings.TrimPrefix(err.Error(), userimport.ErrInvalidFile.Error()+": "))
		return none, false
	case err != nil:
		handleError(w, err)
		return none, false
	}
	return parsed, true
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	// The mode changes nothing in a preview, which is what tells the screen the
	// modes it can offer; only a value that is not a mode is refused.
	switch user.PasswordMode(r.URL.Query().Get("password_mode")) {
	case "", user.PasswordChoose, user.PasswordNone, user.PasswordGenerate:
	default:
		Error(w, http.StatusBadRequest, "bad_request", badPasswordMode)
		return
	}
	parsed, ok := s.readImportFile(w, r)
	if !ok {
		return
	}
	opts, err := s.imports.Options(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	preview, err := s.imports.Preview(r.Context(), parsed)
	if err != nil {
		// Preview's error holds a SQLSTATE, nothing from the file.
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
		"header":    parsed.Header,
		"delimiter": string(parsed.Delimiter),
		"rows":      rows,
		"counts":    toImportCounts(preview.Counts),
		"password_modes": map[user.PasswordMode]importModeJSON{
			user.PasswordChoose:   {opts.Choose.Available, opts.Choose.Why},
			user.PasswordNone:     {opts.None.Available, opts.None.Why},
			user.PasswordGenerate: {opts.Generate.Available, opts.Generate.Why},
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

// handleImportConfirm creates the file's accounts, all in one transaction under
// the request's own context. A 500 means nothing was created.
func (s *Server) handleImportConfirm(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := user.PasswordMode(q.Get("password_mode"))
	if mode != user.PasswordChoose && mode != user.PasswordNone && mode != user.PasswordGenerate {
		Error(w, http.StatusBadRequest, "bad_request", badPasswordMode)
		return
	}
	// A generated password reaches the person only by mail.
	notify := mode == user.PasswordGenerate
	switch q.Get("notify") {
	case "":
	case "false":
		if notify {
			Error(w, http.StatusBadRequest, "bad_request", "password_mode generate emails each password, so notify cannot be false")
			return
		}
	case "true":
		notify = true
	default:
		Error(w, http.StatusBadRequest, "bad_request", "notify must be true or false")
		return
	}
	parsed, ok := s.readImportFile(w, r)
	if !ok {
		return
	}
	res, err := s.imports.Confirm(r.Context(), userimport.Input{
		ActorID: authmw.GetActor(r).UserID, // the session's
		Mode:    mode,
		Notify:  notify,
		File:    parsed,
	})
	switch {
	case errors.Is(err, userimport.ErrModeUnavailable):
		Error(w, http.StatusConflict, "password_mode_unavailable", err.Error())
		return
	case errors.Is(err, userimport.ErrEmailDisabled):
		Error(w, http.StatusConflict, "email_disabled", "email is off, so nobody can be notified")
		return
	case err != nil:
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
