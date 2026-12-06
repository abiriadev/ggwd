// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"testing"
	"time"
	"unsafe"
)

func makeXKeyEvent(typ int32, win _XID, keycode uint32, t _Time) _XEvent {
	var ev _XEvent
	k := ev.xkey()
	k.Type = typ
	k.Window = win
	k.Keycode = keycode
	k.Time = t
	return ev
}

func makeXClientEvent(win _XID, tag _Clong) _XEvent {
	var ev _XEvent
	cm := ev.xclient()
	cm.Type = _ClientMessage
	cm.Window = win
	cm.Data[0] = tag
	return ev
}

// TestX11KimeSpaceOrdering reproduces the kime-xim 3.1.1 + libX11 ordering bug:
// while composing "녕" after committed "안", pressing Space causes kime-xim to
// send XIM_PREEDIT_DRAW(""), XIM_COMMIT("녕"), and XIM_FORWARD_EVENT(Space).
// When clearing preedit moves the caret and the application calls
// SetTextInputRect, calling synchronous XSetICValues enters libX11's _XimRead
// (XIfEvent matching ClientMessage), which consumes both XIM_COMMIT and
// XIM_FORWARD_EVENT and prepends their fabricated KeyPress events onto Xlib's
// queue via XPutBackEvent in LIFO order ([KeyPress(Space), KeyPress(0)]).
// Without deferring XSetICValues and/or normalizing the LIFO put-back prefix,
// Space is delivered before "녕", producing "안 녕" instead of "안녕 ".
func TestX11KimeSpaceOrdering(t *testing.T) {
	const (
		winXID       _XID   = 0x42
		spaceKeycode uint32 = 65
		fakeIM              = uintptr(0x1001)
		fakeIC              = uintptr(0x2002)
		fakeDisplay         = uintptr(0x3003)

		cmPreeditClear = 1
		cmCommitAndFwd = 2
	)

	// Save and restore global GLFW state and X11 function pointers.
	origGLFW := _glfw
	origNow := ximNow
	origEventsQueued := xEventsQueued
	origFilterEvent := xFilterEvent
	origFlush := xFlush
	origFree := xFree
	origNextEvent := xNextEvent
	origPending := xPending
	origQLength := xQLength
	origSetICValues := xSetICValues
	origVaCreateNestedListPoint := xVaCreateNestedListPoint
	origUTF8LookupString := xutf8LookupString
	defer func() {
		_glfw = origGLFW
		ximNow = origNow
		xEventsQueued = origEventsQueued
		xFilterEvent = origFilterEvent
		xFlush = origFlush
		xFree = origFree
		xNextEvent = origNextEvent
		xPending = origPending
		xQLength = origQLength
		xSetICValues = origSetICValues
		xVaCreateNestedListPoint = origVaCreateNestedListPoint
		xutf8LookupString = origUTF8LookupString
	}()

	now := time.Unix(1000, 0)
	ximNow = func() time.Time { return now }

	// Simulated Xlib event queue + XIM state faithfully modeling libX11's
	// _XimRead / _XimPutBackEvent / IS_FABRICATED(im) / ic->commit_info.
	var (
		xQueue      []_XEvent
		commitInfo  string
		fabricated  bool
		setICCalls int
		stagedSpot _XPoint
		lastSpot   _XPoint
		committed  string
		forwarded  int
	)

	putBack := func(ev _XEvent) {
		fabricated = true
		xQueue = append([]_XEvent{ev}, xQueue...)
	}

	deliverCommitAndForward := func() {
		// kime-xim sends XIM_COMMIT("녕") followed by XIM_FORWARD_EVENT(Space).
		// libX11 prepends each via XPutBackEvent (LIFO), reversing their order
		// whenever both are handled before returning to the main event loop.
		commitInfo = "녕"
		putBack(makeXKeyEvent(_KeyPress, winXID, 0, 0))
		putBack(makeXKeyEvent(_KeyPress, winXID, spaceKeycode, 100))
	}

	w := &Window{
		native: newNativeWindowState(),
		platform: platformWindowState{
			handle: winXID,
			ic:     fakeIC,
		},
	}
	w.platform.preeditText = []rune("녕")
	w.platform.preeditFeedback = []_XIMFeedback{_XIMUnderline}
	w.native.composing = true
	w.platform.textInputCallback = func(_ *Window, text string) {
		committed += text
	}
	w.platform.preeditCallback = func(win *Window, text string, _, _ int) {
		// Mirrors ggui's TextInputWidget: when preedit clears, the caret
		// shrinks back left and SetTextInputRect is called immediately.
		if text == "" {
			win.SetTextInputRect(12, 20, 1, 16)
		}
	}

	_glfw = library{
		initialized: true,
		windows:     []*Window{w},
		platformWindow: platformLibraryWindowState{
			display:        fakeDisplay,
			im:             fakeIM,
			windowsByXID:   map[_XID]*Window{winXID: w},
			emptyEventPipe: [2]int{-1, -1},
		},
	}
	_glfw.platformWindow.keycodes[spaceKeycode] = KeySpace

	xPending = func(uintptr) int32 { return int32(len(xQueue)) }
	xQLength = func(uintptr) int32 { return int32(len(xQueue)) }
	xEventsQueued = func(uintptr, int32) int32 { return int32(len(xQueue)) }
	xFlush = func(uintptr) int32 { return 0 }
	xFree = func(uintptr) int32 { return 0 }
	xVaCreateNestedListPoint = func(_ int32, _ *byte, v1 *_XPoint, _ uintptr) uintptr {
		if v1 != nil {
			stagedSpot = *v1
		}
		return 1
	}
	xNextEvent = func(_ uintptr, out *_XEvent) int32 {
		*out = xQueue[0]
		xQueue = xQueue[1:]
		return 0
	}
	xSetICValues = func(_ uintptr, _ string, v1 uintptr, _ uintptr) uintptr {
		setICCalls++
		if v1 != 0 {
			lastSpot = stagedSpot
		}
		// Model libX11's _XimProtoSetICValues -> _XimRead -> XIfEvent(_CheckCMEvent):
		// drains queued ClientMessages (skipping non-CM events) until the reply arrives.
		kept := xQueue[:0]
		var cms []_XEvent
		for _, ev := range xQueue {
			if ev.EventType() == _ClientMessage {
				cms = append(cms, ev)
			} else {
				kept = append(kept, ev)
			}
		}
		xQueue = kept
		for _, cm := range cms {
			if cm.xclient().Data[0] == cmCommitAndFwd {
				deliverCommitAndForward()
			}
		}
		return 0
	}
	xFilterEvent = func(ev *_XEvent, _ _XID) bool {
		switch ev.EventType() {
		case _ClientMessage:
			switch ev.xclient().Data[0] {
			case cmPreeditClear:
				draw := _XIMPreeditDrawCallbackStruct{Caret: 0, ChgFirst: 0, ChgLength: 1}
				preeditDrawCallback(fakeIC, uintptr(winXID), uintptr(unsafe.Pointer(&draw)))
				return true
			case cmCommitAndFwd:
				// Normal event-loop processing delivers XIM_COMMIT first;
				// its fabricated KeyPress(0) is processed before Space's CM.
				commitInfo = "녕"
				putBack(makeXKeyEvent(_KeyPress, winXID, 0, 0))
				// Queue Space's forwarded KeyPress AFTER KeyPress(0) settles.
				xQueue = append(xQueue, makeXClientEvent(winXID, 3))
				return true
			case 3:
				putBack(makeXKeyEvent(_KeyPress, winXID, spaceKeycode, 100))
				return true
			}
		case _KeyPress:
			if fabricated {
				fabricated = false
				return false
			}
			if ev.xkey().Keycode == 0 {
				return false
			}
			// Forward raw Space press to kime-xim; kime-xim replies with
			// XIM_PREEDIT_DRAW("") followed by XIM_COMMIT("녕") + XIM_FORWARD_EVENT(Space).
			forwarded++
			xQueue = append(xQueue,
				makeXClientEvent(winXID, cmPreeditClear),
				makeXClientEvent(winXID, cmCommitAndFwd),
			)
			return true
		}
		return false
	}
	xutf8LookupString = func(_ uintptr, ev *_XKeyEvent, buf []byte, _ int32, _ *_KeySym, status *int32) int32 {
		if ev.Keycode == 0 {
			s := commitInfo
			commitInfo = ""
			if s == "" {
				*status = 0
				return 0
			}
			n := copy(buf, s)
			*status = _XLookupChars
			return int32(n)
		}
		if ev.Keycode == spaceKeycode {
			buf[0] = ' '
			*status = _XLookupBoth
			return 1
		}
		*status = 0
		return 0
	}

	// Already committed "안"; now user presses Space while composing "녕".
	committed = "안"
	xQueue = []_XEvent{makeXKeyEvent(_KeyPress, winXID, spaceKeycode, 100)}

	if err := x11PollEvents(); err != nil {
		t.Fatalf("x11PollEvents: %v", err)
	}

	if committed != "안녕 " {
		t.Fatalf("committed text = %q, want %q (setICCalls=%d, lastSpot=%+v, forwarded=%d)",
			committed, "안녕 ", setICCalls, lastSpot, forwarded)
	}
	if forwarded != 1 {
		t.Fatalf("Space forwarded %d times, want 1", forwarded)
	}
	if setICCalls != 0 {
		t.Fatalf("XSetICValues called %d times while XIM activity was in flight, want 0", setICCalls)
	}

	// Once the XIM defer window elapses and the queue is idle, the deferred
	// spot location flushes cleanly to XSetICValues.
	now = now.Add(ximSpotLocationDefer)
	if err := x11PollEvents(); err != nil {
		t.Fatalf("idle x11PollEvents: %v", err)
	}
	if setICCalls != 1 || lastSpot != (_XPoint{X: 12, Y: 36}) {
		t.Fatalf("after idle flush: setICCalls=%d lastSpot=%+v, want 1 and {12, 36}", setICCalls, lastSpot)
	}

	// While idle, moving to a new caret position updates XSetICValues immediately,
	// and a height/subpixel change mapping to the same integer spot point is deduplicated.
	w.SetTextInputRect(40, 20, 1, 16)
	if setICCalls != 2 || lastSpot != (_XPoint{X: 40, Y: 36}) {
		t.Fatalf("idle SetTextInputRect: setICCalls=%d lastSpot=%+v, want 2 and {40, 36}", setICCalls, lastSpot)
	}
	w.SetTextInputRect(40.4, 20.2, 2, 16.3)
	if setICCalls != 2 {
		t.Fatalf("duplicate integer spot triggered XSetICValues (%d calls, want 2)", setICCalls)
	}
}

// TestX11SyncXIMCallReversesPutBackLIFOEvents verifies Layer 2: even if a
// synchronous XIM call (such as XSetICValues or XmbResetIC) runs while both
// XIM_COMMIT and XIM_FORWARD_EVENT arrive in _XimRead and libX11 prepends them
// via XPutBackEvent in LIFO order, captureNormalizedPutBackEvents restores FIFO
// delivery without double-forwarding the key event.
func TestX11SyncXIMCallReversesPutBackLIFOEvents(t *testing.T) {
	const (
		winXID       _XID   = 0x77
		spaceKeycode uint32 = 65
		fakeIM              = uintptr(0x1001)
		fakeIC              = uintptr(0x2002)
		fakeDisplay         = uintptr(0x3003)
	)

	origGLFW := _glfw
	origNow := ximNow
	origEventsQueued := xEventsQueued
	origFilterEvent := xFilterEvent
	origFlush := xFlush
	origFree := xFree
	origNextEvent := xNextEvent
	origPending := xPending
	origQLength := xQLength
	origSetICValues := xSetICValues
	origVaCreateNestedListPoint := xVaCreateNestedListPoint
	origUTF8LookupString := xutf8LookupString
	defer func() {
		_glfw = origGLFW
		ximNow = origNow
		xEventsQueued = origEventsQueued
		xFilterEvent = origFilterEvent
		xFlush = origFlush
		xFree = origFree
		xNextEvent = origNextEvent
		xPending = origPending
		xQLength = origQLength
		xSetICValues = origSetICValues
		xVaCreateNestedListPoint = origVaCreateNestedListPoint
		xutf8LookupString = origUTF8LookupString
	}()

	var (
		xQueue     []_XEvent
		commitInfo string
		fabricated bool
		committed  string
		reforward  int
	)

	w := &Window{
		native: newNativeWindowState(),
		platform: platformWindowState{
			handle: winXID,
			ic:     fakeIC,
		},
	}
	w.platform.textInputCallback = func(_ *Window, text string) {
		committed += text
	}

	_glfw = library{
		initialized: true,
		windows:     []*Window{w},
		platformWindow: platformLibraryWindowState{
			display:        fakeDisplay,
			im:             fakeIM,
			windowsByXID:   map[_XID]*Window{winXID: w},
			emptyEventPipe: [2]int{-1, -1},
		},
	}
	_glfw.platformWindow.keycodes[spaceKeycode] = KeySpace

	xPending = func(uintptr) int32 { return int32(len(xQueue)) }
	xQLength = func(uintptr) int32 { return int32(len(xQueue)) }
	xEventsQueued = func(uintptr, int32) int32 { return int32(len(xQueue)) }
	xFlush = func(uintptr) int32 { return 0 }
	xFree = func(uintptr) int32 { return 0 }
	xVaCreateNestedListPoint = func(_ int32, _ *byte, v1 *_XPoint, _ uintptr) uintptr {
		return uintptr(unsafe.Pointer(v1))
	}
	xNextEvent = func(_ uintptr, out *_XEvent) int32 {
		*out = xQueue[0]
		xQueue = xQueue[1:]
		return 0
	}
	xSetICValues = func(_ uintptr, _ string, _ uintptr, _ uintptr) uintptr {
		// Simulate _XimRead prepending XIM_COMMIT("녕"), XIM_FORWARD_EVENT(Press Space),
		// and XIM_FORWARD_EVENT(Release Space) via XPutBackEvent (LIFO).
		commitInfo = "녕"
		fabricated = true
		xQueue = []_XEvent{
			makeXKeyEvent(_KeyRelease, winXID, spaceKeycode, 105),
			makeXKeyEvent(_KeyPress, winXID, spaceKeycode, 100),
			makeXKeyEvent(_KeyPress, winXID, 0, 0),
		}
		return 0
	}
	xFilterEvent = func(ev *_XEvent, _ _XID) bool {
		if ev.EventType() == _KeyPress {
			if fabricated {
				fabricated = false
				return false
			}
			if ev.xkey().Keycode != 0 {
				reforward++
				return true
			}
		}
		return false
	}
	xutf8LookupString = func(_ uintptr, ev *_XKeyEvent, buf []byte, _ int32, _ *_KeySym, status *int32) int32 {
		if ev.Keycode == 0 {
			s := commitInfo
			commitInfo = ""
			n := copy(buf, s)
			*status = _XLookupChars
			return int32(n)
		}
		if ev.Keycode == spaceKeycode {
			buf[0] = ' '
			*status = _XLookupBoth
			return 1
		}
		*status = 0
		return 0
	}

	// Idle SetTextInputRect invokes XSetICValues immediately; _XimRead leaves
	// LIFO-inverted events that captureNormalizedPutBackEvents normalizes.
	committed = "안"
	w.SetTextInputRect(10, 20, 1, 16)
	if len(_glfw.platformWindow.pendingX11Events) != 3 {
		t.Fatalf("pendingX11Events = %d, want 3", len(_glfw.platformWindow.pendingX11Events))
	}
	if !waitForAnyEvent(nil) {
		t.Fatal("waitForAnyEvent returned false with pending normalized events")
	}
	if err := x11PollEvents(); err != nil {
		t.Fatalf("x11PollEvents: %v", err)
	}
	if committed != "안녕 " {
		t.Fatalf("committed = %q, want %q", committed, "안녕 ")
	}
	if reforward != 0 {
		t.Fatalf("forwarded Space was re-forwarded %d times (IS_FABRICATED clobbered)", reforward)
	}
}

func TestNormalizeXIMPutBackEventsEdgeCases(t *testing.T) {
	const w1, w2 _XID = 1, 2
	kp0 := makeXKeyEvent(_KeyPress, w1, 0, 0)
	kpSpace := makeXKeyEvent(_KeyPress, w1, 65, 100)
	krSpace := makeXKeyEvent(_KeyRelease, w1, 65, 105)
	kpOtherWin := makeXKeyEvent(_KeyPress, w2, 65, 100)
	var motion _XEvent
	motion.xany().Type = _MotionNotify
	motion.xany().Window = w1

	t.Run("already FIFO stays unchanged", func(t *testing.T) {
		got := normalizeXIMPutBackEvents([]_XEvent{kp0, kpSpace})
		if got[0].event.xkey().Keycode != 0 || got[0].skipFilter || got[1].event.xkey().Keycode != 65 || got[1].skipFilter {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("inverted commit and space reversed with skipFilter on commit", func(t *testing.T) {
		got := normalizeXIMPutBackEvents([]_XEvent{kpSpace, kp0})
		if got[0].event.xkey().Keycode != 0 || !got[0].skipFilter || got[1].event.xkey().Keycode != 65 || got[1].skipFilter {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("inverted release+press+commit plus trailing motion preserves tail", func(t *testing.T) {
		got := normalizeXIMPutBackEvents([]_XEvent{krSpace, kpSpace, kp0, motion})
		if len(got) != 4 ||
			got[0].event.EventType() != _KeyPress || got[0].event.xkey().Keycode != 0 || !got[0].skipFilter ||
			got[1].event.EventType() != _KeyPress || got[1].event.xkey().Keycode != 65 || got[1].skipFilter ||
			got[2].event.EventType() != _KeyRelease || got[2].event.xkey().Keycode != 65 || got[2].skipFilter ||
			got[3].event.EventType() != _MotionNotify {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("different window prefix is not reordered", func(t *testing.T) {
		got := normalizeXIMPutBackEvents([]_XEvent{kpOtherWin, kp0})
		if got[0].event.xany().Window != w2 || got[0].skipFilter || got[1].event.xkey().Keycode != 0 || got[1].skipFilter {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("commit-only pair keeps skipFilter false", func(t *testing.T) {
		got := normalizeXIMPutBackEvents([]_XEvent{kp0, kp0})
		if got[0].skipFilter || got[1].skipFilter {
			t.Fatalf("commit-only pair should not set skipFilter: %+v", got)
		}
	})
}
