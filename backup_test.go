package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// fakeKeyboard answers read requests from a legacy bank, plus invented Multi and Global data.
func fakeKeyboard(t *testing.T, ch int) map[byte][]byte {
	t.Helper()
	raw, e := os.ReadFile("JAYB.X5")
	if e != nil {
		t.Fatal(e)
	}
	replies := map[byte][]byte{}
	for _, d := range dumpItems {
		data := make([]byte, d.raw)
		for i := range data {
			data[i] = byte(i*91 + 7)
		}
		for _, b := range banks {
			if b.code == d.reply {
				copy(data, raw[b.start:b.end])
			}
		}
		m := []byte{0xf0, 0x42, byte(0x2f + ch), 0x36, d.reply}
		if d.header == 6 {
			m = append(m, 0)
		}
		replies[d.request] = append(append(m, pack7(data)...), 0xf7)
	}
	return replies
}
func fakeDump(t *testing.T, ch int) ([][]byte, keyboardDump) {
	t.Helper()
	replies := fakeKeyboard(t, ch)
	var messages [][]byte
	for _, request := range dumpRequests(ch) {
		messages = append(messages, replies[request[4]])
	}
	k, e := parseDump(messages)
	if e != nil {
		t.Fatal(e)
	}
	return messages, k
}
func allSelected() (s backupSelection) {
	s.DrumPair, s.Multi, s.Global = true, true, true
	for i := range s.Programs {
		s.Programs[i], s.Combinations[i] = true, true
	}
	return
}

func TestDumpRequestsMatchManual(t *testing.T) {
	want := []string{"\x0d\x00", "\x1d\x00", "\x1c\x00", "\x06\x00", "\x33\x00", "\x0e\x00"}
	sizes := []int{960, 15543, 18743, 34, 238, 32} // printed on page 173
	for i, m := range dumpRequests(3) {
		if string(m) != "\xf0\x42\x32\x36"+want[i]+"\xf7" {
			t.Fatalf("request %d: % X", i, m)
		}
		if d := dumpItems[i]; d.wireSize() != d.header+sizes[i]+1 {
			t.Fatal(d.name, d.wireSize())
		}
	}
}

func TestFullBackupKeepsReceivedBytes(t *testing.T) {
	for _, ch := range []int{1, 16} {
		messages, k := fakeDump(t, ch)
		got, e := buildBackup(k, allSelected())
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(got, bytes.Join(messages, nil)) {
			t.Fatal("a full backup must contain exactly what the keyboard sent")
		}
	}
}

func TestPartialBackup(t *testing.T) {
	_, k := fakeDump(t, 5)
	raw, _ := os.ReadFile("JAYB.X5")
	var sel backupSelection
	sel.Programs[7], sel.Combinations[99] = true, true
	got, e := buildBackup(k, sel)
	if e != nil {
		t.Fatal(e)
	}
	want, e := convertSelection(raw, 5, sel.soundSelection)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatal("must match the selective export of a file", e)
	}
	got, e = buildBackup(k, backupSelection{Global: true})
	if e != nil || !bytes.Equal(got, k[0x51]) {
		t.Fatal("global only", e)
	}
	if _, e = buildBackup(k, backupSelection{}); e == nil {
		t.Fatal("empty selection accepted")
	}
}

// A keyboard can hold names that would be rejected in a file. They must not prevent a backup.
func TestBackupWithUnusualNames(t *testing.T) {
	replies := fakeKeyboard(t, 1)
	data := unpack7(replies[0x1c][6 : len(replies[0x1c])-1])
	copy(data, make([]byte, 10))
	copy(data[164:], "\x01\xff\x90 \x1f")
	replies[0x1c] = append(append(append([]byte(nil), replies[0x1c][:6]...), pack7(data)...), 0xf7)
	var messages [][]byte
	for _, d := range dumpItems[:3] {
		messages = append(messages, replies[d.request])
	}
	k, e := parseDump(messages) // Multi and Global are optional
	if e != nil || k.hasMulti() || k.hasGlobal() {
		t.Fatal(e)
	}
	sel := allSelected()
	sel.Multi, sel.Global = false, false
	if got, e := buildBackup(k, sel); e != nil || !bytes.Equal(got, bytes.Join(messages, nil)) {
		t.Fatal(e)
	}
	sel.Programs[50] = false
	if _, e := buildBackup(k, sel); e != nil {
		t.Fatal(e)
	}
}

func TestDamagedDumpIsRefused(t *testing.T) {
	messages, _ := fakeDump(t, 1)
	for i, d := range dumpItems {
		for _, lost := range []int{1, 8, 20} {
			bad := append([][]byte(nil), messages...)
			bad[i] = append(append([]byte(nil), messages[i][:10]...), messages[i][10+lost:]...)
			if _, e := parseDump(bad); e == nil || !strings.Contains(e.Error(), d.name) {
				t.Fatal("lost bytes accepted", d.name, lost, e)
			}
		}
		if !d.optional {
			if _, e := parseDump(append(append([][]byte(nil), messages[:i]...), messages[i+1:]...)); e == nil {
				t.Fatal("missing bank accepted", d.name)
			}
		}
	}
}

func TestClassifyReply(t *testing.T) {
	replies := fakeKeyboard(t, 2)
	d := dumpItems[0]
	if match, refused := d.classifyReply(replies[d.request], 2); !match || refused {
		t.Fatal("valid reply")
	}
	for _, m := range [][]byte{replies[dumpItems[1].request], {0xf0, 0x42, 0x31, 0x36, 0x23, 0xf7}, {0xf0, 0x41, 0x31, 0x36, 0x52, 0xf7}} {
		if match, refused := d.classifyReply(m, 2); match || refused {
			t.Fatalf("% X", m[:6])
		}
	}
	if match, _ := d.classifyReply(replies[d.request], 1); match {
		t.Fatal("other channel")
	}
	if _, refused := d.classifyReply([]byte{0xf0, 0x42, 0x31, 0x36, 0x24, 0xf7}, 2); !refused {
		t.Fatal("data load error")
	}
}
