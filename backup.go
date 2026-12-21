package main

import (
	"bytes"
	"fmt"
)

// A dumpItem is one part of the keyboard memory with its documented read request.
// Source: Korg X5D owner's manual, MIDI Data Format, printed pages 171-173.
// Requests never change anything in the keyboard.
type dumpItem struct {
	name           string
	request, reply byte
	header, raw    int  // bytes before the packed data, and size of the unpacked data
	optional       bool // other models of the family may not have it
}

var dumpItems = []dumpItem{
	{"Drum kits", 0x0d, 0x52, 6, 840, false},
	{"Combinations", 0x1d, 0x4d, 6, 13600, false},
	{"Programs", 0x1c, 0x4c, 6, 16400, false},
	{"Multi setup", 0x06, 0x55, 6, 29, true},
	{"Multi setup (expansion)", 0x33, 0x68, 5, 208, true},
	{"Global settings", 0x0e, 0x51, 6, 28, true},
}

func (d dumpItem) message(ch int) []byte {
	return []byte{0xf0, 0x42, byte(0x2f + ch), 0x36, d.request, 0, 0xf7}
}

// wireSize is the exact length of the complete reply.
func (d dumpItem) wireSize() int { return d.header + d.raw + (d.raw+6)/7 + 1 }

// check reports a reply that lost or changed bytes on the way.
func (d dumpItem) check(m []byte) error {
	if len(m) != d.wireSize() {
		return fmt.Errorf("%s: %d bytes instead of %d", d.name, len(m), d.wireSize())
	}
	packed := m[d.header : len(m)-1]
	if d.header == 6 && m[5] != 0 || !bytes.Equal(pack7(unpack7(packed)), packed) {
		return fmt.Errorf("%s: damaged data", d.name)
	}
	return nil
}

// dumpRequests returns the messages that read the whole keyboard memory, in the order of dumpItems.
func dumpRequests(ch int) [][]byte {
	var out [][]byte
	for _, d := range dumpItems {
		out = append(out, d.message(ch))
	}
	return out
}

// classifyReply recognizes the answer to one request on the given channel.
func (d dumpItem) classifyReply(m []byte, ch int) (match, refused bool) {
	if len(m) < 6 || m[0] != 0xf0 || m[1] != 0x42 || m[2] != byte(0x2f+ch) || m[3] != 0x36 || m[len(m)-1] != 0xf7 {
		return false, false
	}
	return m[4] == d.reply, len(m) == 6 && (m[4] == 0x24 || m[4] == 0x26)
}

// keyboardDump holds the complete replies by their function code.
type keyboardDump map[byte][]byte

func parseDump(messages [][]byte) (keyboardDump, error) {
	k := keyboardDump{}
	for _, d := range dumpItems {
		for _, m := range messages {
			if len(m) < 6 || m[1] != 0x42 || m[2]&0xf0 != 0x30 || m[3] != 0x36 || m[4] != d.reply {
				continue
			}
			if e := d.check(m); e != nil {
				return nil, e
			}
			k[d.reply] = m
		}
		if k[d.reply] == nil && !d.optional {
			return nil, fmt.Errorf("%s: not received", d.name)
		}
	}
	return k, nil
}

// legacyLayout puts the sounds into the layout of an X5 / 05R file, so that names and
// selective export work exactly as for a file. The unverified areas stay empty.
func (k keyboardDump) legacyLayout() []byte {
	raw := make([]byte, 30891)
	for _, b := range banks {
		m := k[b.code]
		copy(raw[b.start:b.end], unpack7(m[6:len(m)-1]))
	}
	return raw
}
func (k keyboardDump) hasMulti() bool  { return k[0x55] != nil || k[0x68] != nil }
func (k keyboardDump) hasGlobal() bool { return k[0x51] != nil }

type backupSelection struct {
	soundSelection
	Multi, Global bool
}

// buildBackup writes the selected parts for the same channel the keyboard answered on.
func buildBackup(k keyboardDump, sel backupSelection) ([]byte, error) {
	var out []byte
	if sel.DrumPair || countSounds(sel.Programs)+countSounds(sel.Combinations) > 0 {
		sounds, e := encodeSelection(k.legacyLayout(), int(k[0x4c][2])-0x2f, sel.soundSelection)
		if e != nil {
			return nil, e
		}
		out = append(out, sounds...)
	}
	if sel.Multi {
		out = append(append(out, k[0x55]...), k[0x68]...)
	}
	// Global settings go last, as in the reference bank. They hold tuning, transpose, pedals, scales and curves.
	if sel.Global {
		out = append(out, k[0x51]...)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Select at least one item")
	}
	if _, e := splitSysEx(out); e != nil {
		return nil, e
	}
	return out, nil
}

// noReplyHelp explains the settings that stop a keyboard from answering.
const noReplyHelp = "The keyboard did not answer. " + cableHelp + " Also check the selected MIDI input and output, the MIDI channel (it must match the global channel of the keyboard), and that System Exclusive is enabled (EX: ENA) in the GLOBAL mode of the keyboard."
