package notify

import (
	"context"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// RFC 5322 requires Date. A relay may add it and Message-ID, or may not.
func TestSend_HasDateAndMessageID(t *testing.T) {
	send := func() mail.Header {
		addr, received := captureSMTP(t)
		d := dispatcherFor(t, addr)
		require.NoError(t, d.send(context.Background(), smtpOf(t, d), "user@example.com", "s", []byte("b")))
		msg, err := mail.ReadMessage(strings.NewReader(<-received))
		require.NoError(t, err)
		return msg.Header
	}
	h := send()
	at, err := h.Date()
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), at, time.Minute)
	require.Regexp(t, `^<[0-9a-f]{48}@example\.com>$`, h.Get("Message-ID"))
	require.NotEqual(t, h.Get("Message-ID"), send().Get("Message-ID"))
}

func TestSend_EncodesASubjectThatIsNotASCII(t *testing.T) {
	for _, subject := range []string{
		"Your ticket [GHD-1] =?x?= stays as it is",
		"Ihr Ticket wurde geöffnet",
		strings.Repeat("票券 ?= =? ", 100),
	} {
		addr, received := captureSMTP(t)
		d := dispatcherFor(t, addr)
		require.NoError(t, d.send(context.Background(), smtpOf(t, d), "user@example.com", subject, []byte("b")))
		raw := <-received
		for _, line := range strings.Split(raw, "\r\n") {
			require.LessOrEqual(t, len(line), 998, "RFC 5322 line limit")
		}
		for _, r := range raw {
			require.Less(t, r, rune(0x80), "a raw 8-bit byte in the message")
		}
		msg, err := mail.ReadMessage(strings.NewReader(raw))
		require.NoError(t, err)
		got := msg.Header.Get("Subject")
		if !strings.Contains(subject, "=?x?=") {
			got, err = new(mime.WordDecoder).DecodeHeader(got)
			require.NoError(t, err)
		}
		require.Equal(t, strings.TrimSpace(subject), got)
	}
}

// The relay has the message once it answers the final dot. Reporting a failure
// after that made the worker send the same mail up to eight times.
func TestSendMail_AFailedQuitIsNotAFailedSend(t *testing.T) {
	srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS, f.hangUpAfter = true, true })
	require.NoError(t, sendMail(context.Background(), smtpOptions{Addr: srv.addr(), Timeout: 5 * time.Second}, "a@example.com", "b@example.com", testMsg))
	delivered, _, _, _ := srv.snapshot()
	require.Equal(t, 1, delivered)
}

func TestSendMail_OnlyAnUnknownMailboxIsPermanent(t *testing.T) {
	for answer, permanent := range map[string]bool{
		"550 5.1.1 no such user":            true,
		"550 5.1.10 RecipientNotFound":      true,
		"550 5.7.1 relaying denied":         false,
		"550 no such user":                  false,
		"450 4.1.1 mailbox busy, try later": false,
	} {
		srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS, f.rcptAnswer = true, answer })
		err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), Timeout: 5 * time.Second}, "a@example.com", "b@example.com", testMsg)
		require.ErrorContains(t, err, "RCPT TO", "the stage is named")
		require.NotContains(t, err.Error(), answer[4:], "the server's reply text never reaches an error")
		if permanent {
			require.ErrorIs(t, err, ErrPermanent, answer)
		} else {
			require.NotErrorIs(t, err, ErrPermanent, answer)
		}
	}
}
