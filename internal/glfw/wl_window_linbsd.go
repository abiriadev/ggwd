// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func init() {
	isWaylandBackend = func() bool {
		return activePlatform == PlatformWayland
	}
	platformStartDrag = func(w *Window) {
		if activePlatform == PlatformWayland {
			w.wlStartDrag()
		}
	}
	platformTitlebarDoubleClick = func(w *Window) {
		if activePlatform == PlatformWayland {
			w.wlTitlebarDoubleClick()
		}
	}
}

// --- Pure Coordinate, Scale, and Size-Limit Calculations (Option B) ---

// wlSanitizeScale clamps invalid scales to 1.0.
func wlSanitizeScale(scale float64) float64 {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 1.0
	}
	return scale
}

// wlEffectiveContentScale returns the effective content scale reported to GLFW
// callers. When wp_viewporter is available, arbitrary fractional scales are
// preserved; without wp_viewporter, the scale is rounded to a positive integer
// so framebuffer sizes stay exact integer multiples of the logical size.
func wlEffectiveContentScale(scale float64, hasViewporter bool) float64 {
	scale = wlSanitizeScale(scale)
	if hasViewporter {
		return scale
	}
	s := int(math.Round(scale))
	if s < 1 {
		s = 1
	}
	return float64(s)
}

// wlDeriveBufferSize converts a Wayland logical surface size to buffer pixel
// dimensions and the matching wl_surface buffer_scale / wp_viewport mode.
// Without wp_viewporter, buffer dimensions are strictly integer multiples of
// bufferScale to avoid Wayland's invalid_size protocol error.
func wlDeriveBufferSize(logicalW, logicalH int, scale float64, hasViewporter bool) (fbW, fbH int, bufferScale int32, useViewport bool) {
	if logicalW < 1 {
		logicalW = 1
	}
	if logicalH < 1 {
		logicalH = 1
	}
	scale = wlSanitizeScale(scale)

	if hasViewporter {
		fbW = max(1, int(math.Round(float64(logicalW)*scale)))
		fbH = max(1, int(math.Round(float64(logicalH)*scale)))
		return fbW, fbH, 1, true
	}

	s := max(1, int(math.Round(scale)))
	return logicalW * s, logicalH * s, int32(s), false
}

// wlBufferToLogicalSize converts Option B buffer pixel dimensions into Wayland
// logical coordinates.
func wlBufferToLogicalSize(bufW, bufH int, scale float64, hasViewporter bool) (logicalW, logicalH int) {
	if bufW < 1 {
		bufW = 1
	}
	if bufH < 1 {
		bufH = 1
	}
	eff := wlEffectiveContentScale(scale, hasViewporter)
	logicalW = max(1, int(math.Round(float64(bufW)/eff)))
	logicalH = max(1, int(math.Round(float64(bufH)/eff)))
	return logicalW, logicalH
}

// wlCalcSizeLimits converts GLFW buffer-pixel size limits (with DontCare = -1)
// into Wayland xdg_toplevel logical size limits (with 0 = unconstrained),
// adding the CSD titlebar height when CSD is active and clamping max >= min.
func wlCalcSizeLimits(
	minW, minH, maxW, maxH int,
	logicalW, logicalH int,
	resizable bool,
	scale float64,
	hasViewporter bool,
	csdEnabled bool,
) (outMinW, outMinH, outMaxW, outMaxH int32) {
	csdH := 0
	if csdEnabled {
		csdH = wlCSDTitlebarHeight
	}

	if !resizable {
		w := int32(max(1, logicalW))
		h := int32(max(1, logicalH) + csdH)
		return w, h, w, h
	}

	eff := wlEffectiveContentScale(scale, hasViewporter)
	toLogical := func(v int) int {
		if v == DontCare || v <= 0 {
			return 0
		}
		return max(1, int(math.Round(float64(v)/eff)))
	}

	loMinW := toLogical(minW)
	loMinH := toLogical(minH)
	loMaxW := toLogical(maxW)
	loMaxH := toLogical(maxH)

	if csdH > 0 {
		if loMinH > 0 {
			loMinH += csdH
		}
		if loMaxH > 0 {
			loMaxH += csdH
		}
	}

	if loMaxW > 0 && loMinW > 0 && loMaxW < loMinW {
		loMaxW = loMinW
	}
	if loMaxH > 0 && loMinH > 0 && loMaxH < loMinH {
		loMaxH = loMinH
	}

	return int32(loMinW), int32(loMinH), int32(loMaxW), int32(loMaxH)
}

// --- Window Helper Methods ---

func (w *Window) wlEffectiveScale() float64 {
	if w == nil {
		return 1.0
	}
	hasVP := w.platform.wl.viewport != 0
	if w.platform.wl.fractionalScale120 > 0 {
		return wlEffectiveContentScale(float64(w.platform.wl.fractionalScale120)/120.0, hasVP)
	}
	if w.platform.wl.contentScale > 0 {
		return wlEffectiveContentScale(w.platform.wl.contentScale, hasVP)
	}
	if w.platform.wl.bufferScale > 0 {
		return float64(w.platform.wl.bufferScale)
	}
	return 1.0
}

func (w *Window) wlRawScale() float64 {
	if w == nil {
		return 1.0
	}
	if w.platform.wl.fractionalScale120 > 0 {
		return float64(w.platform.wl.fractionalScale120) / 120.0
	}
	if w.platform.wl.contentScale > 0 {
		return w.platform.wl.contentScale
	}
	if w.platform.wl.bufferScale > 0 {
		return float64(w.platform.wl.bufferScale)
	}
	return 1.0
}

func (w *Window) wlFallbackOutputScale() float64 {
	maxScale := int32(1)
	for _, m := range w.platform.wl.outputs {
		if m != nil && m.platform.wl.scale > maxScale {
			maxScale = m.platform.wl.scale
		}
	}
	return float64(maxScale)
}

func (w *Window) wlUpdateSurfaceGeometryAndEGL(fbW, fbH int, bufScale int32, useVP, resizeEGL bool) {
	w.platform.wl.swapMu.Lock()
	defer w.platform.wl.swapMu.Unlock()

	if resizeEGL && w.platform.wl.eglWindow != 0 && wlEGLWindowResize != nil {
		wlEGLWindowResize(w.platform.wl.eglWindow, int32(fbW), int32(fbH), 0, 0)
	}

	if w.platform.wl.surface == 0 {
		return
	}
	if useVP && w.platform.wl.viewport != 0 {
		w.platform.wl.pendingBufferScale = 0
		w.platform.wl.hasPendingBufferScale = false
		wlSurfaceSetBufferScaleReq(w.platform.wl.surface, 1)
		wpViewportSetDestinationReq(w.platform.wl.viewport, int32(max(1, w.platform.wl.logicalWidth)), int32(max(1, w.platform.wl.logicalHeight)))
		return
	}
	if bufScale < 1 {
		bufScale = 1
	}
	// Without wp_viewporter on a mapped EGL surface, defer set_buffer_scale
	// until swapBuffersEGL confirms the outgoing buffer dimensions are exact
	// multiples of bufScale, preventing wl_surface::invalid_size on an in-flight
	// odd-sized frame.
	if w.platform.wl.mapped.Load() && w.platform.wl.eglWindow != 0 {
		w.platform.wl.pendingBufferScale = bufScale
		w.platform.wl.hasPendingBufferScale = true
		return
	}
	w.platform.wl.pendingBufferScale = 0
	w.platform.wl.hasPendingBufferScale = false
	wlSurfaceSetBufferScaleReq(w.platform.wl.surface, bufScale)
}

func (w *Window) wlApplyBufferScaleAndViewport(bufScale int32, useVP bool) {
	w.wlUpdateSurfaceGeometryAndEGL(w.platform.wl.fbWidth, w.platform.wl.fbHeight, bufScale, useVP, false)
}

func (w *Window) wlUpdateOpaqueRegion() {
	if w == nil || w.platform.wl.surface == 0 || _glfw.platformWindow.wl.compositor == 0 {
		return
	}
	if w.platform.wl.transparent {
		wlSurfaceSetOpaqueRegionReq(w.platform.wl.surface, 0)
		return
	}
	reg := wlCompositorCreateRegionReq(_glfw.platformWindow.wl.compositor)
	if reg == 0 {
		return
	}
	wlRegionAddReq(reg, 0, 0, int32(max(1, w.platform.wl.logicalWidth)), int32(max(1, w.platform.wl.logicalHeight)))
	wlSurfaceSetOpaqueRegionReq(w.platform.wl.surface, reg)
	wlRegionDestroyReq(reg)
}

func (w *Window) wlApplyWindowGeometry() {
	if w == nil || w.platform.wl.xdgSurface == 0 {
		return
	}
	gx, gy, gw, gh := wlCalcWindowGeometry(w.platform.wl.logicalWidth, w.platform.wl.logicalHeight, w.platform.wl.csd.enabled)
	xdgSurfaceSetWindowGeometryReq(w.platform.wl.xdgSurface, int32(gx), int32(gy), int32(gw), int32(gh))
}

func (w *Window) wlApplySizeLimits() {
	if w == nil || w.platform.wl.xdgToplevel == 0 {
		return
	}
	minW, minH, maxW, maxH := wlCalcSizeLimits(
		w.minwidth, w.minheight, w.maxwidth, w.maxheight,
		w.platform.wl.logicalWidth, w.platform.wl.logicalHeight,
		w.resizable,
		w.wlRawScale(),
		w.platform.wl.viewport != 0,
		w.platform.wl.csd.enabled,
	)
	xdgToplevelSetMinSizeReq(w.platform.wl.xdgToplevel, minW, minH)
	xdgToplevelSetMaxSizeReq(w.platform.wl.xdgToplevel, maxW, maxH)
}

// wlUpdateScale atomically updates scale, derived framebuffer dimensions,
// wl_egl_window, opaque region, and CSD BEFORE firing callbacks in the strict
// order: inputWindowContentScale -> inputWindowSize -> inputFramebufferSize.
func (w *Window) wlUpdateScale(rawScale float64) {
	if w == nil {
		return
	}
	hasVP := w.platform.wl.viewport != 0
	newEffScale := wlEffectiveContentScale(rawScale, hasVP)
	newFBW, newFBH, bufScale, useVP := wlDeriveBufferSize(w.platform.wl.logicalWidth, w.platform.wl.logicalHeight, rawScale, hasVP)

	oldEffScale := w.platform.wl.contentScale
	oldFBW := w.platform.wl.fbWidth
	oldFBH := w.platform.wl.fbHeight
	oldBufScale := w.platform.wl.bufferScale

	scaleChanged := math.Abs(newEffScale-oldEffScale) > 1e-6
	sizeChanged := newFBW != oldFBW || newFBH != oldFBH
	if !scaleChanged && !sizeChanged && bufScale == oldBufScale {
		return
	}

	// 1. Atomically update internal state and Wayland objects first.
	w.platform.wl.contentScale = newEffScale
	w.platform.wl.bufferScale = bufScale
	w.platform.wl.fbWidth = newFBW
	w.platform.wl.fbHeight = newFBH

	w.wlUpdateSurfaceGeometryAndEGL(newFBW, newFBH, bufScale, useVP, true)

	w.wlUpdateOpaqueRegion()
	if w.platform.wl.mapped.Load() {
		wlUpdateWindowCSD(w)
		w.wlApplySizeLimits()
	}
	wlSyncCursorOnWindow(w)

	if w.platform.wl.mapped.Load() && _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}

	// 2. Fire callbacks strictly AFTER state/EGL updates:
	//    contentScale -> windowSize -> framebufferSize.
	if scaleChanged {
		s := float32(newEffScale)
		w.inputWindowContentScale(s, s)
	}
	if sizeChanged {
		w.inputWindowSize(newFBW, newFBH)
		w.inputFramebufferSize(newFBW, newFBH)
	}
}

// --- Frame Callback Presentation Gate ---

// wlCanPresentNow reports whether swapBuffersEGL may safely submit a buffer to
// the compositor (the surface must be mapped and have acknowledged its initial
// xdg_surface.configure).
func (w *Window) wlCanPresentNow() bool {
	if w == nil {
		return false
	}
	return w.platform.wl.mapped.Load() && w.platform.wl.configured.Load() && w.platform.wl.surface != 0
}

// wlCanPresent implements the frame callback presentation gate with the 50ms
// safety timeout.
func wlCanPresent(w *Window) bool {
	if w == nil || !w.platform.wl.mapped.Load() || !w.platform.wl.configured.Load() || w.platform.wl.suspended.Load() {
		return false
	}
	if !w.platform.wl.framePending.Load() {
		return true
	}
	since := w.platform.wl.framePendingSince.Load()
	if since == 0 {
		return true
	}
	return time.Since(time.Unix(0, since)) >= wlFrameCallbackTimeout
}

// wlArmFrameCallback registers a wl_surface.frame callback on the main thread
// immediately before host.Flush(true) so both EGL and Vulkan buffer commits
// atomically attach the callback to the presented frame.
//
// wlArmFrameCallback must be called from the main thread.
func (w *Window) wlArmFrameCallback() {
	if w == nil || !w.platform.wl.mapped.Load() || !w.platform.wl.configured.Load() || w.platform.wl.surface == 0 {
		return
	}
	// Replace any stale callback left over from a 50ms safety-timeout present.
	// Both arm and dispatch run exclusively on the main thread, so destroying
	// the old proxy here is race-free.
	if w.platform.wl.frameCallback != 0 {
		wlDestroyProxy(w.platform.wl.frameCallback)
		w.platform.wl.frameCallback = 0
	}

	cb := wlSurfaceFrameReq(w.platform.wl.surface)
	if cb == 0 {
		return
	}
	if err := wlAddDispatcher(cb, w.wlHandleFrameCallback); err != nil {
		wlDestroyProxy(cb)
		return
	}

	w.platform.wl.frameCallback = cb
	w.platform.wl.framePendingSince.Store(time.Now().UnixNano())
	w.platform.wl.framePending.Store(true)
}

func (w *Window) wlHandleFrameCallback(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode != wlCallbackEventDone {
		return
	}
	if w.platform.wl.frameCallback == proxy {
		w.platform.wl.frameCallback = 0
		w.platform.wl.framePending.Store(false)
		w.platform.wl.framePendingSince.Store(0)
	}
	wlDestroyProxy(proxy)
	_ = wlPostEmptyEvent()
}

func (w *Window) wlCancelFrameCallback() {
	if w == nil {
		return
	}
	if cb := w.platform.wl.frameCallback; cb != 0 {
		w.platform.wl.frameCallback = 0
		wlDestroyProxy(cb)
	}
	w.platform.wl.framePending.Store(false)
	w.platform.wl.framePendingSince.Store(0)
}

// --- Wayland Event Handlers ---

func (w *Window) wlHandleSurfaceEvent(proxy uintptr, opcode uint32, args []wlArg) {
	switch opcode {
	case wlSurfaceEventEnter:
		if len(args) < 1 {
			return
		}
		outProxy := args[0].Object()
		m := _glfw.platformWindow.wl.monitorsByOutput[outProxy]
		if m == nil {
			return
		}
		for _, existing := range w.platform.wl.outputs {
			if existing == m {
				return
			}
		}
		w.platform.wl.outputs = append(w.platform.wl.outputs, m)
		if w.platform.wl.fractionalScale120 == 0 && wlProxyGetVersion(proxy) < 6 {
			w.wlUpdateScale(w.wlFallbackOutputScale())
		}

	case wlSurfaceEventLeave:
		if len(args) < 1 {
			return
		}
		outProxy := args[0].Object()
		m := _glfw.platformWindow.wl.monitorsByOutput[outProxy]
		if m == nil {
			return
		}
		for i, existing := range w.platform.wl.outputs {
			if existing == m {
				w.platform.wl.outputs = append(w.platform.wl.outputs[:i], w.platform.wl.outputs[i+1:]...)
				break
			}
		}
		if w.platform.wl.fractionalScale120 == 0 && wlProxyGetVersion(proxy) < 6 {
			w.wlUpdateScale(w.wlFallbackOutputScale())
		}

	case wlSurfaceEventPreferredScale:
		if len(args) < 1 {
			return
		}
		factor := args[0].Int32()
		if factor > 0 && w.platform.wl.fractionalScale120 == 0 {
			w.platform.wl.bufferScale = factor
			w.wlUpdateScale(float64(factor))
		}
	}
}

func (w *Window) wlHandleFractionalScaleEvent(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode != wpFractionalScaleEventPreferredScale || len(args) < 1 {
		return
	}
	scale120 := args[0].Uint32()
	if scale120 == 0 {
		return
	}
	w.platform.wl.fractionalScale120 = scale120
	w.wlUpdateScale(float64(scale120) / 120.0)
}

func (w *Window) wlHandleDecorationEvent(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode != zxdgToplevelDecorationEventConfigure || len(args) < 1 {
		return
	}
	// Per xdg-decoration-unstable-v1, configure is double-buffered and takes
	// effect on the matching xdg_surface.configure event.
	w.platform.wl.pendingDecorationMode = args[0].Uint32()
	w.platform.wl.hasPendingDecoration = true
}

func (w *Window) wlHandleXdgToplevelEvent(proxy uintptr, opcode uint32, args []wlArg) {
	switch opcode {
	case xdgToplevelEventConfigure:
		if len(args) < 3 {
			return
		}
		w.platform.wl.pendingWidth = int(args[0].Int32())
		w.platform.wl.pendingHeight = int(args[1].Int32())
		var mask uint32
		args[2].ForEachUint32(func(st uint32) {
			if st < 32 {
				mask |= 1 << st
			}
		})
		w.platform.wl.pendingStates = mask
		w.platform.wl.hasPendingToplevel = true

	case xdgToplevelEventClose:
		w.inputWindowCloseRequest()

	case xdgToplevelEventWMCapabilities:
		if len(args) < 1 {
			return
		}
		caps := wlWMCapKnownBit
		args[0].ForEachUint32(func(c uint32) {
			if c < 31 {
				caps |= 1 << c
			}
		})
		w.platform.wl.wmCapabilities = caps
		if w.platform.wl.csd.enabled {
			wlRenderCSDTitlebar(w)
		}
	}
}

func (w *Window) wlHandleXdgSurfaceEvent(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode != xdgSurfaceEventConfigure || len(args) < 1 {
		return
	}
	serial := args[0].Uint32()

	// Ignore duplicate serials.
	if w.platform.wl.hasConfigureSerial && serial == w.platform.wl.configureSerial {
		return
	}

	xdgSurfaceAckConfigureReq(proxy, serial)
	w.platform.wl.configureSerial = serial
	w.platform.wl.hasConfigureSerial = true
	w.platform.wl.configured.Store(true)

	hasToplevel := w.platform.wl.hasPendingToplevel
	w.platform.wl.hasPendingToplevel = false

	oldMaximized := w.platform.wl.maximized
	oldFullscreen := w.platform.wl.fullscreen
	oldActivated := w.platform.wl.activated
	oldSuspended := w.platform.wl.suspended.Load()
	oldServerDecorated := w.platform.wl.serverDecorated

	if w.platform.wl.hasPendingDecoration {
		w.platform.wl.decorationMode = w.platform.wl.pendingDecorationMode
		w.platform.wl.serverDecorated = (w.platform.wl.decorationMode == zxdgToplevelDecorationModeServerSide)
		w.platform.wl.hasPendingDecoration = false
	}
	decorationChanged := oldServerDecorated != w.platform.wl.serverDecorated

	newMaximized := oldMaximized
	newFullscreen := oldFullscreen
	newResizing := w.platform.wl.resizing
	newActivated := oldActivated
	newSuspended := oldSuspended

	if hasToplevel {
		mask := w.platform.wl.pendingStates
		newMaximized = mask&(1<<xdgToplevelStateMaximized) != 0
		newFullscreen = mask&(1<<xdgToplevelStateFullscreen) != 0
		newResizing = mask&(1<<xdgToplevelStateResizing) != 0
		newActivated = mask&(1<<xdgToplevelStateActivated) != 0
		newSuspended = mask&(1<<xdgToplevelStateSuspended) != 0

		w.platform.wl.maximized = newMaximized
		w.platform.wl.fullscreen = newFullscreen
		w.platform.wl.resizing = newResizing
		w.platform.wl.activated = newActivated
		w.platform.wl.suspended.Store(newSuspended)
	}

	pendingW := w.platform.wl.pendingWidth
	pendingH := w.platform.wl.pendingHeight
	w.platform.wl.pendingWidth = 0
	w.platform.wl.pendingHeight = 0

	csdActive := w.decorated && !newFullscreen && w.monitor == nil &&
		!w.platform.wl.serverDecorated &&
		_glfw.platformWindow.wl.subcompositor != 0 &&
		_glfw.platformWindow.wl.shm != 0

	newLogicalW := w.platform.wl.logicalWidth
	newLogicalH := w.platform.wl.logicalHeight
	if pendingW > 0 {
		newLogicalW = pendingW
	}
	if pendingH > 0 {
		if csdActive {
			newLogicalH = max(1, pendingH-wlCSDTitlebarHeight)
		} else {
			newLogicalH = pendingH
		}
	}

	oldLogicalW := w.platform.wl.logicalWidth
	oldLogicalH := w.platform.wl.logicalHeight
	oldFBW := w.platform.wl.fbWidth
	oldFBH := w.platform.wl.fbHeight

	rawScale := w.wlRawScale()
	hasVP := w.platform.wl.viewport != 0
	newFBW, newFBH, bufScale, useVP := wlDeriveBufferSize(newLogicalW, newLogicalH, rawScale, hasVP)

	w.platform.wl.logicalWidth = newLogicalW
	w.platform.wl.logicalHeight = newLogicalH
	w.platform.wl.fbWidth = newFBW
	w.platform.wl.fbHeight = newFBH
	w.platform.wl.bufferScale = bufScale
	w.platform.wl.contentScale = wlEffectiveContentScale(rawScale, hasVP)

	w.wlUpdateSurfaceGeometryAndEGL(newFBW, newFBH, bufScale, useVP, newFBW != oldFBW || newFBH != oldFBH)

	w.wlUpdateOpaqueRegion()

	if w.platform.wl.mapped.Load() {
		if decorationChanged || oldFullscreen != newFullscreen || oldMaximized != newMaximized || newLogicalW != oldLogicalW || newLogicalH != oldLogicalH {
			wlUpdateWindowCSD(w)
			if decorationChanged {
				w.wlApplySizeLimits()
			}
		} else if oldActivated != newActivated && w.platform.wl.csd.enabled {
			wlRenderCSDTitlebar(w)
		}
		w.wlApplyWindowGeometry()
	}

	if newFBW != oldFBW || newFBH != oldFBH {
		w.inputWindowSize(newFBW, newFBH)
		w.inputFramebufferSize(newFBW, newFBH)
	}
	if w.platform.wl.mapped.Load() && oldMaximized != newMaximized {
		w.inputWindowMaximize(newMaximized)
	}
	if oldSuspended && !newSuspended {
		w.wlCancelFrameCallback()
		w.inputWindowDamage()
	}
}

// --- Window Lifecycle ---

func wlResolveAppID(wndconfig *wndconfig) string {
	if wlAppID != "" {
		return wlAppID
	}
	if wndconfig.className != "" {
		return wndconfig.className
	}
	if wndconfig.instanceName != "" {
		return wndconfig.instanceName
	}
	if len(os.Args) > 0 && os.Args[0] != "" {
		return filepath.Base(os.Args[0])
	}
	return ""
}

func (w *Window) wlCreateWindow(wndconfig *wndconfig, ctxconfig *ctxconfig, fbconfig_ *fbconfig) error {
	wl := &_glfw.platformWindow.wl
	if wl.compositor == 0 {
		return fmt.Errorf("glfw: wayland: wl_compositor unavailable: %w", PlatformError)
	}

	w.platform.wl.title = wndconfig.title
	w.platform.wl.appID = wlResolveAppID(wndconfig)
	w.platform.wl.transparent = fbconfig_.transparent
	w.platform.wl.visible = wndconfig.visible
	w.platform.wl.maximized = wndconfig.maximized
	w.platform.wl.fullscreen = w.monitor != nil

	initScale := 1.0
	if w.monitor != nil && w.monitor.platform.wl.scale > 0 {
		initScale = float64(w.monitor.platform.wl.scale)
	} else if len(_glfw.monitors) > 0 && _glfw.monitors[0].platform.wl.scale > 0 {
		initScale = float64(_glfw.monitors[0].platform.wl.scale)
	}

	hasVP := wl.viewporter != 0
	isHiddenHelper := !wndconfig.visible && wndconfig.width <= 1 && wndconfig.height <= 1
	if isHiddenHelper {
		w.platform.wl.logicalWidth = 1
		w.platform.wl.logicalHeight = 1
		w.platform.wl.fbWidth = 1
		w.platform.wl.fbHeight = 1
		w.platform.wl.bufferScale = 1
		w.platform.wl.contentScale = 1.0
	} else {
		logicalW, logicalH := wlBufferToLogicalSize(wndconfig.width, wndconfig.height, initScale, hasVP)
		fbW, fbH, bufScale, _ := wlDeriveBufferSize(logicalW, logicalH, initScale, hasVP)
		w.platform.wl.logicalWidth = logicalW
		w.platform.wl.logicalHeight = logicalH
		w.platform.wl.fbWidth = fbW
		w.platform.wl.fbHeight = fbH
		w.platform.wl.bufferScale = bufScale
		w.platform.wl.contentScale = wlEffectiveContentScale(initScale, hasVP)
	}

	surf := wlCompositorCreateSurfaceReq(wl.compositor)
	if surf == 0 {
		return fmt.Errorf("glfw: wayland: failed to create wl_surface: %w", PlatformError)
	}
	w.platform.wl.surface = surf

	if wl.surfaces == nil {
		wl.surfaces = map[uintptr]wlSurfaceTarget{}
	}
	wl.surfaces[surf] = wlSurfaceTarget{window: w, kind: wlSurfaceContent}

	if err := wlAddDispatcher(surf, w.wlHandleSurfaceEvent); err != nil {
		return err
	}

	if wl.fractionalScaleMgr != 0 {
		if fs := wpFractionalScaleMgrGetReq(wl.fractionalScaleMgr, surf); fs != 0 {
			w.platform.wl.fractionalScale = fs
			_ = wlAddDispatcher(fs, w.wlHandleFractionalScaleEvent)
		}
	}

	if wl.viewporter != 0 {
		w.platform.wl.viewport = wpViewporterGetViewportReq(wl.viewporter, surf)
	}

	// Set initial buffer scale / viewport and opaque region without committing a buffer.
	_, _, bufScale, useVP := wlDeriveBufferSize(w.platform.wl.logicalWidth, w.platform.wl.logicalHeight, w.wlRawScale(), w.platform.wl.viewport != 0)
	w.wlApplyBufferScaleAndViewport(bufScale, useVP)
	w.wlUpdateOpaqueRegion()

	if wndconfig.mousePassthrough {
		_ = w.wlSetWindowMousePassthrough(true)
	}

	if ctxconfig.client != NoAPI {
		switch ctxconfig.source {
		case NativeContextAPI, EGLContextAPI:
			if err := initEGL(); err != nil {
				return err
			}
			if err := createContextEGL(w, ctxconfig, fbconfig_); err != nil {
				return err
			}
		default:
			return fmt.Errorf("glfw: wayland: unsupported context creation API: %w", APIUnavailable)
		}

		// refreshContextAttribs skips bootstrap glClear + swapBuffers on Wayland
		// so no buffer is committed before xdg_surface.configure.
		if err := w.refreshContextAttribs(ctxconfig); err != nil {
			return err
		}
	}

	if wndconfig.visible || w.monitor != nil {
		w.wlMapWindow()
	}

	return nil
}

func (w *Window) wlMapWindow() {
	wl := &_glfw.platformWindow.wl
	if w == nil || w.platform.wl.surface == 0 || wl.xdgWmBase == 0 {
		return
	}

	if w.platform.wl.mapped.Load() {
		w.platform.wl.visible = true
		return
	}

	xdgSurf := xdgWmBaseGetXdgSurfaceReq(wl.xdgWmBase, w.platform.wl.surface)
	if xdgSurf == 0 {
		return
	}
	w.platform.wl.xdgSurface = xdgSurf
	_ = wlAddDispatcher(xdgSurf, w.wlHandleXdgSurfaceEvent)

	toplevel := xdgSurfaceGetToplevelReq(xdgSurf)
	if toplevel == 0 {
		xdgSurfaceDestroyReq(xdgSurf)
		w.platform.wl.xdgSurface = 0
		return
	}
	w.platform.wl.xdgToplevel = toplevel
	_ = wlAddDispatcher(toplevel, w.wlHandleXdgToplevelEvent)

	// Negotiate server-side vs client-side decorations.
	if wl.decorationManager != 0 {
		dec := zxdgDecorationManagerGetToplevelReq(wl.decorationManager, toplevel)
		if dec != 0 {
			w.platform.wl.xdgDecoration = dec
			_ = wlAddDispatcher(dec, w.wlHandleDecorationEvent)
			if w.decorated {
				w.platform.wl.serverDecorated = true
				zxdgToplevelDecorationSetModeReq(dec, zxdgToplevelDecorationModeServerSide)
			} else {
				w.platform.wl.serverDecorated = false
				zxdgToplevelDecorationSetModeReq(dec, zxdgToplevelDecorationModeClientSide)
			}
		} else {
			w.platform.wl.serverDecorated = false
		}
	} else {
		w.platform.wl.serverDecorated = false
	}

	// Set initial toplevel metadata and hints before the initial buffer-less commit.
	xdgToplevelSetTitleReq(toplevel, w.platform.wl.title)
	if w.platform.wl.appID != "" {
		xdgToplevelSetAppIDReq(toplevel, w.platform.wl.appID)
	}
	w.wlApplySizeLimits()

	if w.platform.wl.maximized {
		xdgToplevelSetMaximizedReq(toplevel)
	}
	if w.monitor != nil {
		xdgToplevelSetFullscreenReq(toplevel, w.monitor.platform.wl.output)
	}

	// Consume startup activation token once if provided by the launcher.
	if wl.activationMgr != 0 {
		if tok := os.Getenv("XDG_ACTIVATION_TOKEN"); tok != "" {
			_ = os.Unsetenv("XDG_ACTIVATION_TOKEN")
			xdgActivationActivateReq(wl.activationMgr, tok, w.platform.wl.surface)
		}
	}

	// Initial commit with NO buffer attached (xdg-shell contract).
	w.platform.wl.configured.Store(false)
	w.platform.wl.hasConfigureSerial = false
	w.wlUpdateOpaqueRegion()
	wlSurfaceCommitReq(w.platform.wl.surface)
	wlDisplayFlush(wl.display)

	// Wait for the compositor's initial xdg_surface.configure via roundtrip.
	for i := 0; i < 8 && !w.platform.wl.configured.Load(); i++ {
		if wlDisplayGetError(wl.display) != 0 {
			break
		}
		if wlDisplayRoundtrip(wl.display) < 0 {
			break
		}
	}

	w.platform.wl.swapMu.Lock()
	w.platform.wl.visible = true
	w.platform.wl.mapped.Store(true)
	w.platform.wl.swapMu.Unlock()

	// Enable/update CSD and set final xdg_surface window geometry.
	wlUpdateWindowCSD(w)
	w.wlApplySizeLimits()
	w.wlApplyWindowGeometry()
	wlDisplayFlush(wl.display)

	// Guarantee an on-demand redraw now that the window is configured and mapped.
	w.inputWindowDamage()
}

func (w *Window) wlShowWindow() {
	if w == nil {
		return
	}
	w.wlMapWindow()
}

func (w *Window) wlHideWindow() {
	if w == nil {
		return
	}
	w.platform.wl.visible = false
	if !w.platform.wl.mapped.Load() && w.platform.wl.xdgSurface == 0 {
		return
	}

	wlOnWindowHidden(w)

	w.platform.wl.swapMu.Lock()
	w.platform.wl.mapped.Store(false)
	w.platform.wl.configured.Store(false)
	w.platform.wl.suspended.Store(false)
	w.wlCancelFrameCallback()
	w.wlDestroyExportedHandles()
	wlDestroyWindowCSD(w)

	if w.platform.wl.xdgDecoration != 0 {
		zxdgToplevelDecorationDestroyReq(w.platform.wl.xdgDecoration)
		w.platform.wl.xdgDecoration = 0
	}
	if w.platform.wl.xdgToplevel != 0 {
		xdgToplevelDestroyReq(w.platform.wl.xdgToplevel)
		w.platform.wl.xdgToplevel = 0
	}
	if w.platform.wl.xdgSurface != 0 {
		xdgSurfaceDestroyReq(w.platform.wl.xdgSurface)
		w.platform.wl.xdgSurface = 0
	}

	if w.platform.wl.surface != 0 {
		wlSurfaceAttachReq(w.platform.wl.surface, 0, 0, 0)
		wlSurfaceCommitReq(w.platform.wl.surface)
	}

	w.platform.wl.hasConfigureSerial = false
	w.platform.wl.hasPendingDecoration = false
	w.platform.wl.hasPendingBufferScale = false
	w.platform.wl.pendingBufferScale = 0
	w.platform.wl.activated = false
	w.platform.wl.resizing = false
	w.platform.wl.hasPendingToplevel = false

	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
	w.platform.wl.swapMu.Unlock()
}

func (w *Window) wlDestroyWindow() error {
	if w == nil {
		return nil
	}

	// 1. Clear input/DnD/IME references in W3 before destroying any proxies.
	wlOnWindowDestroyed(w)

	// Serialize teardown against any concurrent swapBuffersEGL on the render thread.
	w.platform.wl.swapMu.Lock()
	defer w.platform.wl.swapMu.Unlock()

	w.platform.wl.mapped.Store(false)
	w.platform.wl.configured.Store(false)
	w.platform.wl.suspended.Store(false)
	w.platform.wl.visible = false

	// 2. Destroy EGL surface & context first (destroyContextEGL also destroys wl_egl_window).
	var destroyErr error
	if w.context.destroy != nil {
		destroyErr = w.context.destroy(w)
	}
	// Guard against any leaked wl_egl_window if context.destroy was unset.
	if w.platform.wl.eglWindow != 0 {
		if wlEGLWindowDestroy != nil {
			wlEGLWindowDestroy(w.platform.wl.eglWindow)
		}
		w.platform.wl.eglWindow = 0
	}

	// 3. Cancel pending frame callback, activation token, and exported handles.
	w.wlCancelFrameCallback()
	w.wlDestroyExportedHandles()
	if w.platform.wl.activationToken != 0 {
		xdgActivationTokenDestroyReq(w.platform.wl.activationToken)
		w.platform.wl.activationToken = 0
	}

	// 4. Destroy CSD subsurfaces and SHM buffers.
	wlDestroyWindowCSD(w)

	// 5. Destroy xdg objects in strict reverse order.
	if w.platform.wl.xdgDecoration != 0 {
		zxdgToplevelDecorationDestroyReq(w.platform.wl.xdgDecoration)
		w.platform.wl.xdgDecoration = 0
	}
	if w.platform.wl.xdgToplevel != 0 {
		xdgToplevelDestroyReq(w.platform.wl.xdgToplevel)
		w.platform.wl.xdgToplevel = 0
	}
	if w.platform.wl.xdgSurface != 0 {
		xdgSurfaceDestroyReq(w.platform.wl.xdgSurface)
		w.platform.wl.xdgSurface = 0
	}

	// 6. Destroy surface extensions before wl_surface.
	if w.platform.wl.viewport != 0 {
		wpViewportDestroyReq(w.platform.wl.viewport)
		w.platform.wl.viewport = 0
	}
	if w.platform.wl.fractionalScale != 0 {
		wpFractionalScaleDestroyReq(w.platform.wl.fractionalScale)
		w.platform.wl.fractionalScale = 0
	}

	// 7. Destroy wl_surface and remove from lookup tables.
	if w.platform.wl.surface != 0 {
		delete(_glfw.platformWindow.wl.surfaces, w.platform.wl.surface)
		wlSurfaceDestroyReq(w.platform.wl.surface)
		w.platform.wl.surface = 0
	}

	w.platform.wl.outputs = nil
	w.platform.wl.hasPendingToplevel = false

	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}

	return destroyErr
}

// --- Window Properties & Operations ---

func (w *Window) wlSetWindowTitle(title string) error {
	w.platform.wl.title = title
	if w.platform.wl.xdgToplevel != 0 {
		xdgToplevelSetTitleReq(w.platform.wl.xdgToplevel, title)
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}
	return nil
}

func (w *Window) wlSetWindowIcon(images []*Image) error { return nil }

func (w *Window) wlGetWindowPos() (xpos, ypos int, err error) { return 0, 0, nil }

func (w *Window) wlSetWindowPos(xpos, ypos int) error { return nil }

func (w *Window) wlGetWindowSize() (width, height int, err error) {
	return w.platform.wl.fbWidth, w.platform.wl.fbHeight, nil
}

func (w *Window) wlSetWindowSize(width, height int) error {
	if width <= 0 || height <= 0 {
		return nil
	}
	rawScale := w.wlRawScale()
	hasVP := w.platform.wl.viewport != 0

	logicalW, logicalH := wlBufferToLogicalSize(width, height, rawScale, hasVP)
	fbW, fbH, bufScale, useVP := wlDeriveBufferSize(logicalW, logicalH, rawScale, hasVP)

	w.platform.wl.logicalWidth = logicalW
	w.platform.wl.logicalHeight = logicalH
	w.platform.wl.fbWidth = fbW
	w.platform.wl.fbHeight = fbH
	w.platform.wl.bufferScale = bufScale
	w.platform.wl.contentScale = wlEffectiveContentScale(rawScale, hasVP)

	w.wlUpdateSurfaceGeometryAndEGL(fbW, fbH, bufScale, useVP, true)

	w.wlUpdateOpaqueRegion()
	if w.platform.wl.mapped.Load() {
		wlUpdateWindowCSD(w)
		if !w.resizable {
			w.wlApplySizeLimits()
		}
		w.wlApplyWindowGeometry()
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}

	// Emit size callbacks synchronously so waitForFramebufferSizeCallback does
	// not stall for 100ms on Wayland.
	w.inputWindowSize(fbW, fbH)
	w.inputFramebufferSize(fbW, fbH)
	return nil
}

func (w *Window) wlSetWindowSizeLimits(minwidth, minheight, maxwidth, maxheight int) error {
	w.wlApplySizeLimits()
	if w.platform.wl.mapped.Load() && _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
	return nil
}

func (w *Window) wlSetWindowAspectRatio(numer, denom int) error { return nil }

func (w *Window) wlGetFramebufferSize() (width, height int, err error) {
	return w.platform.wl.fbWidth, w.platform.wl.fbHeight, nil
}

func (w *Window) wlGetWindowFrameSize() (left, top, right, bottom int, err error) {
	if w.platform.wl.csd.enabled {
		top = max(1, int(math.Round(float64(wlCSDTitlebarHeight)*w.wlEffectiveScale())))
		return 0, top, 0, 0, nil
	}
	return 0, 0, 0, 0, nil
}

func (w *Window) wlGetWindowContentScale() (xscale, yscale float32, err error) {
	s := float32(w.wlEffectiveScale())
	if s <= 0 {
		s = 1
	}
	return s, s, nil
}

func (w *Window) wlIconifyWindow() {
	if w.platform.wl.xdgToplevel != 0 {
		xdgToplevelSetMinimizedReq(w.platform.wl.xdgToplevel)
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}
}

func (w *Window) wlRestoreWindow() {
	if w.platform.wl.xdgToplevel == 0 {
		return
	}
	if w.platform.wl.fullscreen {
		xdgToplevelUnsetFullscreenReq(w.platform.wl.xdgToplevel)
	}
	if w.platform.wl.maximized {
		xdgToplevelUnsetMaximizedReq(w.platform.wl.xdgToplevel)
	}
	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
}

func (w *Window) wlMaximizeWindow() error {
	if w.platform.wl.xdgToplevel == 0 {
		w.platform.wl.maximized = true
		return nil
	}
	xdgToplevelSetMaximizedReq(w.platform.wl.xdgToplevel)
	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
	return nil
}

func (w *Window) wlRequestActivation(withSerial bool) {
	wl := &_glfw.platformWindow.wl
	if w == nil || wl.activationMgr == 0 || w.platform.wl.surface == 0 || !w.platform.wl.mapped.Load() {
		return
	}
	if w.platform.wl.activationToken != 0 {
		xdgActivationTokenDestroyReq(w.platform.wl.activationToken)
		w.platform.wl.activationToken = 0
	}

	tok := xdgActivationGetTokenReq(wl.activationMgr)
	if tok == 0 {
		return
	}
	w.platform.wl.activationToken = tok

	_ = wlAddDispatcher(tok, func(proxy uintptr, opcode uint32, args []wlArg) {
		if opcode != xdgActivationTokenEventDone {
			return
		}
		if w.platform.wl.activationToken == proxy {
			w.platform.wl.activationToken = 0
		}
		var tokenStr string
		if len(args) >= 1 {
			tokenStr = args[0].String()
		}
		xdgActivationTokenDestroyReq(proxy)
		if tokenStr != "" && w.platform.wl.surface != 0 && _glfw.platformWindow.wl.activationMgr != 0 {
			xdgActivationActivateReq(_glfw.platformWindow.wl.activationMgr, tokenStr, w.platform.wl.surface)
			if _glfw.platformWindow.wl.display != 0 {
				wlDisplayFlush(_glfw.platformWindow.wl.display)
			}
		}
	})

	if withSerial && wl.seat.proxy != 0 && wl.seat.serials.lastInputSerial != 0 {
		xdgActivationTokenSetSerialReq(tok, wl.seat.serials.lastInputSerial, wl.seat.proxy)
	}
	if w.platform.wl.appID != "" {
		xdgActivationTokenSetAppIDReq(tok, w.platform.wl.appID)
	}
	if wl.seat.keyboardFocus != nil && wl.seat.keyboardFocus.platform.wl.surface != 0 {
		xdgActivationTokenSetSurfaceReq(tok, wl.seat.keyboardFocus.platform.wl.surface)
	}
	xdgActivationTokenCommitReq(tok)
	if wl.display != 0 {
		wlDisplayFlush(wl.display)
	}
}

func (w *Window) wlRequestWindowAttention() {
	w.wlRequestActivation(false)
}

func (w *Window) wlFocusWindow() error {
	w.wlRequestActivation(true)
	return nil
}

// wlActivateWithToken activates w's surface with an externally supplied
// xdg_activation_v1 token (for example, from an XDG Desktop Portal notification
// or single-instance handoff). Must be called on the main thread.
func (w *Window) wlActivateWithToken(token string) bool {
	if activePlatform != PlatformWayland || w == nil || !wlValidProtocolString(token) {
		return false
	}
	wl := &_glfw.platformWindow.wl
	if wl.display == 0 || wl.activationMgr == 0 || w.platform.wl.surface == 0 || !w.platform.wl.mapped.Load() {
		return false
	}
	xdgActivationActivateReq(wl.activationMgr, token, w.platform.wl.surface)
	if err := wlFlushDisplay(); err != nil && !errors.Is(err, unix.EAGAIN) {
		return false
	}
	return true
}

// wlExportWaylandHandle exports w's toplevel via zxdg_exporter_v2 so external
// processes (such as XDG Desktop Portal dialogs) can attach modal windows to w.
// Must be called on the main thread.
func (w *Window) wlExportWaylandHandle() (string, func()) {
	if activePlatform != PlatformWayland || w == nil {
		return "", func() {}
	}
	wl := &_glfw.platformWindow.wl
	if wl.display == 0 || wl.xdgExporterV2 == 0 || w.platform.wl.surface == 0 ||
		w.platform.wl.xdgToplevel == 0 || !w.platform.wl.mapped.Load() {
		return "", func() {}
	}

	exported := zxdgExporterV2ExportToplevelReq(wl.xdgExporterV2, w.platform.wl.surface)
	if exported == 0 {
		return "", func() {}
	}

	var handle string
	if err := wlAddDispatcher(exported, func(proxy uintptr, opcode uint32, args []wlArg) {
		if opcode == zxdgExportedV2EventHandle && len(args) >= 1 {
			handle = args[0].String()
		}
	}); err != nil {
		zxdgExportedV2DestroyReq(exported)
		return "", func() {}
	}

	rec := &wlExportedHandle{proxy: exported}
	if w.platform.wl.exportedHandles == nil {
		w.platform.wl.exportedHandles = map[*wlExportedHandle]struct{}{}
	}
	w.platform.wl.exportedHandles[rec] = struct{}{}

	if wlDisplayRoundtrip(wl.display) < 0 {
		w.wlReleaseExportedHandle(rec)
		return "", func() {}
	}
	// If the window unmapped/destroyed during roundtrip, rec was already invalidated.
	if _, alive := w.platform.wl.exportedHandles[rec]; !alive {
		return "", func() {}
	}
	if handle == "" {
		w.wlReleaseExportedHandle(rec)
		return "", func() {}
	}
	return handle, func() { w.wlReleaseExportedHandle(rec) }
}

func (w *Window) wlReleaseExportedHandle(rec *wlExportedHandle) {
	if w == nil || rec == nil {
		return
	}
	if _, ok := w.platform.wl.exportedHandles[rec]; !ok {
		return
	}
	delete(w.platform.wl.exportedHandles, rec)
	proxy := rec.proxy
	rec.proxy = 0
	if proxy != 0 && _glfw.platformWindow.wl.display != 0 {
		zxdgExportedV2DestroyReq(proxy)
		_ = wlFlushDisplay()
	}
}

func (w *Window) wlDestroyExportedHandles() {
	if w == nil || len(w.platform.wl.exportedHandles) == 0 {
		return
	}
	display := _glfw.platformWindow.wl.display
	for rec := range w.platform.wl.exportedHandles {
		delete(w.platform.wl.exportedHandles, rec)
		proxy := rec.proxy
		rec.proxy = 0
		if proxy != 0 && display != 0 {
			zxdgExportedV2DestroyReq(proxy)
		}
	}
}

func (w *Window) wlSetWindowMonitor(monitor *Monitor, xpos, ypos, width, height, refreshRate int) error {
	w.inputWindowMonitor(monitor)
	if monitor != nil {
		w.platform.wl.fullscreen = true
		if w.platform.wl.xdgToplevel != 0 {
			xdgToplevelSetFullscreenReq(w.platform.wl.xdgToplevel, monitor.platform.wl.output)
			wlUpdateWindowCSD(w)
			if _glfw.platformWindow.wl.display != 0 {
				wlDisplayFlush(_glfw.platformWindow.wl.display)
			}
		}
		return nil
	}

	w.platform.wl.fullscreen = false
	if w.platform.wl.xdgToplevel != 0 {
		xdgToplevelUnsetFullscreenReq(w.platform.wl.xdgToplevel)
		wlUpdateWindowCSD(w)
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}
	if width > 0 && height > 0 {
		return w.wlSetWindowSize(width, height)
	}
	return nil
}

func (w *Window) wlWindowFocused() bool {
	return w != nil && _glfw.platformWindow.wl.seat.keyboardFocus == w
}
func (w *Window) wlWindowIconified() bool        { return false }
func (w *Window) wlWindowVisible() bool          { return w.platform.wl.visible }
func (w *Window) wlWindowMaximized() bool        { return w.platform.wl.maximized }
func (w *Window) wlWindowHovered() (bool, error) { return w.platform.wl.hovered, nil }
func (w *Window) wlFramebufferTransparent() bool { return w.platform.wl.transparent }

func (w *Window) wlSetWindowResizable(enabled bool) error {
	w.wlApplySizeLimits()
	if w.platform.wl.mapped.Load() {
		if w.platform.wl.csd.enabled {
			wlUpdateWindowCSD(w)
		}
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}
	return nil
}

func (w *Window) wlSetWindowDecorated(enabled bool) error {
	if w.platform.wl.xdgDecoration != 0 {
		if enabled {
			w.platform.wl.serverDecorated = true
			zxdgToplevelDecorationSetModeReq(w.platform.wl.xdgDecoration, zxdgToplevelDecorationModeServerSide)
		} else {
			w.platform.wl.serverDecorated = false
			zxdgToplevelDecorationSetModeReq(w.platform.wl.xdgDecoration, zxdgToplevelDecorationModeClientSide)
		}
	} else {
		w.platform.wl.serverDecorated = false
	}

	if w.platform.wl.mapped.Load() {
		wlUpdateWindowCSD(w)
		w.wlApplySizeLimits()
		if _glfw.platformWindow.wl.display != 0 {
			wlDisplayFlush(_glfw.platformWindow.wl.display)
		}
	}
	return nil
}

func (w *Window) wlSetWindowFloating(enabled bool) error { return nil }

func (w *Window) wlSetWindowMousePassthrough(enabled bool) error {
	wl := &_glfw.platformWindow.wl
	if w.platform.wl.surface == 0 || wl.compositor == 0 {
		return nil
	}
	if enabled {
		reg := wlCompositorCreateRegionReq(wl.compositor)
		if reg != 0 {
			wlSurfaceSetInputRegionReq(w.platform.wl.surface, reg)
			wlRegionDestroyReq(reg)
		}
	} else {
		wlSurfaceSetInputRegionReq(w.platform.wl.surface, 0)
	}
	if w.platform.wl.mapped.Load() {
		wlSurfaceCommitReq(w.platform.wl.surface)
		if wl.display != 0 {
			wlDisplayFlush(wl.display)
		}
	}
	return nil
}

func (w *Window) wlGetWindowOpacity() (float32, error) { return 1, nil }

func (w *Window) wlSetWindowOpacity(opacity float32) error { return nil }

// wlOnOutputRemoved is called by W1 when a wl_output global is removed so
// windows drop stale monitor references and refresh content scale if needed.
func wlOnOutputRemoved(m *Monitor) {
	if m == nil {
		return
	}
	for _, w := range _glfw.windows {
		if w == nil {
			continue
		}
		removed := false
		for i, out := range w.platform.wl.outputs {
			if out == m {
				w.platform.wl.outputs = append(w.platform.wl.outputs[:i], w.platform.wl.outputs[i+1:]...)
				removed = true
				break
			}
		}
		if removed && w.platform.wl.fractionalScale120 == 0 &&
			(w.platform.wl.surface == 0 || wlProxyGetVersion(w.platform.wl.surface) < 6) {
			w.wlUpdateScale(w.wlFallbackOutputScale())
		}
	}
}

// wlStartDrag initiates an interactive xdg_toplevel.move when called during a
// valid implicit grab (wired from titlebar_other.go).
func (w *Window) wlStartDrag() {
	if w == nil || w.platform.wl.xdgToplevel == 0 {
		return
	}
	seat, serial, ok := wlLastImplicitGrabSerial(w)
	if !ok {
		return
	}
	xdgToplevelMoveReq(w.platform.wl.xdgToplevel, seat, serial)
	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
}

// wlTitlebarDoubleClick toggles maximize state on double-click (wired from
// titlebar_other.go).
func (w *Window) wlTitlebarDoubleClick() {
	if w == nil || w.platform.wl.xdgToplevel == 0 || !w.resizable {
		return
	}
	if w.platform.wl.maximized {
		xdgToplevelUnsetMaximizedReq(w.platform.wl.xdgToplevel)
	} else {
		xdgToplevelSetMaximizedReq(w.platform.wl.xdgToplevel)
	}
	if _glfw.platformWindow.wl.display != 0 {
		wlDisplayFlush(_glfw.platformWindow.wl.display)
	}
}
