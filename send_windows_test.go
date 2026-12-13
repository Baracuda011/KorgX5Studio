package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func pumpUntil(t *testing.T, limit time.Duration, done func() bool) {
	t.Helper()
	var m message
	for end := time.Now().Add(limit); !done(); {
		if time.Now().After(end) {
			t.Fatal("timed out: ", transferLog.String())
		}
		if r, _, _ := u.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r != 0 {
			u.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		} else {
			time.Sleep(time.Millisecond)
		}
	}
}

// Sends through the real Windows MIDI API, but only to the synthesizer built into Windows.
// It must never open another port: a connected instrument could be overwritten.
func TestSendThroughWindowsMIDI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	f, e := os.Create(filepath.Join(t.TempDir(), "session.log"))
	if e != nil {
		t.Fatal(e)
	}
	diagFile, diagPath, diagStart = f, f.Name(), time.Now()
	defer func() { f.Close(); diagFile = nil }()
	h := createMainWindow()
	if h == 0 {
		t.Fatal("no window")
	}
	defer u.NewProc("DestroyWindow").Call(h)
	port, found := uintptr(0), false
	for i, id := range outIDs {
		send.Call(outBox, 0x14e, uintptr(i), 0)
		if strings.HasPrefix(selectedName(outBox), "Microsoft GS Wavetable Synth") {
			port, found = id, true
			break
		}
	}
	if !found {
		t.Skip("Microsoft GS Wavetable Synth is not available")
	}
	// Computers without a sound card, such as the GitHub runner, list the synthesizer but cannot open it.
	probe, e := openMidi("midiOutOpen", port)
	if e != nil {
		t.Skip(e)
	}
	if e = midiCall("midiOutClose", probe); e != nil {
		t.Fatal(e)
	}
	var messages [][]byte
	total := 0
	for _, size := range []int{8, 967, 3000} {
		m := make([]byte, size)
		m[0], m[1], m[2], m[3], m[size-1] = 0xf0, 0x7d, 0x30, 0x36, 0xf7 // 7D: non-commercial ID, ignored by the synthesizer
		messages = append(messages, m)
		total += size
	}
	idle := func() bool { return !busy() }
	for _, slow := range []bool{false, true} {
		start := time.Now()
		beginSend(port, 0, messages, "test", 10, false, slow)
		pumpUntil(t, 30*time.Second, idle)
		elapsed := time.Since(start)
		if transferLocked || outIndex != len(messages) || outBytes != total || outOffset != 0 {
			t.Fatal("incomplete", slow, outIndex, outBytes, total, transferLog.String())
		}
		if slow && elapsed < time.Duration(total)*time.Second/3125 {
			t.Fatal("faster than a MIDI cable", elapsed)
		}
		t.Logf("slow=%t: %d bytes in %s", slow, total, elapsed.Round(time.Millisecond))
	}
	// Interruptions in the middle of a message, as when the computer is busy.
	for _, gap := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second} {
		start := time.Now()
		beginSend(port, 0, messages, "test", 10, false, true)
		for _, at := range []struct{ index, offset int }{{1, 400}, {2, 1500}} {
			pumpUntil(t, 10*time.Second, func() bool { return outIndex == at.index && outOffset > at.offset })
			time.Sleep(gap) // blocks the window thread
		}
		pumpUntil(t, 30*time.Second, idle)
		if transferLocked || outIndex != len(messages) || outBytes != total || outOffset != 0 {
			t.Fatal("interrupted", gap, outIndex, outBytes, total, transferLog.String())
		}
		t.Logf("slow with two interruptions of %s: %d bytes in %s", gap, total, time.Since(start).Round(time.Millisecond))
	}
	// Stop in the middle of a message must leave the driver usable.
	beginSend(port, 0, messages, "test", 10, false, true)
	pumpUntil(t, 10*time.Second, func() bool { return outIndex == 2 && outOffset > 500 })
	stopTransfer()
	pumpUntil(t, 10*time.Second, idle)
	if transferLocked || outOffset != 0 || outIndex != 2 {
		t.Fatal("stop", transferLocked, outOffset, outIndex, transferLog.String())
	}
	log, _ := os.ReadFile(f.Name())
	if len(log) > 200_000 {
		t.Fatal("slow mode log too large", len(log))
	}
	t.Logf("log size %d bytes", len(log))
}
