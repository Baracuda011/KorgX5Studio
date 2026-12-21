package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type bank struct {
	name                      string
	code                      byte
	start, end, count, stride int
}

var banks = []bank{{"Drum kits", 0x52, 22, 862, 0, 0}, {"Combinations", 0x4d, 862, 14462, 100, 136}, {"Programs", 0x4c, 14462, 30862, 100, 164}}

func pack7(raw []byte) []byte {
	out := make([]byte, 0, len(raw)+(len(raw)+6)/7)
	for i := 0; i < len(raw); i += 7 {
		pos := len(out)
		out = append(out, 0)
		for j := 0; j < 7 && i+j < len(raw); j++ {
			b := raw[i+j]
			out[pos] |= (b >> 7) << j
			out = append(out, b&127)
		}
	}
	return out
}
func unpack7(p []byte) []byte {
	out := make([]byte, 0, len(p))
	for i := 0; i < len(p); {
		mask := p[i]
		i++
		for j := 0; j < 7 && i < len(p); j++ {
			out = append(out, p[i]|(((mask>>j)&1)<<7))
			i++
		}
	}
	return out
}
func convert(raw []byte, channel int, selected [3]bool) ([]byte, error) {
	if len(raw) != 30891 {
		return nil, fmt.Errorf("Unsupported file size: expected 30,891 bytes; got %d", len(raw))
	}
	if channel < 1 || channel > 16 {
		return nil, fmt.Errorf("Invalid MIDI channel")
	}
	if !selected[0] && !selected[1] && !selected[2] {
		return nil, fmt.Errorf("Select at least one bank")
	}
	for _, s := range banks {
		for n := 0; n < s.count; n++ {
			name := raw[s.start+n*s.stride : s.start+n*s.stride+10]
			printable := false
			for _, b := range name {
				if b >= 32 && b <= 127 {
					printable = true
				} else if b != 0 {
					return nil, fmt.Errorf("Unsupported %s name at slot %d", s.name, n)
				}
			}
			if !printable {
				return nil, fmt.Errorf("Unsupported %s name at slot %d", s.name, n)
			}
		}
	}
	return encodeBanks(raw, channel, selected)
}

// encodeBanks writes full bank messages. Names are not checked: a keyboard may hold names that no editor file would.
func encodeBanks(raw []byte, channel int, selected [3]bool) ([]byte, error) {
	out := make([]byte, 0, 35267)
	for i, s := range banks {
		if !selected[i] {
			continue
		}
		data := raw[s.start:s.end]
		p := pack7(data)
		if !bytes.Equal(data, unpack7(p)) {
			return nil, fmt.Errorf("Internal round-trip validation failed")
		}
		for _, b := range p {
			if b >= 128 {
				return nil, fmt.Errorf("Invalid SysEx byte")
			}
		}
		out = append(out, 0xf0, 0x42, byte(0x2f+channel), 0x36, s.code, 0)
		out = append(out, p...)
		out = append(out, 0xf7)
	}
	return out, nil
}

// The legacy layout is shared by the reference X5 and 05R files.
type soundSelection struct {
	DrumPair               bool
	Programs, Combinations [100]bool
}

func legacyExtension(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".x5") || strings.EqualFold(ext, ".05r")
}
func readLegacy(path string) ([]byte, error) {
	if !legacyExtension(path) {
		return nil, fmt.Errorf("Unsupported extension: select .X5 or .05R")
	}
	info, e := os.Stat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() != 30891 {
		return nil, fmt.Errorf("Unsupported file type or size: %d bytes", info.Size())
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if _, e = convert(raw, 1, [3]bool{true, true, true}); e != nil {
		return nil, e
	}
	return raw, nil
}
func soundName(raw []byte, b bank, slot int) string {
	start := b.start + slot*b.stride
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(raw[start:start+10]), "\x00", " "), "\x7f", "←"))
}
func countSounds(v [100]bool) int {
	n := 0
	for _, x := range v {
		if x {
			n++
		}
	}
	return n
}
func convertSelection(raw []byte, ch int, sel soundSelection) ([]byte, error) {
	// Validate the entire source even for partial exports.
	if _, e := convert(raw, ch, [3]bool{true, true, true}); e != nil {
		return nil, e
	}
	return encodeSelection(raw, ch, sel)
}

// encodeSelection expects a valid channel and a buffer in the legacy layout.
func encodeSelection(raw []byte, ch int, sel soundSelection) ([]byte, error) {
	np, nc := countSounds(sel.Programs), countSounds(sel.Combinations)
	if !sel.DrumPair && np+nc == 0 {
		return nil, fmt.Errorf("Select at least one sound or drum bank")
	}
	// Preserve the previously validated full-bank byte stream whenever possible.
	if (np == 0 || np == 100) && (nc == 0 || nc == 100) {
		return encodeBanks(raw, ch, [3]bool{sel.DrumPair, nc == 100, np == 100})
	}
	var out []byte
	appendMessage := func(code byte, payload ...byte) {
		out = append(out, 0xf0, 0x42, byte(0x2f+ch), 0x36, code)
		out = append(out, payload...)
		out = append(out, 0xf7)
	}
	if sel.DrumPair {
		data, e := encodeBanks(raw, ch, [3]bool{true, false, false})
		if e != nil {
			return nil, e
		}
		out = append(out, data...)
	}
	// Programs first for combinations that refer to them. No slot remapping.
	for _, b := range []struct {
		idx               int
		chosen            [100]bool
		mode, dump, write byte
	}{{2, sel.Programs, 3, 0x40, 0x11}, {1, sel.Combinations, 1, 0x49, 0x1a}} {
		n := countSounds(b.chosen)
		if n == 0 {
			continue
		}
		if n == 100 {
			var mask [3]bool
			mask[b.idx] = true
			data, e := encodeBanks(raw, ch, mask)
			if e != nil {
				return nil, e
			}
			out = append(out, data...)
			continue
		}
		// Edit mode, current edit buffer dump (no bank byte), then write to original slot.
		section := banks[b.idx]
		for slot, yes := range b.chosen {
			if !yes {
				continue
			}
			// A write can change the current front-panel selection; re-enter edit mode for each item.
			appendMessage(0x4e, b.mode, 0)
			start := section.start + slot*section.stride
			data := raw[start : start+section.stride]
			packed := pack7(data)
			if !bytes.Equal(data, unpack7(packed)) {
				return nil, fmt.Errorf("Internal round-trip validation failed")
			}
			appendMessage(b.dump, packed...)
			appendMessage(b.write, 0, byte(slot))
		}
	}
	if _, e := splitSysEx(out); e != nil {
		return nil, e
	}
	return out, nil
}

func saveUnique(source string, data []byte) (string, error) {
	base := strings.TrimSuffix(source, filepath.Ext(source))
	for i := 0; i < 10000; i++ {
		name := base + ".syx"
		if i > 0 {
			name = fmt.Sprintf("%s (%d).syx", base, i)
		}
		f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
		if os.IsExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		n, e := f.Write(data)
		if e == nil && n != len(data) {
			e = fmt.Errorf("Incomplete output write: %d of %d bytes", n, len(data))
		}
		ce := f.Close()
		if e == nil {
			e = ce
		}
		if e != nil {
			os.Remove(name)
			return "", e
		}
		return name, nil
	}
	return "", fmt.Errorf("Too many existing output files")
}

// Process each source independently and continue after errors; no input is ever written.
func convertBatch(paths []string, ch int, selected [3]bool, report func(string, string, int, error)) int {
	success := 0
	for _, p := range paths {
		output, n, e := convertFile(p, ch, selected)
		if e == nil {
			success++
		}
		report(p, output, n, e)
	}
	return success
}
func convertFile(p string, ch int, selected [3]bool) (string, int, error) {
	if !legacyExtension(p) {
		return "", 0, fmt.Errorf("unsupported extension")
	}
	info, e := os.Stat(p)
	if e != nil {
		return "", 0, e
	}
	if !info.Mode().IsRegular() || info.Size() != 30891 {
		return "", 0, fmt.Errorf("unsupported file type or size: %d bytes", info.Size())
	}
	raw, e := os.ReadFile(p)
	if e != nil {
		return "", 0, e
	}
	data, e := convert(raw, ch, selected)
	if e != nil {
		return "", 0, e
	}
	output, e := saveUnique(p, data)
	return output, len(data), e
}

const defaultRequireConfirmation = false

// A successful conversion supplies an absolute directory and, if present, the actual exported file.
func syxDialogSeed(last string) (dir, name string) {
	if last == "" {
		return "", ""
	}
	full, e := filepath.Abs(last)
	if e != nil {
		return "", ""
	}
	dir = filepath.Dir(full)
	if info, e := os.Stat(dir); e != nil || !info.IsDir() {
		return "", ""
	}
	if info, e := os.Stat(full); e == nil && info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(full), ".syx") {
		return dir, full
	}
	return dir, ""
}

func requiresInstrumentReply(enabled bool, expected byte) bool { return enabled && expected != 0 }

const maxTransfer = 16 * 1024 * 1024

func splitSysEx(data []byte) ([][]byte, error) {
	if len(data) == 0 || len(data) > maxTransfer {
		return nil, fmt.Errorf("Empty file or exceeds 16 MiB limit")
	}
	var messages [][]byte
	start := -1
	for i, b := range data {
		if start < 0 {
			if b != 0xf0 {
				return nil, fmt.Errorf("Expected F0 at offset %d", i)
			}
			start = i
			continue
		}
		if b == 0xf7 {
			if i-start < 2 {
				return nil, fmt.Errorf("Empty SysEx message at %d", start)
			}
			if len(messages) >= 10000 {
				return nil, fmt.Errorf("Too many SysEx messages (maximum 10,000)")
			}
			messages = append(messages, data[start:i+1])
			start = -1
			continue
		}
		if b >= 0x80 {
			return nil, fmt.Errorf("Unexpected status byte %02X at offset %d", b, i)
		}
	}
	if start >= 0 {
		return nil, fmt.Errorf("Incomplete SysEx message at offset %d (missing F7)", start)
	}
	return messages, nil
}

// Only commands documented to return a six-byte Korg acknowledgement.
func expectedAck(m []byte) byte {
	if len(m) < 6 || m[0] != 0xf0 || m[1] != 0x42 || m[2] < 0x30 || m[2] > 0x3f || m[3] != 0x36 || m[len(m)-1] != 0xf7 {
		return 0
	}
	switch m[4] {
	case 0x40, 0x49, 0x4c, 0x4d, 0x50, 0x51, 0x52, 0x55, 0x68, 0x4e, 0x41, 0x53:
		return 0x23
	case 0x11, 0x1a:
		return 0x21
	}
	return 0
}

type processingGate struct {
	channel, expected    byte
	driverDone, accepted bool
	failure              byte
}

func (g *processingGate) accept(m []byte) bool {
	if len(m) != 6 || m[0] != 0xf0 || m[1] != 0x42 || m[2] != g.channel || m[3] != 0x36 || m[5] != 0xf7 || g.expected == 0 {
		return false
	}
	if m[4] == g.expected {
		g.accepted = true
		return true
	}
	if m[4] == 0x24 || m[4] == 0x26 || m[4] == 0x22 {
		g.failure = m[4]
		return true
	}
	return false
}
func (g processingGate) ready() bool { return g.driverDone && g.accepted && g.failure == 0 }

const minDelayMS, maxDelayMS = 10, 60000

func parseDelay(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("Enter a pause in milliseconds (10-60000).")
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("Enter a whole number of milliseconds (10-60000).")
		}
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < minDelayMS || n > maxDelayMS {
		return 0, fmt.Errorf("Pause must be between 10 and 60000 milliseconds.")
	}
	return n, nil
}
func stepDelay(n, delta int) int {
	n += delta
	if n < minDelayMS {
		return minDelayMS
	}
	if n > maxDelayMS {
		return maxDelayMS
	}
	return n
}

// Slow interface mode: some cheap USB-MIDI cables lose data when a long message arrives at once.
// 48 MIDI bytes fill exactly one 64-byte USB packet. With the pause, the rate always stays below
// the speed of a MIDI cable (3,125 bytes per second), so the interface never has to store a backlog.
const slowPartBytes, slowPartPauseMS = 48, 25

func messagePart(m []byte, offset int, slow bool) []byte {
	if slow && len(m)-offset > slowPartBytes {
		return m[offset : offset+slowPartBytes]
	}
	return m[offset:]
}

// checkDump compares complete bank dumps with their known size. A cable that loses bytes
// can still produce a correctly framed message, which framing validation cannot detect.
func checkDump(messages [][]byte) (found, problems []string) {
	found, problems = []string{}, []string{}
	for _, m := range messages {
		if len(m) < 6 || m[1] != 0x42 || m[2] < 0x30 || m[2] > 0x3f || m[3] != 0x36 {
			continue
		}
		for _, b := range banks {
			if m[4] != b.code {
				continue
			}
			want := 7 + len(pack7(make([]byte, b.end-b.start)))
			if len(m) == want {
				found = append(found, fmt.Sprintf("%s: complete, %d bytes", b.name, want))
			} else {
				problems = append(problems, fmt.Sprintf("%s: %d bytes instead of %d", b.name, len(m), want))
			}
		}
	}
	return found, problems
}
