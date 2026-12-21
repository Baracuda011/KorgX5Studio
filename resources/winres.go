//go:build ignore

// Packs the icon and the manifest into resource_windows_amd64.syso, which go build links into the Windows app.
// The manifest enables the current Windows control style and sharp text on high-resolution screens.
// Run from the repository root after changing either file: go run resources/winres.go
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"
)

const (
	rtIcon, rtGroupIcon, rtManifest = 3, 14, 24
	english                         = 0x409
)

type resource struct {
	kind, id uint32
	data     []byte
}

var le = binary.LittleEndian

func main() {
	ico, e := os.ReadFile("resources/app.ico")
	if e != nil {
		log.Fatal(e)
	}
	manifest, e := os.ReadFile("resources/app.manifest")
	if e != nil {
		log.Fatal(e)
	}
	count := int(le.Uint16(ico[4:]))
	group := append([]byte(nil), ico[:6]...)
	var all []resource // sorted by kind, then by id, as the format requires
	for i := 0; i < count; i++ {
		entry := ico[6+16*i:][:16]
		size, offset := le.Uint32(entry[8:]), le.Uint32(entry[12:])
		all = append(all, resource{rtIcon, uint32(i + 1), ico[offset:][:size]})
		group = le.AppendUint16(append(group, entry[:12]...), uint16(i+1))
	}
	all = append(all, resource{rtGroupIcon, 1, group}, resource{rtManifest, 1, manifest})
	if e := os.WriteFile("resource_windows_amd64.syso", object(section(all)), 0644); e != nil {
		log.Fatal(e)
	}
}

// section builds the three directory levels (kind, id, language), the data entries and the data.
// It also returns the places that hold addresses, which the linker has to adjust.
func section(all []resource) (out []byte, relocations []uint32) {
	kinds := [][]resource{}
	for i, r := range all {
		if i == 0 || r.kind != all[i-1].kind {
			kinds = append(kinds, nil)
		}
		kinds[len(kinds)-1] = append(kinds[len(kinds)-1], r)
	}
	directory := func(entries int) {
		out = append(out, make([]byte, 12)...)
		out = le.AppendUint16(le.AppendUint16(out, 0), uint16(entries))
	}
	entry := func(id, offset uint32) { out = le.AppendUint32(le.AppendUint32(out, id), offset) }
	const sub = 0x80000000
	ids := uint32(16 + 8*len(kinds))
	languages := ids
	for _, k := range kinds {
		languages += uint32(16 + 8*len(k))
	}
	entries := languages + uint32(24*len(all))
	data := entries + uint32(16*len(all))
	directory(len(kinds))
	at := ids
	for _, k := range kinds {
		entry(k[0].kind, at|sub)
		at += uint32(16 + 8*len(k))
	}
	n := uint32(0)
	for _, k := range kinds {
		directory(len(k))
		for _, r := range k {
			entry(r.id, (languages+24*n)|sub)
			n++
		}
	}
	for i := range all {
		directory(1)
		entry(english, entries+uint32(16*i))
	}
	at = data
	for _, r := range all {
		relocations = append(relocations, uint32(len(out)))
		out = le.AppendUint32(le.AppendUint32(out, at), uint32(len(r.data)))
		out = append(out, make([]byte, 8)...)
		at += uint32(len(r.data)+7) &^ 7
	}
	for _, r := range all {
		out = append(out, r.data...)
		out = append(out, make([]byte, (8-len(r.data)%8)%8)...)
	}
	return
}

// object wraps the section into a COFF object file for amd64.
func object(data []byte, relocations []uint32) []byte {
	var b bytes.Buffer
	put := func(values ...any) {
		for _, v := range values {
			binary.Write(&b, le, v)
		}
	}
	const start = 20 + 40
	symbols := uint32(start + len(data) + 10*len(relocations))
	put(uint16(0x8664), uint16(1), uint32(0), symbols, uint32(1), uint16(0), uint16(0))
	put([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(len(data)), uint32(start), uint32(start+len(data)), uint32(0), uint16(len(relocations)), uint16(0), uint32(0x40000040))
	b.Write(data)
	for _, r := range relocations {
		put(r, uint32(0), uint16(3)) // address without image base
	}
	put([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), int16(1), uint16(0), uint8(3), uint8(0), uint32(4))
	return b.Bytes()
}
