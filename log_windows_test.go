package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session.log")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	diagFile = f
	diagStart = time.Now()
	diag("API begin %s", "midiOutLongMsg")
	diag("API end result=%d", 0)
	r, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(r), "API begin midiOutLongMsg\r\n") || !strings.Contains(string(r), "API end result=0\r\n") {
		t.Fatal(string(r))
	}
	diagFile.Close()
	diagFile = nil
	diag("safe when unavailable")
}
func TestMessageSummary(t *testing.T) {
	for _, m := range [][]byte{nil, {0xf0, 0x42, 0xf7}, make([]byte, 20000)} {
		s := messageSummary(m)
		if !strings.Contains(s, fmt.Sprintf("bytes=%d", len(m))) || !strings.Contains(s, fmt.Sprintf("sha256=%x", sha256.Sum256(m))) {
			t.Fatal(s)
		}
		if len(s) > 200 {
			t.Fatal("unexpected full payload")
		}
	}
}
