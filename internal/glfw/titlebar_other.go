// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd || windows

package glfw

// Only a Cocoa window's title bar can be hidden; elsewhere these do nothing.

// SetTitlebarHidden does nothing: only a Cocoa window's title bar can be hidden.
func (w *Window) SetTitlebarHidden(hidden bool) {}

// SetTrafficLights does nothing: only macOS has traffic lights.
func (w *Window) SetTrafficLights(x, y float64) {}

// ResetTrafficLights does nothing: only macOS has traffic lights.
func (w *Window) ResetTrafficLights() {}

var (
	platformStartDrag           func(w *Window)
	platformTitlebarDoubleClick func(w *Window)
)

// StartDrag initiates an interactive window move on backends that support it
// (Wayland xdg_toplevel.move). Elsewhere it does nothing.
func (w *Window) StartDrag() {
	if w != nil && platformStartDrag != nil {
		platformStartDrag(w)
	}
}

// TitlebarDoubleClick toggles maximize state on backends that support it
// (Wayland). Elsewhere it does nothing.
func (w *Window) TitlebarDoubleClick() {
	if w != nil && platformTitlebarDoubleClick != nil {
		platformTitlebarDoubleClick(w)
	}
}
