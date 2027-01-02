package server_test

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The disk floor is 1 GiB, or a tenth of a smaller disk; these stand for a
// large disk with that little to spare above it.
const (
	testFloor = uint64(1 << 30)
	testDisk  = 100 * testFloor
)

// storedFiles counts the files under dir.
func storedFiles(t *testing.T, dir string) (n int) {
	t.Helper()
	require.NoError(t, filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}))
	return n
}

func requireNothingStored(t *testing.T, h *harness, id string, res *http.Response) {
	t.Helper()
	requireUnavailable(t, res)
	require.Zero(t, storedFiles(t, h.attachDir))
	require.Empty(t, attachmentsOf(t, h, uuid.MustParse(id)))
}

// A disk under the floor refuses uploads and tells administrators why.
func TestAttachmentDisk_AlmostFullIsReported(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := ticketForUpload(t, h)
	h.srv.SetDiskSpaceForTest(func(string) (uint64, uint64) { return testFloor - 1, testDisk })

	w := attachmentStorageWarning(t, h)
	require.False(t, w.Writable)
	require.Contains(t, w.Problem, "1 GiB")
	requireNothingStored(t, h, id, uploadAttachment(t, h, id, "notes.txt", []byte("hello")))
}

// There is room above the floor, but not for the body that is announced: the
// file itself would fit, so only the check before the body is read refuses.
func TestAttachmentDisk_NoRoomForTheBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := ticketForUpload(t, h)
	h.srv.SetDiskSpaceForTest(func(string) (uint64, uint64) { return testFloor + 100, testDisk })

	requireNothingStored(t, h, id, uploadAttachment(t, h, id, "notes.txt", []byte("hello")))
}

// The disk fills while the body arrives: the check before the write refuses.
func TestAttachmentDisk_FilledBeforeTheWrite(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := ticketForUpload(t, h)
	reads := 0
	h.srv.SetDiskSpaceForTest(func(string) (uint64, uint64) {
		// The storage probe and the hold for the body see room.
		if reads++; reads <= 2 {
			return testDisk, testDisk
		}
		return testFloor, testDisk
	})

	requireNothingStored(t, h, id, uploadAttachment(t, h, id, "notes.txt", []byte("hello")))
}
