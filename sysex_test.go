package main

import (
	"bytes"
	"os"
	"testing"
)

func TestSysExReference(t *testing.T) {
	r, e := os.ReadFile("JayB_X5D.syx")
	if e != nil {
		t.Fatal(e)
	}
	m, e := splitSysEx(r)
	if e != nil {
		t.Fatal(e)
	}
	if len(m) != 4 {
		t.Fatalf("expected 4 messages got %d", len(m))
	}
	if !bytes.Equal(bytes.Join(m, nil), r) {
		t.Fatal("reassembly differs")
	}
	t.Logf("%d reference messages; %d bytes unchanged", len(m), len(r))
	x, _ := os.ReadFile("JAYB.X5")
	p, e := convert(x, 1, [3]bool{true, true, true})
	if e != nil {
		t.Fatal(e)
	}
	m, e = splitSysEx(p)
	if e != nil || len(m) != 3 || !bytes.Equal(bytes.Join(m, nil), p) {
		t.Fatal("converted messages")
	}
}
func TestSysExInvalid(t *testing.T) {
	for _, p := range [][]byte{nil, {0xf0}, {0xf0, 0xf7}, {0xf0, 0x42}, {0xf0, 0x42, 0x90, 0xf7}, {0xf0, 0xf0, 0x42, 0xf7}, {0x42, 0xf7}, {0xf0, 0x42, 0xf7, 0}, {0xf0, 0x42, 0xf7, 0xf0, 0x42}} {
		if _, e := splitSysEx(p); e == nil {
			t.Fatalf("accepted invalid: %x", p)
		}
	}
}
