package server

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// CheckAttachmentDir reports why dir cannot take a new attachment, or nil.
//
// It makes the directory and its tickets subdirectory if absent and writes then
// removes a scratch file in each, which is what an upload does, so a pass means
// an upload can store its file (#458). Used at startup for the log line and on every upload attempt and
// every security-warnings read, rather than cached: the probe costs one tiny
// file, and it means fixing the permissions recovers at once with no restart
// and no timer to get wrong.
func CheckAttachmentDir(dir string) error {
	return checkAttachmentDir(dir, diskSpace)
}

// spaceFunc is diskSpace's shape: the Server holds one so a test can fill the
// disk without filling it.
type spaceFunc func(dir string) (free, total uint64)

func checkAttachmentDir(dir string, space spaceFunc) error {
	// Refused outright: os.CreateTemp("") writes to the system temp directory
	// and would pass, while uploads go to a path relative to the working
	// directory.
	if dir == "" {
		return errors.New("ATTACHMENT_DIR is empty")
	}
	// Probe the root and ATTACHMENT_DIR/tickets, where an upload writes. The
	// root alone passed when tickets was unusable and then every upload failed.
	// The root stays in because a read-only root has always meant "refuse
	// uploads", whether or not tickets happens to be writable.
	for _, d := range []string{dir, filepath.Join(dir, attachSubdir)} {
		if err := probeWrite(d); err != nil {
			return err
		}
	}
	if spaceLow(space(dir)) {
		return errDiskLow
	}
	return nil
}

var errDiskLow = errors.New("less than 1 GiB is free on the attachment disk (a tenth of a disk smaller than 10 GiB)")

// spaceFloor is the free space uploads leave alone: the database is often on
// the same disk, and it stops when the disk is full.
const spaceFloor = 1 << 30

// spaceLow reports whether free is under the floor, or under a tenth of a
// volume too small for that floor. total is 0 when the space is not known, and
// that refuses nothing.
func spaceLow(free, total uint64) bool {
	return free < min(spaceFloor, total/10)
}

// diskHold counts the bytes that uploads in progress may still write, so uploads
// that arrive together cannot each be promised the same free space. A file being
// written is counted twice for a moment, which errs towards refusing.
type diskHold struct {
	mu   sync.Mutex
	held uint64
}

// take sets n bytes aside on dir's disk, or reports false when that would leave
// less than the floor. The caller releases what it took; release after a refusal
// does nothing.
func (h *diskHold) take(space spaceFunc, dir string, n int64) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	free, total := space(dir)
	want := h.held + uint64(n)
	if spaceLow(free-min(free, want), total) {
		return func() {}, false
	}
	h.held = want
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.held -= uint64(n)
	}, true
}

// probeWrite makes d if absent, then writes a byte into a scratch file there
// and removes it.
func probeWrite(d string) error {
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(d, ".write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	// A byte written and synced, not an empty file: a full disk or an exhausted
	// quota lets the file be created and refuses the data.
	_, werr := f.Write([]byte{0})
	if werr == nil {
		werr = f.Sync()
	}
	cerr := f.Close()
	rerr := os.Remove(name)
	return errors.Join(werr, cerr, rerr)
}

// attachmentStorageProblem is CheckAttachmentDir's failure as a short reason
// that is safe to show anyone: the operating system's words ("permission
// denied") without the path, which belongs to the server.
func (s *Server) attachmentStorageProblem() string {
	err := checkAttachmentDir(s.cfg.AttachmentDir, s.diskSpace)
	if err == nil {
		return ""
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
