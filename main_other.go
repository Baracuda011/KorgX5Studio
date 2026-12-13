//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// JSON command bridge for the native macOS frontend. No network or external services.
func runCore(args []string) (any, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("usage: inspect PATH | convert PATH CHANNEL SELECTION | split PATH")
	}
	switch args[0] {
	case "inspect":
		raw, e := readLegacy(args[1])
		if e != nil {
			return nil, e
		}
		p, c := make([]string, 100), make([]string, 100)
		for i := 0; i < 100; i++ {
			p[i] = soundName(raw, banks[2], i)
			c[i] = soundName(raw, banks[1], i)
		}
		return map[string]any{"programs": p, "combinations": c}, nil
	case "convert":
		if len(args) != 4 || len(args[3]) != 201 {
			return nil, fmt.Errorf("expected channel and 201 selection bits")
		}
		ch, e := strconv.Atoi(args[2])
		if e != nil {
			return nil, e
		}
		var s soundSelection
		for i, b := range args[3] {
			if b != '0' && b != '1' {
				return nil, fmt.Errorf("invalid selection bit")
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
		acks := make([]int, len(m))
		for i, msg := range m {
			acks[i] = int(expectedAck(msg))
		}
		found, problems := checkDump(m)
		return map[string]any{"messages": m, "bytes": len(data), "ackCodes": acks, "found": found, "problems": problems}, nil
	default:
		return nil, fmt.Errorf("unknown command")
	}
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
