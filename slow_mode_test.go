package main

import (
	"bytes"
	"os"
	"testing"
)

func TestSlowModePartsKeepEveryByte(t *testing.T) {
	if slowPartBytes*1000/slowPartPauseMS >= 3125 {
		t.Fatal("slow mode must stay below MIDI cable speed")
	}
	for _, size := range []int{3, 47, 48, 49, 96, 97, 178, 967, 15550, 18750} {
		m := make([]byte, size)
		for i := range m {
			m[i] = byte(i * 7)
		}
		var got []byte
		for len(got) < len(m) {
			part := messagePart(m, len(got), true)
			if len(part) == 0 || len(part) > slowPartBytes {
				t.Fatal("part size", size, len(part))
			}
			got = append(got, part...)
		}
		if !bytes.Equal(got, m) {
			t.Fatal("changed data", size)
		}
		if !bytes.Equal(messagePart(m, 0, false), m) {
			t.Fatal("normal mode must send the whole message", size)
		}
	}
}

func TestCheckDump(t *testing.T) {
	raw, e := os.ReadFile("JayB_X5D.syx")
	if e != nil {
		t.Fatal(e)
	}
	ms, e := splitSysEx(raw)
	if e != nil {
		t.Fatal(e)
	}
	found, problems := checkDump(ms)
	if len(found) != 3 || len(problems) != 0 {
		t.Fatal("complete dump", found, problems)
	}
	for i := range ms {
		code := ms[i][4]
		if code != 0x52 && code != 0x4d && code != 0x4c {
			continue
		}
		// A gap of any length inside the data leaves a correctly framed message.
		for _, lost := range []int{1, 48, 500} {
			short := append(append([]byte(nil), ms[i][:400]...), ms[i][400+lost:]...)
			if _, e := splitSysEx(short); e != nil {
				t.Fatal(e)
			}
			if found, problems := checkDump([][]byte{short}); len(found) != 0 || len(problems) != 1 {
				t.Fatal("lost bytes not reported", lost, found, problems)
			}
		}
	}
	// Other manufacturers and commands have no known size.
	if found, problems := checkDump([][]byte{{0xf0, 0x41, 0x30, 0x36, 0x4c, 0, 0xf7}, {0xf0, 0x42, 0x30, 0x36, 0x4e, 3, 0, 0xf7}, {0xf0, 0x42, 0xf7}}); len(found)+len(problems) != 0 {
		t.Fatal("unexpected result", found, problems)
	}
}
