package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRestoreFileIsAdaptedToChannel(t *testing.T) {
	messages, _ := fakeDump(t, 3)
	k, e := parseBackup(bytes.Join(messages, nil))
	if e != nil {
		t.Fatal(e)
	}
	out, e := restoreMessages(k, allSelected(), 12)
	if e != nil || len(out) != len(messages) {
		t.Fatal(e, len(out))
	}
	for i, m := range out {
		want := append([]byte(nil), messages[i]...)
		want[2] = 0x3b
		if !bytes.Equal(m, want) || expectedAck(m) == 0 {
			t.Fatal("only the channel may change", i)
		}
	}
	if messages[0][2] != 0x32 || k[0x52][2] != 0x32 {
		t.Fatal("the backup itself was changed")
	}
	if _, e := restoreMessages(k, allSelected(), 17); e == nil {
		t.Fatal("invalid channel")
	}
	// A converted bank has no Multi or Global settings, but it can be restored the same way.
	raw, _ := os.ReadFile("JAYB.X5")
	bank, _ := convert(raw, 1, [3]bool{true, true, true})
	if k, e = parseBackup(bank); e != nil || k.hasMulti() || k.hasGlobal() {
		t.Fatal(e)
	}
}

func TestRestoreRefusesOtherFiles(t *testing.T) {
	messages, _ := fakeDump(t, 1)
	all := bytes.Join(messages, nil)
	raw, _ := os.ReadFile("JAYB.X5")
	var one soundSelection
	one.Programs[0] = true
	single, _ := convertSelection(raw, 1, one)
	for name, data := range map[string][]byte{
		"empty": {}, "cut": all[:len(all)-1], "missing": all[len(messages[0]):], "twice": append(append([]byte(nil), all...), messages[0]...),
		"single sound": single, "other maker": append(append([]byte(nil), all...), 0xf0, 0x41, 0x30, 0x36, 0x52, 0, 0xf7),
		"lost bytes": append(append([]byte(nil), all[:500]...), all[508:]...), "short": append(append([]byte(nil), all...), 0xf0, 0x42, 0xf7),
	} {
		if _, e := parseBackup(data); e == nil {
			t.Fatal("accepted:", name)
		}
	}
}

func TestRestoreComparison(t *testing.T) {
	messages, want := fakeDump(t, 1)
	_, same := fakeDump(t, 9) // the channel is not a difference
	if p := compareRestore(want, same, allSelected()); len(p) != 0 {
		t.Fatal(p)
	}
	if ok, s := restoreResult(nil); !ok || !strings.Contains(s, "complete") {
		t.Fatal(s)
	}
	names := []string{"Drum kits", "Combination 0", "Program A0", "Multi setup", "Multi setup (expansion)", "Global settings"}
	for i, d := range dumpItems {
		changed := append([][]byte(nil), messages...)
		m := append([]byte(nil), messages[i]...)
		m[d.header+2] ^= 1
		changed[i] = m
		got, e := parseDump(changed)
		if e != nil {
			t.Fatal(e)
		}
		p := compareRestore(want, got, allSelected())
		if len(p) != 1 || !strings.HasPrefix(p[0], names[i]) {
			t.Fatal(names[i], p)
		}
		if ok, s := restoreResult(p); ok || !strings.Contains(s, names[i]) {
			t.Fatal(s)
		}
		if p = compareRestore(want, got, backupSelection{}); len(p) != 0 {
			t.Fatal("parts that were not selected must not be compared", p)
		}
		if d.optional {
			delete(got, d.reply)
			if p = compareRestore(want, got, allSelected()); len(p) != 1 {
				t.Fatal("missing part", p)
			}
		}
	}
	other := keyboardDump{}
	for code, m := range want {
		other[code] = m
	}
	other[0x4c] = append(append([]byte(nil), want[0x4c][:6]...), append(pack7(make([]byte, 16400)), 0xf7)...)
	if p := compareRestore(want, other, allSelected()); len(p) != 6 || !strings.Contains(p[5], "more") {
		t.Fatal(p)
	}
}

func TestProgress(t *testing.T) {
	last := 0
	for ms := 0; ms <= 20000; ms += 100 {
		p := progressPercent(1000, 15000, 20000, time.Duration(ms)*time.Millisecond)
		if p < last || p < 5 || p > 78 {
			t.Fatal(ms, p)
		}
		last = p
	}
	if progressPercent(0, 0, 0, time.Second) != 0 || progressPercent(20000, 0, 20000, 0) != 100 {
		t.Fatal("limits")
	}
}
