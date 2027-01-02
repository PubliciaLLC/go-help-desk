package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
	"github.com/publiciallc/go-help-desk/backend/internal/reputation"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"golang.org/x/image/bmp"
)

const (
	// transferAnchorBytes is the size the transfer deadline is measured in:
	// five minutes for every 25 MiB, never less than five minutes. See
	// transferTimeout.
	transferAnchorBytes = 25 << 20

	// maxFilenameBytes is the longest uploaded name that is stored. See the
	// check in handleUploadAttachment for why the ceiling exists at all.
	maxFilenameBytes = 255
	attachSubdir     = "tickets"
	jpegQuality      = 85
)

// transferTimeout is how long a body of n bytes may take to arrive or leave on the
// attachment routes: five minutes per 25 MiB, never less (about 700 kbit/s).
// Multiply by time.Second before dividing, so whole MiB come out exact; do not
// multiply n by five minutes first, which overflows time.Duration
// (TestTransferTimeout).
func transferTimeout(n int64) time.Duration {
	return max(5*time.Minute, time.Duration(n)*time.Second/transferAnchorBytes*300)
}

// allowedExt maps lowercase extensions to the MIME type we store.
var allowedExt = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".txt":  "text/plain",
	".log":  "text/plain",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".bmp":  "image/bmp",
}

// imageExt lists extensions that are treated as raster images and recompressed.
var imageExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".bmp": true,
}

// maxImagePixels caps a decoded raster (compressImage uses it): a small compressed
// file can decode to hundreds of MB, so the byte limit is no memory limit. It is
// independent of the upload limit (#673). 25 MP is above a 24 MP camera and a 5K
// display; 48 MP phones are refused, so the refusal must say what to do
// (TestCompressImage_RefusesADecompressionBomb).
const maxImagePixels = 25 << 20

// maxDecodedBytes is the decoded-memory budget; keep it as well as the pixel cap,
// which assumed four bytes a pixel (16-bit RGBA is eight) and still bounds
// per-pixel work. Code working on the image must stay inside this figure, so
// siteicon.MasterFrom shrinks a big source first (test: LargestAcceptedImage;
// TestDecodedSizeWithin_CountsBytesAndNotJustPixels).
const maxDecodedBytes = 100 << 20

// bytesPerPixel is how much heap one pixel of this colour model costs once
// decoded.
//
// Unknown models get the worst case rather than a guess. The point of this
// function is to be pessimistic where it is unsure: an underestimate is the
// bug it exists to fix.
func bytesPerPixel(m color.Model) int64 {
	switch m {
	case color.GrayModel, color.AlphaModel:
		return 1
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.YCbCrModel:
		// Three planes. 4:4:4 is the worst case and the only one worth
		// budgeting for; a subsampled JPEG costs less.
		return 3
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
		return 4
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	}
	if _, ok := m.(color.Palette); ok {
		return 1
	}
	return 8
}

// decodedSizeWithin reports whether the image fits in budget, reading only the
// header. This is the whole defence: it must happen before any full decode,
// because the allocation is the attack.
func decodedSizeWithin(data []byte, maxPixels, maxBytes int64) error {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("reading image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return fmt.Errorf("image reports a non-positive size (%dx%d)", cfg.Width, cfg.Height)
	}
	px := int64(cfg.Width) * int64(cfg.Height)
	if px > maxPixels {
		return fmt.Errorf("the image is %dx%d (%.1f megapixels) and the largest accepted is %.1f megapixels; upload a smaller copy",
			cfg.Width, cfg.Height, float64(px)/1e6, float64(maxPixels)/1e6)
	}

	// JPEG is asked directly: its decoder allocates far more than the colour model
	// says. A JPEG this cannot parse is REFUSED. Do not fall back to the colour model:
	// that let eight bytes of malformed tail buy an unchecked decode. Every real JPEG
	// parses, so fail closed.
	need := px * bytesPerPixel(cfg.ColorModel)
	switch format {
	case "jpeg":
		b, ok := jpegDecodeBytes(data)
		if !ok {
			return errors.New("this JPEG's header could not be read, so there is no way to tell " +
				"how much memory decoding it would take")
		}
		need = b
	case "png":
		// A grayscale PNG with a tRNS chunk decodes four times wider than
		// DecodeConfig's colour model says: it stops at IDAT and ignores
		// transparency, while the decoder builds NRGBA or NRGBA64. Only
		// grayscale moves; truecolor and paletted cost the same either way
		// (TestPNGBudget_GrayscaleWithTransparencyIsCostedProperly).
		if pngUsesTransparency(data) {
			switch cfg.ColorModel {
			case color.GrayModel:
				need = px * 4 // image.NRGBA
			case color.Gray16Model:
				need = px * 8 // image.NRGBA64
			}
		}
	}
	if need > maxBytes {
		return fmt.Errorf("image is %dx%d and would need %d MB to decode; the limit is %d MB",
			cfg.Width, cfg.Height, need>>20, maxBytes>>20)
	}
	return nil
}

// pngUsesTransparency reports a tRNS chunk before the pixel data. It answers TRUE
// for a chunk stream it cannot walk, to fail closed without refusing files that
// decode fine. Stopping at IDAT is safe, unlike in JPEG: image/png enforces chunk
// order, so a later tRNS is a decode error.
func pngUsesTransparency(data []byte) bool {
	const sig = 8 // \x89PNG\r\n\x1a\n
	if len(data) < sig {
		return true
	}
	for off := sig; ; {
		// length (4) + type (4) + data + crc (4)
		if off+8 > len(data) {
			return true
		}
		length := int64(binary.BigEndian.Uint32(data[off : off+4]))
		switch string(data[off+4 : off+8]) {
		case "tRNS":
			return true
		case "IDAT", "IEND":
			return false
		}
		// int64 throughout: a length near 2^32 overflows an int on a 32-bit
		// build, and the offset then walks backwards into a loop with no end.
		next := int64(off) + 8 + length + 4
		if length < 0 || next > int64(len(data)) {
			return true
		}
		off = int(next)
	}
}

// jpegDecodeBytes is what image/jpeg will allocate, from the file's header; false
// if it has no frame header this understands. The colour model is not enough:
// progressive JPEGs hold every coefficient and CMYK builds extra images, up to six
// times the ceiling. Keep the decoder's own arithmetic; a blanket surcharge would
// refuse ordinary 4:2:0 photos.
func jpegDecodeBytes(data []byte) (int64, bool) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0, false
	}

	// Collected in one pass, because the decoder reads them all before it
	// allocates anything and the order they arrive in is the file's choice.
	var (
		haveFrame   bool
		progressive bool
		width       int64
		height      int64
		comps       []sampling
		ids         []byte

		jfif                bool
		adobeTransform      byte
		adobeTransformValid bool
	)

	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			i++
			continue
		}
		marker := data[i+1]
		// Markers with no length: padding, the standalone ones and a stuffed zero. Go's
		// decoder skips FF 00 outside a scan; reading a length after it overran the buffer
		// and lost a parsed frame header. Agree with the decoder.
		if marker == 0x00 || marker == 0xFF || marker == 0x01 || marker == 0xD8 ||
			(marker >= 0xD0 && marker <= 0xD7) {
			i += 2
			continue
		}
		// End of image. The decoder stops here and so does this.
		if marker == 0xD9 {
			break
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 || i+2+segLen > len(data) {
			return 0, false
		}

		// Start of scan: skip the header and compressed data and keep going. Do NOT stop
		// here: Go's decoder reads markers to end-of-image, so an Adobe marker after the
		// scan still turns the file into RGB and changes what it costs. DecodeConfig stops
		// at the scan too, so the colour model would not catch it.
		if marker == 0xDA {
			i += 2 + segLen
			for i+1 < len(data) {
				if data[i] != 0xFF {
					i++
					continue
				}
				// Inside compressed data a 0xFF is either stuffed with a
				// following zero, a fill byte, or a restart marker. None of
				// those ends the scan.
				next := data[i+1]
				if next == 0x00 || next == 0xFF || (next >= 0xD0 && next <= 0xD7) {
					i += 2
					continue
				}
				break
			}
			continue
		}

		payload := data[i+4 : i+2+segLen]

		switch {
		case marker == 0xE0: // APP0
			jfif = len(payload) >= 5 && string(payload[:5]) == "JFIF\x00"

		case marker == 0xEE: // APP14
			if len(payload) >= 12 && string(payload[:5]) == "Adobe" {
				adobeTransformValid = true
				adobeTransform = payload[11]
			}

		case isJPEGFrameHeader(marker):
			if len(payload) < 6 {
				return 0, false
			}
			height = int64(payload[1])<<8 | int64(payload[2])
			width = int64(payload[3])<<8 | int64(payload[4])
			count := int(payload[5])
			if width <= 0 || height <= 0 || count <= 0 || count > 4 {
				return 0, false
			}
			if len(payload) < 6+3*count {
				return 0, false
			}
			for c := range count {
				b := payload[6+3*c:]
				h := int64(b[1] >> 4)
				v := int64(b[1] & 0x0f)
				if h < 1 || v < 1 || h > 4 || v > 4 {
					return 0, false
				}
				comps = append(comps, sampling{h, v})
				ids = append(ids, b[0])
			}
			progressive = marker == 0xC2 || marker == 0xC6 || marker == 0xCA || marker == 0xCE
			haveFrame = true
		}
		i += 2 + segLen
	}

	if !haveFrame {
		return 0, false
	}

	var hmax, vmax int64 = 1, 1
	for _, c := range comps {
		hmax = max(hmax, c.h)
		vmax = max(vmax, c.v)
	}

	// Blocks across and down, in units of the largest sampling factor.
	mxx := (width + 8*hmax - 1) / (8 * hmax)
	myy := (height + 8*vmax - 1) / (8 * vmax)

	var total int64
	for _, c := range comps {
		total += (mxx * 8 * c.h) * (myy * 8 * c.v)
		if progressive {
			total += mxx * myy * c.h * c.v * 256
		}
	}

	// A second full-resolution image whenever the decoder converts: CMYK (four
	// components), and three components marked as RGB (cjpeg -rgb, Adobe transform 0).
	// Use the decoder's own RGB test: assuming every three-component file converts
	// would refuse ordinary 24 MP photographs.
	if len(comps) == 4 || jpegIsRGB(jfif, adobeTransformValid, adobeTransform, ids) {
		total += width * height * 4
	}
	return total, true
}

// jpegIsRGB mirrors image/jpeg's own isRGB: a three-component file whose
// samples are red, green and blue rather than luma and chroma. The decoder
// allocates a whole extra image to convert one.
//
// JFIF settles it: that header means YCbCr, whatever else the file says.
// Otherwise an Adobe marker with a transform of zero means RGB, and failing
// that the component identifiers are read as letters — 'R', 'G', 'B'.
func jpegIsRGB(jfif, adobeValid bool, adobeTransform byte, ids []byte) bool {
	if len(ids) != 3 {
		return false
	}
	if jfif {
		return false
	}
	if adobeValid && adobeTransform == 0 {
		return true
	}
	return ids[0] == 'R' && ids[1] == 'G' && ids[2] == 'B'
}

// isJPEGFrameHeader reports whether a marker starts a frame header (SOF0
// through SOF15, less the two that are not frames: DHT at 0xC4 and DAC at
// 0xC8).
func isJPEGFrameHeader(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8
}

// imageWork bounds how many images are decoded at once: four slots of at most
// maxDecodedBytes, about 400 MB plus encoder allocations. A slot holder must
// stay inside that figure. Package-level on purpose, against the usual rule: it
// protects the process's memory, which two Servers share.
var imageWork = make(chan struct{}, 4)

// compressImage re-encodes a supported raster image, returning the bytes and the
// extension: a JPEG stays JPEG (quality 85), anything else becomes the smaller of
// JPEG and PNG (TestCompressImage_AJPEGStaysAJPEG).
func compressImage(data []byte, ext string) ([]byte, string, error) {
	// Before the decode, never after.
	if err := decodedSizeWithin(data, maxImagePixels, maxDecodedBytes); err != nil {
		return nil, "", err
	}

	imageWork <- struct{}{}
	defer func() { <-imageWork }()

	return recompress(data, ext)
}

// errReadingUpload marks a failure to read the upload's own file, as opposed to
// a file that is not an acceptable image.
var errReadingUpload = errors.New("reading the uploaded file")

// compressImageFrom is compressImage for an upload held on disk. The image is
// read into memory only once a slot of imageWork is held, so the images in
// memory at once are the four the slots bound and not every upload that is
// waiting for one. The size check is still before the decode.
func compressImageFrom(src io.Reader, ext string) ([]byte, string, error) {
	imageWork <- struct{}{}
	defer func() { <-imageWork }()

	data, err := io.ReadAll(src)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", errReadingUpload, err)
	}
	if err := decodedSizeWithin(data, maxImagePixels, maxDecodedBytes); err != nil {
		return nil, "", err
	}
	return recompress(data, ext)
}

// recompress decodes the image and encodes it again, to the smaller of the
// formats compressImage describes. The caller holds a slot of imageWork and has
// checked the decoded size.
func recompress(data []byte, ext string) ([]byte, string, error) {
	var img image.Image
	var format string
	var err error

	switch ext {
	case ".bmp":
		img, err = bmp.Decode(bytes.NewReader(data))
	default:
		img, format, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, "", fmt.Errorf("decoding image: %w", err)
	}
	// Neither encoder writes the orientation tag, so the pixels are turned.
	if o := jpegOrientation(data); o != 1 {
		img = orientedImage{Image: img, orientation: o}
	}

	// JPEG is a candidate only for an opaque image: it has no alpha channel and turns
	// see-through pixels black, under the name the person chose. A type that does not
	// answer Opaque is assumed transparent, the cheaper mistake
	// (TestUpload_ATransparentImageKeepsItsTransparency).
	opaque := false
	if o, ok := img.(interface{ Opaque() bool }); ok {
		opaque = o.Opaque()
	}

	var jpegBuf bytes.Buffer
	if opaque {
		if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return nil, "", fmt.Errorf("encoding JPEG: %w", err)
		}
		// A JPEG stays a JPEG, whatever the file is named.
		if format == "jpeg" {
			return jpegBuf.Bytes(), ".jpg", nil
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return nil, "", fmt.Errorf("encoding PNG: %w", err)
	}

	if opaque && jpegBuf.Len() <= pngBuf.Len() {
		return jpegBuf.Bytes(), ".jpg", nil
	}
	return pngBuf.Bytes(), ".png", nil
}

// POST /api/v1/tickets/{id}/attachments
// Accepts multipart/form-data with field name "file" (one file per request).
// Authenticated users only; a guest uploads through handleGuestUploadAttachment
// instead, which resolves its own ticket from a token rather than a path
// parameter.
func (s *Server) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	if a == nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "login required to upload attachments")
		return
	}

	ticketID := ticketIDFrom(r)

	// How the viewer reaches the ticket decides the rule (WP-20): as the
	// reporter, as staff in scope, or as a copy at its tier. The router has
	// already answered 404 for a ticket the viewer cannot reach at all.
	v := authmw.GetViewer(r)
	acc, err := s.tickets.Access(r.Context(), v, ticketFrom(r))
	if err != nil {
		handleError(w, err)
		return
	}
	// A copy's upload is governed by ticket_cc_attachments_enabled as its link is
	// (guestUploadsMayReach, S8, SF1). While it is off the copy gets the generic
	// 404 its link gets, before the lifecycle is read. The reporter and staff are
	// not copies and are not governed by it.
	if acc.Persona == capability.CC && !v.TicketCCAttachmentsEnabled {
		Error(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	reopenDays, err := s.adminSvc.ReopenWindowDays(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if err := s.tickets.CanUploadAttachment(r.Context(), ticketID, acc, reopenDays); err != nil {
		handleError(w, err)
		return
	}

	// The actor the file is written as is the persona's, as a reply's is
	// (doors.go AddReply): a copy is the requester's side with its row.
	actor, ok := ticket.ActorOf(s.tickets.CopyViewer(r.Context(), v, acc))
	if !ok {
		Error(w, http.StatusUnauthorized, "unauthorized", "login required to upload attachments")
		return
	}

	// Before the body is read, so a refused file costs nothing; every attempt
	// counts, stored or not.
	charged := a.Role == user.RoleUser
	if charged && acc.Persona == capability.CC {
		// The router reads every copy as a requester (ticket_access.go), so
		// only the account says whether this one is staff, who are not charged.
		u, err := s.users.GetByID(r.Context(), a.UserID)
		if err != nil {
			handleError(w, err)
			return
		}
		charged = u.Role == user.RoleUser
	}
	if charged && !allowOrRefuse(r.Context(), w, s.uploadLimiter, a.UserID.String()) {
		return
	}

	s.storeUploadedAttachment(w, r, ticketID, actor, s.attachmentMaxBytes(r.Context()), 0, reopenDays)
}

const (
	// uploadsPerHour is the most files one reporting account may upload in an
	// hour, over all its tickets.
	uploadsPerHour = 20

	// One uploader's files in progress, the ones that may wait (their bodies
	// unread), and for how long. Past that, 429.
	uploadsAtOnce  = 2
	uploadsWaiting = 10
	uploadWait     = 30 * time.Second
)

// attachmentsUnavailable is the answer when a file cannot be stored, whoever
// sends it. reason is safe to show: it names no path.
func attachmentsUnavailable(w http.ResponseWriter, r *http.Request, reason string) {
	slog.WarnContext(r.Context(), "attachment upload refused: storage is not usable", "reason", reason)
	Error(w, http.StatusServiceUnavailable, "attachments_unavailable",
		"attachments are temporarily unavailable: the server cannot store them ("+reason+"). Ask an administrator.")
}

// attachmentMaxBytes is the instance-wide per-file limit in bytes: the
// attachment_max_mb setting (#673), 25 MB when unset. A request reads it once,
// at its start, so it is judged by one limit even if an administrator saves a
// new one while the body arrives.
func (s *Server) attachmentMaxBytes(ctx context.Context) int64 {
	return int64(s.adminSvc.AttachmentMaxMB(ctx)) << 20
}

// tooLargeMessage names the limit that applied, which for a guest may be lower
// than the instance-wide one.
func tooLargeMessage(maxBytes int64) string {
	return fmt.Sprintf("file exceeds %d MB limit", maxBytes>>20)
}

// storeUploadedAttachment is everything past authorisation for both an
// authenticated and a guest upload. It extends the read deadline
// (transferTimeout), best effort. maxBytes is this caller's per-file limit;
// guestCap above zero is the guest per-ticket cap, enforced inside the insert's
// transaction (#445). actor is rechecked before the row is written: a close that
// wins is 404 for a guest, 409 for a reporter
// (TestUpload_AGuestUploadLosingTheRaceToTheCloseIsTheGenericNotFound,
// TestUpload_AReporterUploadLosingTheRaceToTheCloseIsConflict).
func (s *Server) storeUploadedAttachment(w http.ResponseWriter, r *http.Request, ticketID uuid.UUID, actor ticket.Actor, maxBytes int64, guestCap, reopenDays int) {
	// Before the body is read: a directory that cannot be written to would
	// otherwise be discovered after the file was parsed, scanned and hashed,
	// as a 500 (#458). Probed on every attempt, so a fixed directory works
	// on the next upload.
	if problem := s.attachmentStorageProblem(); problem != "" {
		attachmentsUnavailable(w, r, problem)
		return
	}

	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(transferTimeout(maxBytes))); err != nil {
		slog.DebugContext(r.Context(), "could not extend the upload read deadline", "error", err)
	}
	// The write deadline too: net/http starts it when the request headers are
	// read, so it runs while the body is still arriving. A body slower than
	// WriteTimeout was stored and then answered on a dead connection, and the
	// client's retry made a duplicate.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTimeout(maxBytes))); err != nil {
		slog.DebugContext(r.Context(), "could not extend the upload write deadline", "error", err)
	}

	// Before the body is read, so an upload that waits holds no file. It also
	// keeps one account to half of imageWork's slots.
	who := ticketID // a guest is its ticket
	if actor.UserID != nil {
		who = *actor.UserID
	}
	done, err := s.uploadTurns.take(r.Context(), who)
	if errors.Is(err, errNoTurn) {
		tooManyAttempts(w, uploadWait)
		return
	}
	if err != nil {
		return // the uploader hung up while waiting
	}
	defer done()

	// Room for the whole body while it arrives; for what is stored, below.
	size := maxBytes + 1<<20
	if r.ContentLength > 0 && r.ContentLength < size {
		size = r.ContentLength
	}
	release, ok := s.diskHold.take(s.diskSpace, s.cfg.AttachmentDir, size)
	if !ok {
		attachmentsUnavailable(w, r, errDiskLow.Error())
		return
	}
	defer func() { release() }()

	// Cap the body before it is read, so an oversized one is cut off and not
	// swallowed (TestUpload_AnOversizedBodyIsRefusedWithoutBeingSwallowed). The
	// extra megabyte is multipart framing, so a file of exactly maxBytes gets
	// through to the size check, which accepts it and refuses a larger one with
	// its own message.
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))

	// The file goes from the request to a file on disk as it arrives, and
	// everything after this works from that file: the hash is taken on the way
	// past, the type is read from its first bytes, the scanner and the archive
	// writer read it a chunk at a time. Nothing holds the whole upload, so what a
	// request costs in memory does not grow with the file, and an upload does not
	// have to wait for another to finish to have room.
	in, ok := s.receiveUpload(w, r, ticketID, maxBytes)
	if !ok {
		return
	}
	defer in.discard()

	origName, ext := in.name, in.ext

	// Detect and hash the upload as it arrived, before recompression or wrapping: it
	// identifies what the person sent, so a recompressed image's stored hash differs
	// and the UI has to say so (TestUpload_HashAndTypeAreOfTheBytesAsUploaded). Do not
	// go back to per-extension signature checks, whose default passed everything.
	detectedExt, detectedMime, err := attachment.DetectReader(in.reader())
	if err != nil {
		Error(w, http.StatusInternalServerError, "read_error", "failed to read upload")
		return
	}
	sha := in.sha

	// A content contradiction is recorded, never refused. Legitimate ones
	// exist — a .log holding a captured HTML response is an ordinary help desk
	// attachment — and since every download is an octet-stream blob with an
	// attachment disposition, a mismatch is not a risk to this server. It is a
	// deception risk for the person about to open the file, which is why they
	// are told instead of the upload being rejected.
	mismatch := attachment.IsMismatch(ext, detectedExt, detectedMime)

	// Judge a contradiction only for shipped extensions (see shippedExt): on an
	// operator-added one such as .htm it would be a false sentence about an
	// ordinary file. nil, not false, because "no contradiction" is a claim too;
	// detected_mime still records the content
	// (TestUpload_AnOperatorAddedTypeIsNotRefusedForMatchingItsName).
	var judged *bool
	if shippedExt(ext) {
		judged = &mismatch
	}

	// What the scanner made of it, and what the operator chose to do with
	// that. An empty name means the file was not identified as malicious —
	// either it was scanned and found clean, or the policy meant it was never
	// scanned at all. scanUpload has already written the response and
	// returned false for everything that is refused.
	virusName, ok := s.scanUpload(w, r, in.reader(), in.size, origName, ticketID)
	if !ok {
		return
	}

	// mime_type records what the file claims to be; it does not decide how it is served
	// (every download is an octet-stream attachment, #165). For operator-added types
	// the detector answers, else octet-stream, never blank. The wrap below overwrites
	// it; detected_mime keeps the arriving bytes' answer.
	mime, known := allowedExt[ext]
	if !known {
		mime = detectedMime
	}

	up, ok := s.convertUpload(w, r, in, mime, detectedExt, mismatch, virusName)
	if !ok {
		return
	}

	s.saveUpload(w, r, ticketID, actor, up, &release, attachmentFacts{detectedMime: detectedMime,
		sha: sha, judged: judged, virusName: virusName}, guestCap, reopenDays)
}

// checkUpload is the name check: whether a file of this name may be uploaded.
// It answers the request itself when not. ext is the claimed extension, allowed
// the accepted types as read for this upload.
func (s *Server) checkUpload(w http.ResponseWriter, r *http.Request, origName string) (ext string, allowed map[string]bool, ok bool) {
	// The filename must be storable in a Postgres TEXT column: valid UTF-8 and no NUL
	// (NUL is valid UTF-8, and filename*= can smuggle one in). Check before any work,
	// or it fails at the insert with a 500 (#169,
	// TestUpload_RefusesAFilenameThatIsNotText, TestUpload_RefusesANULInTheFilename).
	if !utf8.ValidString(origName) || strings.ContainsRune(origName, 0) {
		Error(w, http.StatusBadRequest, "invalid_filename",
			"filename must be valid UTF-8 and contain no NUL")
		return "", nil, false
	}

	// No character that makes the name display as something else: C0/C1 controls
	// (terminal escapes, CR LF) and bidi overrides, which make an executable look like
	// a document. The download header strips ASCII controls, but the ticket page, logs
	// and archive entry names cannot sanitise (TestDeceptiveRune).
	if i := strings.IndexFunc(origName, deceptiveRune); i >= 0 {
		Error(w, http.StatusBadRequest, "invalid_filename",
			"filename contains a control or text-direction character")
		return "", nil, false
	}

	// Bound the length: a ZIP entry name is a 16-bit field and the writer silently
	// truncates past it, producing an unreadable archive. 255 bytes is what most
	// filesystems accept (TestUpload_RefusesAFilenameNoArchiveCouldHold).
	if len(origName) > maxFilenameBytes {
		Error(w, http.StatusBadRequest, "invalid_filename",
			fmt.Sprintf("filename must be %d bytes or fewer", maxFilenameBytes))
		return "", nil, false
	}

	// The accepted types are the operator's setting, read per upload. Checked on the
	// claimed extension before the body is read or scanned, so a refused type is
	// refused as a type and costs nothing
	// (TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt).
	ext = strings.ToLower(filepath.Ext(origName))
	allowed = s.adminSvc.AllowedTypes(r.Context())
	if !allowed[ext] {
		what := ext + " files"
		if ext == "" {
			what = "files with no extension"
		}
		Error(w, http.StatusUnsupportedMediaType, "unsupported_type",
			"this instance does not accept "+what)
		return "", nil, false
	}
	return ext, allowed, true
}

// storedUpload is an upload in the form it is stored: a file in the ticket's
// directory, ready to take its final name. Whoever holds one removes the file
// unless it was moved (saveUpload does).
type storedUpload struct {
	path      string
	size      int64
	name      string // the uploaded name, unless the file was wrapped
	ext, mime string
}

// wrapUpload writes the upload, wrapped in an archive, to a file of its own and
// answers the request itself when it cannot. The archive is written as the file
// is read.
func wrapUpload(w http.ResponseWriter, in *upload, password string) (path string, size int64, ok bool) {
	f, err := newIncoming(filepath.Dir(in.path))
	if err != nil {
		Error(w, http.StatusInternalServerError, "storage_error", "could not wrap the file")
		return "", 0, false
	}
	err = attachment.WrapTo(f, in.reader(), in.name, password)
	if err == nil {
		size, err = f.Seek(0, io.SeekEnd)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		Error(w, http.StatusInternalServerError, "storage_error", "could not wrap the file")
		return "", 0, false
	}
	return f.Name(), size, true
}

// convertUpload rewrites an upload where the rules say so: it wraps or
// recompresses. It answers the request itself when the file is refused. What it
// returns is a file of its own when the bytes changed, and the received file when
// they did not; the received file is gone by the time a rewrite is returned.
func (s *Server) convertUpload(w http.ResponseWriter, r *http.Request, in *upload,
	mime, detectedExt string, mismatch bool, virusName string) (storedUpload, bool) {
	up := storedUpload{path: in.path, size: in.size, name: in.name, ext: in.ext, mime: mime}
	origName, ext, allowed := in.name, in.ext, in.allowed
	// The two things that can rewrite an upload before it is stored, and they
	// are alternatives: a wrapped file is an archive, so recompressing it
	// would mean asking the JPEG encoder to read a ZIP.
	switch {
	case virusName != "":
		// Quarantine: the operator chose to keep an identified file, so wrap it. The
		// password is published and protects nothing; it stops double-clicking and an
		// on-access scanner eating the sample. Wrap on the way in, or live malware sits in
		// the attachment directory
		// (TestUpload_QuarantineStoresTheSampleWrappedAndSaysWhatItIs).
		path, size, ok := wrapUpload(w, in, attachment.QuarantinePassword)
		if !ok {
			return storedUpload{}, false
		}
		// The uploaded name plus .zip, so nothing downstream double-clicks a
		// .exe. Appended after the allowlist has already had its say on the
		// uploaded name, and after the hash and the detected type were taken
		// from the uploaded bytes: .zip describes our wrapper, not the sample,
		// and it does not need to be an accepted type for this to work.
		up = storedUpload{path: path, size: size, name: origName + ".zip", ext: ".zip", mime: "application/zip"}
		in.discard()

	case mismatch && shippedExt(ext) && !attachment.IsTextExtension(ext) && !allowed[detectedExt]:
		// Content contradicts a binary name and is not an accepted type: refused by default,
		// wrapped if the operator chose (DESIGN.md, "Accepted there means the detector's
		// spelling"). A claimed text extension never reaches here. Do not refuse one: its
		// name already decides how it opens (TestUpload_AClaimedTextExtensionIsNeverRefusedOrWrapped).
		// Infected files are decided above, never by this setting
		// (TestUpload_AnInfectedMismatchIsQuarantinedWhateverTheMismatchSettingSays).
		if s.adminSvc.MismatchHandling(r.Context()) != admin.MismatchHandlingWrap {
			// The same 415 as before this feature existed, verbatim, so an
			// operator who was relying on that response still gets it.
			//
			// detected_mime, sha256 and content_mismatch were computed above
			// regardless — they are facts about what arrived rather than
			// enforcement — and are simply not written, because nothing is
			// stored.
			Error(w, http.StatusUnsupportedMediaType, "invalid_file",
				"file content does not match the expected type")
			return storedUpload{}, false
		}

		// Wrapped, not refused, because the operator asked: a suspicious file is what the
		// ticket is about, and the archive name is a warning that survives forwarding. No
		// password, unlike an infected file: this one is not known bad, and blinding the
		// recipient's antivirus over a wrong extension is the wrong trade.
		path, size, ok := wrapUpload(w, in, "")
		if !ok {
			return storedUpload{}, false
		}
		// Named after the CRC32 of the file inside it — the checksum the
		// archive already carries for its one entry, so the name refers to a
		// value a recipient can verify and costs nothing to produce.
		up = storedUpload{path: path, size: size, name: fmt.Sprintf("suspicious-%08x.zip", in.crc),
			ext: ".zip", mime: "application/zip"}
		in.discard()

	case imageExt[ext]:
		// Image recompression (compressImageFrom says to which format). The image is
		// read into memory only while it is recompressed, and only inside one of the
		// four slots that bound that work: it is decoded, so it has to be.
		compressed, newExt, err := compressImageFrom(in.reader(), ext)
		if errors.Is(err, errReadingUpload) {
			Error(w, http.StatusInternalServerError, "read_error", "failed to read upload")
			return storedUpload{}, false
		}
		if err != nil {
			Error(w, http.StatusUnprocessableEntity, "invalid_image",
				"could not decode image: "+err.Error())
			return storedUpload{}, false
		}
		out, err := newIncoming(filepath.Dir(in.path))
		if err == nil {
			_, err = out.Write(compressed)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				_ = os.Remove(out.Name())
			}
		}
		if err != nil {
			Error(w, http.StatusInternalServerError, "storage_error", "could not write file")
			return storedUpload{}, false
		}
		mime = "image/png"
		if newExt == ".jpg" {
			mime = "image/jpeg"
		}
		up = storedUpload{path: out.Name(), size: int64(len(compressed)), name: in.name, ext: newExt, mime: mime}
		in.discard()
	}
	return up, true
}

// attachmentFacts is what was learnt about the bytes as uploaded.
type attachmentFacts struct {
	detectedMime, sha string
	judged            *bool
	virusName         string
}

// saveUpload is the storage step: it writes the file, records the row and
// answers the request. release is the caller's disk hold, which is swapped here
// for one the size of what is written.
func (s *Server) saveUpload(w http.ResponseWriter, r *http.Request, ticketID uuid.UUID, actor ticket.Actor,
	up storedUpload, release *func(), facts attachmentFacts, guestCap, reopenDays int) {
	// The file is named by an id and the extension: <uuid><ext>. It is already in
	// the ticket's directory, so storing it is a rename.
	//
	// 0700 and 0600, not 0755 and 0644. Nothing but this process ever reads
	// these files — they are served through a handler that checks who is
	// asking — and on a host where the help desk shares a machine with other
	// accounts, world-readable meant every local user could read every
	// customer's attachments, quarantined malware included. Inside the Docker
	// image this changes nothing; outside it, it is the difference.
	stored := false
	defer func() {
		if !stored {
			_ = os.Remove(up.path)
		}
	}()
	storageID := uuid.New()
	subdir := filepath.Dir(up.path)
	// Asked again for the bytes to be stored: the disk may have filled since, and
	// a wrapped or re-encoded file is not the size that arrived.
	(*release)()
	var ok bool
	if *release, ok = s.diskHold.take(s.diskSpace, s.cfg.AttachmentDir, up.size); !ok {
		attachmentsUnavailable(w, r, errDiskLow.Error())
		return
	}
	diskPath := filepath.Join(subdir, storageID.String()+up.ext)
	if err := os.Rename(up.path, diskPath); err != nil {
		// A file that is not where it should be leaves nothing in the
		// directory under its own name; the received file is removed above.
		Error(w, http.StatusInternalServerError, "storage_error", "could not write file")
		return
	}
	stored = true

	att := ticket.Attachment{
		ID:          storageID,
		TicketID:    ticketID,
		Filename:    up.name,
		MimeType:    up.mime,
		SizeBytes:   up.size,
		StoragePath: diskPath,
		CreatedAt:   time.Now(),

		// Of the bytes as uploaded, both of them.
		DetectedMime:    &facts.detectedMime,
		SHA256:          &facts.sha,
		ContentMismatch: facts.judged,
		// A guest is a requester with no account (#445).
		UploadedByGuest: actor.Role == user.RoleUser && actor.UserID == nil,
	}
	// NULL on everything else, and there it is a fact rather than an absence:
	// it means this file was not identified as malicious.
	if facts.virusName != "" {
		att.VirusName = &facts.virusName
	}
	var createErr error
	if guestCap > 0 {
		createErr = s.tickets.CreateGuestAttachment(r.Context(), att, actor, guestCap, reopenDays)
	} else {
		createErr = s.tickets.CreateAttachment(r.Context(), att, actor, reopenDays)
	}
	if err := createErr; err != nil {
		// An unknown COMMIT outcome may have saved the row, which points at this
		// file: keep the file and answer as every other write does (handleError).
		if errors.Is(err, ticket.ErrCommitUnknown) {
			handleError(w, err)
			return
		}
		_ = os.Remove(diskPath)
		if errors.Is(err, ticket.ErrGuestAttachmentLimit) {
			Error(w, http.StatusConflict, "guest_attachment_limit", guestLimitMessage(guestCap))
			return
		}
		if errors.Is(err, ticket.ErrClosed) || errors.Is(err, ticket.ErrReopenWindowClosed) {
			// The ticket closed, or passed its reopen window, while the file was
			// being read and scanned: the locked insert refuses what the check
			// before the read let through.
			if actor.UserID == nil {
				guestWriteError(w, err)
			} else {
				handleError(w, err)
			}
			return
		}
		Error(w, http.StatusInternalServerError, "db_error", "could not record attachment")
		return
	}

	s.addReputationURL(r.Context(), &att)
	// The viewer is the request's: the signed-in caller's, or the guest router's
	// Guest viewer. The 201 is the list's row, not the domain row.
	JSON(w, http.StatusCreated, ticket.AttachmentFor(authmw.GetViewer(r), att))
}

// GET /api/v1/tickets/{id}/attachments
//
// requireTicketAccess has already decided that the caller may see the ticket (a
// requester only their own). What is left is which keys of each file they are
// sent: ticket.AttachmentsFor, the one answer REST and MCP share.
func (s *Server) handleListAttachments(w http.ResponseWriter, r *http.Request) {
	v := authmw.GetViewer(r)
	ticketID := ticketIDFrom(r)
	if err := capability.Require(v, capability.TicketAttachmentsRead); err != nil {
		handleError(w, err)
		return
	}

	atts, err := s.tickets.ListAttachments(r.Context(), ticketID)
	if err != nil {
		handleError(w, err)
		return
	}
	// The verdict is a staff triage tool and it costs an operator's quota, so
	// a customer refreshing their own ticket does not spend one. The link
	// beside it is free and everybody gets that.
	for i := range atts {
		s.addReputationURL(r.Context(), &atts[i])
		if v.IsStaff() {
			// r.Context(), so a reader who closes the tab takes the lookup
			// with them. Nothing here can fail the response: see
			// addReputation.
			s.addReputation(r.Context(), &atts[i])
		}
	}
	JSON(w, http.StatusOK, ticket.AttachmentsFor(v, atts))
}

// POST /api/v1/tickets/{id}/attachments/{attachId}/reputation
//
// Re-checks one verdict because a person asked, even with automatic re-checking
// off. Staff only at the route, so a reporter cannot spend the operator's allowance
// (TestRecheckReputation_ACustomerCannotSpendTheAllowance). The floor, final
// verdicts and budget belong to reputation.Service.
func (s *Server) handleRecheckAttachmentReputation(w http.ResponseWriter, r *http.Request) {
	ticketID := ticketIDFrom(r)
	attID, err := uuid.Parse(chi.URLParam(r, "attachId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_id", "invalid attachment id")
		return
	}

	// AttachmentOn: an attachment on another ticket is the answer for one that
	// does not exist, word for word.
	att, err := s.tickets.AttachmentOn(r.Context(), ticketID, attID)
	if err != nil {
		handleError(w, err)
		return
	}

	// No hash is the same answer as no verdict: there is nothing to look up
	// and nothing to re-check. Attachments that predate the inspection are the
	// case, and they render with no reputation row at all.
	if att.SHA256 == nil || *att.SHA256 == "" {
		noVerdictToRecheck(w)
		return
	}

	svcs := s.reputationServices(r.Context())

	// ?provider=virustotal re-checks one service rather than all of them.
	//
	// Optional, and its absence means "every enabled provider", which is what
	// the single-provider control did before there was more than one. The UI
	// gives each provider its own Check again control, because each verdict
	// has its own expiry clock, so it names the one the reader clicked.
	if want := r.URL.Query().Get("provider"); want != "" {
		svcs = onlyProvider(svcs, want)
		if len(svcs) == 0 {
			// Misspelled, or switched off since the page was rendered. Both
			// mean the same thing to the caller — there is no such lookup on
			// this instance — and splitting them would make a client learn a
			// second code to handle identically.
			Error(w, http.StatusBadRequest, "invalid_provider",
				"that reputation provider is not enabled on this instance")
			return
		}
	}

	if len(svcs) == 0 {
		// No cache wired, or no provider enabled: the feature is off, and a
		// control that cannot work should say so rather than report a refusal
		// that sounds temporary.
		reputationUnavailable(w, "the reputation lookup is not configured on this instance")
		return
	}

	// Every selected provider is asked, and the refusals are collected rather
	// than returned from the first one. An exhausted VirusTotal allowance must
	// not stop CIRCL being re-checked, for the same reason it does not stop
	// CIRCL being looked up: the budgets are per provider because the
	// allowances are.
	var (
		refreshed bool
		final     int // refused because the verdict cannot change
		notCached int // refused because nothing has been looked up yet
		tooSoon   time.Time
		lastState reputation.State
	)
	for _, svc := range svcs {
		rep, err := svc.Refresh(r.Context(), *att.SHA256)
		switch {
		case err == nil:
			refreshed = true

		case errors.Is(err, reputation.ErrNotCached):
			notCached++

		case errors.Is(err, reputation.ErrDetectionIsFinal):
			final++
			lastState = rep.State

		case errors.Is(err, reputation.ErrTooSoon):
			// The earliest clearing time across the refused providers, so the
			// Retry-After a reader waits out is one that actually clears
			// something.
			next := rep.FetchedAt.Add(reputation.ManualRefreshFloor)
			if tooSoon.IsZero() || next.Before(tooSoon) {
				tooSoon = next
			}

		default:
			// The reason goes to the operator's log, not the caller, and carries
			// no API key. WARN is for what the operator must fix; our own
			// refusals (allowance spent, out of time budget) are the system
			// working as configured.
			level := slog.LevelWarn
			if errors.Is(err, reputation.ErrRateLimited) ||
				errors.Is(err, reputation.ErrQuotaExceeded) ||
				errors.Is(err, reputation.ErrDeadlinePassed) {
				level = slog.LevelDebug
			}
			slog.Log(r.Context(), level, "attachment reputation re-check did not complete",
				"error", err, "provider", svc.Provider())
		}
	}

	// The refusal reported is the one that is true of EVERY provider asked,
	// which is why these are counted rather than returned from the first
	// failure. Telling a reader "already identified as malicious" because one
	// of four said so, while the other three were merely checked yesterday,
	// would be false about three of them.
	switch {
	case refreshed:
		// At least one answer changed hands, so the page is rebuilt below.

	case final == len(svcs):
		// Two opposite verdicts are final, so each needs its own sentence: never call a
		// file NSRL knows "malicious". The code stays the same, since a client treats them
		// alike (TestRecheckReputation_ADetectionsRefusalStillSaysMalicious,
		// TestRecheckReputation_AKnownVerdictIsNotReChecked).
		msg := "this file is already identified as malicious; engines do not un-flag a file, " +
			"so re-checking it would tell nobody anything"
		if lastState == reputation.Known {
			msg = "this file is already known: a named feed has this exact hash in its " +
				"catalogue, and a catalogue entry does not decay, so re-checking it " +
				"would tell nobody anything"
		}
		Error(w, http.StatusConflict, "detection_is_final", msg)
		return

	case notCached == len(svcs):
		noVerdictToRecheck(w)
		return

	case !tooSoon.IsZero():
		// The floor is a week per hash per provider. A refusal that does not
		// say when it clears is not actionable, so both the header and the
		// message carry it.
		if wait := time.Until(tooSoon); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		}
		Error(w, http.StatusTooManyRequests, "checked_recently",
			"this file was checked less than seven days ago; it can be checked again on "+
				tooSoon.UTC().Format("2 January 2006"))
		return

	default:
		// A re-check that did not happen, and the reader asked for it, so it
		// gets a refusal rather than a page that silently shows the old
		// answer.
		reputationUnavailable(w, "the reputation service could not be asked right now; please try again shortly")
		return
	}

	// Rebuilt through the ordinary render path so the re-checked provider and
	// its siblings are described by exactly the same code. Refresh has already
	// stored the fresh verdict, so this reads it back from the cache rather
	// than spending a second lookup on it. Shaped by AttachmentFor, as the
	// upload's 201 and the list are, so the row the page swaps in carries the
	// same keys.
	s.addReputationURL(r.Context(), &att)
	s.addReputation(r.Context(), &att)
	JSON(w, http.StatusOK, ticket.AttachmentFor(authmw.GetViewer(r), att))
}

// onlyProvider narrows a set of lookup services to the one named, or to none
// when that provider is not among them.
func onlyProvider(svcs []*reputation.Service, name string) []*reputation.Service {
	for _, svc := range svcs {
		if svc.Provider() == name {
			return []*reputation.Service{svc}
		}
	}
	return nil
}

// noVerdictToRecheck is the refusal for a file nobody has looked up.
//
// Deliberately not a lookup: the ordinary lazy one covers a file with no
// verdict, and a re-check that quietly became a first lookup would be a second
// way to spend the allowance with none of the rules on it.
func noVerdictToRecheck(w http.ResponseWriter) {
	Error(w, http.StatusConflict, "no_verdict",
		"nothing has been looked up for this file yet, so there is nothing to re-check")
}

func reputationUnavailable(w http.ResponseWriter, message string) {
	w.Header().Set("Retry-After", "60")
	Error(w, http.StatusServiceUnavailable, "reputation_unavailable", message)
}

// GET /api/v1/tickets/{id}/attachments/{attachId}
// Streams the file with the original filename in Content-Disposition.
func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	ticketID := ticketIDFrom(r)
	attID, err := uuid.Parse(chi.URLParam(r, "attachId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_id", "invalid attachment id")
		return
	}

	// Whether the caller may see the ticket is requireTicketAccess's answer (a
	// requester only their own); this is whether they may read its files, and
	// which file. An attachment on another ticket is the answer for one that
	// does not exist, word for word (AttachmentOn).
	if err := capability.Require(authmw.GetViewer(r), capability.TicketAttachmentsRead); err != nil {
		handleError(w, err)
		return
	}
	att, err := s.tickets.AttachmentOn(r.Context(), ticketID, attID)
	if err != nil {
		handleError(w, err)
		return
	}

	// Refuse a request that wants to render this: browsers ignore the download
	// headers for <img src> and CSS url(). Ask the browser: it fills
	// Sec-Fetch-Dest and page script cannot forge it. A test scanning our source
	// for <img> is not enough; review walked past it five ways. Allow only an
	// empty Sec-Fetch-Dest (fetch, <a download>), "document", or none (curl and
	// older browsers, a known gap). Keep it an allow list, so a destination
	// invented later is refused. It cannot stop script that fetches the bytes
	// and renders them (TestAttachmentDownload_RefusesToBeRendered; DESIGN.md,
	// #165).
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "empty" {
		Error(w, http.StatusForbidden, "not_downloadable",
			"attachments can only be downloaded, not rendered in the page")
		return
	}

	f, err := os.Open(att.StoragePath)
	if err != nil {
		// A row whose file is gone is lost data, and the log is the operator's only
		// sign of it. Any other failure to open is a fault.
		if errors.Is(err, fs.ErrNotExist) {
			slog.ErrorContext(r.Context(), "attachment row has no file", "attachment_id", att.ID)
			Error(w, http.StatusNotFound, "not_found", "file not found on disk")
			return
		}
		handleError(w, fmt.Errorf("opening attachment %s: %w", att.ID, err))
		return
	}
	defer f.Close()

	// Always serve an unknown blob. Do not send att.MimeType: a browser opens a PDF in a
	// viewer that runs JavaScript, and a list of dangerous types will not stay correct.
	// The stored mime_type is only what the file claims to be, for the list
	// (TestAttachmentDownload_IsAlwaysADownloadNeverARender).
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", contentDisposition(att.Filename))
	// Vary, or the check above is decoration: the browser caches by URL, so after an
	// allowed download an <img> on the same URL would be answered from the cache
	// without asking the server (TestAttachmentDownload_RefusesToBeRendered).
	w.Header().Set("Vary", "Sec-Fetch-Dest")
	// private, no-cache: a browser may keep the file but must ask before using
	// it, so a person whose access was removed is not served it from cache for
	// an hour (REST-AUTHZ F13). Overrides the no-store default every /api/
	// response carries (securityHeaders).
	w.Header().Set("Cache-Control", "private, no-cache")

	// The same reasoning as the upload, pointing the other way: a large file
	// leaving over a slow link outlasts the server-wide 30s write deadline
	// and the download is cut off part-written. The deadline is sized to this
	// file, not to the current limit, so a 100 MB file stored before the limit
	// was lowered still has time to leave. See transferTimeout.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTimeout(att.SizeBytes))); err != nil {
		slog.DebugContext(r.Context(), "could not extend the download write deadline", "error", err)
	}

	// ServeContent handles ranges and conditionals, and keeps the Content-Type set
	// above instead of sniffing. A multi-range request gets multipart/byteranges, whose
	// parts still carry the blob type; no browser renders that.
	http.ServeContent(w, r, att.Filename, att.CreatedAt, f)
}

// contentDisposition names the download in both RFC 6266 forms: ASCII filename= for
// old clients and filename*= UTF-8 for current ones. Do not use %q: it is Go
// quoting, not HTTP quoting (TestContentDisposition,
// TestAttachmentDownload_KeepsANonASCIIFilename).
func contentDisposition(filename string) string {
	// Strip anything that cannot appear in a header value, and any path
	// separator: the name comes from an upload, and it decides what a browser
	// writes to disk.
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, filename)
	if clean == "" {
		clean = "attachment"
	}

	// Cap the name: it goes into a header twice and a very long one exceeds what
	// browsers and proxies accept, failing every download. Truncate on a rune boundary
	// and keep the extension (TestContentDisposition).
	const maxName = 200
	if len(clean) > maxName {
		ext := filepath.Ext(clean)
		if len(ext) > 32 {
			ext = ""
		}
		head := clean[:maxName-len(ext)]
		for len(head) > 0 && !utf8.ValidString(head) {
			head = head[:len(head)-1]
		}
		clean = head + ext
	}

	// The ASCII fallback. Anything outside ASCII becomes an underscore so the
	// plain form stays a legal quoted-string, while filename*= below carries
	// the real thing.
	ascii := strings.Map(func(r rune) rune {
		if r > 0x7e {
			return '_'
		}
		return r
	}, clean)
	// Escape what a quoted-string cannot hold bare. The backslash rule cannot
	// fire today because the map above removes backslashes, but it is here so
	// that stays a choice about path separators rather than the only thing
	// keeping this header well-formed.
	ascii = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(ascii)

	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		ascii, rfc5987(clean))
}

// rfc5987 percent-encodes for filename*=. Do not use url.PathEscape: it passes ":",
// "=" and "@", which RFC 5987 forbids and mime.ParseMediaType then rejects (a saved
// "user@example.com.eml"). Encoded byte by byte, so multi-byte characters become
// percent-encoded UTF-8 (TestContentDisposition).
func rfc5987(s string) string {
	// RFC 5987 attr-char: letters, digits and these. Note "%", "*" and "\'"
	// are excluded on purpose — they are the encoding's own syntax.
	const attrChar = "!#$&+-.^_`|~"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte(attrChar, c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// scanUpload applies the scan policy; false means it has answered. The name is
// non-empty only for a scanner verdict, so scanning off quarantines nothing. Keep
// "could not scan" distinct from clean: by default an unscannable file is refused
// with 503 and Retry-After, as while clamav is still loading signatures
// (TestUpload_IsRefusedWhenItCannotBeScanned, TestUpload_RefusedWhenAConfiguredScannerIsDead).
func (s *Server) scanUpload(w http.ResponseWriter, r *http.Request, src io.Reader, size int64, filename string, ticketID uuid.UUID) (string, bool) {
	ctx := r.Context()
	sc, err := s.scanner(ctx)
	if err != nil {
		// Nothing is stored yet. With no address the policy is off, so a read
		// that fails must refuse the upload, not store it unscanned.
		handleError(w, err)
		return "", false
	}
	policy, err := s.adminSvc.ReadAttachmentScanPolicy(ctx, sc.Configured())
	if err != nil {
		handleError(w, err)
		return "", false
	}
	if policy == antivirus.PolicyOff {
		return "", true
	}

	res := sc.ScanReader(ctx, src, size)
	switch res.Verdict {
	case antivirus.Infected:
		if s.adminSvc.InfectedHandling(ctx) == admin.InfectedHandlingQuarantine {
			// The operator asked for the sample. An IT security team triaging
			// the suspicious .exe a user reported needs to attach precisely
			// the file the ticket is about, and refusing it is refusing the
			// case.
			slog.WarnContext(ctx, "quarantining an infected upload",
				"virus", res.Virus, "filename", filename, "ticket", ticketID)
			return res.Virus, true
		}
		slog.WarnContext(ctx, "infected upload refused",
			"virus", res.Virus, "filename", filename, "ticket", ticketID)
		Error(w, http.StatusUnprocessableEntity, "infected",
			fmt.Sprintf("file rejected: %s", res.Virus))
		return "", false

	case antivirus.Unavailable:
		if policy == antivirus.PolicyPermissive {
			// The old behaviour, now reachable only by choosing it.
			slog.WarnContext(ctx, "accepting an unscanned upload: scan policy is permissive",
				"filename", filename, "ticket", ticketID, "reason", res.Reason)
			return "", true
		}
		slog.ErrorContext(ctx, "refusing an upload that could not be scanned",
			"filename", filename, "ticket", ticketID, "reason", res.Reason)
		// Deliberately says nothing about why the scanner is unreachable: the
		// reason names internal infrastructure, and the caller can do nothing
		// with it either way.
		w.Header().Set("Retry-After", "60")
		Error(w, http.StatusServiceUnavailable, "scanner_unavailable",
			"attachments cannot be accepted right now because the virus scanner is unavailable; please try again shortly")
		return "", false
	}
	return "", true
}

// addReputationURL fills in the public report link for the file's hash, on rows
// worthLookingUp allows, whatever providers are enabled. A link sends nothing from
// this server; the toggles govern lookups. VirusTotal because its report needs no
// account; a provider's own link sits beside its verdict
// (TestAttachments_CarryAHashLinkWhateverIsEnabled).
func (s *Server) addReputationURL(ctx context.Context, att *ticket.Attachment) {
	if att.SHA256 == nil || *att.SHA256 == "" || !worthLookingUp(att) {
		return
	}
	url := reputation.HashLink(*att.SHA256)
	if url == "" {
		return
	}
	att.ReputationURL = &url
}

// worthLookingUp reports whether this instance found something worth a second
// opinion: the scanner named it, or content contradicts the name (wrapped or not).
// A clean, matching file gets no link, since noise teaches people to stop reading.
// The reputation verdict is deliberately not consulted; the hash is shown anyway
// (TestAttachments_OrdinaryFilesCarryNoLookupLink).
func worthLookingUp(att *ticket.Attachment) bool {
	if att.VirusName != nil {
		return true
	}
	return att.ContentMismatch != nil && *att.ContentMismatch
}

// newReputationProvider builds one named provider with the key it needs.
//
// s.repOpts is empty in production, so every provider points at the real
// service. A test passes reputation.WithBaseURL through WithReputationLookup.
func (s *Server) newReputationProvider(name, apiKey string) reputation.Provider {
	switch name {
	case reputation.ProviderMetaDefender:
		return reputation.NewMetaDefender(apiKey, s.repOpts...)
	case reputation.ProviderPolySwarm:
		return reputation.NewPolySwarm(apiKey, s.repOpts...)
	case reputation.ProviderCIRCL:
		// No key, because there is none to give it: hashlookup authenticates
		// nobody, and there is no CIRCL key setting for one to come from.
		return reputation.NewCIRCL(s.repOpts...)
	}
	return reputation.NewVirusTotal(apiKey, s.repOpts...)
}

// shippedExt reports whether this is a shipped extension, each checked against the
// detector (same spelling, or relaxed by IsMismatch). Only for these do we claim a
// contradiction: for an operator-added one (.htm, .tif) the detector's spelling
// differs. Do not build a synonym table; it was tried and libraries disagree
// (TestShippedExtensions_AreNeverAContradictionOfThemselves,
// TestUpload_AnOperatorAddedTypeIsNotRefusedForMatchingItsName).
func shippedExt(ext string) bool {
	_, ok := allowedExt[ext]
	return ok
}

// deceptiveRune: C0 and C1 controls (tab, CR and LF included) and every bidi
// formatting character, not just U+202E, since LRO, RLO and the isolates do the same
// job. Zero-width joiner and non-joiner stay: Persian names and emoji use them
// (TestDeceptiveRune).
func deceptiveRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7F: // C0 and DEL
		return true
	case r >= 0x80 && r <= 0x9F: // C1
		return true
	case r == 0x200B, r == 0x200E, r == 0x200F, r == 0x061C: // zero-width space, LRM, RLM, ALM
		return true
	case r >= 0x202A && r <= 0x202E: // LRE, RLE, PDF, LRO, RLO
		return true
	case r >= 0x2066 && r <= 0x2069: // LRI, RLI, FSI, PDI
		return true
	}
	return false
}

// sampling is one JPEG component's horizontal and vertical sampling factors,
// which is what decides how much of the image that component's plane holds.
type sampling struct{ h, v int64 }
