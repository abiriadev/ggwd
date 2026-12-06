// Copyright 2026 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build freebsd || linux || netbsd

package glfw

import (
	"slices"
	"sync"
	"time"
	"unicode"
	"unsafe"

	"github.com/ebitengine/purego"
)

// PreeditCallback is called when the composition the input method shows
// changes. selStartInBytes and selEndInBytes delimit the highlighted part of
// text, and are both the caret position when nothing is highlighted. An empty
// text means the composition has ended.
type PreeditCallback func(w *Window, text string, selStartInBytes, selEndInBytes int)

// TextInputCallback is called with text produced by the keyboard input path,
// which is either committed by the input method or typed directly.
type TextInputCallback func(w *Window, text string)

// TextInputActiveCallback reports whether the application is taking text
// input.
type TextInputActiveCallback func(w *Window) bool

// SetPreeditCallback sets the callback reporting composition updates, and
// returns the previously set one.
//
// Compositions are reported only when the input method supports the
// on-the-spot input style. Otherwise the input method draws the composition
// itself and this callback is never called.
func (w *Window) SetPreeditCallback(cbfun PreeditCallback) (PreeditCallback, error) {
	if !_glfw.initialized {
		return nil, NotInitialized
	}
	old := w.platform.preeditCallback
	w.platform.preeditCallback = cbfun
	return old, nil
}

// SetTextInputCallback sets the callback reporting committed text, and returns
// the previously set one.
func (w *Window) SetTextInputCallback(cbfun TextInputCallback) (TextInputCallback, error) {
	if !_glfw.initialized {
		return nil, NotInitialized
	}
	old := w.platform.textInputCallback
	w.platform.textInputCallback = cbfun
	return old, nil
}

// SetTextInputActiveCallback sets the callback reporting whether the
// application is taking text input, and returns the previously set one.
//
// While the application is taking text input, a key press is reported only
// once the input method has declined it. Key presses are reported as they
// arrive when no callback is set.
func (w *Window) SetTextInputActiveCallback(cbfun TextInputActiveCallback) (TextInputActiveCallback, error) {
	if !_glfw.initialized {
		return nil, NotInitialized
	}
	old := w.platform.textInputActiveCallback
	w.platform.textInputActiveCallback = cbfun
	return old, nil
}

// textInputActive reports whether the application is taking text input: what
// the callback says, or else whether text input is enabled for the window.
func (w *Window) textInputActive() bool {
	if w.platform.textInputActiveCallback == nil {
		return w.native.textEnabled
	}
	return w.platform.textInputActiveCallback(w)
}

// inputText reports text produced by the keyboard input path. plain reports
// whether the text was produced without a modifier combination the platform
// treats as a shortcut. Text from a shortcut chord, and control characters,
// are dropped: neither is text the application can insert.
func (w *Window) inputText(text string, plain bool) {
	if !plain {
		return
	}
	if w.consumeDiscardedText(text) {
		return
	}
	if w.platform.textInputCallback == nil {
		return
	}
	// The same characters the character callback drops, so that what the input
	// method commits and what an ordinary key press produces agree.
	filtered := make([]rune, 0, len(text))
	for _, r := range text {
		if !isTextCodepoint(r) {
			continue
		}
		filtered = append(filtered, r)
	}
	if len(filtered) == 0 {
		return
	}
	w.platform.textInputCallback(w, string(filtered))
}

// The XIM callbacks registered for the on-the-spot input style. The nested
// list handed to XCreateIC refers to the names and the values, so both live at
// package level to stay valid for as long as the input contexts do. They are
// used on the main thread only.
var (
	preeditStartCallbackName = []byte("preeditStartCallback\x00")
	preeditDoneCallbackName  = []byte("preeditDoneCallback\x00")
	preeditDrawCallbackName  = []byte("preeditDrawCallback\x00")
	preeditCaretCallbackName = []byte("preeditCaretCallback\x00")

	preeditStartCallbackValue _XIMCallback
	preeditDoneCallbackValue  _XIMCallback
	preeditDrawCallbackValue  _XIMCallback
	preeditCaretCallbackValue _XIMCallback
)

// setInputMethodDestroyCallback asks the input method to report its
// destruction.
//
// setInputMethodDestroyCallback must be called from the main thread.
func setInputMethodDestroyCallback() {
	// Xlib copies the callback, so it does not have to outlive the call.
	callback := _XIMCallback{Callback: inputMethodDestroyCallbackPtr()}
	xSetIMValues(_glfw.platformWindow.im, "destroyCallback", &callback, 0)
}

var inputMethodDestroyCallbackPtr = sync.OnceValue(func() uintptr {
	return purego.NewCallback(inputMethodDestroyCallback)
})

// inputMethodDestroyCallback drops the input method and the input contexts it
// created, which Xlib frees as soon as the callback returns. An input method is
// destroyed when the input method server it talks to exits (#3618).
func inputMethodDestroyCallback(im uintptr, clientData uintptr, callData uintptr) uintptr {
	_glfw.platformWindow.im = 0
	for _, w := range _glfw.windows {
		w.platform.ic = 0
		w.platform.spotLocationPending = false
		w.platform.spotLocationSent = false
	}
	return 0
}

// createInputContext creates the window's X input context. The context is 0
// when no input method is available.
//
// createInputContext must be called from the main thread.
func (w *Window) createInputContext() {
	if _glfw.platformWindow.im == 0 {
		return
	}

	if _glfw.platformWindow.imStyle&_XIMPreeditCallbacks != 0 {
		w.platform.ic = w.createOnTheSpotInputContext()
		if w.platform.ic != 0 {
			return
		}
		// The input method advertised the on-the-spot style but would not
		// create a context in it, so fall back to over-the-spot, where the
		// input method draws the composition itself.
		_glfw.platformWindow.imStyle = _XIMPreeditNothing | _XIMStatusNothing
	}

	w.platform.ic = xCreateIC(_glfw.platformWindow.im,
		"inputStyle",
		_glfw.platformWindow.imStyle,
		"clientWindow",
		w.platform.handle,
		"focusWindow",
		w.platform.handle,
		0)
}

// createOnTheSpotInputContext creates an input context that reports its
// composition through the preedit callbacks, and returns 0 on failure.
//
// createOnTheSpotInputContext must be called from the main thread.
func (w *Window) createOnTheSpotInputContext() uintptr {
	// The window is identified to the callbacks by its XID rather than by a Go
	// pointer, which must not be stored in memory handed to a C library.
	clientData := uintptr(w.platform.handle)
	preeditStartCallbackValue = _XIMCallback{ClientData: clientData, Callback: preeditStartCallbackPtr()}
	preeditDoneCallbackValue = _XIMCallback{ClientData: clientData, Callback: preeditDoneCallbackPtr()}
	preeditDrawCallbackValue = _XIMCallback{ClientData: clientData, Callback: preeditDrawCallbackPtr()}
	preeditCaretCallbackValue = _XIMCallback{ClientData: clientData, Callback: preeditCaretCallbackPtr()}

	list := xVaCreateNestedList(0,
		&preeditStartCallbackName[0], &preeditStartCallbackValue,
		&preeditDoneCallbackName[0], &preeditDoneCallbackValue,
		&preeditDrawCallbackName[0], &preeditDrawCallbackValue,
		&preeditCaretCallbackName[0], &preeditCaretCallbackValue,
		0)
	if list == 0 {
		return 0
	}
	defer xFree(list)

	return xCreateICPreedit(_glfw.platformWindow.im,
		"inputStyle",
		_glfw.platformWindow.imStyle,
		"clientWindow",
		w.platform.handle,
		"focusWindow",
		w.platform.handle,
		"preeditAttributes",
		list,
		0)
}

// preeditWindow returns the window the XIM callback client data identifies, or
// nil when the window has already been destroyed.
func preeditWindow(clientData uintptr) *Window {
	return _glfw.platformWindow.windowsByXID[_XID(clientData)]
}

// The XIM callback trampolines. Registering a Go function as a C callback is
// permanent, so each is created once.
var (
	preeditStartCallbackPtr = sync.OnceValue(func() uintptr {
		return purego.NewCallback(preeditStartCallback)
	})
	preeditDoneCallbackPtr = sync.OnceValue(func() uintptr {
		return purego.NewCallback(preeditDoneCallback)
	})
	preeditDrawCallbackPtr = sync.OnceValue(func() uintptr {
		return purego.NewCallback(preeditDrawCallback)
	})
	preeditCaretCallbackPtr = sync.OnceValue(func() uintptr {
		return purego.NewCallback(preeditCaretCallback)
	})
)

// preeditStartCallback returns the maximum length of the composition, which is
// -1 for unlimited.
func preeditStartCallback(ic uintptr, clientData uintptr, callData uintptr) uintptr {
	w := preeditWindow(clientData)
	if w == nil {
		return ^uintptr(0)
	}
	// A new composition means the input method dropped the discarded one.
	w.platform.discardedText = ""
	w.clearPreedit()
	w.deferXIMSpotLocation()
	return ^uintptr(0)
}

func preeditDoneCallback(ic uintptr, clientData uintptr, callData uintptr) uintptr {
	w := preeditWindow(clientData)
	if w == nil {
		return 0
	}
	w.deferXIMSpotLocation()
	w.clearPreedit()
	w.inputPreedit()
	return 0
}

func (w *Window) clearPreedit() {
	w.platform.preeditText = w.platform.preeditText[:0]
	w.platform.preeditFeedback = w.platform.preeditFeedback[:0]
	w.platform.preeditCaret = 0
}

// ResetInputContext discards the composition the input method holds. The
// discarded composition is not reported.
//
// ResetInputContext must be called from the main thread.
func (w *Window) ResetInputContext() error {
	if !_glfw.initialized {
		return NotInitialized
	}
	if activePlatform == PlatformWayland {
		wlResetInputContext(w)
		return nil
	}
	if w.platform.ic == 0 {
		return nil
	}
	// Resetting deletes the pending input, so the buffered composition has to
	// go with it. A reset returns the composition it deleted, and must do so
	// whenever one was visible, leaving the input method with nothing further
	// to report. One that returns nothing may instead report the composition
	// as a commit, so remember it to recognize it if it comes back.
	var s uintptr
	callXIMSync(func() { s = xmbResetIC(w.platform.ic) })
	if s != 0 {
		xFree(s)
		w.platform.discardedText = ""
	} else {
		w.platform.discardedText = string(w.platform.preeditText)
	}
	w.clearPreedit()
	return nil
}

// consumeDiscardedText reports whether text is the composition a reset
// discarded, reported one last time by an input method that commits what it
// was holding instead of dropping it. Such a commit belongs to the target that
// was abandoned, which no longer exists, so it is nobody's input.
//
// The composition is only ever reported once, so the first text after a reset
// settles it either way: it is the discarded composition, or the input method
// dropped it as asked and this is new input.
func (w *Window) consumeDiscardedText(text string) bool {
	if w.platform.discardedText == "" {
		return false
	}
	discarded := w.platform.discardedText
	w.platform.discardedText = ""
	return text == discarded
}

func preeditDrawCallback(ic uintptr, clientData uintptr, callData uintptr) uintptr {
	w := preeditWindow(clientData)
	if w == nil || callData == 0 {
		return 0
	}
	draw := (*_XIMPreeditDrawCallbackStruct)(unsafe.Pointer(callData))

	// The input method addresses the composition it has drawn so far, so clamp
	// the change to what is actually buffered.
	first := min(max(int(draw.ChgFirst), 0), len(w.platform.preeditText))
	length := min(max(int(draw.ChgLength), 0), len(w.platform.preeditText)-first)

	if draw.Text == 0 {
		// The change is a deletion.
		w.platform.preeditText = replaceSlice(w.platform.preeditText, first, length, nil)
		w.platform.preeditFeedback = replaceSlice(w.platform.preeditFeedback, first, length, nil)
	} else if text := (*_XIMText)(unsafe.Pointer(draw.Text)); text.String == 0 && text.Length > 0 {
		// The change restyles characters that are already drawn, leaving them
		// in place. It is a no-op when there is no feedback to apply either.
		w.platform.preeditFeedback = applyFeedback(w.platform.preeditFeedback, first, decodeXIMFeedback(text))
	} else {
		rs, feedback := decodeXIMText(text)
		if feedback == nil {
			feedback = inheritedFeedback(w.platform.preeditFeedback, first, length, len(rs))
		}
		w.platform.preeditText = replaceSlice(w.platform.preeditText, first, length, rs)
		w.platform.preeditFeedback = replaceSlice(w.platform.preeditFeedback, first, length, feedback)
	}

	w.platform.preeditCaret = min(max(int(draw.Caret), 0), len(w.platform.preeditText))
	if len(w.platform.preeditText) > 0 {
		// Drawing a composition means the input method dropped the discarded
		// one. Clearing the composition is part of discarding it, so an empty
		// one says nothing.
		w.platform.discardedText = ""
	}
	w.deferXIMSpotLocation()
	w.inputPreedit()
	return 0
}

func preeditCaretCallback(ic uintptr, clientData uintptr, callData uintptr) uintptr {
	w := preeditWindow(clientData)
	if w == nil || callData == 0 {
		return 0
	}
	w.deferXIMSpotLocation()
	caret := (*_XIMPreeditCaretCallbackStruct)(unsafe.Pointer(callData))
	position := resolvePreeditCaret(caret.Direction, int(caret.Position),
		w.platform.preeditCaret, w.platform.preeditText)
	// The input method reads the resolved position back, whether or not the
	// movement got anywhere.
	caret.Position = int32(position)
	if position == w.platform.preeditCaret {
		return 0
	}
	w.platform.preeditCaret = position
	w.inputPreedit()
	return 0
}

// resolvePreeditCaret returns the character offset a caret movement resolves
// to within text, whose caret is at caret. position is the offset the input
// method supplied, which only an absolute movement uses. A movement that
// resolves nowhere leaves the caret where it is.
func resolvePreeditCaret(direction int32, position, caret int, text []rune) int {
	n := len(text)
	caret = min(max(caret, 0), n)
	switch direction {
	case _XIMAbsolutePosition:
		return min(max(position, 0), n)
	case _XIMForwardChar:
		return min(caret+1, n)
	case _XIMBackwardChar:
		return max(caret-1, 0)
	case _XIMForwardWord:
		return forwardWord(text, caret)
	case _XIMBackwardWord:
		return backwardWord(text, caret)
	case _XIMLineStart:
		return 0
	case _XIMLineEnd:
		return n
	case _XIMDontChange:
		return caret
	default:
		// Vertical movements have nowhere to go in a composition the input
		// method draws as a single run of characters.
		return caret
	}
}

// forwardWord returns the offset past the word that follows caret: the spaces
// before the word, then the word itself. A composition written without spaces
// is one word, so the offset is its end.
func forwardWord(text []rune, caret int) int {
	i := caret
	for i < len(text) && unicode.IsSpace(text[i]) {
		i++
	}
	for i < len(text) && !unicode.IsSpace(text[i]) {
		i++
	}
	return i
}

// backwardWord returns the offset at the start of the word that precedes
// caret. A composition written without spaces is one word, so the offset is
// its start.
func backwardWord(text []rune, caret int) int {
	i := caret
	for i > 0 && unicode.IsSpace(text[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(text[i-1]) {
		i--
	}
	return i
}

// inputPreedit reports the buffered composition, to the preedit callback and
// as the window's composition, which an empty one ends.
func (w *Window) inputPreedit() {
	text := string(w.platform.preeditText)
	start, end := preeditSelection(w.platform.preeditText, w.platform.preeditFeedback, w.platform.preeditCaret)
	if w.platform.preeditCallback != nil {
		w.platform.preeditCallback(w, text, start, end)
	}
	if text == "" {
		if w.native.composing {
			w.inputComposition("", 0, 0, true)
		}
		return
	}
	w.inputComposition(text, start, end, false)
}

// platformSetTextInputEnabled gives the input method the window's key presses
// while text input is enabled, and takes them back, with the composition it
// holds, while it is not.
func (w *Window) x11SetTextInputEnabled(enabled bool) {
	if w.platform.ic == 0 {
		return
	}
	if enabled {
		if w.x11WindowFocused() {
			xSetICFocus(w.platform.ic)
		}
		return
	}
	_ = w.ResetInputContext()
	if w.native.composing {
		w.inputComposition("", 0, 0, true)
	}
	xUnsetICFocus(w.platform.ic)
}

// The spot location handed to the input context. The nested list refers to the
// name and the value, so both live at package level; they are used on the
// main thread only.
var (
	spotLocationName  = []byte("spotLocation\x00")
	spotLocationValue _XPoint
)

// ximSpotLocationDefer is how long a spot location waits after the input
// method's last key event or preedit callback before it goes to the input
// method. XSetICValues waits for the input method's reply, and while it waits
// libX11 handles the input method's other messages: an XIM_COMMIT and an
// XIM_FORWARD_EVENT it receives then are put back on Xlib's queue in reverse.
// The wait lets the messages of a key press arrive first.
const ximSpotLocationDefer = 50 * time.Millisecond

// ximNow is time.Now, which tests replace.
var ximNow = time.Now

// pendingX11Event is an event libX11 put back on Xlib's queue during a
// synchronous XIM call, which processEvent handles before Xlib's queue.
type pendingX11Event struct {
	event _XEvent
	// skipFilter keeps the event from XFilterEvent: see queuePutBackEvents.
	skipFilter bool
}

func (w *Window) deferXIMSpotLocation() {
	until := ximNow().Add(ximSpotLocationDefer)
	if until.After(w.platform.ximDeferUntil) {
		w.platform.ximDeferUntil = until
	}
}

// spotLocationWaits reports whether the window has a spot location that goes
// to the input method once nothing holds it back.
//
// A spot location waits while the input method composes, because an input
// method can answer XSetICValues with the composition again (kime does). So
// an input method that shows a candidate window keeps the window at the spot
// the composition began at, until the composition ends.
func (w *Window) spotLocationWaits() bool {
	return w.platform.ic != 0 && w.platform.spotLocationPending &&
		!w.native.composing && len(w.platform.preeditText) == 0
}

// canFlushSpotLocation reports whether the window's spot location can go to
// the input method now.
func (w *Window) canFlushSpotLocation() bool {
	if !w.spotLocationWaits() {
		return false
	}
	pw := &_glfw.platformWindow
	if pw.pollDepth > 0 || pw.ximCallDepth > 0 || len(pw.pendingX11Events) > 0 {
		return false
	}
	if ximNow().Before(w.platform.ximDeferUntil) {
		return false
	}
	// An event on the queue or on the connection can be a message of the
	// input method, which XSetICValues would handle out of order.
	return xEventsQueued(pw.display, _QueuedAfterReading) == 0
}

func (w *Window) flushSpotLocation() {
	w.platform.spotLocationPending = false
	spotLocationValue = w.platform.spotLocation
	list := xVaCreateNestedListPoint(0, &spotLocationName[0], &spotLocationValue, 0)
	if list == 0 {
		return
	}
	// A callback during the call can set the spot location again, which
	// then waits if it is not this one.
	w.platform.sentSpotLocation = spotLocationValue
	w.platform.spotLocationSent = true
	callXIMSync(func() {
		xSetICValues(w.platform.ic, "preeditAttributes", list, 0)
	})
	xFree(list)
}

// flushPendingSpotLocations sends the spot locations that can go to the input
// method now, and reports whether it sent one.
func flushPendingSpotLocations() bool {
	flushed := false
	for _, w := range _glfw.windows {
		if w.canFlushSpotLocation() {
			w.flushSpotLocation()
			flushed = true
		}
	}
	return flushed
}

// spotLocationDeadline returns when the first spot location that waits only
// for ximSpotLocationDefer can go to the input method. A wait for events ends
// then, so that the spot location does not wait for the next event.
func spotLocationDeadline() (time.Time, bool) {
	var deadline time.Time
	found := false
	for _, w := range _glfw.windows {
		if !w.spotLocationWaits() {
			continue
		}
		if !found || w.platform.ximDeferUntil.Before(deadline) {
			deadline = w.platform.ximDeferUntil
			found = true
		}
	}
	return deadline, found
}

// ximPutBackMark is in the first data item of the ClientMessage that
// callXIMSync puts on Xlib's queue. The message has no window, as no event
// from the X server has, and so no other code takes it for its own.
const ximPutBackMark = 0x67677764

// callXIMSync makes call, a synchronous XIM request, and takes off Xlib's
// queue the events libX11 puts back on it during the call.
//
// While libX11 waits for the input method's reply, it handles the input
// method's other messages. For XIM_COMMIT and XIM_FORWARD_EVENT, it puts a key
// event back on the head of Xlib's queue, so the events of two or more
// messages come in reverse order. callXIMSync puts a mark on the head of the
// queue before the call. The events before the mark after the call are the
// events put back, newest first. The events after the mark stay on the queue.
func callXIMSync(call func()) {
	pw := &_glfw.platformWindow
	if pw.ximCallDepth > 0 {
		// A callback of the call made another request: the call that is
		// already in progress takes the events of both.
		call()
		return
	}
	pw.ximCallDepth++
	defer func() { pw.ximCallDepth-- }()

	var mark _XEvent
	cm := mark.xclient()
	cm.Type = _ClientMessage
	cm.Format = 32
	cm.Data[0] = ximPutBackMark
	xPutBackEvent(pw.display, &mark)

	call()

	var back []_XEvent
	for xEventsQueued(pw.display, _QueuedAlready) > 0 {
		var event _XEvent
		xNextEvent(pw.display, &event)
		if isPutBackMark(&event) {
			queuePutBackEvents(back)
			return
		}
		back = append(back, event)
	}
	// Something took the mark. Put the events back as they were.
	for i := len(back) - 1; i >= 0; i-- {
		xPutBackEvent(pw.display, &back[i])
	}
}

func isPutBackMark(event *_XEvent) bool {
	if event.EventType() != _ClientMessage {
		return false
	}
	cm := event.xclient()
	return cm.Window == _None && cm.MessageType == _None && cm.Data[0] == ximPutBackMark
}

// isClientKeyEvent reports whether the event is a key event of one of the
// windows, as the key events libX11 puts back for an input context are.
func isClientKeyEvent(event *_XEvent) bool {
	typ := event.EventType()
	if typ != _KeyPress && typ != _KeyRelease {
		return false
	}
	return _glfw.platformWindow.windowsByXID[event.xany().Window] != nil
}

// queuePutBackEvents queues the events libX11 put back during a synchronous
// XIM call, given newest first, in the order the input method sent them. They
// come after the events queued before, which came from earlier messages.
//
// libX11 marks each key event it puts back as fabricated, and XFilterEvent
// clears the mark and passes the event on. The mark holds one event: up to
// libX11 1.8.9 it is a flag, and from 1.8.10 it is the serial of the newest
// event. So only the newest key event goes through XFilterEvent, and the other
// key events skip it, the ones queued before too. A key event with no mark
// that went through XFilterEvent would go to the input method again.
//
// Up to libX11 1.8.9, the committed strings are a stack, so the strings of two
// commits in one call still come in reverse.
func queuePutBackEvents(back []_XEvent) {
	pw := &_glfw.platformWindow
	first := len(pw.pendingX11Events)
	for i := len(back) - 1; i >= 0; i-- {
		pw.pendingX11Events = append(pw.pendingX11Events, pendingX11Event{event: back[i]})
	}
	newest := -1
	for i := len(pw.pendingX11Events) - 1; i >= first; i-- {
		if isClientKeyEvent(&pw.pendingX11Events[i].event) {
			newest = i
			break
		}
	}
	if newest < 0 {
		return
	}
	for i := range pw.pendingX11Events {
		e := &pw.pendingX11Events[i]
		e.skipFilter = i != newest && isClientKeyEvent(&e.event)
	}
}

// platformSetTextInputRect puts the input method's composition or candidate
// window under the caret: the spot location is the left end of its baseline.
func (w *Window) x11SetTextInputRect() {
	if w.platform.ic == 0 {
		return
	}
	r := w.native.textRect
	w.platform.spotLocation = _XPoint{X: int16(r[0]), Y: int16(r[1] + r[3])}
	w.platform.spotLocationPending = !w.platform.spotLocationSent ||
		w.platform.sentSpotLocation != w.platform.spotLocation
	if w.canFlushSpotLocation() {
		w.flushSpotLocation()
	}
}

func (w *Window) x11SetTextInputContext() {}

// inheritedFeedback returns the feedback for n characters replacing length
// characters at first, for text the input method sent none with: it keeps the
// appearance of the text around it. The character before the replaced range
// gives it, or the one after when the range starts the composition.
func inheritedFeedback(feedback []_XIMFeedback, first, length, n int) []_XIMFeedback {
	if n == 0 {
		return nil
	}
	var f _XIMFeedback
	switch {
	case first > 0 && first-1 < len(feedback):
		f = feedback[first-1]
	case first+length < len(feedback):
		f = feedback[first+length]
	}
	return slices.Repeat([]_XIMFeedback{f}, n)
}

// applyFeedback overwrites the feedback of len(src) characters at first,
// leaving the characters themselves and any feedback beyond them untouched.
func applyFeedback(feedback []_XIMFeedback, first int, src []_XIMFeedback) []_XIMFeedback {
	for i, f := range src {
		j := first + i
		if j >= len(feedback) {
			break
		}
		feedback[j] = f
	}
	return feedback
}

// selectionFeedback is the feedback an input method marks the part of the
// composition it is working on with. Xlib assigns no meaning to any feedback
// value, so this is what input methods use in practice: the rest describe how
// to draw a character rather than which characters are singled out, and a
// composition whose every character carries one of those has no selection.
const selectionFeedback = _XIMReverse | _XIMHighlight

// preeditSelection returns the byte range of the run the input method has
// highlighted, or the empty range at the caret when nothing is highlighted.
func preeditSelection(text []rune, feedback []_XIMFeedback, caret int) (startInBytes, endInBytes int) {
	first, last := -1, -1
	for i := range text {
		if i < len(feedback) && feedback[i]&selectionFeedback != 0 {
			if first < 0 {
				first = i
			}
			last = i + 1
			continue
		}
		if first >= 0 {
			break
		}
	}
	if first < 0 {
		c := min(max(caret, 0), len(text))
		b := len(string(text[:c]))
		return b, b
	}
	return len(string(text[:first])), len(string(text[:last]))
}

// decodeXIMText returns the characters of an XIMText and their feedback. The
// feedback is as long as the returned text.
func decodeXIMText(text *_XIMText) ([]rune, []_XIMFeedback) {
	n := int(text.Length)
	if n <= 0 || text.String == 0 {
		return nil, nil
	}

	var rs []rune
	if text.EncodingIsWChar != 0 {
		wcs := unsafe.Slice((*int32)(unsafe.Pointer(text.String)), n)
		rs = make([]rune, 0, n)
		for _, wc := range wcs {
			rs = append(rs, rune(wc))
		}
	} else {
		rs = decodeMultiByte(text.String, n)
	}

	// No feedback means the text keeps whatever the text around it has, which
	// only the caller knows.
	src := decodeXIMFeedback(text)
	if src == nil {
		return rs, nil
	}
	fb := make([]_XIMFeedback, len(rs))
	copy(fb, src)
	return rs, fb
}

// decodeMultiByte returns the characters of a NUL-terminated multi-byte string
// of n characters. The string is in the encoding of the locale bound to the
// input method, which is the one initIME set. Decoding reads the process-wide
// LC_CTYPE, so the two agree only as long as nothing changes the locale after
// initIME.
func decodeMultiByte(s uintptr, n int) []rune {
	if mbstowcs != nil {
		// One more than the characters to convert, so that a string of exactly
		// n characters is still terminated.
		wcs := make([]int32, n+1)
		if got := mbstowcs(&wcs[0], s, uintptr(len(wcs))); got != ^uintptr(0) {
			rs := make([]rune, 0, min(int(got), n))
			for _, wc := range wcs[:min(int(got), n)] {
				rs = append(rs, rune(wc))
			}
			return rs
		}
	}
	// The locale does not decode the string, or libc offers no way to. Read it
	// as UTF-8, which is what it is in any locale in ordinary use.
	return []rune(goString(s))
}

// decodeXIMFeedback returns the feedback of an XIMText, which is nil when the
// input method sends none.
func decodeXIMFeedback(text *_XIMText) []_XIMFeedback {
	n := int(text.Length)
	if n <= 0 || text.Feedback == 0 {
		return nil
	}
	return unsafe.Slice((*_XIMFeedback)(unsafe.Pointer(text.Feedback)), n)
}

// replaceSlice replaces length elements of s at first with src.
func replaceSlice[T any](s []T, first, length int, src []T) []T {
	s = slices.Delete(s, first, first+length)
	return slices.Insert(s, first, src...)
}
