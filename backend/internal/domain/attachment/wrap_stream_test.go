package attachment_test

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
	"github.com/yeka/zip"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

// unzipOne reads the single entry of a wrapped archive with the given password.
func unzipOne(t *testing.T, archive []byte, password string) (name string, content []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	require.NoError(t, err)
	require.Len(t, zr.File, 1)
	f := zr.File[0]
	if password != "" {
		require.True(t, f.IsEncrypted())
		f.SetPassword(password)
	}
	rc, err := f.Open()
	require.NoError(t, err)
	defer rc.Close()
	content, err = io.ReadAll(rc)
	require.NoError(t, err)
	return f.Name, content
}

// The archive is written as the file is read, never built from a slice of the
// whole file: what comes out is what Wrap makes, for the same input.
func TestWrapTo_MakesTheArchiveWrapMakes(t *testing.T) {
	sample := append([]byte("MZ\x90\x00"), bytes.Repeat([]byte{0x00, 0xde, 0xad, 0xbe, 0xef}, 20000)...)
	for _, password := range []string{"", attachment.QuarantinePassword} {
		want, err := attachment.Wrap(sample, "invoice.exe", password)
		require.NoError(t, err)

		var got bytes.Buffer
		require.NoError(t, attachment.WrapTo(&got, bytes.NewReader(sample), "invoice.exe", password))

		wantName, wantContent := unzipOne(t, want, password)
		gotName, gotContent := unzipOne(t, got.Bytes(), password)
		require.Equal(t, wantName, gotName)
		require.Equal(t, sample, gotContent)
		require.Equal(t, wantContent, gotContent)
	}
}

// A source that fails part-way is an error, not a short archive that looks whole.
func TestWrapTo_ASourceThatFailsIsAnError(t *testing.T) {
	boom := errors.New("disk went away")
	src := io.MultiReader(bytes.NewReader([]byte("first half")), iotest.ErrReader(boom))

	err := attachment.WrapTo(io.Discard, src, "a.exe", "")

	require.ErrorIs(t, err, boom)
}

// A destination that fails is an error too.
func TestWrapTo_ADestinationThatFailsIsAnError(t *testing.T) {
	boom := errors.New("no space left on device")
	err := attachment.WrapTo(failingWriter{boom}, bytes.NewReader(bytes.Repeat([]byte("x"), 1<<20)), "a.exe", "")
	require.ErrorIs(t, err, boom)
}

type failingWriter struct{ err error }

func (f failingWriter) Write([]byte) (int, error) { return 0, f.err }
