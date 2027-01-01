package audit_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The outgoing-email keys an entry may carry are shown, and searchable under
// the spelling their writers use (#872). The host and the port are not among
// them: an entry names the kind of server, never where it is.
func TestRedact_SMTPKeysAreShown(t *testing.T) {
	before := map[string]any{"smtp_security": "auto", "enabled": true, "source": "settings"}
	after := map[string]any{"smtp_security": "starttls", "credential_replaced": true, "smtp_stage": "rcpt", "enabled": false}

	gotBefore, gotAfter := audit.Redact(before, after)

	require.Equal(t, "auto", gotBefore["smtp_security"])
	require.Equal(t, "settings", gotBefore["source"])
	require.Equal(t, "starttls", gotAfter["smtp_security"])
	require.Equal(t, true, gotAfter["credential_replaced"])
	require.Equal(t, "rcpt", gotAfter["smtp_stage"])
	require.Equal(t, false, gotAfter["enabled"])
}

// A host or a port that a writer might put in an entry is hidden, so a future
// change that records one is not shown by accident.
func TestRedact_SMTPHostAndPortAreNotShown(t *testing.T) {
	gotBefore, _ := audit.Redact(map[string]any{"smtp_host": "mail.example.test", "smtp_port": 587}, nil)
	require.NotContains(t, gotBefore, "smtp_host")
	require.NotContains(t, gotBefore, "smtp_port")
}
