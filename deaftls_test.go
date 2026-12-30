// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// tlsCert is a self-signed certificate for a test's TLS server.
func tlsCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// wrapped hides the TLS connection's own methods, as a server that wraps
// the connections it accepts does.
type wrapped struct{ net.Conn }

// deafTLS is a Mux over TLS with one session, whose peer has just stopped
// reading: nothing is being written, and the next write waits for ever.
func deafTLS(t *testing.T, wrap func(*tls.Conn) net.Conn) (m *Mux, s *Session, raw net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	deaf := &unreadConn{Conn: a, closed: make(chan struct{})}
	cert := tlsCert(t)
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), wrap(tls.Server(b, &tls.Config{Certificates: []tls.Certificate{cert}})), Config{Auth: testToken})
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), tls.Client(deaf, &tls.Config{InsecureSkipVerify: true}), Config{Auth: testToken, Liveness: Liveness{Interval: LivenessDatacenter.Interval, Timeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	c := <-sc
	if c == nil {
		t.FailNow()
	}
	dm := NewMux(cc)
	m = NewMux(c)
	accepted := make(chan *Session, 1)
	go func() { _ = m.Serve(func(_ []byte, s *Session) { _ = s.Accept(); accepted <- s }) }()
	go func() { _ = dm.Serve(nil) }()
	if _, err := dm.Open(context.Background(), []byte("x")); err != nil {
		t.Fatal(err)
	}
	s = <-accepted
	synctest.Wait()
	deaf.deaf.Store(true)
	_ = a.SetReadDeadline(time.Now()) // the read under way ends: nothing more is taken
	synctest.Wait()
	t.Cleanup(func() { close(deaf.closed); _ = a.Close(); _ = dm.Close(); _ = m.Close() })
	return m, s, b
}

// TestCloseOfADeafTLSPeer: TLS says goodbye before it closes, and waits 5 s
// for a peer that reads nothing to take it. A Conn's Close gives it
// closeWait, and the sessions end with it.
func TestCloseOfADeafTLSPeer(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(*tls.Conn) net.Conn{
		"tls":     func(c *tls.Conn) net.Conn { return c },
		"wrapped": func(c *tls.Conn) net.Conn { return wrapped{c} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, s, raw := deafTLS(t, wrap)
				returnsWithin(t, closeWait+time.Millisecond, "Close", func() { _ = m.Close() })
				if _, err := raw.Write([]byte{1}); err == nil {
					t.Error("the network connection is still open")
				}
				returnsWithin(t, time.Millisecond, "a session's Read", func() { _, _ = s.Read(make([]byte, 1)) })
			})
		})
	}
}
