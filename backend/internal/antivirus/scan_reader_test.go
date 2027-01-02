package antivirus_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
)

// The file is scanned from a reader, so it need not be in memory: the verdicts
// are the same as for the same bytes in a slice.
func TestScanReader_ReadsTheSameVerdictsAsScan(t *testing.T) {
	ctx := context.Background()
	payload := strings.Repeat("some file contents ", 1000)

	for _, reply := range []struct {
		text    string
		verdict antivirus.Verdict
		virus   string
	}{
		{"stream: OK", antivirus.Clean, ""},
		{"stream: Eicar-Test-Signature FOUND", antivirus.Infected, "Eicar-Test-Signature"},
	} {
		sc := antivirus.New(fakeClamd(t, reply.text, false))

		got := sc.ScanReader(ctx, strings.NewReader(payload), int64(len(payload)))

		require.Equal(t, reply.verdict, got.Verdict, reply.text)
		require.Equal(t, reply.virus, got.Virus)
		require.Equal(t, sc.Scan(ctx, []byte(payload)), got)
	}
}

// A file that could not be read to its end was not scanned to its end. Clean is
// reachable only by a completed scan of the whole file.
func TestScanReader_AFileThatCannotBeReadIsNeverClean(t *testing.T) {
	sc := antivirus.New(fakeClamd(t, "stream: OK", false))
	boom := errors.New("input/output error")
	src := io.MultiReader(strings.NewReader(strings.Repeat("x", 10000)), iotest.ErrReader(boom))

	got := sc.ScanReader(context.Background(), src, 20000)

	require.Equal(t, antivirus.Unavailable, got.Verdict)
	require.ErrorIs(t, got.Reason, boom)
}

func TestScanReader_NoScannerConfiguredIsUnavailable(t *testing.T) {
	got := antivirus.New("").ScanReader(context.Background(), strings.NewReader("x"), 1)
	require.Equal(t, antivirus.Unavailable, got.Verdict)
	require.ErrorIs(t, got.Reason, antivirus.ErrNotConfigured)
}
