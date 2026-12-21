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

// These tests send through the real Windows MIDI API, but only to the synthesizer built into Windows.
// They must never open another port: a connected instrument could be overwritten.
// Each test is independent, so they can also run at the same time in separate processes.
func openSynthesizer(t *testing.T) uintptr {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	f, e := os.Create(filepath.Join(t.TempDir(), "session.log"))
	if e != nil {
		t.Fatal(e)
	}
	diagFile, diagPath, diagStart = f, f.Name(), time.Now()
	t.Cleanup(func() { f.Close(); diagFile = nil })
	h := createMainWindow()
	if h == 0 {
		t.Fatal("no window")
	}
	t.Cleanup(func() {
		u.NewProc("DestroyWindow").Call(h)
		u.NewProc("UnregisterClassW").Call(ptr("KorgX5ConverterWindow"), instance)
	})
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
	return port
}

func idle() bool { return !busy() }

func testMessages() (messages [][]byte, total int) {
	for _, size := range []int{8, 967, 3000} {
		m := make([]byte, size)
		m[0], m[1], m[2], m[3], m[size-1] = 0xf0, 0x7d, 0x30, 0x36, 0xf7 // 7D: non-commercial ID, ignored by the synthesizer
		messages = append(messages, m)
		total += size
	}
	return
}

func TestSendThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	messages, total := testMessages()
	for _, slow := range []bool{false, true} {
		start := time.Now()
		beginSend(port, 0, messages, "test", 10, false, false, slow)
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
	// Stop in the middle of a message must leave the driver usable.
	beginSend(port, 0, messages, "test", 10, false, false, true)
	pumpUntil(t, 10*time.Second, func() bool { return outIndex == 2 && outOffset > 500 })
	stopTransfer()
	pumpUntil(t, 10*time.Second, idle)
	if transferLocked || outOffset != 0 || outIndex != 2 {
		t.Fatal("stop", transferLocked, outOffset, outIndex, transferLog.String())
	}
	log, _ := os.ReadFile(diagPath)
	if len(log) > 100_000 {
		t.Fatal("slow mode log too large", len(log))
	}
	t.Logf("log size %d bytes", len(log))
}

// Interruptions in the middle of a message, as when the computer is busy.
func TestInterruptedSendThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	messages, total := testMessages()
	for _, gap := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second} {
		start := time.Now()
		beginSend(port, 0, messages, "test", 10, false, false, true)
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
}

// The requests go to the synthesizer, and a fake keyboard answers in place of the MIDI input.
func TestReadKeyboardThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	replies := fakeKeyboard(t, 4)
	openReplyInput = func(uintptr) error { return nil }
	finished := 0
	onReadDone = func() { finished++ }
	defer func() { openReplyInput, onReadDone = startAckInput, reviewBackup }()
	read := func(answer func(item int) []byte) {
		beginRead(port, 0, 4)
		answered := -1
		pumpUntil(t, 60*time.Second, func() bool {
			if busy() && outSubmitted && outIndex > answered && outIndex < len(dumpItems) && gate.expected == dumpItems[outIndex].reply {
				answered = outIndex
				data := answer(outIndex)
				processAckBytes([]byte{0xfe}) // active sensing before, and inside, a reply
				for len(data) > 0 {
					n := min(len(data), 5000)
					processAckBytes(append(append([]byte(nil), data[:n]...), 0xfe))
					data = data[n:]
				}
			}
			return !busy()
		})
	}
	read(func(i int) []byte { return replies[dumpItems[i].request] })
	dump, e := parseDump(readReplies)
	if e != nil || finished != 1 || reading || !dump.hasMulti() || !dump.hasGlobal() {
		t.Fatal("read", e, finished, transferLog.String())
	}
	refusal := []byte{0xf0, 0x42, 0x33, 0x36, 0x26, 0xf7}
	read(func(i int) []byte {
		if dumpItems[i].optional {
			return refusal
		}
		return replies[dumpItems[i].request]
	})
	if dump, e = parseDump(readReplies); e != nil || finished != 2 || dump.hasMulti() || dump.hasGlobal() {
		t.Fatal("optional parts", e, finished, transferLog.String())
	}
	for name, bad := range map[string][]byte{"refused": refusal, "short": append(append([]byte(nil), replies[dumpItems[1].request][:900]...), replies[dumpItems[1].request][1000:]...)} {

		read(func(i int) []byte {
			if i == 1 {
				return bad
			}
			return replies[dumpItems[i].request]
		})
		if finished != 2 || reading || outIndex != 1 || !strings.Contains(transferLog.String(), "ERROR: Combinations") {
			t.Fatal(name, finished, outIndex, transferLog.String())
		}
	}
}

// Without strict confirmation the replies must never change what is sent, only the result.
func TestReplyListeningThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	defer func() { openReplyInput = startAckInput }()
	openReplyInput = func(uintptr) error { return nil }
	// A drum dump addressed to a Korg: the synthesizer ignores it.
	messages := [][]byte{make([]byte, 967), make([]byte, 967)}
	for _, m := range messages {
		m[0], m[1], m[2], m[3], m[4], m[966] = 0xf0, 0x42, 0x30, 0x36, 0x52, 0xf7
	}
	reply := func(code byte) []byte { return []byte{0xf0, 0x42, 0x30, 0x36, code, 0xf7} }
	transfer := func(want string, replies ...[]byte) {
		beginSend(port, 0, messages, "test", 10, false, true, false)
		start := time.Now()
		pumpUntil(t, 20*time.Second, func() bool { return outWaiting || !busy() })
		for _, r := range replies {
			processAckBytes(r)
		}
		pumpUntil(t, 20*time.Second, idle)
		if transferLocked || replyInput || outIndex != 2 || outBytes != 2*967 || !strings.Contains(transferLog.String(), want) {
			t.Fatal(want, outIndex, transferLog.String())
		}
		t.Logf("%s after %s", want, time.Since(start).Round(time.Millisecond))
	}
	transfer("confirmed all 2", reply(0x23), []byte{0xf0, 0x7e, 0, 6, 2, 0xf7}, reply(0x23))
	transfer("REFUSED 1 of 2", reply(0x24), reply(0x23))
	transfer("no answer from the keyboard")
	openReplyInput = func(uintptr) error { return os.ErrPermission }
	transfer("UNVERIFIED")
}

func TestConnectionTestThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	var last string
	onTestDone = func(_ bool, result string) { last = result }
	openReplyInput = func(uintptr) error { return nil }
	defer func() { openReplyInput, onTestDone = startAckInput, showTest }()
	test := func(want string, answers ...[]byte) {
		last = ""
		beginTest(port, 0, 1)
		answered := -1
		pumpUntil(t, 20*time.Second, func() bool {
			if busy() && outSubmitted && gate.expected != 0 && outIndex > answered && outIndex < len(answers) {
				answered = outIndex
				processAckBytes(answers[outIndex])
			}
			return !busy()
		})
		if linkTest || replyInput || ackMode || !strings.Contains(last, want) {
			t.Fatal(want, last, transferLog.String())
		}
	}
	mode := []byte{0xf0, 0x42, 0x30, 0x36, 0x42, 2, 0, 0, 4, 0xf7}
	test("Connection OK", []byte{0xf0, 0x7e, 0, 6, 2, 0x42, 0x36, 0, 0, 0, 0, 0, 0, 0, 0xf7}, mode)
	test("channel 3", []byte{0xf0, 0x7e, 2, 6, 2, 0x42, 0x36, 0, 0, 0, 0, 0, 0, 0, 0xf7})
	test("The keyboard did not answer")
}

// A fake keyboard answers every step. Nothing may be written unless it answers first, and only a
// comparison with the memory after the transfer counts as success.
func TestRestoreThroughWindowsMIDI(t *testing.T) {
	port := openSynthesizer(t)
	openReplyInput = func(uintptr) error { return nil }
	var good bool
	var last string
	onRestoreDone = func(ok bool, result string) { good, last = ok, result }
	defer func() { openReplyInput, onRestoreDone = startAckInput, showRestore }()
	memory := fakeKeyboard(t, 4)
	_, backup := fakeDump(t, 1) // made on another channel
	damaged := map[byte][]byte{}
	for request, m := range memory {
		damaged[request] = append([]byte(nil), m...)
	}
	damaged[0x1c][8] ^= 1
	sel := backupSelection{Multi: true, Global: true}
	sel.DrumPair = true
	messages, e := restoreMessages(backup, sel, 4)
	if e != nil || len(messages) != 4 {
		t.Fatal(e, len(messages))
	}
	status := func(code byte) []byte { return []byte{0xf0, 0x42, 0x33, 0x36, code, 0xf7} }
	run := func(want string, ok, connected bool, code byte, after map[byte][]byte, chosen backupSelection) {
		good, last = !ok, ""
		written := 0
		beginRestore(&restoreJob{id: port, ch: 4, delayMS: 10, name: "test", dump: backup, sel: chosen, messages: messages})
		answered := -1
		phase := ""
		pumpUntil(t, 60*time.Second, func() bool {
			now := map[bool]string{true: "read", false: "send"}[reading]
			if linkTest {
				now = "test"
			}
			if now != phase {
				phase, answered = now, -1
			}
			if !busy() || !outSubmitted || outIndex <= answered || outIndex >= len(outMessages) {
				return restore == nil
			}
			switch phase {
			case "test":
				if gate.expected != 0 && connected {
					answered = outIndex
					processAckBytes([][]byte{{0xf0, 0x7e, 3, 6, 2, 0x42, 0x36, 0, 0, 0, 0, 0, 0, 0, 0xf7}, {0xf0, 0x42, 0x33, 0x36, 0x42, 2, 0, 0, 4, 0xf7}}[outIndex])
				}
			case "send":
				if outOffset == 0 && outHeader != 0 {
					answered = outIndex
					written++
					processAckBytes(status(code))
				}
			case "read":
				if gate.expected == dumpItems[outIndex].reply {
					answered = outIndex
					processAckBytes(after[dumpItems[outIndex].request])
				}
			}
			return restore == nil
		})
		pumpUntil(t, 10*time.Second, idle)
		if good != ok || !strings.Contains(last, want) || linkTest || reading || replyInput || transferLocked {
			t.Fatal(want, good, last, transferLog.String())
		}
		if !connected && written != 0 {
			t.Fatal("written without a connection")
		}
		t.Log(want)
	}
	run("everything matches the backup", true, true, 0x23, memory, sel)
	run("Nothing was written", false, false, 0x23, memory, sel)
	run("REFUSED", false, true, 0x24, memory, sel)
	sel.Programs[0] = true
	run("Different: Program A00", false, true, 0x23, damaged, sel)
}
