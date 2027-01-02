package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// upload is a file that has arrived and is held on disk, in the ticket's own
// directory, ahead of being stored. It is the only form the bytes take between
// the request and the attachment: the hash is taken as they are written, and the
// type, the scan and the archive are all read from this file. Nothing holds the
// whole upload in memory.
type upload struct {
	f       *os.File
	path    string
	size    int64
	name    string // the uploaded name
	ext     string // its extension as claimed, lower case
	allowed map[string]bool
	sha     string // SHA-256 of the bytes as uploaded, hex
	crc     uint32 // CRC-32 of the bytes as uploaded
}

// reader reads the file from its start. Each call is a reader of its own, so the
// type check, the scan and the archive writer do not share a position.
func (u *upload) reader() io.Reader { return io.NewSectionReader(u.f, 0, u.size) }

// discard closes the file and removes it. It is safe to call after the file was
// moved to its final name (there is then nothing to remove) and more than once.
func (u *upload) discard() {
	_ = u.f.Close()
	_ = os.Remove(u.path)
}

// incomingPrefix names a file still being received or converted, so that it is
// not mistaken for a stored attachment, which is named by its id.
const incomingPrefix = ".incoming-"

// ticketDir is where a ticket's attachments are kept.
func (s *Server) ticketDir(ticketID uuid.UUID) string {
	return filepath.Join(s.cfg.AttachmentDir, attachSubdir, ticketID.String())
}

// newIncoming creates the file a received or converted upload is written to. It
// is in the ticket's directory, the directory the attachment is stored in, so
// that storing it is a rename and the bytes are not written twice. 0700 and 0600,
// as for the stored files (see saveUpload).
func newIncoming(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the storage directory: %w", err)
	}
	f, err := os.CreateTemp(dir, incomingPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("creating a file to receive the upload: %w", err)
	}
	return f, nil
}

// readRecorder remembers a failure of the reader it wraps, so a failure to read
// the request can be told from a failure to write the file.
type readRecorder struct {
	r   io.Reader
	err error
}

func (c *readRecorder) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		c.err = err
	}
	return n, err
}

// receiveUpload reads the request's file part into a file on disk and answers
// the request itself when it cannot. The name is checked before any of the file
// is read, so a refused type costs nothing
// (TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt).
//
// The body is read once, in order, as it arrives: the file part is the first
// part named "file" that has a filename; other parts are skipped.
func (s *Server) receiveUpload(w http.ResponseWriter, r *http.Request, ticketID uuid.UUID, maxBytes int64) (*upload, bool) {
	mr, err := r.MultipartReader()
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "could not parse upload")
		return nil, false
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			Error(w, http.StatusBadRequest, "bad_request", "field 'file' is required")
			return nil, false
		}
		if err != nil {
			uploadReadFailed(w, err, maxBytes)
			return nil, false
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		return s.spoolUpload(w, r, ticketID, maxBytes, part.FileName(), part)
	}
}

func (s *Server) spoolUpload(w http.ResponseWriter, r *http.Request, ticketID uuid.UUID, maxBytes int64, name string, body io.Reader) (*upload, bool) {
	ext, allowed, ok := s.checkUpload(w, r, name)
	if !ok {
		return nil, false
	}
	f, err := newIncoming(s.ticketDir(ticketID))
	if err != nil {
		Error(w, http.StatusInternalServerError, "storage_error", "could not create storage directory")
		return nil, false
	}
	fail := func() { _ = f.Close(); _ = os.Remove(f.Name()) }

	sum, crc := sha256.New(), crc32.NewIEEE()
	src := &readRecorder{r: io.LimitReader(body, maxBytes+1)}
	n, err := io.Copy(io.MultiWriter(f, sum, crc), src)
	if err != nil {
		fail()
		if src.err != nil {
			uploadReadFailed(w, src.err, maxBytes)
			return nil, false
		}
		Error(w, http.StatusInternalServerError, "storage_error", "could not write file")
		return nil, false
	}
	if n > maxBytes {
		fail()
		Error(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(maxBytes))
		return nil, false
	}
	return &upload{f: f, path: f.Name(), size: n, name: name, ext: ext, allowed: allowed,
		sha: hex.EncodeToString(sum.Sum(nil)), crc: crc.Sum32()}, true
}

// uploadReadFailed answers a request whose body could not be read. The body
// cap is the same 413, with the same code and message, as the size check on a
// file that arrived whole, so a client that handles one handles both.
func uploadReadFailed(w http.ResponseWriter, err error, maxBytes int64) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		Error(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(maxBytes))
		return
	}
	Error(w, http.StatusBadRequest, "bad_request", "could not parse upload")
}
