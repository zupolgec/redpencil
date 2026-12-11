package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestFramingRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := writeMessage(&buf, map[string]any{"type": "hello", "id": 1}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if got := binary.LittleEndian.Uint32(raw[:4]); int(got) != len(raw)-4 {
		t.Fatalf("length prefix %d, body %d", got, len(raw)-4)
	}
	body, err := readMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"id":1,"type":"hello"}` {
		t.Fatalf("body %s", body)
	}
	if _, err := readMessage(&buf); err != io.EOF {
		t.Fatalf("want EOF at the end, got %v", err)
	}
}

func TestFramingLittleEndian(t *testing.T) {
	msg := []byte(`{"a":"` + strings.Repeat("x", 300) + `"}`)
	frame := append([]byte{byte(len(msg)), byte(len(msg) >> 8), 0, 0}, msg...)
	body, err := readMessage(bytes.NewReader(frame))
	if err != nil || !bytes.Equal(body, msg) {
		t.Fatalf("got %q, %v", body, err)
	}
}

func TestFramingLimits(t *testing.T) {
	big := []byte{0xff, 0xff, 0xff, 0x7f}
	if _, err := readMessage(bytes.NewReader(big)); err == nil {
		t.Fatal("a message over 64 MB must be refused")
	}
	if err := writeMessage(io.Discard, strings.Repeat("x", maxOutgoing)); err == nil {
		t.Fatal("a reply over 1 MB must be refused")
	}
}
