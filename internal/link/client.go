package link

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// machineHost stands in for the address in URLs: which one is used is decided
// per connection, and a certificate is matched by key, not by name.
const machineHost = "machine.quartermaster"

const (
	dialTimeout = 6 * time.Second
	// Addresses are tried this far apart, the last good one first.
	dialStagger = 150 * time.Millisecond
)

// dialTLS connects to one address. wantKey "" accepts any machine, which only
// pairing may do.
func (m *Manager) dialTLS(ctx context.Context, addr, wantKey string) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	raw, err := (&net.Dialer{KeepAlive: 30 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{m.cert},
		NextProtos:   []string{"h2", "http/1.1"},
		// There is no authority to ask. VerifyConnection below is the check: it
		// runs on every handshake, resumed ones included.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the other machine sent no key")
			}
			if wantKey != "" && keyOf(cs.PeerCertificates[0]) != wantKey {
				return errWrongMachine
			}
			return nil
		},
	})
	if err := conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return conn, nil
}

var errWrongMachine = errors.New("a different machine answers at this address")

// dialMachine connects to a paired machine at whichever of its addresses
// answers first, and remembers which one did.
func (m *Manager) dialMachine(ctx context.Context, key string) (net.Conn, error) {
	mc, ok := m.store.byKey(key)
	if !ok {
		return nil, ErrUnknownMachine
	}
	if len(mc.Addresses) == 0 {
		return nil, errors.New("no address is known for it")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		conn *tls.Conn
		addr string
		err  error
	}
	results := make(chan result, len(mc.Addresses))
	for i, addr := range mc.Addresses {
		go func() {
			select {
			case <-time.After(time.Duration(i) * dialStagger):
			case <-ctx.Done():
				results <- result{addr: addr, err: ctx.Err()}
				return
			}
			conn, err := m.dialTLS(ctx, addr, key)
			results <- result{conn, addr, err}
		}()
	}
	var failed error
	for n := range mc.Addresses {
		res := <-results
		if res.err != nil {
			if failed == nil || errors.Is(res.err, errWrongMachine) {
				failed = fmt.Errorf("%s: %w", res.addr, res.err)
			}
			continue
		}
		// The slower ones are hung up on when they arrive.
		go func(left int) {
			for range left {
				if late := <-results; late.conn != nil {
					late.conn.Close()
				}
			}
		}(len(mc.Addresses) - n - 1)
		m.workedAt(key, res.addr)
		return res.conn, nil
	}
	return nil, failed
}

// newTransport is the HTTP client side of one paired machine.
func newTransport(dial func(context.Context) (net.Conn, error)) *http.Transport {
	return &http.Transport{
		DialTLSContext:      func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
		// A laptop that was closed or changed networks leaves a connection that
		// looks alive. Asking finds out while an answer is still being waited for.
		HTTP2: &http.HTTP2Config{SendPingTimeout: 10 * time.Second, PingTimeout: 8 * time.Second},
	}
}

// transportOver speaks HTTP on a connection that is already open.
func transportOver(conn *tls.Conn) *http.Transport {
	t := newTransport(func(context.Context) (net.Conn, error) { return conn, nil })
	t.DisableKeepAlives = conn.ConnectionState().NegotiatedProtocol != "h2"
	return t
}
