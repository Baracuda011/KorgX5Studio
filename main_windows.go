package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var k = syscall.NewLazyDLL("kernel32.dll")
var g = syscall.NewLazyDLL("gdi32.dll")
var d = syscall.NewLazyDLL("comdlg32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var def = u.NewProc("DefWindowProcW")
var send = u.NewProc("SendMessageW")
var create = u.NewProc("CreateWindowExW")
var setText = u.NewProc("SetWindowTextW")
var msgbox = u.NewProc("MessageBoxW")
var mainwin, instance, font, titleFont, channelBox, results uintptr
var previewActive bool
var sources []string
var lastConvertedSYX string

const appVersion = "0.10.0"

const (
	idChoose  = 101
	wmCreate  = 1
	wmDestroy = 2
	wmCommand = 0x111
	wmSetFont = 0x30
	wsChild   = 0x40000000
	wsVisible = 0x10000000
	wsTab     = 0x10000
)

func ptr(s string) uintptr     { return uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(s))) }
func text(h uintptr, s string) { setText.Call(h, ptr(s)) }
func alert(s string)           { msgbox.Call(mainwin, ptr(s), ptr("Korg X5 Studio"), 0x30) }

// Positions and sizes are written for 96 dpi. px adapts them to the screen, so the text stays sharp.
var dpi = 96
var hints = map[uintptr]bool{} // explanations are gray

func px(v int) uintptr { return uintptr(v * dpi / 96) }
func child(parent uintptr, class, caption string, style, ex uintptr, x, y, w, h, id int) uintptr {
	a, _, _ := create.Call(ex, ptr(class), ptr(caption), style|wsChild|wsVisible, px(x), px(y), px(w), px(h), parent, uintptr(id), instance, 0)
	if a != 0 {
		send.Call(a, wmSetFont, font, 1)
	}
	return a
}
func control(class, caption string, style, ex uintptr, x, y, w, h, id int) uintptr {
	return child(mainwin, class, caption, style, ex, x, y, w, h, id)
}
func hint(parent uintptr, caption string, x, y, w, h int) {
	hints[child(parent, "STATIC", caption, 0, 0, x, y, w, h, 0)] = true
}

// setupLook reads the screen resolution once and creates the fonts.
func setupLook() {
	dc, _, _ := u.NewProc("GetDC").Call(0)
	v, _, _ := g.NewProc("GetDeviceCaps").Call(dc, 88)
	u.NewProc("ReleaseDC").Call(0, dc)
	if v >= 96 {
		dpi = int(v)
	}
	face := func(points int, weight uintptr) uintptr {
		h, _, _ := g.NewProc("CreateFontW").Call(uintptr(-points*dpi/72), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, ptr("Segoe UI"))
		if h == 0 {
			h, _, _ = g.NewProc("GetStockObject").Call(17)
		}
		return h
	}
	font, titleFont = face(9, 400), face(15, 600)
}

// paintText gives labels and read-only text the white background of the window.
func paintText(dc, control uintptr) uintptr {
	if hints[control] {
		g.NewProc("SetTextColor").Call(dc, 0x6a6a6a)
	}
	white, _, _ := u.NewProc("GetSysColor").Call(5)
	g.NewProc("SetBkColor").Call(dc, white)
	brush, _, _ := u.NewProc("GetSysColorBrush").Call(5)
	return brush
}

// openWindow creates a window whose inner area has the given size.
func openWindow(class uintptr, title string, w, h int, owner uintptr) uintptr {
	const style = 0x00ca0000
	area := struct{ L, T, R, B int32 }{0, 0, int32(px(w)), int32(px(h))}
	u.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&area)), style, 0, 0)
	a, _, _ := create.Call(0, class, ptr(title), style, 0x80000000, 0x80000000, uintptr(area.R-area.L), uintptr(area.B-area.T), owner, 0, instance, 0)
	return a
}
func appIcon(size uintptr) uintptr {
	h, _, _ := u.NewProc("LoadImageW").Call(instance, 1, 1, size, size, 0)
	if h == 0 {
		h, _, _ = u.NewProc("LoadIconW").Call(0, 32512)
	}
	return h
}

type wndclass struct {
	Size, Style                                                        uint32
	Proc                                                               uintptr
	ClsExtra, WndExtra                                                 int32
	Instance, Icon, Cursor, Background, MenuName, ClassName, IconSmall uintptr
}
type point struct{ X, Y int32 }
type message struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type ofn struct {
	Size                                             uint32
	Owner, Instance, Filter, CustomFilter            uintptr
	MaxCustomFilter, FilterIndex                     uint32
	File                                             uintptr
	MaxFile                                          uint32
	FileTitle                                        uintptr
	MaxFileTitle                                     uint32
	InitialDir, Title                                uintptr
	Flags                                            uint32
	FileOffset, FileExtension                        uint16
	DefExt, CustomData, Hook, TemplateName, Reserved uintptr
	Reserved2, FlagsEx                               uint32
}

func chooseFiles(ext, title string, multi bool) []string {
	var initialDir, initialName string
	if ext == "syx" && !multi {
		initialDir, initialName = syxDialogSeed(lastConvertedSYX)
		if initialDir != "" {
			diag("Opening SYX dialog folder=%q file=%q", initialDir, initialName)
			selected, handled := openSYXInFolder(title, initialDir, initialName)
			if handled {
				if selected == "" {
					return nil
				}
				return []string{selected}
			}
			diag("Modern file dialog unavailable; falling back to original dialog with explicit path")
		}
	}
	buf := make([]uint16, 65536)
	var initialDirW *uint16
	if initialDir != "" {
		initialDirW = syscall.StringToUTF16Ptr(initialDir)
	}
	if initialName != "" {
		copy(buf, syscall.StringToUTF16(initialName))
	}
	filter := syscall.StringToUTF16("Korg files") // replace terminal NUL with a multi-string filter
	pattern := "*." + ext
	if ext == "legacy" {
		pattern = "*.x5;*.05r"
	}
	filter = append(filter, syscall.StringToUTF16(pattern)...)
	filter = append(filter, 0)
	flags := uint32(0x80000 | 0x1000 | 0x800 | 0x8 | 0x4)
	if multi {
		flags |= 0x200
	}
	f := ofn{Owner: mainwin, Filter: uintptr(unsafe.Pointer(&filter[0])), FilterIndex: 1, File: uintptr(unsafe.Pointer(&buf[0])), MaxFile: uint32(len(buf)), Title: ptr(title), InitialDir: uintptr(unsafe.Pointer(initialDirW)), Flags: flags}
	f.Size = uint32(unsafe.Sizeof(f))
	ok, _, _ := d.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&f)))
	runtime.KeepAlive(buf)
	runtime.KeepAlive(filter)
	runtime.KeepAlive(initialDirW)
	if ok == 0 {
		err, _, _ := d.NewProc("CommDlgExtendedError").Call()
		if err != 0 {
			alert(fmt.Sprintf("File dialog error: 0x%X", err))
		}
		return nil
	}
	var parts []string
	for i := 0; i < len(buf) && buf[i] != 0; {
		j := i
		for j < len(buf) && buf[j] != 0 {
			j++
		}
		parts = append(parts, syscall.UTF16ToString(buf[i:j]))
		i = j + 1
	}
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return parts
	}
	var paths []string
	for _, name := range parts[1:] {
		paths = append(paths, filepath.Join(parts[0], name))
	}
	return paths
}

// IFileOpenDialog: SetFolder explicitly selects the converted file's directory.
// A cancelled dialog is handled, not retried with a second dialog.
type comGUID struct {
	D1     uint32
	D2, D3 uint16
	D4     [8]byte
}

var clsidOpen = comGUID{0xdc1c5a9c, 0xe88a, 0x4dde, [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
var iidOpen = comGUID{0xd57c7288, 0xd4ad, 0x4768, [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
var iidShellItem = comGUID{0x43826d1e, 0xe718, 0x42ee, [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}

//go:uintptrescapes
func comMethod(obj uintptr, index int, args ...uintptr) uintptr {
	vtable := *(*uintptr)(unsafe.Pointer(obj))
	method := *(*uintptr)(unsafe.Pointer(vtable + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(method, append([]uintptr{obj}, args...)...)
	return r
}
func failedHR(r uintptr) bool { return int32(r) < 0 }
func openSYXInFolder(title, dir, name string) (string, bool) {
	ole := syscall.NewLazyDLL("ole32.dll")
	r, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2|4) // STA, disable OLE1 DDE
	if failedHR(r) {
		diag("File dialog CoInitializeEx HRESULT=0x%08X", uint32(r))
		return "", false
	}
	defer ole.NewProc("CoUninitialize").Call()
	var dialog uintptr
	r, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsidOpen)), 0, 1, uintptr(unsafe.Pointer(&iidOpen)), uintptr(unsafe.Pointer(&dialog)))
	if failedHR(r) || dialog == 0 {
		diag("File dialog CoCreateInstance HRESULT=0x%08X", uint32(r))
		return "", false
	}
	defer comMethod(dialog, 2)
	var folder uintptr
	dirW := syscall.StringToUTF16Ptr(dir)
	r, _, _ = shell.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(dirW)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder)))
	runtime.KeepAlive(dirW)
	if failedHR(r) || folder == 0 {
		diag("File dialog folder HRESULT=0x%08X", uint32(r))
		return "", false
	}
	defer comMethod(folder, 2)
	if r = comMethod(dialog, 12, folder); failedHR(r) {
		diag("File dialog SetFolder HRESULT=0x%08X", uint32(r))
		return "", false
	}
	var opts uint32
	if r = comMethod(dialog, 10, uintptr(unsafe.Pointer(&opts))); failedHR(r) {
		return "", false
	}
	// FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_FILEMUSTEXIST | FOS_NOCHANGEDIR
	if r = comMethod(dialog, 9, uintptr(opts|0x40|0x800|0x1000|0x8)); failedHR(r) {
		return "", false
	}
	label, pattern := syscall.StringToUTF16Ptr("SysEx files (*.syx)"), syscall.StringToUTF16Ptr("*.syx")
	filter := struct{ Label, Pattern *uint16 }{label, pattern}
	r = comMethod(dialog, 4, 1, uintptr(unsafe.Pointer(&filter)))
	runtime.KeepAlive(filter)
	if failedHR(r) {
		return "", false
	}
	if r = comMethod(dialog, 5, 1); failedHR(r) {
		return "", false
	}
	titleW := syscall.StringToUTF16Ptr(title)
	r = comMethod(dialog, 17, uintptr(unsafe.Pointer(titleW)))
	runtime.KeepAlive(titleW)
	if failedHR(r) {
		return "", false
	}
	if name != "" {
		fileW := syscall.StringToUTF16Ptr(filepath.Base(name))
		r = comMethod(dialog, 15, uintptr(unsafe.Pointer(fileW)))
		runtime.KeepAlive(fileW)
		if failedHR(r) {
			return "", false
		}
	}
	r = comMethod(dialog, 3, mainwin)
	if uint32(r) == 0x800704c7 {
		return "", true
	}
	if failedHR(r) {
		diag("File dialog Show HRESULT=0x%08X", uint32(r))
		return "", false
	}
	var item uintptr
	if r = comMethod(dialog, 20, uintptr(unsafe.Pointer(&item))); failedHR(r) || item == 0 {
		alert("Could not obtain the selected file.")
		return "", true
	}
	defer comMethod(item, 2)
	var path uintptr
	if r = comMethod(item, 5, 0x80058000, uintptr(unsafe.Pointer(&path))); failedHR(r) || path == 0 {
		alert("Could not obtain the selected file path.")
		return "", true
	}
	defer ole.NewProc("CoTaskMemFree").Call(path)
	chars := make([]uint16, 0, 260)
	for i := 0; i < 32768; i++ {
		v := *(*uint16)(unsafe.Pointer(path + uintptr(i)*2))
		if v == 0 {
			return syscall.UTF16ToString(chars), true
		}
		chars = append(chars, v)
	}
	alert("Selected file path is too long.")
	return "", true
}

// Retrieve all paths from Windows Explorer, using Unicode and the exact reported length.
func droppedPaths(drop uintptr) []string {
	defer shell.NewProc("DragFinish").Call(drop)
	query := shell.NewProc("DragQueryFileW")
	n, _, _ := query.Call(drop, 0xffffffff, 0, 0)
	var paths []string
	for i := uintptr(0); i < n; i++ {
		size, _, _ := query.Call(drop, i, 0, 0)
		if size == 0 || size > 32767 {
			diag("Drop: unreadable path index=%d length=%d", i, size)
			continue
		}
		b := make([]uint16, size+1)
		got, _, _ := query.Call(drop, i, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		if got == size {
			paths = append(paths, syscall.UTF16ToString(b))
		} else {
			diag("Drop: path read failed index=%d", i)
		}
		runtime.KeepAlive(b)
	}
	return paths
}
func onDrop(drop uintptr) {
	paths := droppedPaths(drop)
	if busy() || previewActive {
		alert("Finish the current operation before dropping files.")
		return
	}
	if len(paths) == 0 {
		return
	}
	sources = paths
	diag("Explorer drop: %d paths", len(paths))
	run()
}
func choose() {
	paths := chooseFiles("legacy", "Select original Korg X5 or 05R files", true)
	if len(paths) == 0 {
		return
	}
	sources = paths
	run()
}
func run() {
	if previewActive || busy() {
		return
	}
	if len(sources) == 0 {
		alert("Select at least one X5 or 05R file first.")
		return
	}
	idx, _, _ := send.Call(channelBox, 0x147, 0, 0)
	ch := int(idx) + 1
	if ch < 1 || ch > 16 {
		alert("Select a valid MIDI channel.")
		return
	}
	previewActive = true
	defer func() { previewActive = false }()
	resetLog()
	success, skipped, failed := 0, 0, 0
	paths := append([]string(nil), sources...)
	logLine("Reviewing %d file(s). Outputs beside originals.", len(paths))
	for i, p := range paths {
		raw, e := readLegacy(p)
		if e != nil {
			failed++
			logLine("ERROR: %s: %v", p, e)
			continue
		}
		sel, action := reviewLegacy(p, raw, i+1, len(paths))
		if action == 2 {
			skipped += len(paths) - i
			logLine("Remaining batch cancelled.")
			break
		}
		if action != 1 {
			skipped++
			logLine("Skipped: %s", p)
			continue
		}
		data, e := convertSelection(raw, ch, sel)
		if e != nil {
			failed++
			logLine("ERROR: %s: %v", p, e)
			continue
		}
		output, e := saveUnique(p, data)
		if e != nil {
			failed++
			logLine("ERROR: %s: %v", p, e)
			continue
		}
		success++
		lastConvertedSYX = output
		diag("Latest converted SYX path=%q", output)
		logLine("OK: %s | %d bytes | channel %d | Programs %d | Combinations %d | Drum pair %t", output, len(data), ch, countSounds(sel.Programs), countSounds(sel.Combinations), sel.DrumPair)
		u.NewProc("UpdateWindow").Call(results)
	}
	logLine("Converted %d of %d files (%d skipped, %d failed).", success, len(paths), skipped, failed)
}

// Native modal preview with one checkbox per named sound. The drum dump is an indivisible bank.
var reviewWin, reviewList uintptr
var reviewAction int
var reviewRaw []byte
var reviewTitle string
var reviewClass *uint16

// A keyboard backup uses the same window with extra rows after the 201 sound rows.
var reviewKind int
var reviewExtras []string

const (
	reviewFile = iota
	reviewSave
	reviewRestore
)

type reviewText struct{ hint, column, note1, note2, action, cancel, caption, partial string }

var reviewTexts = []reviewText{
	{"Choose the sounds to convert. All are selected initially; use Clear all to start fresh.", "Original memory slot and sound name",
		"Global and Multi settings of the file are not converted. The original file is not changed.", "Sounds keep their memory slots. Combinations may need their programs and drum kits.",
		"Convert selected", "Skip file", "Selective export", "Partial export contains edit-mode and write commands for original slots. Back up the keyboard and do not play or change modes during transfer. Use processing confirmation if the instrument returns replies. Unselected slots are not written. Combinations may sound different without their source programs/drums. Continue?"},
	{"Choose what to save. Everything is selected initially; use Clear all to start fresh.", "Keyboard memory slot and sound name",
		"Nothing was changed on the keyboard. The GM sounds are fixed and need no backup.", "Combinations need their programs and drum kits. For a safe backup, keep everything selected.",
		"Save selected...", "Cancel", "Partial backup", "This backup will contain only some of the programs or combinations. When you send it back, each selected sound is written to its original slot and the others stay unchanged. Combinations may sound different without their programs and drum kits. Continue?"},
	{"Choose what to restore. Everything is selected initially; use Clear all to start fresh.", "Memory slot and sound name in the backup",
		"Selected items replace what is now in the same slots of the keyboard.", "Combinations need their programs and drum kits. To get the whole backup, keep everything selected.",
		"Restore selected...", "Cancel", "Partial restore", "Only some of the programs or combinations will be restored, one by one, to their original slots. The others stay as they are now on the keyboard. Combinations may sound different without their programs and drum kits. Do not play or press buttons during the transfer. Continue?"},
}

var reviewExtraResult []bool

func reviewRows() int { return 201 + len(reviewExtras) }

// LVITEMW prefix plus trailing fields; only text/state is requested.
type lvItem struct {
	Mask               uint32
	Item, Sub          int32
	State, StateMask   uint32
	Text               uintptr
	TextMax, Image     int32
	Param              uintptr
	Indent, Group      int32
	Columns            uint32
	PColumns, PFormats uintptr
	GroupIndex         int32
}
type lvColumn struct {
	Mask, Format                                                   uint32
	Width                                                          int32
	Text                                                           uintptr
	TextMax, Sub, Image, Order, MinWidth, DefaultWidth, IdealWidth int32
}

func reviewControl(class, caption string, style, ex uintptr, x, y, w, h, id int) uintptr {
	return child(reviewWin, class, caption, style, ex, x, y, w, h, id)
}
func setReviewCheck(i int, yes bool) {
	state := uint32(0x1000)
	if yes {
		state = 0x2000
	}
	item := lvItem{State: state, StateMask: 0xf000}
	send.Call(reviewList, 0x102b, uintptr(i), uintptr(unsafe.Pointer(&item)))
	runtime.KeepAlive(&item)
}
func getReviewCheck(i int) bool {
	v, _, _ := send.Call(reviewList, 0x102c, uintptr(i), 0xf000)
	return v&0xf000 == 0x2000
}
func reviewRange(start, end int, yes bool) {
	for i := start; i < end; i++ {
		setReviewCheck(i, yes)
	}
}
func toggleReviewRange(start, end int) {
	all := true
	for i := start; i < end; i++ {
		if !getReviewCheck(i) {
			all = false
			break
		}
	}
	reviewRange(start, end, !all)
}
func reviewSelection() soundSelection {
	var sel soundSelection
	sel.DrumPair = getReviewCheck(0)
	for i := 0; i < 100; i++ {
		sel.Programs[i] = getReviewCheck(i + 1)
		sel.Combinations[i] = getReviewCheck(i + 101)
	}
	return sel
}
func reviewInsert(i int, label string) bool {
	item := lvItem{Mask: 1, Item: int32(i), Text: ptr(label)}
	v, _, _ := send.Call(reviewList, 0x104d, 0, uintptr(unsafe.Pointer(&item)))
	runtime.KeepAlive(&item)
	return int32(v) == int32(i)
}
func reviewProc(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case wmCreate:
		reviewWin = h
		words := reviewTexts[reviewKind]
		reviewControl("STATIC", reviewTitle, 0x4000, 0, 20, 14, 660, 20, 0) // long names are shortened
		hint(h, words.hint, 20, 38, 660, 20)
		reviewControl("BUTTON", "Select all", wsTab, 0, 20, 66, 110, 28, 301)
		reviewControl("BUTTON", "Clear all", wsTab, 0, 138, 66, 110, 28, 302)
		reviewControl("BUTTON", "Toggle programs", wsTab, 0, 256, 66, 140, 28, 303)
		reviewControl("BUTTON", "Toggle combinations", wsTab, 0, 404, 66, 160, 28, 304)
		reviewList = reviewControl("SysListView32", "", wsTab|1|4|8, 0x200, 20, 104, 660, 390, 305)
		if reviewList == 0 {
			return ^uintptr(0)
		}
		send.Call(reviewList, 0x1036, 0x24, 0x24) // full-row selection and checkboxes
		col := lvColumn{Mask: 6, Width: int32(px(620)), Text: ptr(words.column)}
		v, _, _ := send.Call(reviewList, 0x1061, 0, uintptr(unsafe.Pointer(&col)))
		runtime.KeepAlive(&col)
		if int32(v) == -1 {
			return ^uintptr(0)
		}
		if !reviewInsert(0, "Drum kits 1 + 2 (both together; 60 entries each)") {
			return ^uintptr(0)
		}
		for i := 0; i < 100; i++ {
			if !reviewInsert(i+1, fmt.Sprintf("Program A%02d  |  %s", i, soundName(reviewRaw, banks[2], i))) {
				return ^uintptr(0)
			}
		}
		for i := 0; i < 100; i++ {
			if !reviewInsert(i+101, fmt.Sprintf("Combination %02d  |  %s", i, soundName(reviewRaw, banks[1], i))) {
				return ^uintptr(0)
			}
		}
		for i, label := range reviewExtras {
			if !reviewInsert(i+201, label) {
				return ^uintptr(0)
			}
		}
		reviewRange(0, reviewRows(), true)
		hint(h, words.note1, 20, 502, 660, 20)
		hint(h, words.note2, 20, 522, 660, 20)
		reviewControl("BUTTON", words.action, wsTab|1, 0, 20, 552, 180, 34, 306)
		reviewControl("BUTTON", words.cancel, wsTab, 0, 212, 552, 120, 34, 307)
		if reviewKind == reviewFile {
			reviewControl("BUTTON", "Cancel batch", wsTab, 0, 344, 552, 140, 34, 308)
		}
		return 0
	case 0x138:
		return paintText(w, l)
	case wmCommand:
		switch w & 0xffff {
		case 301:
			reviewRange(0, reviewRows(), true)
		case 302:
			reviewRange(0, reviewRows(), false)
		case 303:
			toggleReviewRange(1, 101)
		case 304:
			toggleReviewRange(101, 201)
		case 306:
			sel := reviewSelection()
			extras, anyExtra := make([]bool, len(reviewExtras)), false
			for i := range extras {
				extras[i] = getReviewCheck(i + 201)
				anyExtra = anyExtra || extras[i]
			}
			if !anyExtra && !sel.DrumPair && countSounds(sel.Programs)+countSounds(sel.Combinations) == 0 {
				msgbox.Call(h, ptr("Select at least one item."), ptr("Nothing selected"), 0x30)
				return 0
			}
			np, nc := countSounds(sel.Programs), countSounds(sel.Combinations)
			if (np > 0 && np < 100) || (nc > 0 && nc < 100) {
				if r, _, _ := msgbox.Call(h, ptr(reviewTexts[reviewKind].partial), ptr(reviewTexts[reviewKind].caption), 0x34); r != 6 {
					return 0
				}
			}
			reviewResult = sel
			reviewExtraResult = extras
			reviewAction = 1
			u.NewProc("DestroyWindow").Call(h)
		case 307:
			reviewAction = 0
			u.NewProc("DestroyWindow").Call(h)
		case 308:
			reviewAction = 2
			u.NewProc("DestroyWindow").Call(h)
		}
		return 0
	case 0x10:
		reviewAction = 0
		u.NewProc("DestroyWindow").Call(h)
		return 0
	case wmDestroy:
		reviewWin = 0
		return 0
	}
	r, _, _ := def.Call(h, uintptr(m), w, l)
	return r
}

var reviewResult soundSelection

func reviewLegacy(path string, raw []byte, i, n int) (soundSelection, int) {
	reviewKind, reviewExtras = reviewFile, nil
	return openReview(raw, fmt.Sprintf("File %d of %d: %s  |  %d bytes", i, n, filepath.Base(path), len(raw)))
}

// openReview expects sounds in the legacy layout.
func openReview(raw []byte, title string) (soundSelection, int) {
	reviewRaw = raw
	reviewTitle = title
	reviewAction = 0
	reviewResult = soundSelection{}
	reviewExtraResult = nil
	if reviewClass == nil {
		reviewClass = syscall.StringToUTF16Ptr("KorgX5SoundReview")
		cursor, _, _ := u.NewProc("LoadCursorW").Call(0, 32512)
		wc := wndclass{Proc: syscall.NewCallback(reviewProc), Instance: instance, Icon: appIcon(px(32)), IconSmall: appIcon(px(16)), Cursor: cursor, Background: 6, ClassName: uintptr(unsafe.Pointer(reviewClass))}
		wc.Size = uint32(unsafe.Sizeof(wc))
		r, _, _ := u.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
		if r == 0 {
			reviewClass = nil
			alert("Cannot register preview window.")
			return reviewResult, 2
		}
	}
	enable(mainwin, false)
	h := openWindow(uintptr(unsafe.Pointer(reviewClass)), "Choose sounds", 700, 602, mainwin)
	if h == 0 {
		enable(mainwin, true)
		alert("Cannot open sound selection window.")
		return reviewResult, 2
	}
	u.NewProc("ShowWindow").Call(h, 5)
	u.NewProc("UpdateWindow").Call(h)
	var m message
	for reviewWin != 0 {
		r, _, _ := u.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			reviewAction = 2
			if r == 0 {
				u.NewProc("PostQuitMessage").Call(m.WParam)
			}
			break
		}
		if handled, _, _ := u.NewProc("IsDialogMessageW").Call(h, uintptr(unsafe.Pointer(&m))); handled == 0 {
			u.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			u.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	enable(mainwin, true)
	u.NewProc("SetActiveWindow").Call(mainwin)
	reviewRaw = nil
	return reviewResult, reviewAction
}
func wndproc(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case wmCreate:
		mainwin = h
		send.Call(control("STATIC", "Korg X5 Studio", 0, 0, 18, 8, 400, 30, 0), wmSetFont, titleFont, 1)
		hint(h, "Back up, restore and convert the sounds of the Korg X5D. Works offline.", 20, 40, 660, 20)
		setupMidiUI()
		control("STATIC", "Activity", 0, 0, 20, 484, 300, 18, 0)
		results = control("EDIT", "", wsTab|0x4|0x40|0x800|0x200000, 0x200, 16, 504, 688, 112, 0)
		hint(h, "Version "+appVersion, 20, 630, 300, 20)
		control("BUTTON", "Open log folder", wsTab, 0, 564, 624, 140, 28, idOpenLog)
		shell.NewProc("DragAcceptFiles").Call(mainwin, 1)
		refreshPorts()
		if diagFile == nil {
			alert("Diagnostic log could not be opened: " + diagError)
		} else {
			diag("Diagnostic log: %s", diagPath)
		}
		return 0
	case 0x138: // WM_CTLCOLORSTATIC
		return paintText(w, l)
	case 0x233: // WM_DROPFILES
		onDrop(w)
		return 0
	case wmCommand:
		if previewActive {
			return 0
		}
		switch w & 0xffff {
		case idChoose:
			if !busy() {
				choose()
			}
		case idRefresh:
			if !busy() {
				refreshPorts()
			}
		case idSend:
			if !busy() {
				startSend()
			}
		case idReceive:
			if !busy() {
				startReceive()
			}
		case idBackup:
			if !busy() {
				startBackup()
			}
		case idRestore:
			if !busy() {
				startRestore()
			}
		case idTest:
			if !busy() {
				startTest()
			}
		case idStop:
			stopTransfer()
		case idOpenLog:
			openLogFolder()
		case idSave:
			if !busy() {
				saveCapture()
			}
		}
		return 0
	case 0x3c1, 0x3c2, 0x3c7, 0x3c8:
		diag("MIDI callback %s handle=0x%X param=0x%X", callbackName(m), w, l)
		return 0
	case 0x3c3: // MM_MIM_DATA: a short message, for example a key
		testHeard = true
		return 0
	case 0x3c4, 0x3c6:
		diag("MIDI callback %s handle=0x%X header=0x%X", callbackName(m), w, l)
		onInput(m, w, l)
		return 0
	case 0x3c9:
		if !quietPart() {
			diag("MIDI callback %s handle=0x%X header=0x%X", callbackName(m), w, l)
		}
		onOutput(w, l)
		return 0
	case 0x113:
		onTimer(w)
		return 0
	case 0x10:
		if previewActive {
			return 0
		}
		if captureReady && !busy() && !confirm("Close without saving the received SysEx data?") {
			return 0
		}
		if busy() {
			alert("Stop the current transfer before closing.")
			return 0
		}
	case wmDestroy:
		shell.NewProc("DragAcceptFiles").Call(h, 0)
		diag("Window destroyed")
		u.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	a, _, _ := def.Call(h, uintptr(m), w, l)
	return a
}
func main() {
	runtime.LockOSThread()
	initDiag()
	defer func() {
		if r := recover(); r != nil {
			diag("PANIC: %v", r)
			if diagFile != nil {
				diagFile.Close()
			}
			panic(r)
		}
		diag("Application exit")
		if diagFile != nil {
			diagFile.Close()
		}
	}()
	h := createMainWindow()
	if h == 0 {
		return
	}
	u.NewProc("ShowWindow").Call(h, 5)
	u.NewProc("UpdateWindow").Call(h)
	var m message
	for {
		r, _, _ := u.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		handled, _, _ := u.NewProc("IsDialogMessageW").Call(h, uintptr(unsafe.Pointer(&m)))
		if handled == 0 {
			u.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			u.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}

// createMainWindow builds the hidden main window with all controls. It returns 0 after showing an error.
func createMainWindow() uintptr {
	// Register the native up-down window class before constructing the UI.
	icc := struct{ Size, Classes uint32 }{8, 0x31} // ICC_UPDOWN_CLASS | ICC_LISTVIEW_CLASSES | ICC_PROGRESS_CLASS
	ok, _, _ := syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&icc)))
	runtime.KeepAlive(&icc)
	if ok == 0 {
		diag("InitCommonControlsEx failed for up-down control")
	}
	instance, _, _ = k.NewProc("GetModuleHandleW").Call(0)
	setupLook()
	cursor, _, _ := u.NewProc("LoadCursorW").Call(0, 32512)
	name := syscall.StringToUTF16Ptr("KorgX5ConverterWindow")
	wc := wndclass{Proc: syscall.NewCallback(wndproc), Instance: instance, Icon: appIcon(px(32)), Cursor: cursor, Background: 6, ClassName: uintptr(unsafe.Pointer(name)), IconSmall: appIcon(px(16))}
	wc.Size = uint32(unsafe.Sizeof(wc))
	a, _, _ := u.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if a == 0 {
		alert("Could not register application window.")
		return 0
	}
	h := openWindow(uintptr(unsafe.Pointer(name)), "Korg X5 Studio", 720, 662, 0)
	runtime.KeepAlive(name)
	if h == 0 {
		alert("Could not create application window.")
	}
	return h
}

// A .syx file is a concatenation of complete SysEx messages. No implicit editing.
const (
	idRefresh   = 201
	idSend      = 202
	idReceive   = 203
	idStop      = 204
	idSave      = 205
	idDelaySpin = 206
	idBackup    = 207
	idOpenLog   = 208
	idTest      = 211
	idRestore   = 212
)

var mm = syscall.NewLazyDLL("winmm.dll")
var inBox, outBox, delayBox, sendButton, receiveButton, backupButton, restoreButton, testButton, stopButton, saveButton, refreshButton uintptr
var delaySpin uintptr
var delaySpinReady bool
var inIDs, outIDs []uintptr
var hIn, hOut uintptr
var inBuffers map[uintptr]bool // true while queued to the driver
var capture []byte
var captureBad, captureStopping, captureReady bool
var outMessages [][]byte
var outIndex, outBytes int
var outOffset int // bytes of the current message already sent; only slow mode splits messages
var slowMode bool
var slowCheck uintptr
var captureProblems string
var outHeader uintptr
var outStopping, outSubmitted bool
var sendDelay time.Duration
var transferLog strings.Builder
var transferLocked bool // unsafe driver state: require closing and restarting, never reuse native buffers
var inDeadline time.Time
var ackCheck uintptr
var ackMode bool
var gate processingGate
var ackBytes []byte
var confirmedCount int
var ackDeadline time.Time

// Without strict confirmation the app still listens when an input is selected. Replies never change
// how the file is sent; they only tell at the end whether the keyboard received it.
var replyInput bool // the input is open for replies, not for a capture
var refusedCount int
var outWaiting bool // everything is sent, late replies may still arrive

// The connection test uses the same transport.
var linkTest, testHeard bool
var testChannel int
var testReplies [2][]byte
var onTestDone = showTest

// A restore is a connection test, then the transfer, then a reading that is compared with the backup.
type restoreJob struct {
	id, inputID uintptr
	ch, delayMS int
	slow, sent  bool
	name        string
	dump        keyboardDump
	sel         backupSelection
	messages    [][]byte
}

var restore *restoreJob
var onRestoreDone = showRestore

// The progress bar estimates the position inside the current message.
var statusLabel, progressBar uintptr
var partStart time.Time

// Reading the keyboard sends one request at a time and waits for its reply, with the same
// transport and reply input as a confirmed send.
var reading, readDone bool
var readChannel int
var readReplies [][]byte
var openReplyInput, onReadDone = startAckInput, reviewBackup

type midiHeader struct {
	Data             uintptr
	Length, Recorded uint32
	User             uintptr
	Flags            uint32
	Next, Reserved   uintptr
	Offset           uint32
	ReservedArray    [8]uintptr
}

func hdr(p uintptr) *midiHeader     { return (*midiHeader)(unsafe.Pointer(p)) }
func nativeAlloc(n uintptr) uintptr { p, _, _ := k.NewProc("GlobalAlloc").Call(0x40, n); return p }
func nativeFree(p uintptr) {
	if p != 0 {
		k.NewProc("GlobalFree").Call(p)
	}
}
func newHeader(n int) uintptr {
	p := nativeAlloc(unsafe.Sizeof(midiHeader{}))
	if p == 0 {
		return 0
	}
	q := nativeAlloc(uintptr(n))
	if q == 0 {
		nativeFree(p)
		return 0
	}
	hdr(p).Data = q
	hdr(p).Length = uint32(n)
	return p
}
func freeHeader(p uintptr) { nativeFree(hdr(p).Data); nativeFree(p) }
func nativeData(p uintptr, n int) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(hdr(p).Data)), n)
}

// A slow transfer has hundreds of parts per bank. Only the first part of a message is logged in detail;
// every log entry is flushed to disk, and errors are always logged.
func quietPart() bool { return outOffset > 0 }
func midiCall(name string, args ...uintptr) error {
	if !quietPart() {
		diag("API begin %s args=%#x", name, args)
	}
	start := time.Now()
	r, _, _ := mm.NewProc(name).Call(args...)
	elapsed := time.Since(start)
	if r != 0 {
		errorText := midiErrorText(name, r)
		diag("API end %s result=%d (0x%X) elapsed=%s error=%q", name, r, r, elapsed, errorText)
		return fmt.Errorf("%s: Windows MIDI error %d (%s)", name, r, errorText)
	}
	if !quietPart() {
		diag("API end %s result=0 elapsed=%s", name, elapsed)
	}
	return nil
}
func openMidi(name string, id uintptr) (uintptr, error) {
	p := nativeAlloc(unsafe.Sizeof(uintptr(0)))
	if p == 0 {
		return 0, fmt.Errorf("Memory allocation failed")
	}
	defer nativeFree(p)
	if e := midiCall(name, p, id, mainwin, 0, 0x10000); e != nil {
		return 0, e
	}
	h := *(*uintptr)(unsafe.Pointer(p))
	diag("Opened %s port_id=%d handle=0x%X callback_window=0x%X", name, id, h, mainwin)
	return h, nil
}
func headerCall(name string, h, p uintptr) error {
	if quietPart() {
		return midiCall(name, h, p, unsafe.Sizeof(midiHeader{}))
	}
	diag("Header before %s ptr=0x%X data=0x%X length=%d recorded=%d flags=0x%X size=%d", name, p, hdr(p).Data, hdr(p).Length, hdr(p).Recorded, hdr(p).Flags, unsafe.Sizeof(midiHeader{}))
	e := midiCall(name, h, p, unsafe.Sizeof(midiHeader{}))
	diag("Header after %s ptr=0x%X length=%d recorded=%d flags=0x%X", name, p, hdr(p).Length, hdr(p).Recorded, hdr(p).Flags)
	return e
}
func logLine(f string, args ...any) {
	diag(f, args...)
	if transferLog.Len() > 24000 {
		transferLog.Reset()
		transferLog.WriteString("Earlier activity omitted.\r\n")
	}
	fmt.Fprintf(&transferLog, f+"\r\n", args...)
	text(results, transferLog.String())
	send.Call(results, 0xb1, ^uintptr(0), ^uintptr(0))
	send.Call(results, 0xb7, 0, 0)
}
func resetLog()  { transferLog.Reset(); diag("--- New activity ---") }
func busy() bool { return hIn != 0 || hOut != 0 }
func enable(h uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	u.NewProc("EnableWindow").Call(h, v)
}
func updateButtons() {
	idle := !busy() && !transferLocked
	enable(sendButton, idle && len(outIDs) > 0)
	enable(receiveButton, idle && len(inIDs) > 0)
	enable(backupButton, idle && len(inIDs) > 0 && len(outIDs) > 0)
	enable(restoreButton, idle && len(inIDs) > 0 && len(outIDs) > 0)
	enable(testButton, idle && len(inIDs) > 0 && len(outIDs) > 0)
	enable(refreshButton, idle)
	enable(inBox, idle)
	enable(outBox, idle)
	enable(delayBox, idle)
	enable(delaySpin, idle && delaySpinReady)
	enable(ackCheck, idle)
	enable(slowCheck, idle)
	enable(stopButton, busy() && !captureStopping && !outStopping)
	enable(saveButton, !busy() && captureReady)
	showProgress()
}

// showProgress says in plain words what is going on.
func showProgress() {
	status, percent := "Ready.", 0
	switch {
	case transferLocked:
		status = "Close the app and start it again."
	case hOut != 0 && len(outMessages) > 0:
		size := func(i int) int {
			if reading {
				return dumpItems[i].wireSize()
			}
			return len(outMessages[i])
		}
		done, total, current := 0, 0, 0
		for i := range outMessages {
			if i < outIndex {
				done += size(i)
			} else if i == outIndex {
				current = size(i)
			}
			total += size(i)
		}
		elapsed := time.Since(partStart)
		if slowMode && outOffset > 0 {
			elapsed = time.Duration(outOffset) * time.Second / 3125
		}
		percent = progressPercent(done, current, total, elapsed)
		switch {
		case restore != nil && linkTest:
			status, percent = "Step 1 of 3: checking the connection...", 0
		case restore != nil && reading:
			status = "Step 3 of 3: reading the keyboard to check the result..."
		case restore != nil:
			status = "Step 2 of 3: writing the backup. Do not touch the keyboard."
		case linkTest:
			status, percent = "Testing the connection. Press a few keys on the keyboard.", 0
		case reading:
			status = "Reading the keyboard. Do not play or press its buttons."
		default:
			status = "Sending. Do not play or press buttons on the keyboard."
		}
	case hIn != 0:
		status = "Receiving. Start the data dump on the keyboard."
	}
	if selectedText(statusLabel) != status {
		text(statusLabel, status)
	}
	send.Call(progressBar, 0x402, uintptr(percent), 0)
	if !busy() {
		killTimer(14)
	}
}
func selectedText(h uintptr) string {
	var b [256]uint16
	u.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}
func setupMidiUI() {
	control("BUTTON", "Connection", 7, 0, 16, 66, 688, 128, 0)
	control("STATIC", "MIDI output (to keyboard)", 0, 0, 32, 92, 170, 20, 0)
	outBox = control("COMBOBOX", "", wsTab|3|0x200000, 0, 206, 88, 330, 220, 0)
	refreshButton = control("BUTTON", "Refresh", wsTab, 0, 548, 87, 140, 27, idRefresh)
	control("STATIC", "MIDI input (from keyboard)", 0, 0, 32, 126, 170, 20, 0)
	inBox = control("COMBOBOX", "", wsTab|3|0x200000, 0, 206, 122, 330, 220, 0)
	testButton = control("BUTTON", "Test connection", wsTab, 0, 548, 121, 140, 27, idTest)
	control("STATIC", "MIDI channel", 0, 0, 32, 160, 170, 20, 0)
	channelBox = control("COMBOBOX", "", wsTab|3|0x200000, 0, 206, 156, 70, 250, 0)
	for i := 1; i <= 16; i++ {
		send.Call(channelBox, 0x143, 0, ptr(fmt.Sprint(i)))
	}
	send.Call(channelBox, 0x14e, 0, 0)
	hint(mainwin, "Must match the global channel of the keyboard.", 290, 160, 380, 20)

	control("BUTTON", "Whole keyboard", 7, 0, 16, 200, 338, 104, 0)
	backupButton = control("BUTTON", "Back up keyboard...", wsTab, 0, 32, 222, 148, 34, idBackup)
	restoreButton = control("BUTTON", "Restore backup...", wsTab, 0, 190, 222, 148, 34, idRestore)
	hint(mainwin, "Saves the whole memory to a file, or writes a backup to the keyboard and checks it.", 32, 262, 310, 36)

	control("BUTTON", "Sound banks", 7, 0, 366, 200, 338, 104, 0)
	control("BUTTON", "Convert X5 / 05R...", wsTab, 0, 382, 222, 148, 34, idChoose)
	sendButton = control("BUTTON", "Send SYX file...", wsTab, 0, 540, 222, 148, 34, idSend)
	hint(mainwin, "Converts old banks to .syx files. You can also drop .X5 and .05R files on this window.", 382, 262, 310, 36)

	control("BUTTON", "Transfer options", 7, 0, 16, 310, 688, 98, 0)
	slowCheck = control("BUTTON", "Slow mode (Roland UM-ONE, inexpensive cables)", wsTab|3, 0, 32, 334, 324, 22, 210)
	ackCheck = control("BUTTON", "Wait for Korg confirmation of each message", wsTab|3, 0, 32, 368, 324, 22, 209)
	control("STATIC", "Pause between messages", 0, 0, 382, 336, 150, 20, 0)
	delayBox = control("EDIT", "250", wsTab|0x2000|0x80, 0x200, 540, 332, 90, 24, 0)
	setupDelaySpin()
	control("STATIC", "ms", 0, 0, 638, 336, 40, 20, 0)
	receiveButton = control("BUTTON", "Receive manually", wsTab, 0, 382, 366, 148, 28, idReceive)
	saveButton = control("BUTTON", "Save received...", wsTab, 0, 540, 366, 148, 28, idSave)

	statusLabel = control("STATIC", "Ready.", 0, 0, 20, 418, 530, 20, 0)
	progressBar = control("msctls_progress32", "", 0, 0, 16, 444, 534, 16, 0)
	stopButton = control("BUTTON", "Stop", wsTab, 0, 564, 432, 140, 34, idStop)
	if defaultRequireConfirmation {
		send.Call(ackCheck, 0xf1, 1, 0)
	} else {
		send.Call(ackCheck, 0xf1, 0, 0)
	}
}

// WinMM device names: both capability structures begin with MID/PID/version and 32 UTF-16 chars.
func portNames(input bool, box uintptr) []uintptr {
	pre := "midiOut"
	size := uintptr(84)
	if input {
		pre = "midiIn"
		size = 76
	}
	send.Call(box, 0x14b, 0, 0)
	n, _, _ := mm.NewProc(pre + "GetNumDevs").Call()
	diag("Enumerate %s: count=%d", pre, n)
	var ids []uintptr
	for i := uintptr(0); i < n; i++ {
		var caps [128]byte
		r, _, _ := mm.NewProc(pre+"GetDevCapsW").Call(i, uintptr(unsafe.Pointer(&caps[0])), size)
		if r != 0 {
			diag("%sGetDevCapsW id=%d result=%d", pre, i, r)
			continue
		}
		name := syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&caps[8])), 32))
		diag("Port %s id=%d name=%q caps=%x", pre, i, name, caps[:size])
		send.Call(box, 0x143, 0, ptr(fmt.Sprintf("%s [%d]", name, i)))
		ids = append(ids, i)
	}
	if len(ids) == 1 {
		send.Call(box, 0x14e, 0, 0)
	}
	return ids
}
func refreshPorts() {
	inIDs = portNames(true, inBox)
	outIDs = portNames(false, outBox)
	resetLog()
	logLine("Found %d MIDI output(s) and %d input(s). Select the interface of the keyboard in both lists.", len(outIDs), len(inIDs))
	updateButtons()
}
func selectedName(box uintptr) string {
	n, _, _ := send.Call(box, 0x147, 0, 0)
	var b [256]uint16
	send.Call(box, 0x148, n, uintptr(unsafe.Pointer(&b[0])))
	return syscall.UTF16ToString(b[:])
}
func selectedPort(box uintptr, ids []uintptr) (uintptr, bool) {
	n, _, _ := send.Call(box, 0x147, 0, 0)
	if n >= uintptr(len(ids)) {
		return 0, false
	}
	return ids[n], true
}
func setTimer(id, ms uintptr) {
	r, _, e := u.NewProc("SetTimer").Call(mainwin, id, ms, 0)
	if !quietPart() || r == 0 {
		diag("SetTimer id=%d ms=%d result=%d last_error=%v", id, ms, r, e)
	}
}
func killTimer(id uintptr) { u.NewProc("KillTimer").Call(mainwin, id) }
func confirm(s string) bool {
	r, _, _ := msgbox.Call(mainwin, ptr(s), ptr("Korg X5 Studio"), 0x34|0x100)
	return r == 6
}
func lockTransfer(e error) {
	transferLocked = true
	hIn = 0
	hOut = 0
	killTimer(10)
	killTimer(11)
	killTimer(12)
	killTimer(13)
	ackMode = false
	replyInput = false
	outWaiting = false
	reading = false
	linkTest = false
	restore = nil
	logLine("Driver cleanup failed: %v. Close and restart the application before another transfer.", e)
	updateButtons()
}

func readDelay() (int, error) {
	n, _, _ := u.NewProc("GetWindowTextLengthW").Call(delayBox)
	if n > 64 {
		return 0, fmt.Errorf("Pause must be between 10 and 60000 milliseconds.")
	}
	var b [65]uint16
	u.NewProc("GetWindowTextW").Call(delayBox, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return parseDelay(syscall.UTF16ToString(b[:]))
}

// Use the native Windows up-down control attached to the numeric edit.
// A single acceleration entry keeps the increment fixed at 10 ms.
func setupDelaySpin() {
	const (
		udsSetBuddyInt = 0x0002
		udsAlignRight  = 0x0004
		udsArrowKeys   = 0x0020
		udsNoThousands = 0x0080
		udmSetBuddy    = 0x0469
		udmSetAccel    = 0x046b
		udmSetRange32  = 0x046f
		udmSetPos32    = 0x0471
	)
	delaySpin = control("msctls_updown32", "", udsSetBuddyInt|udsAlignRight|udsArrowKeys|udsNoThousands, 0, 612, 332, 18, 24, idDelaySpin)
	if delaySpin == 0 {
		diag("Could not create native transfer delay spinner; manual input remains available")
		alert("Could not create the transfer delay arrows. Manual input is still available.")
		return
	}
	send.Call(delaySpin, udmSetBuddy, delayBox, 0)
	send.Call(delaySpin, udmSetRange32, minDelayMS, maxDelayMS)
	accel := struct{ Seconds, Increment uint32 }{0, 10}
	ok, _, _ := send.Call(delaySpin, udmSetAccel, 1, uintptr(unsafe.Pointer(&accel)))
	runtime.KeepAlive(&accel)
	send.Call(delaySpin, udmSetPos32, 0, 250)
	diag("Transfer delay spinner initialized: min=%d max=%d default=250 step=10 acceleration_set=%t", minDelayMS, maxDelayMS, ok != 0)
	delaySpinReady = ok != 0
	if !delaySpinReady {
		enable(delaySpin, false)
		alert("Could not configure the transfer delay step. Please use manual input.")
	}
}
func startSend() {
	diag("Send button pressed")
	if transferLocked {
		return
	}
	id, ok := selectedPort(outBox, outIDs)
	if !ok {
		diag("Send aborted: no output selected")
		alert("Select a MIDI output first.")
		return
	}
	delayMS, delayErr := readDelay()
	if delayErr != nil {
		diag("Send aborted: invalid delay: %v", delayErr)
		alert(delayErr.Error())
		return
	}
	paths := chooseFiles("syx", "Select a SysEx file to send", false)
	if len(paths) != 1 {
		diag("Send cancelled at file selection")
		return
	}
	info, e := os.Stat(paths[0])
	if e != nil || info.Size() > maxTransfer {
		diag("Send aborted: stat error=%v or oversized file", e)
		alert("Cannot read file or exceeds 16 MiB limit.")
		return
	}
	raw, e := os.ReadFile(paths[0])
	if e != nil {
		alert(e.Error())
		return
	}
	diag("File selected name=%q bytes=%d sha256=%x output=%q port_id=%d delay_ms=%d", filepath.Base(paths[0]), len(raw), sha256.Sum256(raw), selectedName(outBox), id, delayMS)
	messages, e := splitSysEx(raw)
	if e != nil {
		diag("Send aborted: invalid SysEx: %v", e)
		alert(e.Error())
		return
	}
	check, _, _ := send.Call(ackCheck, 0xf0, 0, 0)
	verify := check == 1
	inputID, listen := selectedPort(inBox, inIDs)
	if verify {
		if !listen {
			alert("Select the MIDI input from your Korg for processing confirmation.")
			return
		}
		for i, m := range messages {
			if expectedAck(m) == 0 {
				alert(fmt.Sprintf("Message %d does not have a documented Korg processing confirmation. To send unchanged without verification, explicitly uncheck the confirmation option.", i+1))
				return
			}
		}
	}
	slow, _, _ := send.Call(slowCheck, 0xf0, 0, 0)
	verifyNote := "Korg confirmation is OFF. Transfer proceeds after Windows completes each message and the configured delay. Instrument acceptance is NOT verified."
	if listen {
		verifyNote = "Korg confirmation is OFF. The transfer does not wait for the keyboard, but the app listens and tells you at the end if the keyboard answered."
	}
	if verify {
		verifyNote = "Korg confirmation is ON. Transfer stops on a missing or rejected expected reply."
	}
	if _, problems := checkDump(messages); len(problems) > 0 {
		verifyNote = "WARNING: this file looks damaged or incomplete. " + strings.Join(problems, "; ") + ".\n\n" + verifyNote
	}
	if !confirm(fmt.Sprintf("Send %s (%d bytes, %d messages) to %s?\n\nThis may overwrite sounds and other settings on the selected MIDI device. Make a backup first. The file is sent unchanged, including its original MIDI channel and commands.\n\n%s", filepath.Base(paths[0]), len(raw), len(messages), selectedName(outBox), verifyNote)) {
		return
	}
	beginSend(id, inputID, messages, filepath.Base(paths[0]), delayMS, verify, listen, slow == 1)
}

// beginSend starts a transfer that the user has already confirmed.
func beginSend(id, inputID uintptr, messages [][]byte, name string, delayMS int, verify, listen, slow bool) {
	if restore == nil || linkTest {
		resetLog()
	}
	diag("Send confirmed: %d messages; strict Korg confirmation=%t; slow mode=%t", len(messages), verify, slow)
	total := 0
	for i, m := range messages {
		total += len(m)
		diag("File message %d/%d %s", i+1, len(messages), messageSummary(m))
	}
	sendDelay = time.Duration(delayMS) * time.Millisecond
	h, e := openMidi("midiOutOpen", id)
	if e != nil {
		logLine("%v", e)
		transferEnded()
		return
	}
	hOut = h
	setTimer(14, 200)
	ackMode = verify
	replyInput = verify || listen
	confirmedCount, refusedCount, outWaiting = 0, 0, false
	gate = processingGate{}
	ackBytes = nil
	if ackMode {
		if e := openReplyInput(inputID); e != nil {
			logLine("Cannot start confirmation input: %v. Nothing sent.", e)
			finishOutput()
			return
		}
		if !reading && !linkTest {
			logLine("Korg processing confirmation enabled: %s", selectedName(inBox))
		}
	} else if replyInput {
		if e := openReplyInput(inputID); e != nil {
			logLine("Cannot listen for replies: %v. Sending without them.", e)
			replyInput = hIn != 0 // a partly opened input is closed at the end
		} else {
			logLine("Listening for replies: %s", selectedName(inBox))
		}
	} else {
		logLine("No MIDI input selected: the app cannot check if the keyboard receives the data.")
	}
	outMessages = messages
	outIndex = 0
	outBytes = 0
	outOffset = 0
	slowMode = slow
	outStopping = false
	if reading {
		logLine("Reading the keyboard on MIDI channel %d. Do not play or press its buttons.", readChannel)
	} else if linkTest {
		logLine("Testing the connection. Press a few keys on the keyboard now...")
	} else {
		logLine("Sending %s: %d messages, %d bytes; pause %d ms.", name, len(messages), total, delayMS)
	}
	if slowMode {
		logLine("Slow mode: %d-byte parts. A full bank file takes up to a minute.", slowPartBytes)
	}
	updateButtons()
	sendNext()
}
func sendNext() {
	if hOut == 0 || outStopping {
		return
	}
	if outIndex == len(outMessages) {
		if reading {
			readDone = true
			logLine("Reading finished. Nothing was changed on the keyboard.")
		} else if linkTest {
			readDone = true
		} else if ackMode {
			logLine("Finished: Korg confirmed processing of %d/%d messages (%d bytes).", confirmedCount, len(outMessages), outBytes)
		} else {
			expected := expectedReplies(outMessages)
			if replyInput && !outWaiting && confirmedCount+refusedCount < expected {
				outWaiting = true
				logLine("Everything is sent. Waiting for the keyboard's answer...")
				setTimer(13, 5000)
				return
			}
			logLine("Finished: %d messages, %d bytes submitted to the MIDI driver. %s", outIndex, outBytes, sendResult(replyInput, expected, confirmedCount, refusedCount))
			if restore != nil {
				restore.sent = refusedCount == 0
			}
		}
		finishOutput()
		return
	}
	m := outMessages[outIndex]
	if outOffset == 0 {
		partStart = time.Now()
		if ackMode {
			gate = processingGate{channel: m[2], expected: expectedAck(m)}
			if reading {
				gate.expected = dumpItems[outIndex].reply
			} else if linkTest {
				gate.expected = 0xff // any value: isTestReply decides
			}
			ackBytes = nil
		}
		diag("Begin output message %d/%d %s", outIndex+1, len(outMessages), messageSummary(m))
	}
	fail := finishOutput
	if outOffset > 0 {
		fail = stopOutput // ends the message that is already partly sent
	}
	part := messagePart(m, outOffset, slowMode)
	p := newHeader(len(part))
	if p == 0 {
		logLine("Memory allocation failed.")
		fail()
		return
	}
	copy(nativeData(p, len(part)), part)
	if e := headerCall("midiOutPrepareHeader", hOut, p); e != nil {
		freeHeader(p)
		logLine("%v", e)
		fail()
		return
	}
	outHeader = p
	outSubmitted = false
	if e := headerCall("midiOutLongMsg", hOut, p); e != nil {
		logLine("%v", e)
		stopOutput()
		return
	}
	outSubmitted = true
	// Physical DIN MIDI runs at 3125 bytes/sec; generous deadline for slow drivers.
	setTimer(10, uintptr(10000+len(part)*2))
	if outOffset == 0 {
		diag("midiOutLongMsg accepted by API; waiting for MM_MOM_DONE; Korg confirmation enabled=%t", ackMode)
		if reading {
			logLine("Reading %s, about %d s...", dumpItems[outIndex].name, dumpItems[outIndex].wireSize()/3125+1)
		} else if !linkTest {
			logLine("Queued message %d/%d (%d bytes).", outIndex+1, len(outMessages), len(m))
		}
	}
}
func onOutput(h, p uintptr) {
	if hOut == 0 || h != hOut || p != outHeader || p == 0 {
		diag("Ignoring unmatched output callback: expected handle=0x%X header=0x%X", hOut, outHeader)
		return
	}
	if !quietPart() {
		diag("Output done message=%d flags=0x%X length=%d", outIndex+1, hdr(p).Flags, hdr(p).Length)
	}
	killTimer(10)
	if e := headerCall("midiOutUnprepareHeader", hOut, p); e != nil {
		lockTransfer(e)
		return
	}
	freeHeader(p)
	outHeader = 0
	if outStopping {
		finishOutput()
		return
	}
	m := outMessages[outIndex]
	before := outOffset
	outOffset += len(messagePart(m, outOffset, slowMode))
	if outOffset < len(m) {
		if q := len(m) / 4; len(m) > 4000 && outOffset/q > before/q {
			logLine("Message %d/%d: %d%%", outIndex+1, len(outMessages), outOffset/q*25)
		}
		setTimer(11, slowPartPauseMS)
		return
	}
	outOffset = 0
	outBytes += len(m)
	diag("Completed driver buffer %d; cumulative bytes=%d", outIndex+1, outBytes)
	if requiresInstrumentReply(ackMode, gate.expected) {
		gate.driverDone = true
		if gate.ready() {
			advanceOutput()
		} else {
			if !reading && !linkTest {
				logLine("PROCESSING: waiting for Korg confirmation of message %d/%d...", outIndex+1, len(outMessages))
			}
			wait := 15 * time.Second
			if linkTest {
				wait = testStepMS * time.Millisecond
			}
			ackDeadline = time.Now().Add(wait)
			setTimer(13, uintptr(wait/time.Millisecond))
		}
	} else {
		advanceOutput()
	}
}
func advanceOutput() {
	killTimer(13)
	if requiresInstrumentReply(ackMode, gate.expected) {
		if !reading && !linkTest {
			confirmedCount++
			logLine("Korg confirmed message %d/%d (0x%02X).", outIndex+1, len(outMessages), gate.expected)
		}
		gate = processingGate{}
	}
	outIndex++
	if outIndex == len(outMessages) {
		sendNext()
	} else {
		setTimer(11, uintptr(sendDelay/time.Millisecond))
	}
}
func startAckInput(id uintptr) error {
	h, e := openMidi("midiInOpen", id)
	if e != nil {
		return e
	}
	hIn = h
	captureStopping = false
	inBuffers = make(map[uintptr]bool)
	for i := 0; i < 4; i++ {
		p := newHeader(65536)
		if p == 0 {
			return fmt.Errorf("Memory allocation failed")
		}
		if e := headerCall("midiInPrepareHeader", hIn, p); e != nil {
			freeHeader(p)
			return e
		}
		inBuffers[p] = false
		if e := headerCall("midiInAddBuffer", hIn, p); e != nil {
			return e
		}
		inBuffers[p] = true
	}
	return midiCall("midiInStart", hIn)
}
func processAckBytes(data []byte) {
	for _, b := range data {
		if b == 0xf0 {
			ackBytes = append(ackBytes[:0], b)
			continue
		}
		if len(ackBytes) == 0 {
			continue
		}
		if b >= 0xf8 {
			continue
		} // real-time bytes are not part of SysEx
		ackBytes = append(ackBytes, b)
		if b == 0xf7 {
			diag("Instrument reply %s", messageSummary(ackBytes))
			if reading {
				onReadReply(append([]byte(nil), ackBytes...))
			} else if linkTest {
				onTestReply(append([]byte(nil), ackBytes...))
			} else if !ackMode {
				onLateReply(replyStatus(ackBytes))
			} else if !outStopping && outSubmitted && gate.accept(ackBytes) {
				if gate.failure != 0 {
					logLine("Korg rejected message %d (0x%02X). Transfer stopped.", outIndex+1, gate.failure)
					stopOutput()
				} else if gate.ready() {
					advanceOutput()
				}
			}
			ackBytes = nil
		} else if len(ackBytes) > 65536 || b >= 0x80 {
			ackBytes = nil
		}
	}
}
func stopOutput() {
	if hOut == 0 || outStopping {
		return
	}
	outStopping = true
	killTimer(10)
	killTimer(11)
	killTimer(13)
	if reading {
		logLine("Reading stopped. Nothing was changed on the keyboard and no backup was made.")
	} else if linkTest {
		logLine("Test stopped.")
	} else if outWaiting {
		logLine("Stopped waiting for the keyboard's answer. The whole file was sent.")
	} else {
		logLine("Transfer stopped or failed. Partial data may already have reached the instrument.")
	}
	updateButtons()
	if outHeader == 0 {
		// Between two parts of a message: reset ends it, so the instrument does not wait for the rest.
		if outOffset > 0 {
			outOffset = 0
			if e := midiCall("midiOutReset", hOut); e != nil {
				lockTransfer(e)
				return
			}
		}
		finishOutput()
		return
	}
	outOffset = 0
	if e := midiCall("midiOutReset", hOut); e != nil {
		lockTransfer(e)
		return
	}
	// Reset returns outstanding buffers. A failed submission may not generate a callback.
	if !outSubmitted {
		if e := headerCall("midiOutUnprepareHeader", hOut, outHeader); e == nil {
			freeHeader(outHeader)
			outHeader = 0
			finishOutput()
			return
		}
	}
	setTimer(10, 5000)
}
func finishOutput() {
	killTimer(10)
	killTimer(11)
	killTimer(13)
	if hOut != 0 {
		if e := midiCall("midiOutClose", hOut); e != nil {
			lockTransfer(e)
			return
		}
	}
	hOut = 0
	outMessages = nil
	outOffset = 0
	outStopping = false
	outWaiting = false
	gate = processingGate{}
	if (replyInput || ackMode) && hIn != 0 {
		stopInput() // transferEnded follows when the input is closed
	} else {
		ackMode = false
		replyInput = false
		updateButtons()
		transferEnded()
	}
	updateButtons()
}

// onLateReply counts the answers to a file that is sent without waiting for them.
func onLateReply(status byte) {
	if status == 0 || outStopping || outMessages == nil {
		return
	}
	if replyRefused(status) {
		refusedCount++
		logLine("The keyboard refused a message (0x%02X).", status)
		if restore != nil {
			stopOutput()
			return
		}
	} else {
		confirmedCount++
		logLine("The keyboard confirmed a message (0x%02X).", status)
	}
	if outWaiting && confirmedCount+refusedCount >= expectedReplies(outMessages) {
		killTimer(13)
		sendNext()
	}
}

func startTest() {
	diag("Test connection button pressed")
	if transferLocked {
		return
	}
	id, ok := selectedPort(outBox, outIDs)
	inputID, found := selectedPort(inBox, inIDs)
	idx, _, _ := send.Call(channelBox, 0x147, 0, 0)
	if !ok || !found || idx > 15 {
		alert("Select the MIDI output, the MIDI input and the MIDI channel of the keyboard.")
		return
	}
	beginTest(id, inputID, int(idx)+1)
}
func beginTest(id, inputID uintptr, ch int) {
	linkTest, testHeard, testChannel, testReplies, readDone = true, false, ch, [2][]byte{}, false
	beginSend(id, inputID, testRequests(ch), "requests", 250, true, true, false)
}
func onTestReply(m []byte) {
	testHeard = true
	if !outStopping && outSubmitted && gate.expected != 0 && !gate.accepted && isTestReply(outIndex, m) {
		testReplies[outIndex] = m
		acceptRead()
	}
}
func showTest(ok bool, result string) {
	icon := uintptr(0x30)
	if ok {
		icon = 0x40
	}
	msgbox.Call(mainwin, ptr(result), ptr("Test connection"), icon)
}

func startBackup() {
	diag("Back up button pressed")
	if transferLocked {
		return
	}
	id, ok := selectedPort(outBox, outIDs)
	inputID, found := selectedPort(inBox, inIDs)
	if !ok || !found {
		alert("Select the MIDI output and the MIDI input that are connected to the keyboard.")
		return
	}
	idx, _, _ := send.Call(channelBox, 0x147, 0, 0)
	ch := int(idx) + 1
	if ch < 1 || ch > 16 {
		alert("Select a valid MIDI channel.")
		return
	}
	if captureReady && !confirm("Discard the previous unsaved capture and start a new one?") {
		return
	}
	if !confirm(fmt.Sprintf("Read the whole memory of the keyboard?\n\nOutput: %s\nInput: %s\nMIDI channel: %d (must match the global channel of the keyboard)\n\nThe app asks for programs, combinations, drum kits, Multi and Global settings. Nothing is changed on the keyboard. Sounds that you edited but did not write to memory are not included. This takes about 20 seconds; then you choose what to save.", selectedName(outBox), selectedName(inBox), ch)) {
		return
	}
	capture, captureProblems = nil, ""
	captureReady, captureBad = false, false
	beginRead(id, inputID, ch)
}

// beginRead starts a reading that the user has already confirmed.
func beginRead(id, inputID uintptr, ch int) {
	reading, readDone, readChannel, readReplies = true, false, ch, nil
	beginSend(id, inputID, dumpRequests(ch), "requests", 250, true, true, false)
}
func onReadReply(m []byte) {
	if outStopping || !outSubmitted || gate.expected == 0 || gate.accepted {
		return
	}
	item := dumpItems[outIndex]
	match, refused := item.classifyReply(m, readChannel)
	if refused {
		readFailed("the keyboard refused the request")
		return
	}
	if !match {
		return
	}
	if e := item.check(m); e != nil {
		readFailed(fmt.Sprintf("%v; the MIDI cable probably lost data", e))
		return
	}
	readReplies = append(readReplies, m)
	logLine("%s: complete, %d bytes.", item.name, len(m))
	acceptRead()
}
func acceptRead() {
	gate.accepted = true
	if gate.ready() {
		advanceOutput()
	}
}

// readFailed skips parts that other models may not have. Without the sounds there is no backup.
func readFailed(reason string) {
	item := dumpItems[outIndex]
	if item.optional {
		logLine("WARNING: %s is not included: %s.", item.name, reason)
		acceptRead()
		return
	}
	logLine("ERROR: %s: %s.", item.name, reason)
	stopOutput()
}

// transferEnded runs when both ports are closed. A restore continues here with its next step.
func transferEnded() {
	job := restore
	switch {
	case linkTest:
		linkTest = false
		if !readDone {
			endRestore(false, "Nothing was written to the keyboard.")
			return
		}
		ok, result := testResult(testChannel, testReplies[0], testReplies[1], testHeard)
		if job == nil {
			logLine("%s", result)
			onTestDone(ok, result)
		} else if !ok {
			endRestore(false, "Nothing was written to the keyboard. "+result)
		} else {
			logLine("%s", result)
			beginSend(job.id, job.inputID, job.messages, job.name, job.delayMS, false, true, job.slow)
		}
	case reading:
		reading = false
		if job == nil {
			if readDone {
				onReadDone()
			}
			return
		}
		if readDone {
			if got, e := parseDump(readReplies); e == nil {
				endRestore(restoreResult(compareRestore(job.dump, got, job.sel)))
				return
			}
		}
		endRestore(false, restoreUnchecked)
	case job != nil && job.sent:
		beginRead(job.id, job.inputID, job.ch)
	case job != nil:
		reason := restoreIncomplete
		if refusedCount > 0 {
			reason += " " + sendResult(true, expectedReplies(job.messages), confirmedCount, refusedCount)
		}
		endRestore(false, reason)
	}
}
func endRestore(ok bool, result string) {
	if restore == nil {
		return
	}
	restore, readReplies = nil, nil
	logLine("%s", result)
	updateButtons()
	onRestoreDone(ok, result)
}
func showRestore(ok bool, result string) {
	icon := uintptr(0x30)
	if ok {
		icon = 0x40
	}
	msgbox.Call(mainwin, ptr(result), ptr("Restore backup"), icon)
}
func startRestore() {
	diag("Restore button pressed")
	if transferLocked {
		return
	}
	id, ok := selectedPort(outBox, outIDs)
	inputID, found := selectedPort(inBox, inIDs)
	idx, _, _ := send.Call(channelBox, 0x147, 0, 0)
	if !ok || !found || idx > 15 {
		alert("Select the MIDI output, the MIDI input and the MIDI channel of the keyboard. A restore needs both MIDI cables.")
		return
	}
	delayMS, e := readDelay()
	if e != nil {
		alert(e.Error())
		return
	}
	paths := chooseFiles("syx", "Select a keyboard backup", false)
	if len(paths) != 1 {
		return
	}
	info, e := os.Stat(paths[0])
	if e != nil || info.Size() > maxTransfer {
		alert("Cannot read the file, or it exceeds 16 MiB.")
		return
	}
	raw, e := os.ReadFile(paths[0])
	if e != nil {
		alert(e.Error())
		return
	}
	dump, e := parseBackup(raw)
	if e != nil {
		alert(e.Error() + ".")
		return
	}
	name := filepath.Base(paths[0])
	diag("Restore file name=%q bytes=%d sha256=%x", name, len(raw), sha256.Sum256(raw))
	sel, chosen := reviewDump(dump, reviewRestore, "Backup: "+name)
	if !chosen {
		return
	}
	messages, e := restoreMessages(dump, sel, int(idx)+1)
	if e != nil {
		alert(e.Error())
		return
	}
	slow, _, _ := send.Call(slowCheck, 0xf0, 0, 0)
	if !confirm(fmt.Sprintf("Restore %s to the keyboard?\n\nOutput: %s\nInput: %s\nMIDI channel: %d\nPrograms: %d, combinations: %d, drum kits: %s, Multi: %s, Global settings: %s\n\nThis REPLACES the selected sounds and settings that are now in the keyboard. Back up the keyboard first if you want to keep them. Turn off memory protection in GLOBAL mode.\n\nThe app checks the connection, writes the backup, and reads the keyboard again to compare. Do not play or press buttons until it finishes.", name, selectedName(outBox), selectedName(inBox), int(idx)+1, countSounds(sel.Programs), countSounds(sel.Combinations), yesNo(sel.DrumPair), yesNo(sel.Multi), yesNo(sel.Global))) {
		return
	}
	beginRestore(&restoreJob{id: id, inputID: inputID, ch: int(idx) + 1, delayMS: max(delayMS, restorePauseMS), slow: slow == 1, name: name, dump: dump, sel: sel, messages: messages})
}
func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// beginRestore starts a restore that the user has already confirmed.
func beginRestore(job *restoreJob) {
	restore = job
	beginTest(job.id, job.inputID, job.ch)
}

func reviewBackup() {
	dump, e := parseDump(readReplies)
	readReplies = nil
	if e != nil {
		logLine("ERROR: %v", e)
		return
	}
	sel, chosen := reviewDump(dump, reviewSave, fmt.Sprintf("Contents of the keyboard  |  MIDI channel %d", readChannel))
	if !chosen {
		logLine("Backup cancelled. Nothing was saved.")
		return
	}
	data, e := buildBackup(dump, sel)
	if e != nil {
		logLine("ERROR: %v", e)
		return
	}
	capture, captureReady = data, true
	logLine("Backup ready: Programs %d | Combinations %d | Drum kits %t | Multi %t | Global %t | %d bytes.", countSounds(sel.Programs), countSounds(sel.Combinations), sel.DrumPair, sel.Multi, sel.Global, len(data))
	updateButtons()
	saveCapture()
}

// reviewDump lets the user choose parts of a memory dump.
func reviewDump(dump keyboardDump, kind int, title string) (sel backupSelection, ok bool) {
	reviewKind, reviewExtras = kind, nil
	if dump.hasMulti() {
		reviewExtras = append(reviewExtras, "Multi setup")
	}
	if dump.hasGlobal() {
		reviewExtras = append(reviewExtras, "Global settings (tuning, transpose, pedals, scales, curves)")
	}
	previewActive = true
	sounds, action := openReview(dump.legacyLayout(), title)
	previewActive = false
	if action != 1 {
		return sel, false
	}
	sel.soundSelection = sounds
	extras := reviewExtraResult
	if dump.hasMulti() {
		sel.Multi, extras = extras[0], extras[1:]
	}
	if dump.hasGlobal() {
		sel.Global = extras[0]
	}
	return sel, true
}
func startReceive() {
	diag("Receive button pressed")
	if transferLocked {
		return
	}
	id, ok := selectedPort(inBox, inIDs)
	if !ok {
		alert("Select a MIDI input first.")
		return
	}
	if captureReady && !confirm("Discard the previous unsaved capture and start a new one?") {
		return
	}
	resetLog()
	diag("Receive selected port=%q id=%d", selectedName(inBox), id)
	h, e := openMidi("midiInOpen", id)
	if e != nil {
		logLine("%v", e)
		return
	}
	hIn = h
	setTimer(14, 1000)
	capture = nil
	captureProblems = ""
	captureBad = false
	captureStopping = false
	captureReady = false
	inBuffers = make(map[uintptr]bool)
	for i := 0; i < 8; i++ {
		p := newHeader(65536)
		if p == 0 {
			captureBad = true
			logLine("Memory allocation failed.")
			stopInput()
			return
		}
		if e := headerCall("midiInPrepareHeader", hIn, p); e != nil {
			freeHeader(p)
			captureBad = true
			logLine("%v", e)
			stopInput()
			return
		}
		inBuffers[p] = false
		if e := headerCall("midiInAddBuffer", hIn, p); e != nil {
			captureBad = true
			logLine("%v", e)
			stopInput()
			return
		}
		inBuffers[p] = true
	}
	if e := midiCall("midiInStart", hIn); e != nil {
		captureBad = true
		logLine("%v", e)
		stopInput()
		return
	}
	logLine("Listening. Initiate the data dump on the Korg. Wait for the keyboard to finish, then click Stop.")
	updateButtons()
}
func onInput(m uint32, h, p uintptr) {
	if hIn == 0 || h != hIn || !inBuffers[p] {
		return
	}
	inBuffers[p] = false
	if replyInput {
		// Requeue before processing replies; processing may close/reset the input.
		n := int(hdr(p).Recorded)
		var data []byte
		bad := m == 0x3c6 || n > int(hdr(p).Length)
		if !bad && n > 0 {
			data = append(data, nativeData(p, n)...)
		}
		if captureStopping {
			finishInputIfReady()
			return
		}
		if bad && ackMode {
			logLine("Invalid confirmation input buffer; stopping transfer.")
			stopOutput()
			return
		}
		hdr(p).Recorded = 0
		if e := headerCall("midiInAddBuffer", hIn, p); e != nil {
			logLine("Confirmation input error: %v", e)
			if ackMode {
				stopOutput()
			}
			return
		}
		inBuffers[p] = true
		processAckBytes(data)
		return
	}
	if m == 0x3c6 {
		captureBad = true
		logLine("Driver reported malformed SysEx data. Capture cannot be saved as a valid backup.")
	}
	n := int(hdr(p).Recorded)
	if n > int(hdr(p).Length) || n+len(capture) > maxTransfer {
		captureBad = true
		logLine("Capture exceeded buffer or file limit.")
	} else if n > 0 && !captureBad {
		capture = append(capture, nativeData(p, n)...)
		logLine("Received %d bytes (%d total).", n, len(capture))
	}
	if captureStopping {
		finishInputIfReady()
		return
	}
	if captureBad {
		stopInput()
		return
	}
	hdr(p).Recorded = 0
	if e := headerCall("midiInAddBuffer", hIn, p); e != nil {
		captureBad = true
		logLine("%v", e)
		stopInput()
		return
	}
	inBuffers[p] = true
}
func stopInput() {
	if hIn == 0 || captureStopping {
		return
	}
	captureStopping = true
	updateButtons()
	if replyInput {
		diag("Closing processing confirmation input")
	} else {
		logLine("Stopping capture...")
	}
	if e := midiCall("midiInReset", hIn); e != nil {
		captureBad = true
		lockTransfer(e)
		return
	}
	inDeadline = time.Now().Add(8 * time.Second)
	setTimer(12, 500)
	finishInputIfReady()
}
func finishInputIfReady() {
	if !captureStopping || hIn == 0 {
		return
	}
	for _, queued := range inBuffers {
		if queued {
			return
		}
	}
	killTimer(12)
	for p := range inBuffers {
		if e := headerCall("midiInUnprepareHeader", hIn, p); e != nil {
			captureBad = true
			lockTransfer(e)
			return
		}
		freeHeader(p)
		delete(inBuffers, p)
	}
	if e := midiCall("midiInClose", hIn); e != nil {
		captureBad = true
		lockTransfer(e)
		return
	}
	hIn = 0
	captureStopping = false
	if replyInput {
		ackMode = false
		replyInput = false
		ackBytes = nil
		updateButtons()
		transferEnded()
		return
	}
	if !captureBad {
		messages, e := splitSysEx(capture)
		if e != nil {
			logLine("Cannot save: %v", e)
		} else {
			captureReady = true
			logLine("Capture ready: %d complete SysEx messages, %d bytes. Click Save received.", len(messages), len(capture))
			logLine("Framing verified; completeness of the instrument's entire memory is not guaranteed.")
			found, problems := checkDump(messages)
			for _, line := range found {
				logLine("%s", line)
			}
			for _, line := range problems {
				logLine("WARNING: %s. Data was lost; receive it again.", line)
			}
			captureProblems = strings.Join(problems, "; ")
		}
	}
	updateButtons()
}
func stopTransfer() {
	diag("Stop requested")
	if hOut != 0 {
		stopOutput()
	} else if hIn != 0 {
		stopInput()
	}
}
func onTimer(id uintptr) {
	if id == 14 {
		showProgress()
		return
	}
	if !quietPart() || id != 11 {
		diag("Timer fired id=%d", id)
	}
	switch id {
	case 10:
		killTimer(10)
		if hOut != 0 {
			if outStopping {
				lockTransfer(fmt.Errorf("Timed out waiting for output buffer return"))
			} else {
				logLine("Timed out waiting for driver completion.")
				stopOutput()
			}
		}
	case 11:
		killTimer(11)
		sendNext()
	case 13:
		killTimer(13)
		if outWaiting && hOut != 0 {
			sendNext()
		} else if ackMode && hOut != 0 && gate.driverDone && !gate.ready() {
			if left := time.Until(ackDeadline); left > 0 {
				setTimer(13, uintptr(left/time.Millisecond)+1)
				return
			}
			if linkTest {
				acceptRead() // the result names the missing answers
				return
			}
			if reading {
				if outIndex == 0 {
					logLine("%s", noReplyHelp)
				}
				readFailed("no answer within 15 seconds")
				return
			}
			logLine("No Korg reply 0x%02X for message %d/%d (command 0x%02X) within 15 seconds. Strict mode stopped transfer; remaining messages not sent. To send without waiting, uncheck Wait for Korg confirmation and retry only after checking the instrument state.", gate.expected, outIndex+1, len(outMessages), outMessages[outIndex][4])
			logLine("%s Use Test connection to check both directions.", noReplyHelp)
			stopOutput()
		}
	case 12:
		if time.Now().After(inDeadline) {
			captureBad = true
			lockTransfer(fmt.Errorf("Timed out waiting for input buffer return"))
		}
	}
}
func saveCapture() {
	if !captureReady || busy() {
		return
	}
	if _, e := splitSysEx(capture); e != nil {
		alert(e.Error())
		return
	}
	if captureProblems != "" && !confirm("This capture is damaged or incomplete: "+captureProblems+". It is not a safe backup. Save it anyway?") {
		return
	}
	buf := make([]uint16, 32768)
	copy(buf, syscall.StringToUTF16("Korg-backup-"+time.Now().Format("20060102-150405")+".syx"))
	filter := append(syscall.StringToUTF16("SysEx files (*.syx)"), syscall.StringToUTF16("*.syx")...)
	filter = append(filter, 0)
	f := ofn{Owner: mainwin, Filter: uintptr(unsafe.Pointer(&filter[0])), FilterIndex: 1, File: uintptr(unsafe.Pointer(&buf[0])), MaxFile: uint32(len(buf)), Title: ptr("Save received SysEx backup"), DefExt: ptr("syx"), Flags: 0x80000 | 0x800 | 0x8 | 0x4}
	f.Size = uint32(unsafe.Sizeof(f))
	ok, _, _ := d.NewProc("GetSaveFileNameW").Call(uintptr(unsafe.Pointer(&f)))
	runtime.KeepAlive(buf)
	runtime.KeepAlive(filter)
	if ok == 0 {
		return
	}
	name := syscall.UTF16ToString(buf)
	if !strings.EqualFold(filepath.Ext(name), ".syx") {
		name += ".syx"
	}
	file, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if e != nil {
		alert("Cannot save; existing files are never overwritten. " + e.Error())
		return
	}
	n, e := file.Write(capture)
	ce := file.Close()
	if e == nil {
		e = ce
	}
	if e != nil || n != len(capture) {
		os.Remove(name)
		alert("Could not save complete backup.")
		return
	}
	logLine("Saved %s (%d bytes).", name, len(capture))
	captureReady = false
	updateButtons()
}

var diagFile *os.File
var diagPath, diagError string
var diagStart time.Time

func initDiag() {
	diagStart = time.Now()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		h, e := os.UserHomeDir()
		if e != nil {
			diagError = e.Error()
			return
		}
		base = filepath.Join(h, "AppData", "Local")
	}
	folder := filepath.Join(base, "KorgX5Studio", "Logs")
	if e := os.MkdirAll(folder, 0700); e != nil {
		diagError = e.Error()
		return
	}
	diagPath = filepath.Join(folder, fmt.Sprintf("Korg-X5-Studio-%s-%d.log", time.Now().Format("20060102-150405.000"), os.Getpid()))
	f, e := os.OpenFile(diagPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		diagError = e.Error()
		return
	}
	diagFile = f
	diag("Korg X5 Studio v%s | %s/%s | %s | pid=%d | MIDIHDR size=%d", appVersion, runtime.GOOS, runtime.GOARCH, runtime.Version(), os.Getpid(), unsafe.Sizeof(midiHeader{}))
	var ver struct {
		Size, Major, Minor, Build, Platform uint32
		CSD                                 [128]uint16
	}
	ver.Size = uint32(unsafe.Sizeof(ver))
	r, _, _ := syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion").Call(uintptr(unsafe.Pointer(&ver)))
	if r == 0 {
		diag("Windows version %d.%d build %d", ver.Major, ver.Minor, ver.Build)
	} else {
		diag("RtlGetVersion status=0x%X", r)
	}
}
func diag(f string, args ...any) {
	if diagFile == nil {
		return
	}
	line := fmt.Sprintf(f, args...)
	_, e := fmt.Fprintf(diagFile, "%s +%dms %s\r\n", time.Now().Format("2006-01-02 15:04:05.000 -07:00"), time.Since(diagStart).Milliseconds(), line)
	if e != nil {
		diagError = e.Error()
		diagFile.Close()
		diagFile = nil
		return
	}
	if e = diagFile.Sync(); e != nil {
		diagError = e.Error()
		diagFile.Close()
		diagFile = nil
	}
}
func openLogFolder() {
	if diagPath == "" || diagFile == nil {
		alert("Log unavailable: " + diagError)
		return
	}
	diag("Open log folder requested")
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(mainwin, ptr("open"), ptr(filepath.Dir(diagPath)), 0, 0, 1)
	if r <= 32 {
		alert(fmt.Sprintf("Cannot open log folder (code %d): %s", r, filepath.Dir(diagPath)))
	}
}
func midiErrorText(name string, r uintptr) string {
	proc := "midiOutGetErrorTextW"
	if strings.HasPrefix(name, "midiIn") {
		proc = "midiInGetErrorTextW"
	}
	var buf [256]uint16
	ret, _, _ := mm.NewProc(proc).Call(r, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ret != 0 {
		return fmt.Sprintf("error text unavailable: %d", ret)
	}
	return syscall.UTF16ToString(buf[:])
}
func callbackName(m uint32) string {
	switch m {
	case 0x3c1:
		return "MM_MIM_OPEN"
	case 0x3c2:
		return "MM_MIM_CLOSE"
	case 0x3c4:
		return "MM_MIM_LONGDATA"
	case 0x3c6:
		return "MM_MIM_LONGERROR"
	case 0x3c7:
		return "MM_MOM_OPEN"
	case 0x3c8:
		return "MM_MOM_CLOSE"
	case 0x3c9:
		return "MM_MOM_DONE"
	}
	return fmt.Sprintf("0x%X", m)
}
func messageSummary(m []byte) string {
	n := len(m)
	h := n
	if h > 6 {
		h = 6
	}
	t := n
	if t > 4 {
		t = 4
	}
	return fmt.Sprintf("bytes=%d header=% X tail=% X sha256=%x", n, m[:h], m[n-t:], sha256.Sum256(m))
}
