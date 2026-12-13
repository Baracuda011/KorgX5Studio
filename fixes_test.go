package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestConvertedDialogSeed(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "Prvi")
	b := filepath.Join(root, "Drugi čć")
	os.Mkdir(a, 0700)
	os.Mkdir(b, 0700)
	raw, _ := os.ReadFile("BOSNA.05R")
	for _, dir := range []string{a, b} {
		p := filepath.Join(dir, "BOSNA.05R")
		os.WriteFile(p, raw, 0600)
		out, e := saveUnique(p, []byte{1})
		if e != nil {
			t.Fatal(e)
		}
		d, n := syxDialogSeed(out)
		if d != dir || n != out {
			t.Fatal(d, n)
		}
		out2, e := saveUnique(p, []byte{2})
		if e != nil {
			t.Fatal(e)
		}
		d, n = syxDialogSeed(out2)
		if d != dir || n != out2 || out == out2 {
			t.Fatal(d, n)
		}
		os.Remove(out2)
		d, n = syxDialogSeed(out2)
		if d != dir || n != "" {
			t.Fatal("missing file", d, n)
		}
	}
	if d, n := syxDialogSeed(filepath.Join(root, "deleted", "none.syx")); d != "" || n != "" {
		t.Fatal(d, n)
	}
	if d, n := syxDialogSeed(""); d != "" || n != "" {
		t.Fatal(d, n)
	}
}
func TestScreenshotTransferPolicy(t *testing.T) {
	raw, e := os.ReadFile("BOSNA.05R")
	if e != nil {
		t.Fatal(e)
	}
	var sel soundSelection
	sel.Combinations[0] = true
	data, e := convertSelection(raw, 1, sel)
	if e != nil {
		t.Fatal(e)
	}
	ms, e := splitSysEx(data)
	if e != nil || len(ms) != 3 || len(data) != 178 || len(ms[0]) != 8 {
		t.Fatal(len(ms), len(data), e)
	}
	if defaultRequireConfirmation {
		t.Fatal("must not block by default")
	}
	var sent [][]byte
	for _, m := range ms {
		if requiresInstrumentReply(defaultRequireConfirmation, expectedAck(m)) {
			t.Fatal("unexpected wait")
		}
		sent = append(sent, m)
		if !requiresInstrumentReply(true, expectedAck(m)) {
			t.Fatal("strict confirmation lost")
		}
	}
	if !bytes.Equal(bytes.Join(sent, nil), data) {
		t.Fatal("modified transfer")
	}
	if requiresInstrumentReply(true, 0) {
		t.Fatal("undocumented reply")
	}
	g := processingGate{channel: 0x30, expected: 0x23, driverDone: true}
	if g.ready() {
		t.Fatal("strict should not advance without reply")
	}
	if !g.accept([]byte{0xf0, 0x42, 0x30, 0x36, 0x23, 0xf7}) || !g.ready() {
		t.Fatal("valid reply not accepted")
	}
}
