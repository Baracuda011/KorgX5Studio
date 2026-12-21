package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestConnectionRequestsOnlyRead(t *testing.T) {
	for ch := 1; ch <= 16; ch++ {
		m := testRequests(ch)
		if len(m) != 2 || !bytes.Equal(m[0], []byte{0xf0, 0x7e, 0x7f, 6, 1, 0xf7}) || !bytes.Equal(m[1], []byte{0xf0, 0x42, byte(0x2f + ch), 0x36, 0x12, 0, 0xf7}) {
			t.Fatalf("% X", m)
		}
		for step := range m {
			if isTestReply(step, m[step]) {
				t.Fatal("an echo of the request must not count as an answer")
			}
		}
	}
}

func TestConnectionResult(t *testing.T) {
	identity := func(ch byte) []byte { return []byte{0xf0, 0x7e, ch - 1, 6, 2, 0x42, 0x36, 0, 0, 0, 0, 0, 0, 0, 0xf7} }
	mode := []byte{0xf0, 0x42, 0x30, 0x36, 0x42, 2, 0, 0, 4, 0xf7}
	if !isTestReply(0, identity(1)) || !isTestReply(1, mode) || isTestReply(1, identity(1)) || isTestReply(0, mode) {
		t.Fatal("reply not recognized")
	}
	for _, c := range []struct {
		identity, mode []byte
		heard, ok      bool
		want           string
	}{
		{identity(1), mode, true, true, "Connection OK"},
		{nil, mode, true, true, "Connection OK"},
		{identity(5), nil, true, false, "uses MIDI channel 5"},
		{identity(1), nil, true, false, "EX: ENA"},
		{nil, nil, true, false, "Data arrives from the keyboard"},
		{nil, nil, false, false, "UM-ONE"},
	} {
		if ok, s := testResult(1, c.identity, c.mode, c.heard); ok != c.ok || !strings.Contains(s, c.want) {
			t.Fatal(c.want, ok, s)
		}
	}
}

func TestSendResult(t *testing.T) {
	for _, c := range []struct {
		listened                     bool
		expected, confirmed, refused int
		want                         string
	}{
		{false, 3, 0, 0, "UNVERIFIED"}, {true, 0, 0, 0, "UNVERIFIED"}, {true, 3, 3, 0, "confirmed all 3"},
		{true, 3, 1, 0, "only 1 of 3"}, {true, 3, 2, 1, "REFUSED 1 of 3"}, {true, 3, 0, 0, "no answer"},
	} {
		if s := sendResult(c.listened, c.expected, c.confirmed, c.refused); !strings.Contains(s, c.want) {
			t.Fatal(c.want, s)
		}
	}
	for code := 0; code < 128; code++ {
		s := replyStatus([]byte{0xf0, 0x42, 0x30, 0x36, byte(code), 0xf7})
		if known := code >= 0x21 && code <= 0x24 || code == 0x26; (s != 0) != known || replyRefused(s) != (code == 0x22 || code == 0x24 || code == 0x26) {
			t.Fatalf("%02X %02X", code, s)
		}
	}
}
