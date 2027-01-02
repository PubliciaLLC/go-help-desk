package notify

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// stallingSMTP accepts connections and never speaks: a relay that takes the
// connection and then stops responding. It returns its address.
func stallingSMTP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		var held []net.Conn
		defer func() {
			for _, c := range held {
				_ = c.Close()
			}
		}()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			held = append(held, c)
		}
	}()
	return ln.Addr().String()
}

// A stalled relay is given up at the one budget, not at that budget after the
// dial: the dial takes 400 ms of a 500 ms budget, so the send must end by about
// 500 ms. A separate deadline for the exchange would let it run to 900 ms.
func TestSendMail_StalledRelayIsBoundedByOneBudget(t *testing.T) {
	addr := stallingSMTP(t)
	o := smtpOptions{Addr: addr, Timeout: 500 * time.Millisecond,
		dial: slowDial(addr, 400*time.Millisecond)}
	start := time.Now()
	err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
	elapsed := time.Since(start)
	require.ErrorIs(t, err, errSMTPStopped)
	require.Less(t, elapsed, 800*time.Millisecond, "the dial and the exchange share one budget")
}

// slowDial is a dial hook that takes d before it connects to addr.
func slowDial(addr string, d time.Duration) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		time.Sleep(d)
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, addr)
	}
}

// Cancelling the context stops a send in progress, long before its budget.
func TestSendMail_CancelStopsAStalledSend(t *testing.T) {
	o := smtpOptions{Addr: stallingSMTP(t), Timeout: time.Minute}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	err := sendMail(ctx, o, "from@example.com", "to@example.com", testMsg)
	require.ErrorIs(t, err, errSMTPStopped)
	require.Less(t, time.Since(start), 5*time.Second)
}

// The SMTP test send runs the same delivery under its own budget, and says
// that the delivery did not finish.
func TestSMTPTestSend_StalledRelayAnswersWithinItsBudget(t *testing.T) {
	c := admin.SMTPConfig{Host: "127.0.0.1", Port: 25, Security: admin.SecurityNone}
	o := smtpOptionsFor(c)
	addr := stallingSMTP(t)
	o.Addr = addr
	o.Timeout = 500 * time.Millisecond
	o.dial = slowDial(addr, 400*time.Millisecond)
	start := time.Now()
	got := smtpTestSend(context.Background(), o, "help@example.test", "someone@example.test", "[Test] s", "b")
	require.Less(t, time.Since(start), 800*time.Millisecond)
	require.False(t, got.OK)
	require.Equal(t, "connect", got.Stage)
	require.Equal(t, errSMTPStopped.Error(), got.Message)
}
