package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Chrome's native messaging limits: 64 MB towards the host, 1 MB back.
const (
	maxIncoming = 64 << 20
	maxOutgoing = 1 << 20
)

// readMessage reads one message: a 4-byte little-endian length, then JSON.
func readMessage(r io.Reader) ([]byte, error) {
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	if size > maxIncoming {
		return nil, fmt.Errorf("message of %d bytes is over the limit", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// errTooLong is a message over Chrome's limit: it is never written.
var errTooLong = errors.New("message over 1 MB")

// writeMessage writes v as JSON with its length in front, in a single write.
func writeMessage(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(body) > maxOutgoing {
		return errTooLong
	}
	frame := make([]byte, 4+len(body))
	binary.LittleEndian.PutUint32(frame, uint32(len(body)))
	copy(frame[4:], body)
	_, err = w.Write(frame)
	return err
}
