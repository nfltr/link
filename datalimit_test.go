// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

// TestRecvRefusesDataPastMaxData: a data frame whose payload is over
// MaxData is a protocol error (ErrFrame, WIRE.md section 4) however large
// the receiver's window is, also when its body fits MaxFrame (an empty
// sid leaves room for 255 bytes more); a payload of exactly MaxData is
// taken.
func TestRecvRefusesDataPastMaxData(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		sid  string
		n    int
		want error
	}{
		{"max", "\x01", MaxData, nil},
		{"one-over", "\x01", MaxData + 1, ErrFrame},
		{"255-over-in-max-frame", "", MaxData + 255, ErrFrame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := append(append([]byte{byte(len(tc.sid))}, tc.sid...), make([]byte, tc.n)...)
			c := v2Conn(bufConn{r: bytes.NewReader(frame(uint32(len(body)), typeData, body...)), w: io.Discard}) // #nosec G115 -- at most MaxFrame
			c.credit.window = MaxWindow
			c.credit.Open(tc.sid)
			f, err := c.recvFrame()
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("recv of %d bytes: %v, want %v", tc.n, err, tc.want)
				}
				return
			}
			if err != nil || len(f.Data) != tc.n {
				t.Fatalf("recv of %d bytes: %d bytes, %v", tc.n, len(f.Data), err)
			}
		})
	}
}
