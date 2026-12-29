package server

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// failedEmailEntityID is the audit entity id for the mail that was given up on,
// which is many rows and so has no id of its own.
var failedEmailEntityID = uuid.NewSHA1(uuid.NameSpaceOID, []byte("email:failed"))

// POST /api/v1/admin/email/resend-failed
//
// The ordinary send steps run again for each mail, so who may see the ticket is
// decided when it is sent, not when it was first queued.
func (s *Server) handleResendFailedEmail(w http.ResponseWriter, r *http.Request) {
	// With email off the dispatcher reports each send as done, and the worker
	// would delete the rows as sent. This must stay the same "is email on" that
	// the dispatcher reads: an off switch (#872) has to reach both.
	if !s.cfg.EmailEnabled() || s.emailHealth == nil {
		Error(w, http.StatusServiceUnavailable, "email_not_configured", "email is not configured: set SMTP_HOST and SMTP_FROM")
		return
	}
	// Detached: a caller who hangs up must not leave the mail requeued and the
	// entry unwritten.
	ctx := context.WithoutCancel(r.Context())
	n, err := s.emailHealth.RequeueFailedEmail(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if n > 0 && s.auditStore != nil {
		actor := authmw.GetActor(r)
		s.writeAudit(ctx, audit.Entry{
			ID: uuid.New(), ActorID: &actor.UserID, EntityType: "email", EntityID: failedEmailEntityID,
			Action: "failed_email_requeued", After: map[string]any{"count": n}, CreatedAt: time.Now(),
		})
	}
	JSON(w, http.StatusOK, map[string]any{"queued": n})
}
