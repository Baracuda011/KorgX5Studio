package main

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestReference(t *testing.T) {
	if !realReference {
		t.Skip("set KORG_REFERENCE_DIR for real reference comparison")
	}
	raw, _ := os.ReadFile("JAYB.X5")
	ref, _ := os.ReadFile("JayB_X5D.syx")
	var expected []byte
	for len(ref) > 0 {
		end := bytes.IndexByte(ref, 0xf7)
		if end < 0 {
			t.Fatal("missing F7")
		}
		m := ref[:end+1]
		if m[4] == 0x52 || m[4] == 0x4d || m[4] == 0x4c {
			expected = append(expected, m...)
		}
		ref = ref[end+1:]
	}
	for ch := 1; ch <= 16; ch++ {
		for mask := 1; mask <= 7; mask++ {
			sel := [3]bool{mask&1 != 0, mask&2 != 0, mask&4 != 0}
			got, e := convert(raw, ch, sel)
			if e != nil {
				t.Fatal(e)
			}
			var want []byte
			for p := expected; len(p) > 0; {
				n := bytes.IndexByte(p, 0xf7) + 1
				m := p[:n]
				for i, b := range banks {
					if m[4] == b.code && sel[i] {
						x := append([]byte(nil), m...)
						x[2] = byte(0x2f + ch)
						want = append(want, x...)
					}
				}
				p = p[n:]
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("reference mismatch ch %d mask %d", ch, mask)
			}
		}
	}
	t.Logf("Reference exact match, %d bytes, 112 channel/bank combinations", len(expected))
}
func TestRoundtrip(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for n := 0; n < 512; n++ {
		b := make([]byte, n)
		r.Read(b)
		if !bytes.Equal(b, unpack7(pack7(b))) {
			t.Fatal(n)
		}
	}
}
func TestRejectAndSave(t *testing.T) {
	raw, _ := os.ReadFile("JAYB.X5")
	sel := [3]bool{true, true, true}
	if _, e := convert(raw[:2], 1, sel); e == nil {
		t.Fatal("size")
	}
	if _, e := convert(raw, 17, sel); e == nil {
		t.Fatal("channel")
	}
	if _, e := convert(raw, 1, [3]bool{}); e == nil {
		t.Fatal("selection")
	}
	raw[862] = 0xff
	if _, e := convert(raw, 1, sel); e == nil {
		t.Fatal("name")
	}
	p := filepath.Join(t.TempDir(), "sample.X5")
	os.WriteFile(p, []byte{9}, 0600)
	a, e := saveUnique(p, []byte{1})
	if e != nil {
		t.Fatal(e)
	}
	b, e := saveUnique(p, []byte{2})
	if e != nil || a == b {
		t.Fatal("overwrite")
	}
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(b)
	z, _ := os.ReadFile(p)
	if !bytes.Equal(x, []byte{1}) || !bytes.Equal(y, []byte{2}) || !bytes.Equal(z, []byte{9}) {
		t.Fatal("file integrity")
	}
}
