// Copyright 2026 The ggfx Authors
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

// Package native reaches the platform's side of a ggwd window: its native handle, and the hooks
// a screen reader goes through on macOS and Windows. What it returns and takes is the
// platform's, and differs from one to another; an app that only draws and handles events does
// not need it.
package native

import (
	"errors"
	"fmt"

	"github.com/ironpark/ggwd"
	"github.com/ironpark/ggwd/internal/ui"
	"github.com/ironpark/ggwd/internal/windowbridge"
)

// DragOffer pairs a MIME type with its payload bytes for an outbound Wayland
// drag-and-drop operation.
type DragOffer struct {
	MIME string
	Data []byte
}

var (
	// ErrUnsupported is returned when the requested native operation is not
	// supported on the active platform or window. It wraps errors.ErrUnsupported.
	ErrUnsupported = fmt.Errorf("native: operation unsupported: %w", errors.ErrUnsupported)
	// ErrNoDragGesture is returned by StartWaylandDrag when no active pointer
	// button press serial exists on the window's content surface.
	ErrNoDragGesture = ui.ErrNoDragGesture
	// ErrDragInProgress is returned by StartWaylandDrag when an outbound
	// Wayland drag is already active.
	ErrDragInProgress = ui.ErrDragInProgress
)

// Platform identifies the active display backend.
type Platform int

const (
	PlatformUnknown Platform = iota
	PlatformCocoa
	PlatformWin32
	PlatformX11
	PlatformWayland
	PlatformBrowser
	PlatformRemote
)

// String returns a human-readable name for the platform.
func (p Platform) String() string {
	switch p {
	case PlatformCocoa:
		return "cocoa"
	case PlatformWin32:
		return "win32"
	case PlatformX11:
		return "x11"
	case PlatformWayland:
		return "wayland"
	case PlatformBrowser:
		return "browser"
	case PlatformRemote:
		return "remote"
	default:
		return "unknown"
	}
}

// CurrentPlatform returns the active display backend.
func CurrentPlatform() Platform {
	switch ui.Get().CurrentPlatform() {
	case ui.PlatformCocoa:
		return PlatformCocoa
	case ui.PlatformWin32:
		return PlatformWin32
	case ui.PlatformX11:
		return PlatformX11
	case ui.PlatformWayland:
		return PlatformWayland
	case ui.PlatformBrowser:
		return PlatformBrowser
	case ui.PlatformRemote:
		return PlatformRemote
	default:
		return PlatformUnknown
	}
}

// WaylandDisplay returns the active wl_display* pointer on Wayland, or 0 elsewhere.
func WaylandDisplay() uintptr {
	return ui.Get().WaylandDisplay()
}

// WaylandSurface returns the window's wl_surface* pointer on Wayland, or 0 elsewhere.
func WaylandSurface(w *ggwd.Window) uintptr {
	return windowbridge.UI(w).WaylandSurface()
}

// Handle returns the platform's window object: an NSWindow on macOS, an HWND on Windows, an X11
// window on Linux. It runs on the main thread.
func Handle(w *ggwd.Window) uintptr {
	return windowbridge.UI(w).NativeHandle()
}

// AccessibilityView returns a mouse-transparent NSView owned by w on macOS, or zero elsewhere.
// The view is valid until the window closes.
func AccessibilityView(w *ggwd.Window) uintptr {
	return windowbridge.UI(w).AccessibilityView()
}

// SetAccessibilityHandlers supplies the macOS accessibility container's children (an
// autoreleased NSArray) and hit test (an NSAccessibilityElement). Hit test coordinates are native
// screen points. Callbacks run on the main thread and must not call window methods or wait for
// the event handler. Nil detaches them. Other platforms ignore these callbacks.
func SetAccessibilityHandlers(w *ggwd.Window, children func() uintptr, hitTest func(x, y float64) uintptr) {
	windowbridge.UI(w).SetAccessibilityHandlers(children, hitTest)
}

// SetGetObjectHandler handles Windows WM_GETOBJECT. The callback runs on the main thread and must
// not call window methods or wait for the event handler. Return false to use the default window
// procedure; nil removes the handler. Other platforms ignore it.
func SetGetObjectHandler(w *ggwd.Window, f func(wparam, lparam uintptr) (uintptr, bool)) {
	windowbridge.UI(w).SetGetObjectHandler(f)
}

// MouseDownEvent returns the active initiating NSEvent for an in-progress left-button
// press or drag on macOS while the button is still held, or 0 elsewhere.
// It runs on the main thread.
func MouseDownEvent(w *ggwd.Window) uintptr {
	return windowbridge.UI(w).MouseDownEvent()
}

// CancelMousePress releases native pointer capture (Windows) or implicit pointer grab (X11)
// and resets button press bookkeeping so an external OS drag session can take over cleanly.
// It runs on the main thread.
func CancelMousePress(w *ggwd.Window) {
	windowbridge.UI(w).CancelMousePress()
}

// ExportWaylandHandle exports w's toplevel via zxdg_exporter_v2 on Wayland and
// returns the opaque handle string (without the "wayland:" portal prefix) along
// with an idempotent release callback that destroys the zxdg_exported_v2
// object. Call release once the external consumer (such as an XDG Desktop
// Portal modal dialog) has closed.
//
// On non-Wayland platforms, unmapped windows, or compositors without
// zxdg_exporter_v2, it returns ("", noop).
func ExportWaylandHandle(w *ggwd.Window) (handle string, release func()) {
	if w == nil {
		return "", func() {}
	}
	return windowbridge.UI(w).ExportWaylandHandle()
}

// StartWaylandDrag initiates a copy-only outbound Wayland drag-and-drop session
// on w using wl_data_device.start_drag (requiring wl_data_device_manager v3+)
// with the window's active pointer button press serial on its content surface.
// Offers are advertised in slice order.
//
// When StartWaylandDrag returns nil, the existing pointer press state on w is
// cleared without emitting a MouseButtonEvent(Release) (just like
// CancelMousePress), and onEnd (when non-nil) is invoked once in its own
// goroutine when the drag finishes (dropped=true) or is cancelled
// (dropped=false). If StartWaylandDrag returns a non-nil error, onEnd is never
// called.
func StartWaylandDrag(w *ggwd.Window, offers []DragOffer, onEnd func(dropped bool)) error {
	if w == nil {
		return ErrUnsupported
	}
	uiOffers := make([]ui.DragOffer, len(offers))
	for i, o := range offers {
		uiOffers[i] = ui.DragOffer{MIME: o.MIME, Data: o.Data}
	}
	err := windowbridge.UI(w).StartWaylandDrag(uiOffers, onEnd)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ui.ErrDragUnsupported):
		return ErrUnsupported
	case errors.Is(err, ui.ErrNoDragGesture):
		return ErrNoDragGesture
	case errors.Is(err, ui.ErrDragInProgress):
		return ErrDragInProgress
	default:
		return err
	}
}

// ActivateWithToken requests compositor focus/activation for w using an
// externally supplied xdg_activation_v1 token (for example, from an XDG
// Desktop Portal notification or single-instance handoff). It returns true if
// the activation request was sent for a mapped Wayland window on a compositor
// advertising xdg_activation_v1, and false elsewhere (including unmapped
// windows, invalid tokens, or non-Wayland platforms). Note that compositors may
// still ignore stale or policy-rejected tokens.
func ActivateWithToken(w *ggwd.Window, token string) bool {
	if w == nil || token == "" {
		return false
	}
	return windowbridge.UI(w).ActivateWithToken(token)
}
