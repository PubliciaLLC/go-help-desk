// Package antivirus scans uploaded files, and — the part that matters — is
// able to say that it could not.
//
// The scanner this replaces returned (infected bool, virusName string). There
// was no way to express "I could not reach the daemon", so every failure —
// unconfigured, unreachable, a write error mid-stream — collapsed into
// infected=false, which every caller read as clean. An instance whose ClamAV
// container had been dead for a month accepted everything, logged a warning
// nobody reads, and told the administrator nothing.
//
// A scanner that cannot distinguish "clean" from "I don't know" is not a
// control. It is a thing that sometimes catches a virus.
package antivirus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

// Verdict is what the scanner concluded. The third case is the point of the
// package.
type Verdict string

const (
	// Clean means the file was scanned and nothing was found. Only ever
	// returned after a scan actually completed.
	Clean Verdict = "clean"

	// Infected means the scanner identified something. Virus names it.
	Infected Verdict = "infected"

	// Unavailable means no scan happened: no scanner configured, unreachable,
	// or the conversation failed part-way. Never conflated with Clean.
	Unavailable Verdict = "unavailable"
)

// Result is a scan outcome. Reason is set only for Unavailable and is for
// operators, not for callers to parse.
type Result struct {
	Verdict Verdict
	Virus   string
	Reason  error
}

// Policy decides what an Unavailable verdict means for an upload. It is a domain decision,
// defined in internal/domain/attachment so the settings reader needs no scanner.
type Policy = attachment.ScanPolicy

const (
	PolicyOff        = attachment.ScanPolicyOff
	PolicyRequired   = attachment.ScanPolicyRequired
	PolicyPermissive = attachment.ScanPolicyPermissive
)

// ValidPolicy reports whether s names a policy (attachment.ValidScanPolicy).
func ValidPolicy(s string) bool { return attachment.ValidScanPolicy(s) }

// ErrNotConfigured is the reason when no scanner address is set.
var ErrNotConfigured = errors.New("no scanner is configured")

// Scanner talks to a clamd daemon over INSTREAM.
//
// Safe for concurrent use: it holds no connection between calls, dialling per
// scan. clamd forks a worker per connection, so this is the shape it expects.
type Scanner struct {
	addr        string
	dialTimeout time.Duration
	scanTimeout func(int) time.Duration // scanTimeoutFor; a field so a test need not wait a minute
}

// New returns a Scanner for addr, which may be "tcp://host:port" or
// "unix:///path/to/socket". An empty addr yields a Scanner whose every scan is
// Unavailable with ErrNotConfigured — deliberately not a nil Scanner, so a
// caller cannot forget to check and get a nil dereference instead of a policy
// decision.
func New(addr string) *Scanner {
	return &Scanner{
		addr:        addr,
		dialTimeout: 5 * time.Second,
		scanTimeout: scanTimeoutFor,
	}
}

// scanTimeoutFor is how long a scan of n bytes may take: one minute for every
// 25 MiB, never less. A timeout that fires on a healthy scanner produces
// Unavailable, which under PolicyRequired refuses a legitimate upload, so the
// deadline grows with the file. It is exact at whole MiB for the same reason
// as the transfer deadline: multiply before divide, and no bytes-per-second
// constant that would truncate.
func scanTimeoutFor(n int) time.Duration {
	return max(time.Minute, time.Duration(n)*time.Second/(25<<20)*60)
}

// Configured reports whether an address was supplied at all.
func (s *Scanner) Configured() bool { return s.addr != "" }

// Ping asks the daemon whether it is alive, without sending a file.
//
// Used to show scanner state in the admin UI: an operator should be able to
// see that scanning is degraded without reading logs, and without waiting for
// an upload to fail to find out.
func (s *Scanner) Ping(ctx context.Context) error {
	if !s.Configured() {
		return ErrNotConfigured
	}
	conn, err := s.dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if err := conn.SetDeadline(time.Now().Add(s.dialTimeout)); err != nil {
		return err
	}
	if _, err := conn.Write([]byte("zPING\x00")); err != nil {
		return fmt.Errorf("pinging scanner: %w", err)
	}
	// With z-commands clamd ends every reply with NUL, so a reply without one
	// is not a reply, whatever its text. Any read error, before or after some
	// text, is a failed ping.
	reply, err := bufio.NewReader(conn).ReadString(0)
	if err != nil {
		return fmt.Errorf("reading ping response: %w", err)
	}
	// Exact match, not a prefix: a daemon that answers anything else is not
	// one whose verdicts we should trust.
	if strings.TrimRight(reply, "\x00\n") != "PONG" {
		return fmt.Errorf("scanner answered %q, not PONG", strings.TrimRight(reply, "\x00\n"))
	}
	return nil
}

// Scan streams data to clamd and reports what it found, or that it could not
// look.
//
// Every error path returns Unavailable, including a read that fails after some
// of the reply has arrived. None returns Clean. That is the whole contract:
// Clean is reachable only by a completed scan that found nothing.
func (s *Scanner) Scan(ctx context.Context, data []byte) Result {
	return s.ScanReader(ctx, bytes.NewReader(data), int64(len(data)))
}

// ScanReader is Scan for a file that is not in memory: r is streamed to clamd a
// chunk at a time, so the memory it takes does not grow with the file. size is
// how many bytes r holds, and sets the deadline (scanTimeoutFor). A r that
// fails part-way is Unavailable, never Clean: a file that could not be read to
// its end was not scanned to its end.
func (s *Scanner) ScanReader(ctx context.Context, r io.Reader, size int64) Result {
	if !s.Configured() {
		return Result{Verdict: Unavailable, Reason: ErrNotConfigured}
	}
	conn, err := s.dial(ctx)
	if err != nil {
		return unavailable("dialling scanner", err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.SetDeadline(time.Now().Add(s.scanTimeout(int(min(size, math.MaxInt))))); err != nil {
		return unavailable("setting deadline", err)
	}
	// The deadline bounds a hung daemon; this bounds a client that gave up.
	// Without it a cancelled upload still holds a goroutine, its bytes (up to the
	// attachment_max_mb limit), and a clamd worker for the whole scan timeout — and clamd has a small thread pool, so
	// a handful of abandoned uploads can deny scanning to everyone else, which
	// under PolicyRequired denies attachments to everyone else.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	// INSTREAM: zINSTREAM\0, then [4-byte big-endian length][chunk]…,
	// terminated by a zero length.
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return unavailable("starting stream", err)
	}
	const chunkSize = 4096
	// One buffer holds the length and the chunk, so each chunk is one write.
	buf := make([]byte, 4+chunkSize)
	for {
		n, rerr := io.ReadFull(r, buf[4:])
		if n > 0 {
			binary.BigEndian.PutUint32(buf[:4], uint32(n))
			if _, err := conn.Write(buf[:4+n]); err != nil {
				return unavailable("writing chunk", err)
			}
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
		if rerr != nil {
			return unavailable("reading the file", rerr)
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return unavailable("ending stream", err)
	}

	// Read to the NUL terminator, not one conn.Read.
	//
	// A single Read returns whatever arrived in the first TCP segment. If the
	// reply were split — "stream: Win.Trojan.LOOK" then " FOUND\0" — the first
	// half ends in "OK" and the suffix test below would have called an
	// infected file Clean. The delimiter is what makes the reply a reply
	// rather than a guess about packet boundaries.
	// With z-commands clamd ends every reply with NUL, so a reply without one
	// is not a reply. Any read error, before or after some of the text, is
	// unavailable, and the policy decides: required refuses with 503,
	// permissive accepts with a WARN.
	reply, err := bufio.NewReader(conn).ReadString(0)
	if err != nil {
		return unavailable("reading verdict", err)
	}
	reply = strings.TrimRight(reply, "\x00\n")

	switch {
	case strings.HasSuffix(reply, "FOUND"):
		// "stream: Eicar-Test-Signature FOUND"
		fields := strings.Fields(reply)
		name := "unknown"
		if len(fields) >= 2 {
			name = fields[len(fields)-2]
		}
		return Result{Verdict: Infected, Virus: name}
	case strings.HasSuffix(reply, "OK"):
		return Result{Verdict: Clean}
	default:
		// An ERROR reply, or anything unrecognised. Not clean: a reply we
		// cannot parse is a scan we cannot vouch for.
		return Result{Verdict: Unavailable, Reason: fmt.Errorf("scanner replied %q", reply)}
	}
}

func (s *Scanner) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: s.dialTimeout}
	if strings.HasPrefix(s.addr, "unix://") {
		return d.DialContext(ctx, "unix", strings.TrimPrefix(s.addr, "unix://"))
	}
	return d.DialContext(ctx, "tcp", strings.TrimPrefix(s.addr, "tcp://"))
}

func unavailable(doing string, err error) Result {
	return Result{Verdict: Unavailable, Reason: fmt.Errorf("%s: %w", doing, err)}
}
