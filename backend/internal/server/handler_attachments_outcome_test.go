package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// unknownCommitOnce runs the transaction for real, then reports that its COMMIT
// outcome is unknown, once: the row may have been saved, and the caller cannot
// tell.
type unknownCommitOnce struct {
	ticket.Atomic
	armed *atomic.Bool
}

func (u unknownCommitOnce) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	if err := u.Atomic.InTx(ctx, fn); err != nil {
		return err
	}
	if u.armed.CompareAndSwap(true, false) {
		return fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, errors.New("connection reset"))
	}
	return nil
}

// An upload whose COMMIT outcome is unknown gets the same answer as every other
// write (outcome_unknown), and the file stays: the row may point at it.
func TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo(t *testing.T) {
	armed := &atomic.Bool{}
	h, cleanup := newHarnessWrapped(t, func(next ticket.Atomic) ticket.Atomic {
		return unknownCommitOnce{Atomic: next, armed: armed}
	})
	defer cleanup()

	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Upload", Description: "x", CategoryID: h.catID,
		ReporterUserID: &h.staffID,
	})
	require.NoError(t, err)

	armed.Store(true)
	res := uploadAsSession(t, verifiedSession(t, h, h.staffID, user.RoleStaff), tk.ID.String(), "shot.txt", []byte("log"))
	defer res.Body.Close()
	body := readAll(t, res)
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)

	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &out), "body: %s", body)
	require.Equal(t, "outcome_unknown", out.Error.Code)
	require.Equal(t, "the change may have been saved; check before trying again", out.Error.Message)
	require.NotContains(t, string(body), "connection reset", "the cause is not echoed")

	var files []string
	require.NoError(t, filepath.WalkDir(h.attachDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	}))
	require.Len(t, files, 1, "the file the row may point at is kept")
}
