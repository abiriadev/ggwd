// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

// SetWaylandAppID sets the default xdg_toplevel app_id for Wayland windows.
func SetWaylandAppID(appID string) {
	wlAppID = appID
}

// GetWaylandDisplay returns the active wl_display* pointer, or 0 when the
// active backend is not Wayland.
func GetWaylandDisplay() (uintptr, error) {
	if activePlatform != PlatformWayland {
		return 0, nil
	}
	return _glfw.platformWindow.wl.display, nil
}

// HasWaylandServerDecorations reports whether the Wayland compositor advertises
// zxdg_decoration_manager_v1. On non-Wayland backends it returns true.
func HasWaylandServerDecorations() bool {
	if activePlatform != PlatformWayland {
		return true
	}
	return _glfw.platformWindow.wl.decorationManager != 0
}

// GetWaylandSurface returns the window's wl_surface* pointer, or 0 when the
// active backend is not Wayland.
func (w *Window) GetWaylandSurface() (uintptr, error) {
	if activePlatform != PlatformWayland || w == nil {
		return 0, nil
	}
	return w.platform.wl.surface, nil
}

// CanPresent reports whether the window is ready to present a new frame without
// blocking. On Wayland it checks that the window is mapped, configured, not
// suspended, and that no unacknowledged wl_surface.frame callback is still
// within the safety timeout.
func (w *Window) CanPresent() bool {
	if w == nil {
		return false
	}
	if activePlatform != PlatformWayland {
		return true
	}
	return wlCanPresent(w)
}

// ArmFrameCallback registers a wl_surface.frame callback on the main thread
// before presenting a frame so both EGL and Vulkan commits attach the callback
// atomically to the presented frame. Must be called from the main thread.
func (w *Window) ArmFrameCallback() {
	if w == nil || activePlatform != PlatformWayland {
		return
	}
	w.wlArmFrameCallback()
}

// IsSuspended reports whether the compositor has marked this window as
// suspended (xdg_toplevel v6). Always false on X11.
func (w *Window) IsSuspended() bool {
	if activePlatform != PlatformWayland || w == nil {
		return false
	}
	return w.platform.wl.suspended.Load()
}

// IsMapped reports whether the window is currently mapped on screen.
func (w *Window) IsMapped() bool {
	if w == nil {
		return false
	}
	if activePlatform != PlatformWayland {
		return w.platformWindowVisible()
	}
	return w.platform.wl.mapped.Load()
}

// GetCurrentMonitor returns the monitor the window currently resides on, when
// known by the platform backend (e.g. wl_surface.enter on Wayland).
func (w *Window) GetCurrentMonitor() (*Monitor, error) {
	if w == nil {
		return nil, nil
	}
	if activePlatform != PlatformWayland {
		return nil, nil
	}
	if len(w.platform.wl.outputs) > 0 {
		return w.platform.wl.outputs[0], nil
	}
	return nil, nil
}
