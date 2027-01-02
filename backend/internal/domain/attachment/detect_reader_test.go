package attachment_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

// readCounter counts what was read from it.
type readCounter struct {
	r io.Reader
	n int
}

func (c *readCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// A stored file is identified from a reader, and the answer is the one Detect
// gives for the same bytes in a slice, whatever the format and however big the
// file grows. Only a prefix is read, so an upload does not have to be in memory
// to be identified.
func TestDetectReader_AgreesWithDetectAndReadsOnlyAPrefix(t *testing.T) {
	cases := map[string][]byte{
		"png":  pngFixture(t),
		"jpeg": jpegFixture(t),
		"bmp":  bmpFixture(t),
		"pdf":  pdfFixture(),
		"docx": docxFixture(t),
		"xlsx": xlsxFixture(t),
		"html": htmlFixture(),
		"svg":  svgFixture(),
		"csv":  csvFixture(),
		"log":  logFixture(),
		"none": unrecognisableFixture(),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			// The same file, a few megabytes longer.
			big := append(bytes.Clone(data), bytes.Repeat([]byte("tail of the file "), 200000)...)
			wantExt, wantMime := attachment.Detect(big)

			src := &readCounter{r: bytes.NewReader(big)}
			ext, mime, err := attachment.DetectReader(src)

			require.NoError(t, err)
			require.Equal(t, wantExt, ext)
			require.Equal(t, wantMime, mime)
			require.Less(t, src.n, 1<<16, "the file was read past the prefix the detector needs")
		})
	}
}
