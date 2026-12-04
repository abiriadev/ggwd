// Copyright 2026 The ggfx Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

func (w *Window) platformEnableDrag() error          { return nil }
func (w *Window) platformAccessibilityView() uintptr { return 0 }
func (w *Window) platformMouseDownEvent() uintptr    { return 0 }

func (w *Window) platformCancelMousePress() {
	if _glfw.platformWindow.display != 0 {
		xUngrabPointer(_glfw.platformWindow.display, _CurrentTime)
		xFlush(_glfw.platformWindow.display)
	}
	for i := MouseButton(0); i <= MouseButtonLast; i++ {
		w.mouseButtons[i] = Release
	}
}
