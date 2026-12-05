// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
)

// Platform identifies the active Unix display backend.
type Platform int

const (
	PlatformUnknown Platform = iota
	PlatformX11
	PlatformWayland
)

// waylandDefaultInHybrid controls whether auto mode selects Wayland when both
// Wayland (WAYLAND_DISPLAY / WAYLAND_SOCKET) and X11 (DISPLAY) are present.
const waylandDefaultInHybrid = false

var (
	activePlatform Platform
	forcedPlatform Platform
)

// GetPlatform returns the currently active Unix display backend.
func GetPlatform() Platform {
	return activePlatform
}

// SetForcedPlatform pins the backend for the next Init call (used for X11
// fallback reinitialization). Passing PlatformUnknown restores automatic
// selection.
func SetForcedPlatform(p Platform) {
	forcedPlatform = p
}

func platformInit() error {
	activePlatform = PlatformUnknown

	if forcedPlatform != PlatformUnknown {
		switch forcedPlatform {
		case PlatformWayland:
			if err := wlPlatformInit(); err != nil {
				return err
			}
			activePlatform = PlatformWayland
			return nil
		case PlatformX11:
			if err := x11PlatformInit(); err != nil {
				return err
			}
			activePlatform = PlatformX11
			return nil
		}
	}

	env := strings.ToLower(strings.TrimSpace(os.Getenv("GGWD_PLATFORM")))
	switch env {
	case "wayland":
		if err := wlPlatformInit(); err != nil {
			return err
		}
		activePlatform = PlatformWayland
		return nil
	case "x11":
		if err := x11PlatformInit(); err != nil {
			return err
		}
		activePlatform = PlatformX11
		return nil
	case "", "auto":
		hasWayland := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("WAYLAND_SOCKET") != ""
		hasX11 := os.Getenv("DISPLAY") != ""

		if hasWayland && (!hasX11 || waylandDefaultInHybrid) {
			wlErr := wlPlatformInit()
			if wlErr == nil {
				activePlatform = PlatformWayland
				return nil
			}
			if hasX11 {
				// Clean up any partial Wayland state before falling back to X11.
				_ = wlPlatformTerminate()
				x11Err := x11PlatformInit()
				if x11Err == nil {
					activePlatform = PlatformX11
					return nil
				}
				return errors.Join(wlErr, x11Err)
			}
			return wlErr
		}

		if err := x11PlatformInit(); err != nil {
			return err
		}
		activePlatform = PlatformX11
		return nil
	default:
		return fmt.Errorf("glfw: unknown GGWD_PLATFORM %q: %w", env, PlatformError)
	}
}

func platformTerminate() error {
	var err error
	switch activePlatform {
	case PlatformWayland:
		err = wlPlatformTerminate()
	case PlatformX11:
		err = x11PlatformTerminate()
	default:
		// Handle cleanup after a partial initialization failure.
		if _glfw.platformWindow.wl.display != 0 || _glfw.platformWindow.wl.arena != nil {
			err = errors.Join(err, wlPlatformTerminate())
		}
		if _glfw.platformWindow.display != 0 {
			err = errors.Join(err, x11PlatformTerminate())
		}
	}
	activePlatform = PlatformUnknown
	return err
}

// Monitor dispatch

func (m *Monitor) platformGetMonitorID() string {
	if activePlatform == PlatformWayland {
		return m.wlGetMonitorID()
	}
	return m.x11GetMonitorID()
}

func (m *Monitor) platformGetMonitorPos() (xpos, ypos int, ok bool) {
	if activePlatform == PlatformWayland {
		return m.wlGetMonitorPos()
	}
	return m.x11GetMonitorPos()
}

func (m *Monitor) platformGetMonitorContentScale() (xscale, yscale float32, err error) {
	if activePlatform == PlatformWayland {
		return m.wlGetMonitorContentScale()
	}
	return m.x11GetMonitorContentScale()
}

func (m *Monitor) platformGetMonitorWorkarea() (xpos, ypos, width, height int) {
	if activePlatform == PlatformWayland {
		return m.wlGetMonitorWorkarea()
	}
	return m.x11GetMonitorWorkarea()
}

func (m *Monitor) platformAppendVideoModes(monitors []*VidMode) ([]*VidMode, error) {
	if activePlatform == PlatformWayland {
		return m.wlAppendVideoModes(monitors)
	}
	return m.x11AppendVideoModes(monitors)
}

func (m *Monitor) platformGetVideoMode() *VidMode {
	if activePlatform == PlatformWayland {
		return m.wlGetVideoMode()
	}
	return m.x11GetVideoMode()
}

// Window dispatch

func (w *Window) platformCreateWindow(wndconfig *wndconfig, ctxconfig *ctxconfig, fbconfig_ *fbconfig) error {
	if activePlatform == PlatformWayland {
		return w.wlCreateWindow(wndconfig, ctxconfig, fbconfig_)
	}
	return w.x11CreateWindow(wndconfig, ctxconfig, fbconfig_)
}

func (w *Window) platformDestroyWindow() error {
	if activePlatform == PlatformWayland {
		return w.wlDestroyWindow()
	}
	return w.x11DestroyWindow()
}

func (w *Window) platformSetWindowTitle(title string) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowTitle(title)
	}
	return w.x11SetWindowTitle(title)
}

func (w *Window) platformSetWindowIcon(images []*Image) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowIcon(images)
	}
	return w.x11SetWindowIcon(images)
}

func (w *Window) platformGetWindowPos() (xpos, ypos int, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetWindowPos()
	}
	return w.x11GetWindowPos()
}

func (w *Window) platformSetWindowPos(xpos, ypos int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowPos(xpos, ypos)
	}
	return w.x11SetWindowPos(xpos, ypos)
}

func (w *Window) platformGetWindowSize() (width, height int, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetWindowSize()
	}
	return w.x11GetWindowSize()
}

func (w *Window) platformSetWindowSize(width, height int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowSize(width, height)
	}
	return w.x11SetWindowSize(width, height)
}

func (w *Window) platformSetWindowSizeLimits(minwidth, minheight, maxwidth, maxheight int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowSizeLimits(minwidth, minheight, maxwidth, maxheight)
	}
	return w.x11SetWindowSizeLimits(minwidth, minheight, maxwidth, maxheight)
}

func (w *Window) platformSetWindowAspectRatio(numer, denom int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowAspectRatio(numer, denom)
	}
	return w.x11SetWindowAspectRatio(numer, denom)
}

func (w *Window) platformGetFramebufferSize() (width, height int, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetFramebufferSize()
	}
	return w.x11GetFramebufferSize()
}

func (w *Window) platformGetWindowFrameSize() (left, top, right, bottom int, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetWindowFrameSize()
	}
	return w.x11GetWindowFrameSize()
}

func (w *Window) platformGetWindowContentScale() (xscale, yscale float32, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetWindowContentScale()
	}
	return w.x11GetWindowContentScale()
}

func (w *Window) platformIconifyWindow() {
	if activePlatform == PlatformWayland {
		w.wlIconifyWindow()
		return
	}
	w.x11IconifyWindow()
}

func (w *Window) platformRestoreWindow() {
	if activePlatform == PlatformWayland {
		w.wlRestoreWindow()
		return
	}
	w.x11RestoreWindow()
}

func (w *Window) platformMaximizeWindow() error {
	if activePlatform == PlatformWayland {
		return w.wlMaximizeWindow()
	}
	return w.x11MaximizeWindow()
}

func (w *Window) platformShowWindow() {
	if activePlatform == PlatformWayland {
		w.wlShowWindow()
		return
	}
	w.x11ShowWindow()
}

func (w *Window) platformHideWindow() {
	if activePlatform == PlatformWayland {
		w.wlHideWindow()
		return
	}
	w.x11HideWindow()
}

func (w *Window) platformRequestWindowAttention() {
	if activePlatform == PlatformWayland {
		w.wlRequestWindowAttention()
		return
	}
	w.x11RequestWindowAttention()
}

func (w *Window) platformFocusWindow() error {
	if activePlatform == PlatformWayland {
		return w.wlFocusWindow()
	}
	return w.x11FocusWindow()
}

func (w *Window) platformSetWindowMonitor(monitor *Monitor, xpos, ypos, width, height, refreshRate int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowMonitor(monitor, xpos, ypos, width, height, refreshRate)
	}
	return w.x11SetWindowMonitor(monitor, xpos, ypos, width, height, refreshRate)
}

func (w *Window) platformWindowFocused() bool {
	if activePlatform == PlatformWayland {
		return w.wlWindowFocused()
	}
	return w.x11WindowFocused()
}

func (w *Window) platformWindowIconified() bool {
	if activePlatform == PlatformWayland {
		return w.wlWindowIconified()
	}
	return w.x11WindowIconified()
}

func (w *Window) platformWindowVisible() bool {
	if activePlatform == PlatformWayland {
		return w.wlWindowVisible()
	}
	return w.x11WindowVisible()
}

func (w *Window) platformWindowMaximized() bool {
	if activePlatform == PlatformWayland {
		return w.wlWindowMaximized()
	}
	return w.x11WindowMaximized()
}

func (w *Window) platformWindowHovered() (bool, error) {
	if activePlatform == PlatformWayland {
		return w.wlWindowHovered()
	}
	return w.x11WindowHovered()
}

func (w *Window) platformFramebufferTransparent() bool {
	if activePlatform == PlatformWayland {
		return w.wlFramebufferTransparent()
	}
	return w.x11FramebufferTransparent()
}

func (w *Window) platformSetWindowResizable(enabled bool) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowResizable(enabled)
	}
	return w.x11SetWindowResizable(enabled)
}

func (w *Window) platformSetWindowDecorated(enabled bool) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowDecorated(enabled)
	}
	return w.x11SetWindowDecorated(enabled)
}

func (w *Window) platformSetWindowFloating(enabled bool) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowFloating(enabled)
	}
	return w.x11SetWindowFloating(enabled)
}

func (w *Window) platformSetWindowMousePassthrough(enabled bool) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowMousePassthrough(enabled)
	}
	return w.x11SetWindowMousePassthrough(enabled)
}

func (w *Window) platformGetWindowOpacity() (float32, error) {
	if activePlatform == PlatformWayland {
		return w.wlGetWindowOpacity()
	}
	return w.x11GetWindowOpacity()
}

func (w *Window) platformSetWindowOpacity(opacity float32) error {
	if activePlatform == PlatformWayland {
		return w.wlSetWindowOpacity(opacity)
	}
	return w.x11SetWindowOpacity(opacity)
}

// Input, cursor, event loop, clipboard, and IME dispatch

func (w *Window) platformSetRawMouseMotion(enabled bool) error {
	if activePlatform == PlatformWayland {
		return w.wlSetRawMouseMotion(enabled)
	}
	return w.x11SetRawMouseMotion(enabled)
}

func platformRawMouseMotionSupported() bool {
	if activePlatform == PlatformWayland {
		return wlRawMouseMotionSupported()
	}
	return x11RawMouseMotionSupported()
}

func platformPollEvents() error {
	if activePlatform == PlatformWayland {
		return wlPollEvents()
	}
	return x11PollEvents()
}

func platformWaitEvents() error {
	if activePlatform == PlatformWayland {
		return wlWaitEvents()
	}
	return x11WaitEvents()
}

func platformWaitEventsTimeout(timeout float64) error {
	if activePlatform == PlatformWayland {
		return wlWaitEventsTimeout(timeout)
	}
	return x11WaitEventsTimeout(timeout)
}

func platformPostEmptyEvent() error {
	if activePlatform == PlatformWayland {
		return wlPostEmptyEvent()
	}
	return x11PostEmptyEvent()
}

func (w *Window) platformGetCursorPos() (xpos, ypos float64, err error) {
	if activePlatform == PlatformWayland {
		return w.wlGetCursorPos()
	}
	return w.x11GetCursorPos()
}

func (w *Window) platformSetCursorPos(xpos, ypos float64) error {
	if activePlatform == PlatformWayland {
		return w.wlSetCursorPos(xpos, ypos)
	}
	return w.x11SetCursorPos(xpos, ypos)
}

func (w *Window) platformSetCursorMode(mode int) error {
	if activePlatform == PlatformWayland {
		return w.wlSetCursorMode(mode)
	}
	return w.x11SetCursorMode(mode)
}

func platformGetScancodeName(scancode int) (string, error) {
	if activePlatform == PlatformWayland {
		return wlGetScancodeName(scancode)
	}
	return x11GetScancodeName(scancode)
}

func platformGetKeyScancode(key Key) int {
	if activePlatform == PlatformWayland {
		return wlGetKeyScancode(key)
	}
	return x11GetKeyScancode(key)
}

func (c *Cursor) platformCreateCursor(img *image.NRGBA, xhot, yhot int) error {
	if activePlatform == PlatformWayland {
		return c.wlCreateCursor(img, xhot, yhot)
	}
	return c.x11CreateCursor(img, xhot, yhot)
}

func (c *Cursor) platformCreateStandardCursor(shape StandardCursor) error {
	if activePlatform == PlatformWayland {
		return c.wlCreateStandardCursor(shape)
	}
	return c.x11CreateStandardCursor(shape)
}

func (c *Cursor) platformDestroyCursor() error {
	if activePlatform == PlatformWayland {
		return c.wlDestroyCursor()
	}
	return c.x11DestroyCursor()
}

func (w *Window) platformSetCursor(cursor *Cursor) error {
	if activePlatform == PlatformWayland {
		return w.wlSetCursor(cursor)
	}
	return w.x11SetCursor(cursor)
}

func platformSetClipboardString(str string) error {
	if activePlatform == PlatformWayland {
		return wlSetClipboardString(str)
	}
	return x11SetClipboardString(str)
}

func platformGetClipboardString() (string, error) {
	if activePlatform == PlatformWayland {
		return wlGetClipboardString()
	}
	return x11GetClipboardString()
}

func (w *Window) platformSetTextInputEnabled(enabled bool) {
	if activePlatform == PlatformWayland {
		w.wlSetTextInputEnabled(enabled)
		return
	}
	w.x11SetTextInputEnabled(enabled)
}

func (w *Window) platformSetTextInputRect() {
	if activePlatform == PlatformWayland {
		w.wlSetTextInputRect()
		return
	}
	w.x11SetTextInputRect()
}

func (w *Window) platformSetTextInputContext() {
	if activePlatform == PlatformWayland {
		w.wlSetTextInputContext()
		return
	}
	w.x11SetTextInputContext()
}

func (w *Window) platformCancelMousePress() {
	if activePlatform == PlatformWayland {
		w.wlCancelMousePress()
		return
	}
	w.x11CancelMousePress()
}

func (w *Window) platformExportWaylandHandle() (string, func()) {
	if activePlatform == PlatformWayland {
		return w.wlExportWaylandHandle()
	}
	return "", func() {}
}

func (w *Window) platformStartWaylandDrag(offers []DragOffer, onEnd func(dropped bool)) error {
	if activePlatform == PlatformWayland {
		return w.wlStartOutboundDrag(offers, onEnd)
	}
	return ErrDragUnsupported
}

func (w *Window) platformActivateWithToken(token string) bool {
	if activePlatform == PlatformWayland {
		return w.wlActivateWithToken(token)
	}
	return false
}
