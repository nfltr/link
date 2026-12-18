// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// TestClientRefusesAuthPastMaxAuth: a credential larger than the hello
// allows is refused before a byte is written, and the error names the
// way out (WIRE.md section 14); one of exactly MaxAuth bytes is sent.
func TestClientRefusesAuthPastMaxAuth(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	_, err := Client(context.Background(), closingConn{bufConn{r: bytes.NewReader(nil), w: &out}},
		Config{Auth: tokenAuth(strings.Repeat("a", MaxAuth+1))})
	if err == nil || !strings.Contains(err.Error(), "over MaxAuth") || !strings.Contains(err.Error(), "session once bound") {
		t.Fatalf("Client: %v, want a refusal that names MaxAuth and the session after the hello", err)
	}
	if out.Len() != 0 {
		t.Fatalf("wrote %d bytes before refusing, want none", out.Len())
	}

	_, _ = Client(context.Background(), closingConn{bufConn{r: bytes.NewReader(nil), w: &out}},
		Config{Auth: tokenAuth(strings.Repeat("a", MaxAuth))})
	if want := 29 + MaxAuth; out.Len() != want {
		t.Fatalf("a hello with %d bytes of auth wrote %d bytes, want %d", MaxAuth, out.Len(), want)
	}
}
