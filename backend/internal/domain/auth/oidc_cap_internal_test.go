package auth

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// countingReader records how many bytes were pulled from it, so a test can
// see that the cap stops the read instead of draining the source.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func TestCappedBody_StopsOneByteOverTheLimit(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		wantErr bool
		wantLen int
	}{
		{name: "empty body", in: "", wantLen: 0},
		{name: "exactly the limit", in: strings.Repeat("a", 10), wantLen: 10},
		{name: "one byte over the limit", in: strings.Repeat("a", 11), wantErr: true},
		{name: "ten MiB", in: strings.Repeat("a", 10<<20), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := &countingReader{r: strings.NewReader(tc.in)}
			b := &cappedBody{ReadCloser: io.NopCloser(src), left: 10}

			got, err := io.ReadAll(b)
			if tc.wantErr {
				if !errors.Is(err, errOIDCResponseTooLarge) {
					t.Fatalf("err = %v, want errOIDCResponseTooLarge", err)
				}
				if src.n > 11 {
					t.Fatalf("read %d bytes from the source, want at most 11", src.n)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != tc.wantLen {
				t.Fatalf("got %d bytes, want %d", len(got), tc.wantLen)
			}
		})
	}
}
