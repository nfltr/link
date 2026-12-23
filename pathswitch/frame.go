// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
)

// The frames (doc.go "Wire"): a type byte, then uvarints.
const (
	fData   = 'D' // D len payload
	fAck    = 'K' // K n
	fOpen   = 'O' // O epoch rcvd flags toklen token
	fResume = 'R' // R n
	fEnd    = 'E' // E n
	fAbort  = 'X' // X n: the reset, after the sender's bytes below n
)

const (
	maxFrame = 16 << 10 // the largest DATA payload
	maxToken = 256      // the largest OPEN token

	// maxWindow is the most bytes a sender keeps unacknowledged (WIRE.md),
	// so the most a receiver takes past the last count it sent (ACK, OPEN,
	// RESUME): a peer that sends more is refused, not held until memory
	// runs out (TestUnreadDataIsBounded). It is no bound on the unread
	// bytes: an OPEN's or RESUME's count takes in those not yet read
	// (TestSlowReaderAcrossAMove).
	maxWindow = 64 << 20
)

type frame struct {
	t     byte
	n     uint64 // ACK, RESUME, END, ABORT: the count; OPEN: the client's rcvd
	epoch uint64 // OPEN
	token []byte // OPEN
	data  []byte // DATA: valid until the next readFrame
}

func appendCount(b []byte, t byte, n uint64) []byte {
	return binary.AppendUvarint(append(b, t), n)
}

func appendOpen(b []byte, epoch, rcvd uint64, token []byte) []byte {
	b = binary.AppendUvarint(append(b, fOpen), epoch)
	b = binary.AppendUvarint(b, rcvd)
	b = binary.AppendUvarint(append(b, 0), uint64(len(token))) // flags: none defined
	return append(b, token...)
}

// appendData appends a DATA frame's header for n bytes and the first p of them.
func appendData(b, p []byte, n int) []byte {
	return append(binary.AppendUvarint(append(b, fData), uint64(n)), p...) // #nosec G115 -- n >= 0
}

// readFrame reads one frame. A DATA payload is r's buffer when it fits
// there (no copy), else *buf: valid until the next read of r.
func readFrame(r *bufio.Reader, buf *[]byte) (frame, error) {
	t, err := r.ReadByte()
	if err != nil {
		return frame{}, err
	}
	f := frame{t: t}
	uv := func() (uint64, error) {
		v, err := binary.ReadUvarint(r)
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return v, err
	}
	switch t {
	case fData:
		n, err := uv()
		if err != nil {
			return f, err
		}
		if n == 0 || n > maxFrame {
			return f, fmt.Errorf("%w: DATA of %d bytes", ErrProtocol, n)
		}
		if int(n) <= r.Size() { // in r's buffer, not copied out (TestReadFrameDataInPlace)
			p, err := r.Peek(int(n))
			if err != nil {
				if err == io.EOF && len(p) > 0 {
					err = io.ErrUnexpectedEOF // as io.ReadFull
				}
				return f, err
			}
			_, _ = r.Discard(len(p))
			f.data = p
			break
		}
		if cap(*buf) < int(n) {
			*buf = make([]byte, maxFrame)
		}
		f.data = (*buf)[:n]
		if _, err := io.ReadFull(r, f.data); err != nil {
			return f, err
		}
	case fAck, fResume, fEnd, fAbort:
		if f.n, err = uv(); err != nil {
			return f, err
		}
	case fOpen:
		if f.epoch, err = uv(); err != nil {
			return f, err
		}
		if f.n, err = uv(); err != nil {
			return f, err
		}
		fl, err := r.ReadByte()
		if err != nil {
			return f, err
		}
		tl, err := uv()
		if err != nil {
			return f, err
		}
		if tl > maxToken || fl != 0 {
			return f, fmt.Errorf("%w: OPEN token %d bytes, flags %#x", ErrProtocol, tl, fl)
		}
		f.token = make([]byte, tl)
		if _, err := io.ReadFull(r, f.token); err != nil {
			return f, err
		}
	default:
		return f, fmt.Errorf("%w: frame type %#x", ErrProtocol, t)
	}
	return f, nil
}
