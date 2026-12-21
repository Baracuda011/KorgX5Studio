//go:build !windows

package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// JSON command bridge for the native macOS frontend. No network or external services.
func runCore(args []string) (any, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("usage: inspect PATH | convert PATH CHANNEL SELECTION | split PATH | requests CHANNEL | test-requests CHANNEL | test-result CHANNEL HEARD IDENTITY MODE | send-result LISTENED EXPECTED CONFIRMED REFUSED | inspect-backup PATH | build-backup PATH SELECTION | build-restore PATH SELECTION CHANNEL | check-restore READ_PATH SELECTION PATH")
	}
	switch args[0] {
	case "inspect":
		raw, e := readLegacy(args[1])
		if e != nil {
			return nil, e
		}
		p, c := soundNames(raw)
		return map[string]any{"programs": p, "combinations": c}, nil
	case "requests":
		ch, e := strconv.Atoi(args[1])
		if e != nil || ch < 1 || ch > 16 {
			return nil, fmt.Errorf("Invalid MIDI channel")
		}
		var items []map[string]any
		for _, d := range dumpItems {
			items = append(items, map[string]any{"name": d.name, "message": d.message(ch), "reply": d.reply, "bytes": d.wireSize(), "optional": d.optional})
		}
		return map[string]any{"items": items, "help": noReplyHelp}, nil
	case "test-requests":
		ch, e := strconv.Atoi(args[1])
		if e != nil || ch < 1 || ch > 16 {
			return nil, fmt.Errorf("Invalid MIDI channel")
		}
		return map[string]any{"messages": testRequests(ch), "wait": testStepMS}, nil
	case "test-result": // replies in hexadecimal, empty when missing
		if len(args) != 5 {
			return nil, fmt.Errorf("expected channel, heard and two replies")
		}
		ch, e := strconv.Atoi(args[1])
		if e != nil {
			return nil, e
		}
		var replies [2][]byte
		for i := range replies {
			m, e := hex.DecodeString(args[3+i])
			if e != nil {
				return nil, e
			}
			if isTestReply(i, m) {
				replies[i] = m
			}
		}
		ok, result := testResult(ch, replies[0], replies[1], args[2] == "1")
		return map[string]any{"ok": ok, "result": result}, nil
	case "send-result":
		if len(args) != 5 {
			return nil, fmt.Errorf("expected four numbers")
		}
		var n [4]int
		for i := range n {
			v, e := strconv.Atoi(args[1+i])
			if e != nil {
				return nil, e
			}
			n[i] = v
		}
		return map[string]any{"result": sendResult(n[0] == 1, n[1], n[2], n[3])}, nil
	case "inspect-backup":
		k, e := readDump(args[1])
		if e != nil {
			return nil, e
		}
		p, c := soundNames(k.legacyLayout())
		return map[string]any{"programs": p, "combinations": c, "multi": k.hasMulti(), "global": k.hasGlobal()}, nil
	case "build-backup":
		if len(args) != 3 {
			return nil, fmt.Errorf("expected path and selection")
		}
		s, e := parseBackupBits(args[2])
		if e != nil {
			return nil, e
		}
		k, e := readDump(args[1])
		if e != nil {
			return nil, e
		}
		out, e := buildBackup(k, s)
		if e != nil {
			return nil, e
		}
		return map[string]any{"data": out}, nil
	case "build-restore":
		if len(args) != 4 {
			return nil, fmt.Errorf("expected path, selection and channel")
		}
		s, e := parseBackupBits(args[2])
		if e != nil {
			return nil, e
		}
		ch, e := strconv.Atoi(args[3])
		if e != nil {
			return nil, e
		}
		k, e := readDump(args[1])
		if e != nil {
			return nil, e
		}
		m, e := restoreMessages(k, s, ch)
		if e != nil {
			return nil, e
		}
		return map[string]any{"messages": m, "ackCodes": ackCodes(m), "pause": restorePauseMS, "incomplete": restoreIncomplete, "unchecked": restoreUnchecked}, nil
	case "check-restore":
		if len(args) != 4 {
			return nil, fmt.Errorf("expected two paths and selection")
		}
		s, e := parseBackupBits(args[2])
		if e != nil {
			return nil, e
		}
		got, e := readDump(args[1])
		if e != nil {
			return nil, e
		}
		want, e := readDump(args[3])
		if e != nil {
			return nil, e
		}
		ok, result := restoreResult(compareRestore(want, got, s))
		return map[string]any{"ok": ok, "result": result}, nil
	case "convert":
		if len(args) != 4 || len(args[3]) != 201 {
			return nil, fmt.Errorf("expected channel and 201 selection bits")
		}
		ch, e := strconv.Atoi(args[2])
		if e != nil {
			return nil, e
		}
		s, e := parseBits(args[3])
		if e != nil {
			return nil, e
		}
		raw, e := readLegacy(args[1])
		if e != nil {
			return nil, e
		}
		out, e := convertSelection(raw, ch, s)
		if e != nil {
			return nil, e
		}
		path, e := saveUnique(args[1], out)
		if e != nil {
			return nil, e
		}
		return map[string]any{"path": path, "bytes": len(out)}, nil
	case "split":
		if !strings.HasSuffix(strings.ToLower(args[1]), ".syx") {
			return nil, fmt.Errorf("select a .syx file")
		}
		info, e := os.Stat(args[1])
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() || info.Size() > maxTransfer {
			return nil, fmt.Errorf("unsupported file")
		}
		data, e := os.ReadFile(args[1])
		if e != nil {
			return nil, e
		}
		m, e := splitSysEx(data)
		if e != nil {
			return nil, e
		}
		found, problems := checkDump(m)
		return map[string]any{"messages": m, "bytes": len(data), "ackCodes": ackCodes(m), "found": found, "problems": problems}, nil
	default:
		return nil, fmt.Errorf("unknown command")
	}
}
func ackCodes(m [][]byte) []int {
	codes := make([]int, len(m))
	for i, msg := range m {
		codes[i] = int(expectedAck(msg))
	}
	return codes
}
func parseBackupBits(bits string) (s backupSelection, e error) {
	if len(bits) != 203 {
		return s, fmt.Errorf("expected 203 selection bits")
	}
	s.soundSelection, e = parseBits(bits[:201])
	s.Multi, s.Global = bits[201] == '1', bits[202] == '1'
	return s, e
}
func soundNames(raw []byte) (programs, combinations []string) {
	for i := 0; i < 100; i++ {
		programs = append(programs, soundName(raw, banks[2], i))
		combinations = append(combinations, soundName(raw, banks[1], i))
	}
	return
}

// parseBits reads 100 programs, 100 combinations and the drum pair.
func parseBits(bits string) (s soundSelection, e error) {
	for i, b := range bits {
		if b != '0' && b != '1' {
			return s, fmt.Errorf("invalid selection bit")
		}
		v := b == '1'
		if i < 100 {
			s.Programs[i] = v
		} else if i < 200 {
			s.Combinations[i-100] = v
		} else {
			s.DrumPair = v
		}
	}
	return s, nil
}
func readDump(path string) (keyboardDump, error) {
	info, e := os.Stat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > maxTransfer {
		return nil, fmt.Errorf("Unsupported file")
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	return parseBackup(data)
}
func main() {
	result, e := runCore(os.Args[1:])
	if e != nil {
		result = map[string]string{"error": e.Error()}
	}
	if e = json.NewEncoder(os.Stdout).Encode(result); e != nil {
		os.Exit(1)
	}
}
