package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBatchAcrossDirectories(t *testing.T) {
	raw, e := os.ReadFile("JAYB.X5")
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	d1 := filepath.Join(root, "prvi")
	d2 := filepath.Join(root, "drugi č ć")
	os.Mkdir(d1, 0700)
	os.Mkdir(d2, 0700)
	p1 := filepath.Join(d1, "Bank.X5")
	p2 := filepath.Join(d2, "Bank.x5")
	bad := filepath.Join(d1, "broken.x5")
	other := filepath.Join(d2, "other.txt")
	for _, p := range []string{p1, p2} {
		if e := os.WriteFile(p, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	os.WriteFile(bad, []byte{1}, 0600)
	os.WriteFile(other, raw, 0600)
	prior := filepath.Join(d1, "Bank.syx")
	os.WriteFile(prior, []byte("old"), 0600)
	paths := []string{p1, bad, other, p2}
	var got []string
	var errs int
	count := convertBatch(paths, 1, [3]bool{true, true, true}, func(p, out string, n int, e error) {
		got = append(got, p)
		if e != nil {
			errs++
			return
		}
		if filepath.Dir(p) != filepath.Dir(out) || n != 35267 {
			t.Fatal("output destination/size", out, n)
		}
		data, _ := os.ReadFile(out)
		ref, _ := convert(raw, 1, [3]bool{true, true, true})
		if !bytes.Equal(data, ref) {
			t.Fatal("output mismatch")
		}
	})
	if count != 2 || errs != 2 || len(got) != len(paths) {
		t.Fatal(count, errs, got)
	}
	for i := range paths {
		if paths[i] != got[i] {
			t.Fatal("not sequential")
		}
	}
	for _, p := range []string{p1, p2} {
		d, _ := os.ReadFile(p)
		if !bytes.Equal(d, raw) {
			t.Fatal("original changed")
		}
	}
	d, _ := os.ReadFile(prior)
	if string(d) != "old" {
		t.Fatal("overwritten")
	}
	if _, e := os.Stat(filepath.Join(d1, "Bank (1).syx")); e != nil {
		t.Fatal(e)
	}
}
func TestProcessingGate(t *testing.T) {
	raw, _ := os.ReadFile("JayB_X5D.syx")
	ms, e := splitSysEx(raw)
	if e != nil {
		t.Fatal(e)
	}
	for _, m := range ms {
		if expectedAck(m) != 0x23 {
			t.Fatal("bank code", m[4])
		}
	}
	for _, ch := range []byte{0x30, 0x3f} {
		for _, code := range []byte{0x23, 0x21} {
			good := []byte{0xf0, 0x42, ch, 0x36, code, 0xf7}
			g := processingGate{channel: ch, expected: code}
			if g.ready() {
				t.Fatal("premature success")
			}
			if !g.accept(good) || g.ready() {
				t.Fatal("early ack")
			}
			g.driverDone = true
			if !g.ready() {
				t.Fatal("ack then driver")
			}
			g = processingGate{channel: ch, expected: code, driverDone: true}
			if g.ready() {
				t.Fatal("driver-only success")
			}
			wrong := append([]byte(nil), good...)
			wrong[2] ^= 1
			if g.accept(wrong) {
				t.Fatal("wrong channel")
			}
			if !g.accept(good) || !g.ready() {
				t.Fatal("driver then ack")
			}
			for _, failure := range []byte{0x24, 0x26, 0x22} {
				g = processingGate{channel: ch, expected: code, driverDone: true}
				bad := append([]byte(nil), good...)
				bad[4] = failure
				if !g.accept(bad) || g.failure != failure || g.ready() {
					t.Fatal("error accepted")
				}
			}
		}
	}
	if expectedAck([]byte{0xf0, 0x42, 0x30, 0x36, 0x0f, 0, 0xf7}) != 0 {
		t.Fatal("request requires different response")
	}
	if expectedAck([]byte{0xf0, 0x42, 0x30, 0x36, 0x11, 0, 0, 0xf7}) != 0x21 {
		t.Fatal("write command")
	}
}
