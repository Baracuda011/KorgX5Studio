package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyBothFormats(t *testing.T) {
	for _, name := range []string{"JAYB.X5", "BOSNA.05R"} {
		raw, e := readLegacy(name)
		if e != nil {
			t.Fatal(e)
		}
		var sel soundSelection
		sel.DrumPair = true
		for i := 0; i < 100; i++ {
			sel.Programs[i] = true
			sel.Combinations[i] = true
			if soundName(raw, banks[2], i) == "" || soundName(raw, banks[1], i) == "" {
				t.Fatal("missing name", i)
			}
		}
		for ch := 1; ch <= 16; ch++ {
			got, e := convertSelection(raw, ch, sel)
			if e != nil {
				t.Fatal(e)
			}
			want, e := convert(raw, ch, [3]bool{true, true, true})
			if e != nil || !bytes.Equal(want, got) || len(got) != 35267 {
				t.Fatal("full conversion changed", name, ch)
			}
		}
		if name == "BOSNA.05R" {
			if soundName(raw, banks[2], 0) != "Juzna Fla." || soundName(raw, banks[2], 1) != "Harmonika" || soundName(raw, banks[1], 0) != "Alah str.." {
				t.Fatal("wrong sound names")
			}
		}
	}
}
func TestEverySingleSlot(t *testing.T) {
	for _, name := range []string{"JAYB.X5", "BOSNA.05R"} {
		raw, e := readLegacy(name)
		if e != nil {
			t.Fatal(e)
		}
		for _, kind := range []int{1, 2} {
			for slot := 0; slot < 100; slot++ {
				for _, ch := range []int{1, 16} {
					var sel soundSelection
					mode, dump, write := byte(1), byte(0x49), byte(0x1a)
					if kind == 2 {
						sel.Programs[slot] = true
						mode, dump, write = 3, 0x40, 0x11
					} else {
						sel.Combinations[slot] = true
					}
					got, e := convertSelection(raw, ch, sel)
					if e != nil {
						t.Fatal(e)
					}
					ms, e := splitSysEx(got)
					if e != nil || len(ms) != 3 {
						t.Fatal("count", e, len(ms))
					}
					head := []byte{0xf0, 0x42, byte(0x2f + ch), 0x36}
					for _, m := range ms {
						if !bytes.Equal(m[:4], head) {
							t.Fatal("header")
						}
					}
					if !bytes.Equal(ms[0][4:], []byte{0x4e, mode, 0, 0xf7}) || ms[1][4] != dump || !bytes.Equal(ms[2][4:], []byte{write, 0, byte(slot), 0xf7}) {
						t.Fatal("command or destination")
					}
					b := banks[kind]
					start := b.start + slot*b.stride
					if !bytes.Equal(unpack7(ms[1][5:len(ms[1])-1]), raw[start:start+b.stride]) {
						t.Fatal("payload")
					}
					if expectedAck(ms[0]) != 0x23 || expectedAck(ms[1]) != 0x23 || expectedAck(ms[2]) != 0x21 {
						t.Fatal("ack")
					}
				}
			}
		}
	}
}
func TestMixedSelection(t *testing.T) {
	raw, e := readLegacy("BOSNA.05R")
	if e != nil {
		t.Fatal(e)
	}
	var sel soundSelection
	sel.DrumPair = true
	sel.Programs[1] = true
	sel.Programs[99] = true
	sel.Combinations[0] = true
	sel.Combinations[42] = true
	got, e := convertSelection(raw, 9, sel)
	if e != nil {
		t.Fatal(e)
	}
	ms, e := splitSysEx(got)
	if e != nil || len(ms) != 13 {
		t.Fatal("messages", len(ms), e)
	}
	for i, w := range []struct {
		index      int
		code, slot byte
	}{{3, 0x11, 1}, {6, 0x11, 99}, {9, 0x1a, 0}, {12, 0x1a, 42}} {
		m := ms[w.index]
		if m[4] != w.code || m[6] != w.slot {
			t.Fatal("wrong slot", i)
		}
	}
	if ms[0][4] != 0x52 {
		t.Fatal("drums")
	}
	if _, e := convertSelection(raw, 1, soundSelection{}); e == nil {
		t.Fatal("empty accepted")
	}
	if _, e := convertSelection(raw, 0, sel); e == nil {
		t.Fatal("invalid channel accepted")
	}
	p := filepath.Join(t.TempDir(), "BOSNA.05R")
	os.WriteFile(p, raw, 0600)
	a, e := saveUnique(p, got)
	if e != nil {
		t.Fatal(e)
	}
	b, e := saveUnique(p, got)
	if e != nil || a == b {
		t.Fatal("overwrite", e)
	}
	stored, _ := os.ReadFile(a)
	orig, _ := os.ReadFile(p)
	if !bytes.Equal(stored, got) || !bytes.Equal(orig, raw) {
		t.Fatal("file mismatch")
	}
}
