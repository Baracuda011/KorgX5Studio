package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Never distribute third-party or personal sound banks. Set KORG_REFERENCE_DIR
// to a local folder containing JAYB.X5, JayB_X5D.syx and BOSNA.05R to run real-file tests.
var realReference bool

func TestMain(m *testing.M) {
	dir, e := os.MkdirTemp("", "korg-test-")
	if e != nil {
		panic(e)
	}
	if ref := os.Getenv("KORG_REFERENCE_DIR"); ref != "" {
		ref, e = filepath.Abs(ref)
		if e != nil {
			panic(e)
		}
		for _, name := range []string{"JAYB.X5", "JayB_X5D.syx", "BOSNA.05R"} {
			b, e := os.ReadFile(filepath.Join(ref, name))
			if e != nil {
				panic(e)
			}
			if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
				panic(e)
			}
		}
		realReference = true
	} else {
		raw := make([]byte, 30891)
		for i := range raw {
			raw[i] = byte(i*37 + 13)
		}
		for _, bank := range banks {
			for n := 0; n < bank.count; n++ {
				copy(raw[bank.start+n*bank.stride:], fmt.Sprintf("Sound %03d ", n))
			}
		}
		copy(raw[banks[2].start:], "Juzna Fla.")
		copy(raw[banks[2].start+banks[2].stride:], "Harmonika ")
		copy(raw[banks[1].start:], "Alah str..")
		for _, name := range []string{"JAYB.X5", "BOSNA.05R"} {
			if e = os.WriteFile(filepath.Join(dir, name), raw, 0600); e != nil {
				panic(e)
			}
		}
		syx, e := convert(raw, 1, [3]bool{true, true, true})
		if e != nil {
			panic(e)
		}
		global := append([]byte{0xf0, 0x42, 0x30, 0x36, 0x51, 0}, make([]byte, 32)...)
		global = append(global, 0xf7)
		syx = append(syx, global...)
		if e = os.WriteFile(filepath.Join(dir, "JayB_X5D.syx"), syx, 0600); e != nil {
			panic(e)
		}
	}
	if e = os.Chdir(dir); e != nil {
		panic(e)
	}
	code := m.Run()
	os.Chdir(os.TempDir())
	os.RemoveAll(dir)
	os.Exit(code)
}
