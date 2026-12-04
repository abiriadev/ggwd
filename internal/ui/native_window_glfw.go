// Copyright 2026 The ggfx Authors
// SPDX-License-Identifier: Apache-2.0

//go:build !android && !ios && !js && !nintendosdk && !playstation5

package ui

import (
	"io/fs"

	"github.com/ironpark/ggwd/internal/file"
	"github.com/ironpark/ggwd/internal/glfw"
)

func (w *appWindow) withNativeWindow(f func(*glfw.Window)) {
	w.backend.call(func() error {
		f(w.backend.window)
		return nil
	})
}

func (w *appWindow) SetTextInputEnabled(enabled bool) {
	w.withNativeWindow(func(n *glfw.Window) { n.SetTextInputEnabled(enabled) })
}

func (w *appWindow) SetTextInputRect(x, y, width, height float64) {
	w.withNativeWindow(func(n *glfw.Window) {
		s := 1.0
		if m, err := w.backend.currentMonitor(); err == nil && m != nil {
			s = m.DeviceScaleFactor()
		}
		n.SetTextInputRect(dipToGLFWPixel(x, s), dipToGLFWPixel(y, s), dipToGLFWPixel(width, s), dipToGLFWPixel(height, s))
	})
}

func (w *appWindow) AccessibilityView() (view uintptr) {
	w.withNativeWindow(func(n *glfw.Window) { view = n.AccessibilityView() })
	return
}

func (w *appWindow) SetAccessibilityHandlers(children func() uintptr, hitTest func(x, y float64) uintptr) {
	w.withNativeWindow(func(n *glfw.Window) { n.SetAccessibilityHandlers(children, hitTest) })
}

func (w *appWindow) SetGetObjectHandler(f func(wparam, lparam uintptr) (uintptr, bool)) {
	w.withNativeWindow(func(n *glfw.Window) { n.SetGetObjectHandler(f) })
}

func (w *appWindow) MouseDownEvent() (ev uintptr) {
	w.withNativeWindow(func(n *glfw.Window) { ev = n.MouseDownEvent() })
	return
}

func (w *appWindow) CancelMousePress() {
	w.withNativeWindow(func(n *glfw.Window) { n.CancelMousePress() })
}

func (u *glfwBackend) registerNativeCallbacks() error {
	aw := u.appWindow()
	u.window.SetTextInputEnabled(true)
	u.window.SetTextCallback(func(text string, start, end int, replacement, passthrough bool) {
		u.ui.pushEvent(TextEvent{Window: aw, Text: text, ReplacementStart: start, ReplacementEnd: end, HasReplacement: replacement, Passthrough: passthrough})
		aw.RequestFrame()
	})
	u.window.SetCompositionCallback(func(text string, start, end int, done bool) {
		u.ui.pushEvent(CompositionEvent{Window: aw, Text: text, Start: start, End: end, Done: done})
		// Posting an empty event also wakes a native wait that is servicing a
		// synchronous callback (notably OLE) without returning a queued message.
		aw.RequestFrame()
	})
	return u.window.SetDragCallback(func(phase int, x, y float64, paths []string) {
		x, y = u.cursorPositionInDIP(x, y)
		var files fs.FS
		if len(paths) != 0 {
			var err error
			files, err = file.NewVirtualFS(paths)
			if err != nil {
				u.ui.setError(err)
				return
			}
		}
		u.ui.pushEvent(DragEvent{Window: aw, Phase: phase, X: x, Y: y, Files: files})
		aw.RequestFrame()
	})
}

func (w *appWindow) SetTextInputContext(before, after string) {
	w.withNativeWindow(func(n *glfw.Window) { n.SetTextInputContext(before, after) })
}
