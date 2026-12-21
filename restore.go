package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// A restore writes a backup to the keyboard and then reads the memory again. Only the comparison
// proves that the data arrived; a finished transfer does not.

// parseBackup accepts files that hold complete parts of the memory, each at most once.
func parseBackup(data []byte) (keyboardDump, error) {
	messages, e := splitSysEx(data)
	if e != nil {
		return nil, e
	}
	seen := map[byte]bool{}
	for i, m := range messages {
		known := false
		for _, d := range dumpItems {
			known = known || len(m) > 6 && m[1] == 0x42 && m[2]&0xf0 == 0x30 && m[3] == 0x36 && m[4] == d.reply
		}
		if !known || seen[m[4]] {
			return nil, fmt.Errorf("This file is not a full backup: message %d holds other data. Use Send SYX file to send it unchanged", i+1)
		}
		seen[m[4]] = true
	}
	k, e := parseDump(messages)
	if e != nil {
		return nil, fmt.Errorf("This file is not a full backup. %v", e)
	}
	return k, nil
}

// forChannel addresses the same data to a keyboard on another MIDI channel.
func (k keyboardDump) forChannel(ch int) keyboardDump {
	out := keyboardDump{}
	for code, m := range k {
		c := append([]byte(nil), m...)
		c[2] = byte(0x2f + ch)
		out[code] = c
	}
	return out
}

func restoreMessages(k keyboardDump, sel backupSelection, ch int) ([][]byte, error) {
	if ch < 1 || ch > 16 {
		return nil, fmt.Errorf("Invalid MIDI channel")
	}
	data, e := buildBackup(k.forChannel(ch), sel)
	if e != nil {
		return nil, e
	}
	return splitSysEx(data)
}

// compareRestore lists the selected parts that differ between the backup and the keyboard.
func compareRestore(want, got keyboardDump, sel backupSelection) (problems []string) {
	a, b := want.legacyLayout(), got.legacyLayout()
	if drums := banks[0]; sel.DrumPair && !bytes.Equal(a[drums.start:drums.end], b[drums.start:drums.end]) {
		problems = append(problems, "Drum kits")
	}
	for _, s := range []struct {
		bank   bank
		label  string
		chosen [100]bool
	}{{banks[2], "Program A", sel.Programs}, {banks[1], "Combination ", sel.Combinations}} {
		var slots []string
		for i, yes := range s.chosen {
			at := s.bank.start + i*s.bank.stride
			if yes && !bytes.Equal(a[at:at+s.bank.stride], b[at:at+s.bank.stride]) {
				slots = append(slots, fmt.Sprintf("%s%02d", s.label, i))
			}
		}
		if n := len(slots); n > 5 {
			slots = append(slots[:5], fmt.Sprintf("%d more", n-5))
		}
		problems = append(problems, slots...)
	}
	for _, d := range dumpItems[3:] {
		chosen := sel.Multi
		if d.reply == 0x51 {
			chosen = sel.Global
		}
		if m := want[d.reply]; chosen && m != nil && (got[d.reply] == nil || !bytes.Equal(m[4:], got[d.reply][4:])) {
			problems = append(problems, d.name)
		}
	}
	return
}

func restoreResult(problems []string) (ok bool, result string) {
	if len(problems) == 0 {
		return true, "Restore complete. The app read the keyboard again, and everything matches the backup."
	}
	return false, "The restore finished, but the keyboard does not match the backup. Different: " + strings.Join(problems, ", ") + ". Check that memory protection is off in the GLOBAL mode of the keyboard, turn on Slow mode, and restore the backup again."
}

const restoreIncomplete = "The restore is NOT complete. Restore the backup again before you use the keyboard."
const restoreUnchecked = "The backup was sent, but the app could not read the keyboard again to check it. Check the sounds, or restore the backup again."

// restorePauseMS gives the keyboard time to store a whole bank before the next one arrives.
const restorePauseMS = 1000

// progressPercent estimates the position inside a message from the speed of a MIDI cable,
// because the system reports a message only when it is finished.
func progressPercent(done, current, total int, elapsed time.Duration) int {
	if total <= 0 {
		return 0
	}
	sent := int(elapsed.Seconds() * 3125)
	return (done + min(sent, current*97/100)) * 100 / total
}
