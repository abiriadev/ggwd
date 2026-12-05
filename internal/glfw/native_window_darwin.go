// Copyright 2026 The ggfx Authors
// SPDX-License-Identifier: Apache-2.0

package glfw

import (
	"sync"
	"unicode/utf16"

	"github.com/ebitengine/purego/objc"
	"github.com/ironpark/ggwd/internal/cocoa"
)

const (
	nsTextCursorAccessoryPlacementUnspecified = 0
	nsTextCursorAccessoryPlacementInvisible   = 3
)

func (w *Window) platformEnableDrag() error { return nil }

func (w *Window) platformSetTextInputEnabled(enabled bool) {
	if !enabled {
		// Read super's inputContext directly because our overridden
		// inputContext already returns nil while textEnabled is false.
		if ctx := w.platform.view.SendSuper(sel_inputContext); ctx != 0 {
			ctx.Send(sel_discardMarkedText)
			ctx.Send(sel_invalidateCharacterCoordinates)
			ctx.Send(sel_deactivate)
		}
		w.platform.view.Send(sel_unmarkText)
	} else {
		w.platform.object.Send(sel_makeFirstResponder, w.platform.view)
		if ctx := w.platform.view.Send(sel_inputContext); ctx != 0 {
			if byte(cocoa.MsgSend0(w.platform.object, sel_isKeyWindow)) != 0 {
				ctx.Send(sel_activate)
			}
			ctx.Send(sel_invalidateCharacterCoordinates)
		}
	}
}

func (w *Window) platformSetTextInputRect() {
	if ctx := w.platform.view.Send(sel_inputContext); ctx != 0 {
		ctx.Send(sel_invalidateCharacterCoordinates)
	}
}

// hasVisibleTextRect reports whether native text input is enabled and the
// caret rectangle is non-empty and intersects the view's bounds. When false,
// macOS hides cursor-anchored input indicators rather than placing them at a
// stale or offscreen position.
func (w *Window) hasVisibleTextRect() bool {
	if !w.native.textEnabled {
		return false
	}
	r := w.native.textRect
	if r[2] <= 0 && r[3] <= 0 {
		return false
	}
	bounds := cocoa.SendRect(w.platform.view, sel_bounds)
	return r[0]+r[2] > 0 && r[0] < bounds.Size.Width && r[1]+r[3] > 0 && r[1] < bounds.Size.Height
}

// inputCharacters commits the characters of s, skipping the function-key
// private-use range AppKit puts in a key event's characters.
func (w *Window) inputCharacters(s string, mods ModifierKey, plain bool) {
	for _, r := range s {
		if r >= 0xf700 && r <= 0xf7ff {
			continue
		}
		w.inputChar(r, mods, plain)
	}
}

func (w *Window) textInputRect() cocoa.NSRect {
	r := w.native.textRect
	bounds := cocoa.SendRect(w.platform.view, sel_bounds)
	rect := cocoa.NSRect{Origin: cocoa.NSPoint{X: r[0], Y: bounds.Size.Height - r[1] - r[3]}, Size: cocoa.CGSize{Width: r[2], Height: r[3]}}
	rect = cocoa.Send[cocoa.NSRect](w.platform.view, sel_convertRect_toView, rect, objc.ID(0))
	return cocoa.SendRectRect(w.platform.object, sel_convertRectToScreen, rect)
}

// cocoaDrag reports one phase of a file drag. The pasteboard is read when the
// drag enters and the paths are kept for the moves that follow, which AppKit
// sends continuously; the pasteboard cannot change during a drag session.
func cocoaDrag(self, sender objc.ID, phase int) uintptr {
	w := getGoWindow(self)
	if w == nil {
		return 0
	}
	r := cocoa.SendRect(self, sel_bounds)
	p := cocoa.Send[cocoa.NSPoint](sender, sel_draggingLocation)
	p = cocoa.Send[cocoa.NSPoint](self, sel_convertPoint_fromView, p, objc.ID(0))
	if phase == DragEntered {
		w.native.dragPaths = cocoaDragPaths(sender)
	}
	paths := w.native.dragPaths
	if f := w.native.drag; f != nil {
		f(phase, p.X, r.Size.Height-p.Y, paths)
	}
	if phase == DragExited || phase == DragEnded {
		w.native.dragPaths = nil
	}
	if len(paths) == 0 {
		return 0
	}
	return 1 // NSDragOperationCopy
}

// dragURLQuery is the class list and options of a file-URL pasteboard read,
// built once and retained.
var dragURLQuery = sync.OnceValues(func() (classes, options objc.ID) {
	classes = objc.ID(class_NSArray).Send(sel_arrayWithObject, objc.ID(class_NSURL)).Send(sel_retain)
	yes := objc.ID(objc.GetClass("NSNumber")).Send(sel_numberWithBool, true)
	options = objc.ID(objc.GetClass("NSDictionary")).Send(sel_dictionaryWithObject_forKey, uintptr(yes), uintptr(nsPasteboardURLReadingFileURLsOnlyKey)).Send(sel_retain)
	return classes, options
})

// cocoaDragPaths returns the file paths on a drag's pasteboard, through
// fileSystemRepresentation so that HFS+ normalization is handled.
func cocoaDragPaths(sender objc.ID) []string {
	classes, options := dragURLQuery()
	urls := sender.Send(sel_draggingPasteboard).Send(sel_readObjectsForClasses_options, classes, uintptr(options))
	if urls == 0 {
		return nil
	}
	var paths []string
	for i, n := 0, int(urls.Send(sel_count)); i < n; i++ {
		if p := urls.Send(sel_objectAtIndex, i).Send(sel_fileSystemRepresentation); p != 0 {
			paths = append(paths, goStringFromCString(uintptr(p)))
		}
	}
	return paths
}

var accessibilityClass = sync.OnceValue(func() objc.Class {
	c, err := objc.RegisterClass("GGWDAccessibilityView", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("hitTest:"), Fn: func(objc.ID, objc.SEL, cocoa.NSPoint) objc.ID { return 0 }},
		{Cmd: objc.RegisterName("isAccessibilityElement"), Fn: func(objc.ID, objc.SEL) bool { return false }},
		{Cmd: objc.RegisterName("accessibilityRole"), Fn: func(objc.ID, objc.SEL) objc.ID {
			return cocoa.NSString_alloc().InitWithUTF8String("AXGroup").ID.Send(sel_autorelease)
		}},
		{Cmd: objc.RegisterName("accessibilityChildren"), Fn: func(self objc.ID, _ objc.SEL) objc.ID {
			if w := getGoWindow(self); w != nil && w.native.accessibilityChildren != nil {
				return objc.ID(w.native.accessibilityChildren())
			}
			return objc.ID(class_NSArray).Send(sel_array)
		}},
		{Cmd: objc.RegisterName("accessibilityHitTest:"), Fn: func(self objc.ID, _ objc.SEL, p cocoa.NSPoint) objc.ID {
			if w := getGoWindow(self); w != nil && w.native.accessibilityHitTest != nil {
				return objc.ID(w.native.accessibilityHitTest(p.X, p.Y))
			}
			return 0
		}},
	})
	if err != nil {
		panic(err)
	}
	return c
})

func (w *Window) platformAccessibilityView() uintptr {
	if w.native.accessibilityView != 0 {
		return w.native.accessibilityView
	}
	v := objc.ID(accessibilityClass()).Send(sel_alloc).Send(sel_init)
	v.Send(sel_setFrame, cocoa.SendRect(w.platform.view, sel_bounds))
	v.Send(sel_setAutoresizingMask, uint(2|16))
	theGoWindows[v] = w
	w.platform.view.Send(sel_addSubview, v)
	v.Send(sel_release) // The content view owns its lifetime.
	w.native.accessibilityView = uintptr(v)
	return uintptr(v)
}

func (w *Window) insertNativeText(text string, replacement nsRange) {
	// Control characters and function-key private-use characters remain KeyEvents.
	for _, r := range text {
		if r < 0x20 || (r >= 0xf700 && r <= 0xf7ff) {
			return
		}
	}
	before, after := w.native.before, w.native.after
	marked := ""
	if w.platform.markedText != 0 {
		marked = (cocoa.NSString{ID: w.platform.markedText.Send(sel_string)}).String()
	}
	start, end, replace := 0, 0, replacement.Location < uintptr(^uint(0)>>1)
	if replace {
		prefix := utf16Length(before)
		mark := utf16Length(marked)
		offset := func(pos int) int {
			if pos <= prefix {
				return utf16ByteOffset(before, pos) - len(before)
			}
			if pos >= prefix+mark {
				return utf16ByteOffset(after, pos-prefix-mark)
			}
			return 0
		}
		start = offset(int(replacement.Location))
		end = offset(int(replacement.Location + replacement.Length))
	}
	w.platform.view.Send(sel_unmarkText)
	f := w.native.text
	w.emit(func(pass bool) { f(text, start, end, replace, pass) })
	// AppKit can issue a commit and the next marked text in a single key event.
	// Keep its surrounding-text view current before the app drains the events.
	if replace {
		combined := before + after
		lo, hi := max(0, min(len(combined), len(before)+start)), max(0, min(len(combined), len(before)+end))
		w.native.before, w.native.after = combined[:lo]+text, combined[max(lo, hi):]
	} else {
		w.native.before += text
	}
}

// textInRange is the part of the text around the caret the IME sees, the
// context the field gave and the marked text between, that a UTF-16 range
// covers, clamped to it, and the range it does cover.
func (w *Window) textInRange(location, length int) (string, nsRange, bool) {
	marked := ""
	if w.platform.markedText != 0 {
		marked = (cocoa.NSString{ID: w.platform.markedText.Send(sel_string)}).String()
	}
	units := utf16.Encode([]rune(w.native.before + marked + w.native.after))
	if location < 0 || location > len(units) {
		return "", nsRange{}, false
	}
	end := min(location+max(length, 0), len(units))
	return string(utf16.Decode(units[location:end])), nsRange{Location: uintptr(location), Length: uintptr(end - location)}, true
}

func (w *Window) platformMouseDownEvent() uintptr {
	if w.platform.lastMouseDown == 0 {
		return 0
	}
	if objc.ID(objc.GetClass("NSEvent")).Send(sel_pressedMouseButtons)&1 == 0 {
		w.clearMouseDown()
		return 0
	}
	return uintptr(w.platform.lastMouseDown)
}

func (w *Window) platformCancelMousePress() {
	w.clearMouseDown()
	for i := MouseButton(0); i <= MouseButtonLast; i++ {
		w.mouseButtons[i] = Release
	}
}

func (w *Window) platformExportWaylandHandle() (string, func()) { return "", func() {} }
func (w *Window) platformStartWaylandDrag([]DragOffer, func(bool)) error {
	return ErrDragUnsupported
}
func (w *Window) platformActivateWithToken(string) bool { return false }
