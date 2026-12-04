// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"unicode/utf8"
)

// wlMaxSurroundingTextBytes is the maximum UTF-8 byte length permitted by
// zwp_text_input_v3.set_surrounding_text (protocol specifies 4000 bytes).
const wlMaxSurroundingTextBytes = 4000

// wlInitTextInput creates zwp_text_input_v3 once both zwp_text_input_manager_v3
// and wl_seat are bound (called by W1/W3).
func wlInitTextInput() {
	wl := &_glfw.platformWindow.wl
	if wl.textInputMgr == 0 || wl.seat.proxy == 0 || wl.seat.ime.textInput != 0 {
		return
	}

	ti := zwpTextInputMgrGetReq(wl.textInputMgr, wl.seat.proxy)
	if ti == 0 {
		return
	}
	wl.seat.ime.textInput = ti
	_ = wlAddDispatcher(ti, wlHandleTextInputEvent)
}

// wlDestroyTextInput tears down zwp_text_input_v3.
func wlDestroyTextInput() {
	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.focusedWindow != nil && ime.focusedWindow.native.composing {
		wlClearWindowComposition(ime.focusedWindow)
	}
	if ime.textInput != 0 {
		zwpTextInputDestroyReq(ime.textInput)
		ime.textInput = 0
	}
	*ime = wlIMEState{}
}

func wlClearWindowIMERef(w *Window) {
	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.focusedWindow != w {
		return
	}
	if w != nil && w.native.composing {
		wlClearWindowComposition(w)
	}
	if ime.enabled && ime.textInput != 0 {
		zwpTextInputDisableReq(ime.textInput)
		zwpTextInputCommitReq(ime.textInput)
		ime.serial++
		ime.enabled = false
	}
	ime.active = false
	ime.focusedWindow = nil
	wlResetIMEPending(ime)
}

func wlResetIMEPending(ime *wlIMEState) {
	ime.pendingPreedit = ""
	ime.pendingCursorBeg = 0
	ime.pendingCursorEnd = 0
	ime.hasPendingPreedit = false
	ime.pendingCommit = ""
	ime.hasPendingCommit = false
	ime.pendingDelBefore = 0
	ime.pendingDelAfter = 0
	ime.hasPendingDelete = false
}

func wlClearWindowComposition(w *Window) {
	if w == nil {
		return
	}
	if w.platform.preeditCallback != nil {
		w.platform.preeditCallback(w, "", 0, 0)
	}
	if w.native.composing {
		w.inputComposition("", 0, 0, true)
	}
}

// wlClampPreeditCursor clamps and aligns preedit byte offsets to valid UTF-8 rune boundaries.
// zwp_text_input_v3 uses (-1, -1) to signal a hidden cursor.
func wlClampPreeditCursor(text string, cursorBegin, cursorEnd int32) (start, end int) {
	n := len(text)
	if n == 0 {
		return 0, 0
	}
	if cursorBegin < 0 && cursorEnd < 0 {
		return n, n
	}

	s := int(cursorBegin)
	e := int(cursorEnd)
	if s < 0 {
		s = 0
	}
	if s > n {
		s = n
	}
	if e < 0 {
		e = s
	}
	if e > n {
		e = n
	}
	if s > e {
		s, e = e, s
	}

	for s > 0 && s < n && !utf8.RuneStart(text[s]) {
		s--
	}
	for e > 0 && e < n && !utf8.RuneStart(text[e]) {
		e++
	}
	if e > n {
		e = n
	}
	return s, e
}

// wlTrimSurroundingText trims before and after around the caret so that the combined
// UTF-8 byte length is at most maxBytes and never splits a multi-byte UTF-8 rune.
func wlTrimSurroundingText(before, after string, maxBytes int) (text string, cursor int32) {
	if maxBytes <= 0 {
		return "", 0
	}
	if len(before)+len(after) <= maxBytes {
		return before + after, int32(len(before))
	}

	half := maxBytes / 2
	beforeBudget := half
	afterBudget := maxBytes - half
	if len(before) < beforeBudget {
		beforeBudget = len(before)
		afterBudget = maxBytes - beforeBudget
	} else if len(after) < afterBudget {
		afterBudget = len(after)
		beforeBudget = maxBytes - afterBudget
	}

	if len(before) > beforeBudget {
		start := len(before) - beforeBudget
		for start < len(before) && !utf8.RuneStart(before[start]) {
			start++
		}
		before = before[start:]
	}

	if len(after) > afterBudget {
		end := afterBudget
		for end > 0 && !utf8.RuneStart(after[end]) {
			end--
		}
		after = after[:end]
	}

	return before + after, int32(len(before))
}

// wlLogicalTextInputRect converts a window's buffer-pixel text input rectangle
// into Wayland surface-local logical coordinates, clamped to >= 1x1 and inside the window.
func wlLogicalTextInputRect(w *Window) (x, y, width, height int32) {
	r := w.native.textRect
	scale := wlWindowScale(w)

	lx := int32(math.Round(r[0] / scale))
	ly := int32(math.Round(r[1] / scale))
	lw := int32(math.Round(r[2] / scale))
	lh := int32(math.Round(r[3] / scale))

	if lw < 1 {
		lw = 1
	}
	if lh < 1 {
		lh = 1
	}

	winW := int32(w.platform.wl.logicalWidth)
	winH := int32(w.platform.wl.logicalHeight)
	if winW > 0 {
		if lx < 0 {
			lx = 0
		}
		if lx >= winW {
			lx = winW - 1
		}
		if lx+lw > winW {
			lw = max(int32(1), winW-lx)
		}
	}
	if winH > 0 {
		if ly < 0 {
			ly = 0
		}
		if ly >= winH {
			ly = winH - 1
		}
		if ly+lh > winH {
			lh = max(int32(1), winH-ly)
		}
	}

	return lx, ly, lw, lh
}

func wlIMESendRectAndContext(ime *wlIMEState, w *Window) {
	lx, ly, lw, lh := wlLogicalTextInputRect(w)
	zwpTextInputSetCursorRectReq(ime.textInput, lx, ly, lw, lh)

	surrounding, cursor := wlTrimSurroundingText(w.native.before, w.native.after, wlMaxSurroundingTextBytes)
	zwpTextInputSetSurroundingTextReq(ime.textInput, surrounding, cursor, cursor)
	zwpTextInputSetChangeCauseReq(ime.textInput, zwpTextInputChangeCauseOther)
}

func wlIMEEnableAndSync(w *Window) {
	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.textInput == 0 || !ime.active || ime.focusedWindow != w {
		return
	}
	zwpTextInputEnableReq(ime.textInput)
	zwpTextInputSetContentTypeReq(ime.textInput, 0, 0)
	wlIMESendRectAndContext(ime, w)
	zwpTextInputCommitReq(ime.textInput)
	ime.serial++
	ime.enabled = true
}

// wlIMEApplyDone applies accumulated zwp_text_input_v3 pending events atomically in
// protocol order:
//  1. Clear prior preedit (if ending composition or before delete/commit)
//  2. Apply delete_surrounding_text (combined with commit_string as replacement)
//  3. Emit commit_string
//  4. Apply new preedit_string
//  5. Clear pending state and report whether a serial mismatch requires resync.
func wlIMEApplyDone(ime *wlIMEState, serial uint32) (resync bool) {
	hasPreedit := ime.hasPendingPreedit
	preedit := ime.pendingPreedit
	cursorBeg := ime.pendingCursorBeg
	cursorEnd := ime.pendingCursorEnd

	hasCommit := ime.hasPendingCommit && ime.pendingCommit != ""
	commit := ime.pendingCommit

	hasDelete := ime.hasPendingDelete && (ime.pendingDelBefore > 0 || ime.pendingDelAfter > 0)
	delBefore := int(ime.pendingDelBefore)
	delAfter := int(ime.pendingDelAfter)

	// Always reset pending state before invoking callbacks (re-entrancy safe).
	wlResetIMEPending(ime)

	w := ime.focusedWindow
	if w == nil {
		return false
	}

	hasNewPreedit := hasPreedit && preedit != ""

	// 1. Clear previous preedit before delete/commit, or when preedit ended.
	if w.native.composing && (hasDelete || hasCommit || !hasNewPreedit) {
		wlClearWindowComposition(w)
	}

	// 2 & 3. Apply delete_surrounding_text and/or commit_string.
	if hasDelete || hasCommit {
		start, end := 0, 0
		if hasDelete {
			start = -delBefore
			end = delAfter
		}

		if f := w.native.text; f != nil {
			w.emit(func(pass bool) {
				f(commit, start, end, hasDelete, pass)
			})
		} else if hasCommit {
			for _, r := range commit {
				w.inputChar(r, _glfw.platformWindow.wl.seat.xkbMods, true)
			}
		}

		if hasCommit {
			w.inputText(commit, true)
		}

		// Keep surrounding-text cache synchronized with applied edits.
		if hasDelete {
			lo := max(0, len(w.native.before)-delBefore)
			hi := min(len(w.native.after), delAfter)
			w.native.before = w.native.before[:lo] + commit
			w.native.after = w.native.after[hi:]
		} else {
			w.native.before += commit
		}
	}

	// 4. Apply new preedit_string.
	if hasNewPreedit {
		start, end := wlClampPreeditCursor(preedit, cursorBeg, cursorEnd)
		w.inputComposition(preedit, start, end, false)
		if w.platform.preeditCallback != nil {
			w.platform.preeditCallback(w, preedit, start, end)
		}
	}

	// 5. Even on serial mismatch, text edits above were applied; request resync commit.
	return serial != ime.serial && ime.enabled && ime.active
}

func wlHandleTextInputEvent(proxy uintptr, opcode uint32, args []wlArg) {
	ime := &_glfw.platformWindow.wl.seat.ime
	if proxy != ime.textInput {
		return
	}

	switch opcode {
	case zwpTextInputEventEnter:
		if len(args) < 1 {
			return
		}
		target, ok := wlSurfaceLookup(args[0].Object())
		if !ok || target.window == nil {
			return
		}
		w := target.window
		if ime.focusedWindow != nil && ime.focusedWindow != w {
			wlClearWindowComposition(ime.focusedWindow)
		}
		ime.focusedWindow = w
		ime.active = true
		wlResetIMEPending(ime)

		if w.textInputActive() {
			wlIMEEnableAndSync(w)
		}

	case zwpTextInputEventLeave:
		if ime.focusedWindow != nil {
			wlClearWindowComposition(ime.focusedWindow)
		}
		if ime.enabled && ime.textInput != 0 {
			zwpTextInputDisableReq(ime.textInput)
			zwpTextInputCommitReq(ime.textInput)
			ime.serial++
			ime.enabled = false
		}
		ime.active = false
		ime.focusedWindow = nil
		wlResetIMEPending(ime)

	case zwpTextInputEventPreeditString:
		if len(args) < 3 {
			return
		}
		ime.pendingPreedit = args[0].String()
		ime.pendingCursorBeg = args[1].Int32()
		ime.pendingCursorEnd = args[2].Int32()
		ime.hasPendingPreedit = true

	case zwpTextInputEventCommitString:
		if len(args) < 1 {
			return
		}
		ime.pendingCommit = args[0].String()
		ime.hasPendingCommit = true

	case zwpTextInputEventDeleteSurrounding:
		if len(args) < 2 {
			return
		}
		ime.pendingDelBefore = args[0].Uint32()
		ime.pendingDelAfter = args[1].Uint32()
		ime.hasPendingDelete = true

	case zwpTextInputEventDone:
		if len(args) < 1 {
			return
		}
		serial := args[0].Uint32()
		resync := wlIMEApplyDone(ime, serial)
		if resync && ime.textInput != 0 && ime.focusedWindow != nil {
			wlIMESendRectAndContext(ime, ime.focusedWindow)
			zwpTextInputCommitReq(ime.textInput)
			ime.serial++
		}
	}
}

// --- Window IME control hooks ---

func (w *Window) wlSetTextInputEnabled(enabled bool) {
	if !enabled && w.native.composing {
		wlClearWindowComposition(w)
	}

	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.textInput == 0 || !ime.active || ime.focusedWindow != w {
		return
	}

	if enabled {
		wlIMEEnableAndSync(w)
		return
	}

	if ime.enabled {
		zwpTextInputDisableReq(ime.textInput)
		zwpTextInputCommitReq(ime.textInput)
		ime.serial++
		ime.enabled = false
	}
}

func (w *Window) wlSetTextInputRect() {
	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.textInput == 0 || !ime.active || !ime.enabled || ime.focusedWindow != w {
		return
	}

	lx, ly, lw, lh := wlLogicalTextInputRect(w)
	zwpTextInputSetCursorRectReq(ime.textInput, lx, ly, lw, lh)
	zwpTextInputCommitReq(ime.textInput)
	ime.serial++
}

func (w *Window) wlSetTextInputContext() {
	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.textInput == 0 || !ime.active || !ime.enabled || ime.focusedWindow != w {
		return
	}

	surrounding, cursor := wlTrimSurroundingText(w.native.before, w.native.after, wlMaxSurroundingTextBytes)
	zwpTextInputSetSurroundingTextReq(ime.textInput, surrounding, cursor, cursor)
	zwpTextInputSetChangeCauseReq(ime.textInput, zwpTextInputChangeCauseOther)
	zwpTextInputCommitReq(ime.textInput)
	ime.serial++
}

// wlResetInputContext resets the active zwp_text_input_v3 session by disabling,
// committing, and re-enabling if text input remains active on w.
func wlResetInputContext(w *Window) {
	if w == nil {
		return
	}
	wlClearWindowComposition(w)

	ime := &_glfw.platformWindow.wl.seat.ime
	if ime.textInput == 0 || !ime.active || ime.focusedWindow != w {
		return
	}

	wlResetIMEPending(ime)
	zwpTextInputDisableReq(ime.textInput)
	zwpTextInputCommitReq(ime.textInput)
	ime.serial++
	ime.enabled = false

	if w.textInputActive() {
		wlIMEEnableAndSync(w)
	}
}

// wlOnWindowFocusChanged notifies the IME state machine when keyboard focus
// enters or leaves w.
func wlOnWindowFocusChanged(w *Window, focused bool) {
	ime := &_glfw.platformWindow.wl.seat.ime
	if !focused {
		if w != nil && w.native.composing {
			wlClearWindowComposition(w)
		}
		if ime.focusedWindow == w && ime.enabled && ime.textInput != 0 {
			zwpTextInputDisableReq(ime.textInput)
			zwpTextInputCommitReq(ime.textInput)
			ime.serial++
			ime.enabled = false
		}
		return
	}

	if ime.focusedWindow == w && ime.active && !ime.enabled && w != nil && w.textInputActive() {
		wlIMEEnableAndSync(w)
	}
}
