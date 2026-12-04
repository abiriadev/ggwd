// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWLEvdevKeyMapping(t *testing.T) {
	keycodes, scancodes := wlBuildEvdevKeyTables()

	cases := []struct {
		scancode int
		want     Key
	}{
		{1, KeyEscape},
		{2, Key1},
		{11, Key0},
		{14, KeyBackspace},
		{15, KeyTab},
		{16, KeyQ},
		{28, KeyEnter},
		{29, KeyLeftControl},
		{30, KeyA},
		{42, KeyLeftShift},
		{44, KeyZ},
		{54, KeyRightShift},
		{56, KeyLeftAlt},
		{57, KeySpace},
		{58, KeyCapsLock},
		{59, KeyF1},
		{68, KeyF10},
		{69, KeyNumLock},
		{86, KeyWorld2},
		{87, KeyF11},
		{88, KeyF12},
		{96, KeyKPEnter},
		{97, KeyRightControl},
		{100, KeyRightAlt},
		{103, KeyUp},
		{105, KeyLeft},
		{106, KeyRight},
		{108, KeyDown},
		{111, KeyDelete},
		{125, KeyLeftSuper},
		{126, KeyRightSuper},
		{127, KeyMenu},
		{183, KeyF13},
		{194, KeyF24},
	}

	for _, tc := range cases {
		if got := keycodes[tc.scancode]; got != tc.want {
			t.Errorf("evdev[%d] = %v, want %v", tc.scancode, got, tc.want)
		}
		if got := scancodes[tc.want]; got != tc.scancode {
			t.Errorf("scancodes[%v] = %d, want %d", tc.want, got, tc.scancode)
		}
	}

	if got := keycodes[0]; got != KeyUnknown {
		t.Errorf("evdev[0] = %v, want KeyUnknown", got)
	}
	if got := scancodes[KeyWorld1]; got != -1 {
		t.Errorf("scancodes[KeyWorld1] = %d, want -1", got)
	}
}

func TestWLEvdevButtonMapping(t *testing.T) {
	cases := []struct {
		code uint32
		want MouseButton
		ok   bool
	}{
		{0x110, MouseButtonLeft, true},
		{0x111, MouseButtonRight, true},
		{0x112, MouseButtonMiddle, true},
		{0x113, MouseButton4, true},
		{0x114, MouseButton5, true},
		{0x117, MouseButton8, true},
		{0x10f, 0, false},
		{0x118, 0, false},
	}
	for _, tc := range cases {
		got, ok := wlEvdevButtonToGLFW(tc.code)
		if ok != tc.ok || got != tc.want {
			t.Errorf("wlEvdevButtonToGLFW(%#x) = (%v, %v), want (%v, %v)", tc.code, got, ok, tc.want, tc.ok)
		}
	}
}

func TestWLIMEDoneStateTransitionsHangulAndDelete(t *testing.T) {
	type compEvt struct {
		text       string
		start, end int
		done       bool
	}
	type textEvt struct {
		text        string
		start, end  int
		replacement bool
		passthrough bool
	}

	w := &Window{native: newNativeWindowState()}
	w.native.before = "안녕 "
	w.native.after = "!"

	var comps []compEvt
	var texts []textEvt
	var ximCommits []string

	w.SetCompositionCallback(func(text string, start, end int, done bool) {
		comps = append(comps, compEvt{text, start, end, done})
	})
	w.SetTextCallback(func(text string, start, end int, replacement, passthrough bool) {
		texts = append(texts, textEvt{text, start, end, replacement, passthrough})
	})
	w.platform.textInputCallback = func(_ *Window, text string) {
		ximCommits = append(ximCommits, text)
	}

	ime := &wlIMEState{
		focusedWindow: w,
		enabled:       true,
		active:        true,
		serial:        1,
	}

	// 1. Preedit "ㅎ" with hidden cursor (-1, -1) -> defended to end of string (3, 3).
	ime.pendingPreedit = "ㅎ"
	ime.pendingCursorBeg = -1
	ime.pendingCursorEnd = -1
	ime.hasPendingPreedit = true
	if resync := wlIMEApplyDone(ime, 1); resync {
		t.Fatalf("step 1: unexpected resync on matching serial")
	}
	if !w.native.composing {
		t.Fatalf("step 1: expected composing=true")
	}
	if len(comps) != 1 || comps[0] != (compEvt{"ㅎ", 3, 3, false}) {
		t.Fatalf("step 1 comps = %+v, want [{ㅎ 3 3 false}]", comps)
	}

	// 2. Preedit updates "ㅎ" -> "하" (no spurious done:true in between).
	ime.pendingPreedit = "하"
	ime.pendingCursorBeg = 0
	ime.pendingCursorEnd = 3
	ime.hasPendingPreedit = true
	wlIMEApplyDone(ime, 1)
	if len(comps) != 2 || comps[1] != (compEvt{"하", 0, 3, false}) {
		t.Fatalf("step 2 comps = %+v", comps)
	}

	// 3. Syllable split: commit "한" + new preedit "ㄱ" in a single done.
	// Order MUST be: clear prior preedit -> commit "한" -> set new preedit "ㄱ".
	var order []string
	w.SetCompositionCallback(func(text string, start, end int, done bool) {
		if done {
			order = append(order, "comp:done")
		} else {
			order = append(order, "comp:"+text)
		}
		comps = append(comps, compEvt{text, start, end, done})
	})
	w.SetTextCallback(func(text string, start, end int, replacement, passthrough bool) {
		order = append(order, "text:"+text)
		texts = append(texts, textEvt{text, start, end, replacement, passthrough})
	})

	ime.pendingCommit = "한"
	ime.hasPendingCommit = true
	ime.pendingPreedit = "ㄱ"
	ime.pendingCursorBeg = 0
	ime.pendingCursorEnd = 3
	ime.hasPendingPreedit = true
	wlIMEApplyDone(ime, 1)

	wantOrder := []string{"comp:done", "text:한", "comp:ㄱ"}
	if strings.Join(order, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("step 3 event order = %v, want %v", order, wantOrder)
	}
	if !w.native.composing {
		t.Fatalf("step 3: expected composing=true for ㄱ")
	}
	if w.native.before != "안녕 한" {
		t.Fatalf("step 3: w.native.before = %q, want %q", w.native.before, "안녕 한")
	}

	// 4. delete_surrounding_text(3, 0) + commit_string("글") with serial mismatch:
	// MUST still apply edit and signal resync=true.
	ime.pendingDelBefore = 3 // delete "한" (3 UTF-8 bytes)
	ime.pendingDelAfter = 0
	ime.hasPendingDelete = true
	ime.pendingCommit = "글"
	ime.hasPendingCommit = true
	resync := wlIMEApplyDone(ime, 99)
	if !resync {
		t.Fatalf("step 4: expected resync=true on serial mismatch")
	}
	if w.native.composing {
		t.Fatalf("step 4: expected composing=false after commit without new preedit")
	}
	lastText := texts[len(texts)-1]
	if lastText != (textEvt{text: "글", start: -3, end: 0, replacement: true, passthrough: false}) {
		t.Fatalf("step 4 text = %+v, want {글 -3 0 true false}", lastText)
	}
	if w.native.before != "안녕 글" {
		t.Fatalf("step 4: w.native.before = %q, want %q", w.native.before, "안녕 글")
	}
	if len(ximCommits) != 2 || ximCommits[0] != "한" || ximCommits[1] != "글" {
		t.Fatalf("ximCommits = %v, want [한 글]", ximCommits)
	}
	if ime.hasPendingPreedit || ime.hasPendingCommit || ime.hasPendingDelete {
		t.Fatalf("pending flags were not cleared after done")
	}
}

func TestWLTrimSurroundingTextUTF8Boundaries(t *testing.T) {
	// Small strings stay untouched.
	got, cur := wlTrimSurroundingText("hello ", "world", 4000)
	if got != "hello world" || cur != 6 {
		t.Fatalf("short trim = (%q, %d), want (%q, 6)", got, cur, "hello world")
	}

	// 3-byte Hangul characters exceeding 4000 bytes on both sides.
	beforeHangul := strings.Repeat("한", 1000) // 3000 bytes
	afterHangul := strings.Repeat("글", 1000)  // 3000 bytes
	got, cur = wlTrimSurroundingText(beforeHangul, afterHangul, wlMaxSurroundingTextBytes)
	if len(got) > wlMaxSurroundingTextBytes {
		t.Fatalf("hangul len = %d, exceeds %d", len(got), wlMaxSurroundingTextBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("hangul result is not valid UTF-8")
	}
	if int(cur) < 0 || int(cur) > len(got) || !utf8.ValidString(got[:cur]) || !utf8.ValidString(got[cur:]) {
		t.Fatalf("hangul cursor %d splits UTF-8 rune (len=%d)", cur, len(got))
	}
	// Each side gets 2000 bytes -> floor(2000/3) = 666 chars = 1998 bytes each.
	if int(cur) != 1998 || len(got) != 3996 {
		t.Fatalf("hangul trim len=%d cursor=%d, want len=3996 cursor=1998", len(got), cur)
	}

	// 4-byte emoji characters with asymmetric lengths (short after, huge before).
	beforeEmoji := strings.Repeat("😀", 1500) // 6000 bytes
	afterEmoji := "ok"                       // 2 bytes
	got, cur = wlTrimSurroundingText(beforeEmoji, afterEmoji, wlMaxSurroundingTextBytes)
	if len(got) > wlMaxSurroundingTextBytes {
		t.Fatalf("emoji len = %d, exceeds %d", len(got), wlMaxSurroundingTextBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("emoji result is not valid UTF-8")
	}
	if !strings.HasSuffix(got, "ok") {
		t.Fatalf("expected suffix 'ok'")
	}
	// beforeBudget = 3998 -> floor(3998/4)*4 = 3996 bytes.
	if int(cur) != 3996 || len(got) != 3998 {
		t.Fatalf("emoji trim len=%d cursor=%d, want len=3998 cursor=3996", len(got), cur)
	}
}

func TestWLKeyRepeatTimeoutAndDispatch(t *testing.T) {
	base := time.Unix(1700000000, 0)
	w := &Window{native: newNativeWindowState()}
	w.keys[KeyA] = Press

	var keyActions []Action
	w.callbacks.key = func(_ *Window, key Key, scancode int, action Action, mods ModifierKey) {
		if key == KeyA {
			keyActions = append(keyActions, action)
		}
	}

	seat := &wlSeatState{
		keyboardFocus:  w,
		repeatRate:     25, // 40ms interval
		repeatDelay:    600,
		repeatKey:      KeyA,
		repeatScancode: 30,
		repeatKeycode:  38,
		repeatActive:   true,
		repeatNextAt:   base.Add(25*time.Millisecond + 200*time.Microsecond).UnixNano(),
	}

	// Ceiling rounding: 25.2ms remaining -> 26ms timeout.
	if got := wlNextKeyRepeatTimeoutAt(seat, base); got != 26 {
		t.Fatalf("timeout = %d ms, want 26", got)
	}

	// Not yet due: no repeat emitted.
	wlDispatchKeyRepeatAt(seat, base.Add(20*time.Millisecond))
	if len(keyActions) != 0 {
		t.Fatalf("expected 0 repeats before deadline, got %v", keyActions)
	}

	// Due: emits Repeat and keeps w.keys[KeyA] == Press.
	if got := wlNextKeyRepeatTimeoutAt(seat, base.Add(30*time.Millisecond)); got != 0 {
		t.Fatalf("overdue timeout = %d, want 0", got)
	}
	wlDispatchKeyRepeatAt(seat, base.Add(30*time.Millisecond))
	if len(keyActions) != 1 || keyActions[0] != Repeat {
		t.Fatalf("keyActions = %v, want [Repeat]", keyActions)
	}
	if w.keys[KeyA] != Press {
		t.Fatalf("w.keys[KeyA] = %v, want Press", w.keys[KeyA])
	}

	// Rate == 0 disables repeat timeout.
	seat.repeatRate = 0
	if got := wlNextKeyRepeatTimeoutAt(seat, base); got != -1 {
		t.Fatalf("rate=0 timeout = %d, want -1", got)
	}
}

func TestWLScrollDirectionAndValue120(t *testing.T) {
	// 1. Standard wheel notch down (+120 in Wayland) -> GLFW yoff = -1, line = 53, not precise.
	r := wlComputeScrollFrame(wlScrollFrameParams{
		axis:      [2]float64{15, 0},
		value120:  [2]int32{120, 0},
		source:    wlPointerAxisSourceWheel,
		hasSource: true,
	})
	if !r.emit || r.yoff != -1 || r.xoff != 0 || r.line != x11WheelLine || r.precise || r.phase != ScrollPhaseNone {
		t.Fatalf("wheel down = %+v, want yoff=-1 line=53 precise=false", r)
	}

	// 2. Wheel notch up (-120 in Wayland) -> GLFW yoff = +1.
	r = wlComputeScrollFrame(wlScrollFrameParams{
		value120:  [2]int32{-120, 0},
		source:    wlPointerAxisSourceWheel,
		hasSource: true,
	})
	if !r.emit || r.yoff != 1 || r.precise {
		t.Fatalf("wheel up = %+v, want yoff=+1", r)
	}

	// 3. High-resolution wheel half notch (+60) -> precise points equivalent to half of 53.
	r = wlComputeScrollFrame(wlScrollFrameParams{
		value120:  [2]int32{60, 0},
		source:    wlPointerAxisSourceWheel,
		hasSource: true,
	})
	if !r.emit || !r.precise || r.line != PreciseLine || math.Abs(r.yoff*r.line-(-26.5)) > 1e-6 {
		t.Fatalf("hi-res wheel = %+v, want precise total=-26.5", r)
	}

	// 4. Touchpad finger scroll: Began -> Changed -> Ended on axis_stop.
	r = wlComputeScrollFrame(wlScrollFrameParams{
		axis:      [2]float64{20, -10}, // down 20pt, left 10pt
		source:    wlPointerAxisSourceFinger,
		hasSource: true,
		wasFinger: false,
	})
	if !r.emit || !r.precise || r.line != PreciseLine || r.phase != ScrollPhaseBegan || !r.nextFinger {
		t.Fatalf("finger began = %+v", r)
	}
	if r.yoff != -2 || r.xoff != 1 {
		t.Fatalf("finger began offsets = (%v, %v), want (1, -2)", r.xoff, r.yoff)
	}

	r = wlComputeScrollFrame(wlScrollFrameParams{
		axis:      [2]float64{10, 0},
		source:    wlPointerAxisSourceFinger,
		hasSource: true,
		wasFinger: r.nextFinger,
	})
	if !r.emit || r.phase != ScrollPhaseChanged || !r.nextFinger {
		t.Fatalf("finger changed = %+v", r)
	}

	r = wlComputeScrollFrame(wlScrollFrameParams{
		stop:      [2]bool{true, false},
		source:    wlPointerAxisSourceFinger,
		hasSource: true,
		wasFinger: r.nextFinger,
	})
	if !r.emit || r.phase != ScrollPhaseEnded || r.nextFinger {
		t.Fatalf("finger ended = %+v", r)
	}
}

func TestWLCursorHelpersAndLogicalIMERect(t *testing.T) {
	bw, bh := wlPadCursorDimensions(15, 17, 2)
	if bw != 16 || bh != 18 {
		t.Fatalf("wlPadCursorDimensions(15, 17, 2) = (%d, %d), want (16, 18)", bw, bh)
	}
	hx, hy := wlLogicalCursorHotspot(15, 9, 2.0)
	if hx != 8 || hy != 5 {
		t.Fatalf("wlLogicalCursorHotspot(15, 9, 2) = (%d, %d), want (8, 5)", hx, hy)
	}

	w := &Window{native: newNativeWindowState()}
	w.platform.wl.contentScale = 1.5
	w.platform.wl.logicalWidth = 800
	w.platform.wl.logicalHeight = 600
	w.native.textRect = [4]float64{150, 300, 0, 30}
	x, y, rw, rh := wlLogicalTextInputRect(w)
	if x != 100 || y != 200 || rw != 1 || rh != 20 {
		t.Fatalf("wlLogicalTextInputRect = (%d, %d, %d, %d), want (100, 200, 1, 20)", x, y, rw, rh)
	}

	// Clamp outside window bounds.
	w.native.textRect = [4]float64{-30, 1200, 3000, 90}
	x, y, rw, rh = wlLogicalTextInputRect(w)
	if x != 0 || y != 599 || rw != 800 || rh != 1 {
		t.Fatalf("clamped wlLogicalTextInputRect = (%d, %d, %d, %d), want (0, 599, 800, 1)", x, y, rw, rh)
	}
}

func TestWLSelectClipboardMIME(t *testing.T) {
	mime, ok := wlSelectClipboardMIME([]string{"image/png", "text/plain", "text/plain;charset=utf-8"})
	if !ok || mime != "text/plain;charset=utf-8" {
		t.Fatalf("got (%q, %v), want (text/plain;charset=utf-8, true)", mime, ok)
	}
	mime, ok = wlSelectClipboardMIME([]string{"text/plain", "UTF8_STRING"})
	if !ok || mime != "UTF8_STRING" {
		t.Fatalf("got (%q, %v), want (UTF8_STRING, true)", mime, ok)
	}
	if _, ok := wlSelectClipboardMIME([]string{"image/png"}); ok {
		t.Fatalf("expected no match for image/png")
	}
}

func TestWLEnsureKeyTablesSurvivesReinit(t *testing.T) {
	origKeycodes := _glfw.platformWindow.wl.keycodes
	origScancodes := _glfw.platformWindow.wl.scancodes
	defer func() {
		_glfw.platformWindow.wl.keycodes = origKeycodes
		_glfw.platformWindow.wl.scancodes = origScancodes
	}()

	wlEnsureKeyTables()
	if got := wlTranslateEvdevKey(1); got != KeyEscape {
		t.Fatalf("initial evdev[1] = %v, want KeyEscape", got)
	}

	// Simulate Terminate() -> Init() zeroing _glfw.
	_glfw.platformWindow.wl.keycodes = [256]Key{}
	_glfw.platformWindow.wl.scancodes = [KeyLast + 1]int{}

	if got := wlTranslateEvdevKey(1); got != KeyEscape {
		t.Fatalf("post-reinit evdev[1] = %v, want KeyEscape", got)
	}
	if got := wlGetKeyScancode(KeyA); got != 30 {
		t.Fatalf("post-reinit scancode(KeyA) = %d, want 30", got)
	}
}
