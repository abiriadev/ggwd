// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	testXIMWindow   _XID   = 0x42
	testIMWindow    _XID   = 0x43 // the window libX11 gets the input method's messages on
	testXIMProtocol _Atom  = 0x99 // _XIM_PROTOCOL
	testIMHandle           = uintptr(0x1001)
	testICHandle           = uintptr(0x2002)
	testDisplay            = uintptr(0x3003)
	keycodeSpace    uint32 = 65
	keycodeB        uint32 = 56
)

// stub sets *p to v until the test ends.
func stub[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func keyEvent(typ int32, keycode uint32, serial _Culong, time _Time) _XEvent {
	var ev _XEvent
	k := ev.xkey()
	k.Type = typ
	k.Window = testXIMWindow
	k.Keycode = keycode
	k.Serial = serial
	k.Time = time
	return ev
}

// ximMessage is a message of the input method, which arrives as a
// ClientMessage.
type ximMessage struct {
	commit       string   // XIM_COMMIT
	forward      *_XEvent // XIM_FORWARD_EVENT
	preeditClear bool     // XIM_PREEDIT_DRAW that empties the composition
	reply        bool     // the reply to a synchronous request
}

func commit(s string) ximMessage    { return ximMessage{commit: s} }
func forward(ev _XEvent) ximMessage { return ximMessage{forward: &ev} }

// fakeXlib models what of Xlib and its XIM client the order of the input
// method's events depends on: the event queue and XPutBackEvent, the wait for
// the reply of a synchronous XIM request (_XimRead), the mark on the key
// events libX11 puts back, and the committed strings.
//
// With serialMark, it is libX11 1.8.10 and newer: the mark is the serial of
// the newest event put back, and the committed strings are a FIFO. Without,
// it is libX11 1.8.9 and older: the mark is a flag, and the committed strings
// are a stack.
type fakeXlib struct {
	t          *testing.T
	serialMark bool

	queue    []_XEvent
	messages []ximMessage // by the first data item of their ClientMessage

	fabricated       bool
	fabricatedSerial _Culong
	commits          []string
	lastRequest      _Culong // LastKnownRequestProcessed

	now            time.Time
	failNestedList bool
	nestedList     _XPoint

	// onKey is the input method's answer to a key event it gets.
	onKey func(k _XKeyEvent) []ximMessage
	// onRequest is what the input method sends before its reply to a
	// synchronous request, and after it in the same read.
	onRequest func() (before, after []ximMessage)

	forwarded []_XKeyEvent // the key events that went to the input method
	spots     []_XPoint    // the spot locations XSetICValues set
	text      string       // the text the window got
}

func newFakeXlib(t *testing.T, serialMark bool) (*fakeXlib, *Window) {
	f := &fakeXlib{t: t, serialMark: serialMark, now: time.Unix(1000, 0), lastRequest: 500}

	w := &Window{
		native: newNativeWindowState(),
		platform: platformWindowState{
			handle: testXIMWindow,
			ic:     testICHandle,
		},
	}
	w.native.textEnabled = true
	w.platform.textInputCallback = func(_ *Window, text string) { f.text += text }

	stub(t, &_glfw, library{
		initialized: true,
		windows:     []*Window{w},
		platformWindow: platformLibraryWindowState{
			display:        testDisplay,
			im:             testIMHandle,
			windowsByXID:   map[_XID]*Window{testXIMWindow: w},
			emptyEventPipe: [2]int{-1, -1},
		},
	})
	_glfw.platformWindow.keycodes[keycodeSpace] = KeySpace
	_glfw.platformWindow.keycodes[keycodeB] = KeyB
	// No key repeat detection, which peeks at the queue.
	_glfw.platformWindow.xkb.detectable = true

	stub(t, &ximNow, func() time.Time { return f.now })
	stub(t, &xPending, func(uintptr) int32 { return int32(len(f.queue)) })
	stub(t, &xQLength, func(uintptr) int32 { return int32(len(f.queue)) })
	stub(t, &xEventsQueued, func(uintptr, int32) int32 { return int32(len(f.queue)) })
	stub(t, &xNextEvent, f.nextEvent)
	stub(t, &xPutBackEvent, func(_ uintptr, ev *_XEvent) int32 {
		f.queue = slices.Insert(f.queue, 0, *ev)
		return 0
	})
	stub(t, &xFlush, func(uintptr) int32 { return 0 })
	stub(t, &xFree, func(uintptr) int32 { return 0 })
	stub(t, &xSetICFocus, func(uintptr) {})
	stub(t, &xUnsetICFocus, func(uintptr) {})
	stub(t, &xFilterEvent, f.filterEvent)
	stub(t, &xutf8LookupString, f.lookupString)
	stub(t, &xVaCreateNestedListPoint, func(_ int32, _ *byte, v *_XPoint, _ uintptr) uintptr {
		if f.failNestedList {
			return 0
		}
		f.nestedList = *v
		return 1
	})
	stub(t, &xSetICValues, func(uintptr, string, uintptr, uintptr) uintptr {
		f.spots = append(f.spots, f.nestedList)
		f.request()
		return 0
	})
	stub(t, &xmbResetIC, func(uintptr) uintptr {
		f.request()
		return 0
	})
	return f, w
}

func (f *fakeXlib) nextEvent(_ uintptr, ev *_XEvent) int32 {
	if len(f.queue) == 0 {
		f.t.Fatal("XNextEvent on an empty queue would block")
	}
	*ev = f.queue[0]
	f.queue = f.queue[1:]
	return 0
}

// send queues the input method's messages.
func (f *fakeXlib) send(messages ...ximMessage) {
	for _, m := range messages {
		var ev _XEvent
		cm := ev.xclient()
		cm.Type = _ClientMessage
		cm.Window = testIMWindow
		cm.MessageType = testXIMProtocol
		cm.Format = 32
		cm.Data[0] = _Clong(len(f.messages))
		f.messages = append(f.messages, m)
		f.queue = append(f.queue, ev)
	}
}

func (f *fakeXlib) putBack(ev _XEvent) {
	k := ev.xkey()
	f.fabricated = true
	if f.serialMark && k.Serial != 0 {
		f.fabricatedSerial = k.Serial
	}
	f.queue = slices.Insert(f.queue, 0, ev)
}

// handle is libX11's handling of a message of the input method.
func (f *fakeXlib) handle(m ximMessage) {
	switch {
	case m.commit != "":
		f.commits = append(f.commits, m.commit)
		f.putBack(keyEvent(_KeyPress, 0, f.lastRequest, 0))
	case m.forward != nil:
		f.putBack(*m.forward)
	case m.preeditClear:
		w := _glfw.platformWindow.windowsByXID[testXIMWindow]
		draw := _XIMPreeditDrawCallbackStruct{ChgLength: int32(len(w.platform.preeditText))}
		preeditDrawCallback(testICHandle, uintptr(testXIMWindow), uintptr(unsafe.Pointer(&draw)))
	}
}

// request is a synchronous XIM request: _XimRead takes the input method's
// messages off the queue, wherever they are, and handles them until the
// reply.
func (f *fakeXlib) request() {
	f.lastRequest++
	var before, after []ximMessage
	if f.onRequest != nil {
		before, after = f.onRequest()
	}
	f.send(before...)
	f.send(ximMessage{reply: true})
	f.send(after...)
	for {
		i := slices.IndexFunc(f.queue, func(ev _XEvent) bool {
			return ev.EventType() == _ClientMessage && ev.xclient().MessageType == testXIMProtocol
		})
		if i < 0 {
			f.t.Fatal("no reply to the request")
		}
		m := f.messages[f.queue[i].xclient().Data[0]]
		f.queue = slices.Delete(f.queue, i, i+1)
		if m.reply {
			return
		}
		f.handle(m)
	}
}

func (f *fakeXlib) filterEvent(ev *_XEvent, _ _XID) bool {
	switch ev.EventType() {
	case _ClientMessage:
		if ev.xclient().MessageType != testXIMProtocol {
			return false
		}
		f.handle(f.messages[ev.xclient().Data[0]])
		return true
	case _KeyPress, _KeyRelease:
		k := ev.xkey()
		if k.Window != testXIMWindow {
			return false
		}
		marked := f.fabricated
		if f.serialMark && k.Serial != 0 {
			marked = k.Serial == f.fabricatedSerial
		}
		if marked {
			f.fabricated = false
			f.fabricatedSerial = 0
			return false
		}
		// A key event without the mark goes to the input method.
		f.forwarded = append(f.forwarded, *k)
		if f.onKey != nil {
			f.send(f.onKey(*k)...)
		}
		return true
	}
	return false
}

func (f *fakeXlib) lookupString(_ uintptr, k *_XKeyEvent, buf []byte, _ int32, _ *_KeySym, status *int32) int32 {
	var s string
	switch k.Keycode {
	case 0:
		if len(f.commits) == 0 {
			*status = 0
			return 0
		}
		if f.serialMark {
			s, f.commits = f.commits[0], f.commits[1:]
		} else {
			s, f.commits = f.commits[len(f.commits)-1], f.commits[:len(f.commits)-1]
		}
		*status = _XLookupChars
		return int32(copy(buf, s))
	case keycodeSpace:
		s = " "
	case keycodeB:
		s = "b"
	default:
		*status = 0
		return 0
	}
	*status = _XLookupBoth
	return int32(copy(buf, s))
}

func forEachLibX11(t *testing.T, test func(t *testing.T, serialMark bool)) {
	t.Run("libX11 1.8.9", func(t *testing.T) { test(t, false) })
	t.Run("libX11 1.8.10", func(t *testing.T) { test(t, true) })
}

// TestX11KimeSpaceOrdering types Space after "안" while "녕" is composed. kime
// answers the key press with XIM_PREEDIT_DRAW(""), XIM_COMMIT("녕") and
// XIM_FORWARD_EVENT(Space). The empty composition moves the caret back, and
// the application sets the spot location. With an XSetICValues at once,
// libX11 handles the commit and the forwarded key while it waits for the
// reply, and puts them back in reverse: "안 녕". The spot location waits.
func TestX11KimeSpaceOrdering(t *testing.T) {
	forEachLibX11(t, func(t *testing.T, serialMark bool) {
		f, w := newFakeXlib(t, serialMark)
		f.text = "안"
		w.platform.preeditText = []rune("녕")
		w.platform.preeditFeedback = []_XIMFeedback{_XIMUnderline}
		w.native.composing = true
		w.platform.preeditCallback = func(w *Window, text string, _, _ int) {
			if text == "" {
				w.SetTextInputRect(12, 20, 1, 16)
			}
		}
		f.onKey = func(k _XKeyEvent) []ximMessage {
			var ev _XEvent
			*ev.xkey() = k
			return []ximMessage{{preeditClear: true}, commit("녕"), forward(ev)}
		}
		f.queue = []_XEvent{keyEvent(_KeyPress, keycodeSpace, 10, 100)}

		if err := x11PollEvents(); err != nil {
			t.Fatal(err)
		}
		if f.text != "안녕 " {
			t.Errorf("text = %q, want %q", f.text, "안녕 ")
		}
		if len(f.forwarded) != 1 {
			t.Errorf("%d key events went to the input method, want 1", len(f.forwarded))
		}
		if len(f.spots) != 0 {
			t.Fatalf("XSetICValues set %v while the input method was busy", f.spots)
		}

		f.now = f.now.Add(ximSpotLocationDefer)
		if err := x11PollEvents(); err != nil {
			t.Fatal(err)
		}
		if want := []_XPoint{{X: 12, Y: 36}}; !slices.Equal(f.spots, want) {
			t.Fatalf("spot locations = %v, want %v", f.spots, want)
		}

		// Once the input method is idle, a spot location goes at once, and
		// one at the same point in whole pixels does not go again.
		w.SetTextInputRect(40, 20, 1, 16)
		w.SetTextInputRect(40.4, 20.2, 2, 16.3)
		if want := []_XPoint{{X: 12, Y: 36}, {X: 40, Y: 36}}; !slices.Equal(f.spots, want) {
			t.Fatalf("spot locations = %v, want %v", f.spots, want)
		}
	})
}

// TestX11SyncXIMCallKeepsEventOrder makes the input method send a commit and
// a forwarded key press and release while libX11 waits for the reply to a
// synchronous request, and another commit and key press after the reply. The
// events libX11 put back come in the order the input method sent them, and
// the messages after the reply stay on Xlib's queue, to be handled one by
// one. No key event goes to the input method again.
func TestX11SyncXIMCallKeepsEventOrder(t *testing.T) {
	requests := []struct {
		name string
		make func(t *testing.T, w *Window)
	}{
		{"ResetInputContext", func(t *testing.T, w *Window) {
			if err := w.ResetInputContext(); err != nil {
				t.Fatal(err)
			}
		}},
		{"SetTextInputRect", func(_ *testing.T, w *Window) { w.SetTextInputRect(10, 20, 1, 16) }},
	}
	for _, r := range requests {
		t.Run(r.name, func(t *testing.T) {
			forEachLibX11(t, func(t *testing.T, serialMark bool) {
				f, w := newFakeXlib(t, serialMark)
				f.text = "안"
				f.onRequest = func() (before, after []ximMessage) {
					return []ximMessage{
						commit("녕"),
						forward(keyEvent(_KeyPress, keycodeSpace, 10, 100)),
						forward(keyEvent(_KeyRelease, keycodeSpace, 11, 105)),
					}, []ximMessage{
						commit("하"),
						forward(keyEvent(_KeyPress, keycodeB, 12, 110)),
					}
				}

				r.make(t, w)

				pending := _glfw.platformWindow.pendingX11Events
				var got []string
				for _, e := range pending {
					got = append(got, describeKeyEvent(e))
				}
				want := []string{"press 0 skip", "press 65 skip", "release 65"}
				if !slices.Equal(got, want) {
					t.Errorf("events put back = %v, want %v", got, want)
				}
				if len(f.queue) != 2 {
					t.Errorf("Xlib's queue holds %d events, want the 2 messages after the reply", len(f.queue))
				}

				if err := x11PollEvents(); err != nil {
					t.Fatal(err)
				}
				if f.text != "안녕 하b" {
					t.Errorf("text = %q, want %q", f.text, "안녕 하b")
				}
				if len(f.forwarded) != 0 {
					t.Errorf("key events went to the input method again: %v", f.forwarded)
				}
			})
		})
	}
}

func describeKeyEvent(e pendingX11Event) string {
	s := "press"
	if e.event.EventType() == _KeyRelease {
		s = "release"
	}
	s = fmt.Sprintf("%s %d", s, e.event.xkey().Keycode)
	if e.skipFilter {
		s += " skip"
	}
	return s
}

// TestX11PutBackEventsAfterQueuedOnes makes a second synchronous request
// while the events put back during the first are handled: the text callback
// of the first commit resets the input context, and the input method commits
// again. The second commit comes after the events of the first request, and
// only its key event goes through XFilterEvent, as the mark is on it.
func TestX11PutBackEventsAfterQueuedOnes(t *testing.T) {
	forEachLibX11(t, func(t *testing.T, serialMark bool) {
		f, w := newFakeXlib(t, serialMark)
		f.text = "안"
		requests := [][]ximMessage{
			{commit("녕"), forward(keyEvent(_KeyPress, keycodeSpace, 10, 100))},
			{commit("요")},
		}
		f.onRequest = func() (before, after []ximMessage) {
			before, requests = requests[0], requests[1:]
			return before, nil
		}
		w.platform.textInputCallback = func(w *Window, text string) {
			f.text += text
			if text == "녕" {
				if err := w.ResetInputContext(); err != nil {
					t.Fatal(err)
				}
			}
		}

		w.SetTextInputRect(10, 20, 1, 16)
		if err := x11PollEvents(); err != nil {
			t.Fatal(err)
		}
		if f.text != "안녕 요" {
			t.Errorf("text = %q, want %q", f.text, "안녕 요")
		}
		if len(f.forwarded) != 0 {
			t.Errorf("key events went to the input method again: %v", f.forwarded)
		}
	})
}

// TestX11SpotLocationAfterTextInputEnds sets a spot location that waits, and
// ends text input before it goes. The spot location still goes. A spot
// location that XSetICValues did not set goes when it is set again.
func TestX11SpotLocationAfterTextInputEnds(t *testing.T) {
	f, w := newFakeXlib(t, true)

	w.deferXIMSpotLocation()
	w.SetTextInputRect(12, 20, 1, 16)
	w.x11SetTextInputEnabled(false)
	f.now = f.now.Add(ximSpotLocationDefer)
	if err := x11PollEvents(); err != nil {
		t.Fatal(err)
	}
	if want := []_XPoint{{X: 12, Y: 36}}; !slices.Equal(f.spots, want) {
		t.Fatalf("spot locations = %v, want %v", f.spots, want)
	}

	f.failNestedList = true
	w.SetTextInputRect(30, 20, 1, 16)
	f.failNestedList = false
	w.SetTextInputRect(30.4, 20, 1, 16)
	if want := []_XPoint{{X: 12, Y: 36}, {X: 30, Y: 36}}; !slices.Equal(f.spots, want) {
		t.Fatalf("spot locations = %v, want %v", f.spots, want)
	}
}

// TestX11SpotLocationSetDuringXSetICValues sets the spot location back to
// the one sent before while XSetICValues sends another. The one set last goes
// after the call.
func TestX11SpotLocationSetDuringXSetICValues(t *testing.T) {
	f, w := newFakeXlib(t, true)
	w.SetTextInputRect(5, 20, 1, 16)
	f.onRequest = func() (before, after []ximMessage) {
		f.onRequest = nil
		w.SetTextInputRect(5.2, 20, 1, 16)
		return nil, nil
	}
	w.SetTextInputRect(30, 20, 1, 16)
	if err := x11PollEvents(); err != nil {
		t.Fatal(err)
	}
	if want := []_XPoint{{X: 5, Y: 36}, {X: 30, Y: 36}, {X: 5, Y: 36}}; !slices.Equal(f.spots, want) {
		t.Fatalf("spot locations = %v, want %v", f.spots, want)
	}
}

// TestX11WaitEventsEndsForSpotLocation waits for events, with no event to
// come, while a spot location waits for ximSpotLocationDefer. The wait ends
// when the spot location can go, and the spot location goes.
func TestX11WaitEventsEndsForSpotLocation(t *testing.T) {
	f, w := newFakeXlib(t, true)
	stub(t, &ximNow, time.Now)

	var connection, empty [2]int
	for _, p := range []*[2]int{&connection, &empty} {
		if err := unix.Pipe2(p[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			unix.Close(p[0])
			unix.Close(p[1])
		})
	}
	stub(t, &xConnectionNumber, func(uintptr) int32 { return int32(connection[0]) })
	_glfw.platformWindow.emptyEventPipe = empty

	w.deferXIMSpotLocation()
	w.SetTextInputRect(12, 20, 1, 16)
	if len(f.spots) != 0 {
		t.Fatalf("spot locations = %v before the wait ended", f.spots)
	}

	done := make(chan error)
	go func() { done <- x11WaitEvents() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		writeEmptyEvent()
		<-done
		t.Fatal("the wait did not end when the spot location could go")
	}
	if want := []_XPoint{{X: 12, Y: 36}}; !slices.Equal(f.spots, want) {
		t.Fatalf("spot locations = %v, want %v", f.spots, want)
	}
}

func TestSpotLocationDeadline(t *testing.T) {
	_, w := newFakeXlib(t, true)
	if _, ok := spotLocationDeadline(); ok {
		t.Fatal("a deadline with no spot location")
	}

	w.deferXIMSpotLocation()
	w.SetTextInputRect(12, 20, 1, 16)
	deadline, ok := spotLocationDeadline()
	if want := ximNow().Add(ximSpotLocationDefer); !ok || !deadline.Equal(want) {
		t.Fatalf("deadline = %v, %v, want %v", deadline, ok, want)
	}

	// While the input method composes, the spot location waits for the
	// composition to end, which an event reports.
	w.native.composing = true
	if _, ok := spotLocationDeadline(); ok {
		t.Fatal("a deadline while the input method composes")
	}
}

func TestQueuePutBackEvents(t *testing.T) {
	_, _ = newFakeXlib(t, true)
	commitPress := keyEvent(_KeyPress, 0, 600, 0)
	spacePress := keyEvent(_KeyPress, keycodeSpace, 10, 100)
	spaceRelease := keyEvent(_KeyRelease, keycodeSpace, 11, 105)
	// The TCP transport of libX11 wakes itself with a key press on a window
	// of its own, which XFilterEvent has to see.
	wake := keyEvent(_KeyPress, 0, 601, 0)
	wake.xkey().Window = testIMWindow

	// Newest first, as libX11 puts them back.
	queuePutBackEvents([]_XEvent{spaceRelease, wake, spacePress, commitPress})
	queuePutBackEvents(nil)
	var got []string
	for _, e := range _glfw.platformWindow.pendingX11Events {
		got = append(got, describeKeyEvent(e))
	}
	if want := []string{"press 0 skip", "press 65 skip", "press 0", "release 65"}; !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}

	// The mark moved to the newest event, so the one before skips XFilterEvent.
	queuePutBackEvents([]_XEvent{commitPress})
	got = got[:0]
	for _, e := range _glfw.platformWindow.pendingX11Events {
		got = append(got, describeKeyEvent(e))
	}
	if want := []string{"press 0 skip", "press 65 skip", "press 0", "release 65 skip", "press 0"}; !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}

// TestCallXIMSyncWithoutMark leaves the queue as it was when a call takes the
// mark off the queue, which no call does.
func TestCallXIMSyncWithoutMark(t *testing.T) {
	f, _ := newFakeXlib(t, true)
	a := keyEvent(_KeyPress, keycodeB, 20, 200)
	b := keyEvent(_KeyRelease, keycodeB, 21, 205)
	f.queue = []_XEvent{a, b}

	callXIMSync(func() {
		if !isPutBackMark(&f.queue[0]) {
			t.Fatal("no mark on the head of the queue")
		}
		f.queue = f.queue[1:]
	})
	if len(f.queue) != 2 || f.queue[0] != a || f.queue[1] != b {
		t.Fatal("the queue changed")
	}
	if len(_glfw.platformWindow.pendingX11Events) != 0 {
		t.Fatal("events queued as put back")
	}
}
