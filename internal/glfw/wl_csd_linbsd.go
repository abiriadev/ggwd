// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const (
	wlCSDButtonNone     = 0
	wlCSDButtonClose    = 1
	wlCSDButtonMaximize = 2
	wlCSDButtonMinimize = 3

	wlCSDButtonSize    = 24 // logical px
	wlCSDButtonSpacing = 4  // logical px
	wlCSDButtonMarginR = 6  // logical px
	wlCSDResizeBorder  = 5  // logical px
	wlCSDCornerSize    = 12 // logical px

	wlCSDDoubleClickMS = 400
	wlEvdevBtnLeft     = 0x110 // BTN_LEFT

	// wlWMCapKnownBit is set in wlWindowState.wmCapabilities once the compositor
	// delivers xdg_toplevel.wm_capabilities (v5+). When unset (0), all standard
	// window-management capabilities are assumed available.
	wlWMCapKnownBit uint32 = 1 << 31
)

type wlCSDHitKind int

const (
	wlCSDHitNone wlCSDHitKind = iota
	wlCSDHitTitlebar
	wlCSDHitClose
	wlCSDHitMaximize
	wlCSDHitMinimize
	wlCSDHitResize
)

type wlCSDHitResult struct {
	kind       wlCSDHitKind
	button     int
	resizeEdge uint32
}

type wlCSDRect struct {
	x0, y0, x1, y1 int
}

func (r wlCSDRect) contains(x, y float64) bool {
	return x >= float64(r.x0) && x < float64(r.x1) && y >= float64(r.y0) && y < float64(r.y1)
}

type wlCSDButtonLayout struct {
	hasClose    bool
	closeRect   wlCSDRect
	hasMaximize bool
	maxRect     wlCSDRect
	hasMinimize bool
	minRect     wlCSDRect
}

// wlHasWMCapability reports whether the compositor allows capID.
// Before xdg_toplevel.wm_capabilities (v5) is received, wmCaps is 0 and all
// standard capabilities default to true.
func wlHasWMCapability(wmCaps uint32, capID uint32) bool {
	if wmCaps&wlWMCapKnownBit == 0 {
		return true
	}
	return wmCaps&(1<<capID) != 0
}

// wlCalcWindowGeometry computes the xdg_surface.set_window_geometry rectangle
// in Wayland logical units. The primary wl_surface remains at origin (0, 0)
// and the CSD titlebar subsurface sits at (0, -wlCSDTitlebarHeight).
func wlCalcWindowGeometry(logicalW, logicalH int, csdEnabled bool) (x, y, width, height int) {
	if logicalW < 1 {
		logicalW = 1
	}
	if logicalH < 1 {
		logicalH = 1
	}
	if csdEnabled {
		return 0, -wlCSDTitlebarHeight, logicalW, logicalH + wlCSDTitlebarHeight
	}
	return 0, 0, logicalW, logicalH
}

// wlCalcCSDButtonLayout computes the right-aligned titlebar button rectangles
// in titlebar-local logical coordinates.
func wlCalcCSDButtonLayout(width int, resizable bool, wmCaps uint32) wlCSDButtonLayout {
	var layout wlCSDButtonLayout
	y0 := (wlCSDTitlebarHeight - wlCSDButtonSize) / 2
	y1 := y0 + wlCSDButtonSize
	right := width - wlCSDButtonMarginR

	// Close button (always present if width permits).
	if right-wlCSDButtonSize >= 0 {
		layout.hasClose = true
		layout.closeRect = wlCSDRect{x0: right - wlCSDButtonSize, y0: y0, x1: right, y1: y1}
		right = layout.closeRect.x0 - wlCSDButtonSpacing
	}

	// Maximize button (shown when resizable and supported by wm_capabilities).
	if resizable && wlHasWMCapability(wmCaps, xdgToplevelWMCapMaximize) && right-wlCSDButtonSize >= 0 {
		layout.hasMaximize = true
		layout.maxRect = wlCSDRect{x0: right - wlCSDButtonSize, y0: y0, x1: right, y1: y1}
		right = layout.maxRect.x0 - wlCSDButtonSpacing
	}

	// Minimize button (shown when supported by wm_capabilities).
	if wlHasWMCapability(wmCaps, xdgToplevelWMCapMinimize) && right-wlCSDButtonSize >= 0 {
		layout.hasMinimize = true
		layout.minRect = wlCSDRect{x0: right - wlCSDButtonSize, y0: y0, x1: right, y1: y1}
	}

	return layout
}

// wlCSDHitTest classifies a pointer position (x, y) in surface-local logical
// coordinates for the given CSD surface kind.
func wlCSDHitTest(kind wlSurfaceKind, width, height int, x, y float64, resizable, maximized bool, wmCaps uint32) wlCSDHitResult {
	canResize := resizable && !maximized

	switch kind {
	case wlSurfaceCSDBorderLeft:
		if !canResize {
			return wlCSDHitResult{kind: wlCSDHitNone}
		}
		edge := xdgToplevelResizeEdgeLeft
		if y < wlCSDCornerSize {
			edge = xdgToplevelResizeEdgeTopLeft
		} else if y >= float64(height-wlCSDCornerSize) {
			edge = xdgToplevelResizeEdgeBottomLeft
		}
		return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: edge}

	case wlSurfaceCSDBorderRight:
		if !canResize {
			return wlCSDHitResult{kind: wlCSDHitNone}
		}
		edge := xdgToplevelResizeEdgeRight
		if y < wlCSDCornerSize {
			edge = xdgToplevelResizeEdgeTopRight
		} else if y >= float64(height-wlCSDCornerSize) {
			edge = xdgToplevelResizeEdgeBottomRight
		}
		return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: edge}

	case wlSurfaceCSDBorderBottom:
		if !canResize {
			return wlCSDHitResult{kind: wlCSDHitNone}
		}
		edge := xdgToplevelResizeEdgeBottom
		if x < wlCSDCornerSize {
			edge = xdgToplevelResizeEdgeBottomLeft
		} else if x >= float64(width-wlCSDCornerSize) {
			edge = xdgToplevelResizeEdgeBottomRight
		}
		return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: edge}

	case wlSurfaceCSDBorderTop:
		if !canResize {
			return wlCSDHitResult{kind: wlCSDHitNone}
		}
		edge := xdgToplevelResizeEdgeTop
		if x < wlCSDCornerSize {
			edge = xdgToplevelResizeEdgeTopLeft
		} else if x >= float64(width-wlCSDCornerSize) {
			edge = xdgToplevelResizeEdgeTopRight
		}
		return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: edge}

	case wlSurfaceCSDClose:
		return wlCSDHitResult{kind: wlCSDHitClose, button: wlCSDButtonClose}
	case wlSurfaceCSDMaximize:
		return wlCSDHitResult{kind: wlCSDHitMaximize, button: wlCSDButtonMaximize}
	case wlSurfaceCSDMinimize:
		return wlCSDHitResult{kind: wlCSDHitMinimize, button: wlCSDButtonMinimize}

	case wlSurfaceCSDTitlebar:
		if canResize {
			if y < wlCSDResizeBorder {
				edge := xdgToplevelResizeEdgeTop
				if x < wlCSDCornerSize {
					edge = xdgToplevelResizeEdgeTopLeft
				} else if x >= float64(width-wlCSDCornerSize) {
					edge = xdgToplevelResizeEdgeTopRight
				}
				return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: edge}
			}
			if x < wlCSDResizeBorder {
				return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: xdgToplevelResizeEdgeLeft}
			}
			if x >= float64(width-wlCSDResizeBorder) {
				return wlCSDHitResult{kind: wlCSDHitResize, resizeEdge: xdgToplevelResizeEdgeRight}
			}
		}

		layout := wlCalcCSDButtonLayout(width, resizable, wmCaps)
		if layout.hasClose && layout.closeRect.contains(x, y) {
			return wlCSDHitResult{kind: wlCSDHitClose, button: wlCSDButtonClose}
		}
		if layout.hasMaximize && layout.maxRect.contains(x, y) {
			return wlCSDHitResult{kind: wlCSDHitMaximize, button: wlCSDButtonMaximize}
		}
		if layout.hasMinimize && layout.minRect.contains(x, y) {
			return wlCSDHitResult{kind: wlCSDHitMinimize, button: wlCSDButtonMinimize}
		}
		return wlCSDHitResult{kind: wlCSDHitTitlebar}
	}

	return wlCSDHitResult{kind: wlCSDHitNone}
}

// wlCSDExtraState stores per-window CSD auxiliary state outside the frozen
// wlWindowState struct (border subsurfaces, active SHM buffers, pointer coords).
type wlCSDSHMBuffer struct {
	owner   *wlCSDExtraState
	pool    uintptr
	buffer  uintptr
	data    []byte
	width   int // buffer pixels
	height  int // buffer pixels
	busy    bool
	retired bool
}

type wlCSDBorderPart struct {
	kind       wlSurfaceKind
	surface    uintptr
	subsurface uintptr
	viewport   uintptr
	shm        *wlCSDSHMBuffer
	width      int
	height     int
}

type wlCSDExtraState struct {
	titlebarBuf *wlCSDSHMBuffer
	borders     [3]wlCSDBorderPart // 0=left, 1=right, 2=bottom
	retired     []*wlCSDSHMBuffer
	pointerKind wlSurfaceKind
	pointerX    float64
	pointerY    float64
	lastShape   uint32
}

var (
	wlCSDExtras = map[*Window]*wlCSDExtraState{}

	wlMemfdOnce sync.Once
	wlMemfdFn   func(name string, flags uint32) int32
)

func wlGetCSDExtra(w *Window) *wlCSDExtraState {
	ex := wlCSDExtras[w]
	if ex == nil {
		ex = &wlCSDExtraState{}
		wlCSDExtras[w] = ex
	}
	return ex
}

func wlCreateSHMFD(size int) (int, error) {
	if size < 1 {
		size = 1
	}

	// Prefer Linux memfd_create(MFD_CLOEXEC = 1) when available.
	if runtime.GOOS == "linux" {
		wlMemfdOnce.Do(func() {
			if ptr, err := purego.Dlsym(purego.RTLD_DEFAULT, "memfd_create"); err == nil && ptr != 0 {
				purego.RegisterFunc(&wlMemfdFn, ptr)
			}
		})
		if wlMemfdFn != nil {
			const mfdCloexec = 1
			fd := int(wlMemfdFn("ggwd-wl-shm", mfdCloexec))
			if fd >= 0 {
				if err := unix.Ftruncate(fd, int64(size)); err != nil {
					_ = unix.Close(fd)
					return -1, err
				}
				return fd, nil
			}
		}
	}

	// Fallback: unlinked temporary file in XDG_RUNTIME_DIR (or TempDir).
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "ggwd-wl-shm-*")
	if err != nil {
		return -1, err
	}
	name := f.Name()
	_ = os.Remove(name)

	fd, err := unix.Dup(int(f.Fd()))
	_ = f.Close()
	if err != nil {
		return -1, err
	}
	unix.CloseOnExec(fd)
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

func wlAllocCSDSHMBuffer(bufW, bufH int, format uint32) (*wlCSDSHMBuffer, error) {
	shm := _glfw.platformWindow.wl.shm
	if shm == 0 || bufW <= 0 || bufH <= 0 {
		return nil, PlatformError
	}
	stride := bufW * 4
	size := stride * bufH

	fd, err := wlCreateSHMFD(size)
	if err != nil {
		return nil, err
	}

	data, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}

	pool := wlShmCreatePoolReq(shm, int32(fd), int32(size))
	_ = unix.Close(fd)
	if pool == 0 {
		_ = unix.Munmap(data)
		return nil, PlatformError
	}

	buffer := wlShmPoolCreateBufferReq(pool, 0, int32(bufW), int32(bufH), int32(stride), format)
	if buffer == 0 {
		wlShmPoolDestroyReq(pool)
		_ = unix.Munmap(data)
		return nil, PlatformError
	}

	b := &wlCSDSHMBuffer{
		pool:   pool,
		buffer: buffer,
		data:   data,
		width:  bufW,
		height: bufH,
	}

	_ = wlAddDispatcher(buffer, func(proxy uintptr, opcode uint32, args []wlArg) {
		if opcode == wlBufferEventRelease {
			b.busy = false
			if b.retired {
				if b.owner != nil {
					b.owner.removeRetired(b)
				}
				b.destroyNow()
			}
		}
	})

	return b, nil
}

func (b *wlCSDSHMBuffer) destroyNow() {
	if b == nil {
		return
	}
	if b.buffer != 0 {
		wlBufferDestroyReq(b.buffer)
		b.buffer = 0
	}
	if b.pool != 0 {
		wlShmPoolDestroyReq(b.pool)
		b.pool = 0
	}
	if len(b.data) > 0 {
		_ = unix.Munmap(b.data)
		b.data = nil
	}
}

func (ex *wlCSDExtraState) retireBuffer(b *wlCSDSHMBuffer) {
	if b == nil {
		return
	}
	b.retired = true
	if !b.busy {
		b.destroyNow()
		return
	}
	if ex != nil {
		b.owner = ex
		ex.retired = append(ex.retired, b)
	}
}

func (ex *wlCSDExtraState) removeRetired(b *wlCSDSHMBuffer) {
	if ex == nil || b == nil {
		return
	}
	for i, r := range ex.retired {
		if r == b {
			last := len(ex.retired) - 1
			ex.retired[i] = ex.retired[last]
			ex.retired[last] = nil
			ex.retired = ex.retired[:last]
			break
		}
	}
	b.owner = nil
}

// wlShouldUseCSD reports whether w should display procedural client-side
// decorations in its current state.
func wlShouldUseCSD(w *Window) bool {
	if w == nil || !w.decorated || w.platform.wl.fullscreen || w.monitor != nil {
		return false
	}
	if w.platform.wl.serverDecorated {
		return false
	}
	if !w.platform.wl.mapped.Load() || w.platform.wl.surface == 0 {
		return false
	}
	return _glfw.platformWindow.wl.subcompositor != 0 && _glfw.platformWindow.wl.shm != 0
}

func wlCreateWindowCSD(w *Window) {
	if w == nil || w.platform.wl.csd.enabled {
		return
	}
	if !wlShouldUseCSD(w) {
		return
	}
	wl := &_glfw.platformWindow.wl
	if wl.compositor == 0 || wl.subcompositor == 0 || wl.shm == 0 {
		return
	}

	surf := wlCompositorCreateSurfaceReq(wl.compositor)
	if surf == 0 {
		return
	}
	sub := wlSubcompositorGetSubsurfaceReq(wl.subcompositor, surf, w.platform.wl.surface)
	if sub == 0 {
		wlSurfaceDestroyReq(surf)
		return
	}

	wlSubsurfaceSetDesyncReq(sub)
	wlSubsurfaceSetPositionReq(sub, 0, -int32(wlCSDTitlebarHeight))

	var vp uintptr
	if wl.viewporter != 0 {
		vp = wpViewporterGetViewportReq(wl.viewporter, surf)
	}

	if wl.surfaces == nil {
		wl.surfaces = map[uintptr]wlSurfaceTarget{}
	}
	wl.surfaces[surf] = wlSurfaceTarget{window: w, kind: wlSurfaceCSDTitlebar}

	w.platform.wl.csd.enabled = true
	w.platform.wl.csd.surface = surf
	w.platform.wl.csd.subsurface = sub
	w.platform.wl.csd.viewport = vp
	w.platform.wl.csd.height = wlCSDTitlebarHeight
	w.platform.wl.csd.dirty = true

	wlCreateCSDBorders(w)
	wlRenderCSDTitlebar(w)
}

func wlCreateCSDBorders(w *Window) {
	wl := &_glfw.platformWindow.wl
	ex := wlGetCSDExtra(w)

	kinds := [3]wlSurfaceKind{
		wlSurfaceCSDBorderLeft,
		wlSurfaceCSDBorderRight,
		wlSurfaceCSDBorderBottom,
	}
	for i, kind := range kinds {
		part := &ex.borders[i]
		if part.surface != 0 {
			continue
		}
		surf := wlCompositorCreateSurfaceReq(wl.compositor)
		if surf == 0 {
			continue
		}
		sub := wlSubcompositorGetSubsurfaceReq(wl.subcompositor, surf, w.platform.wl.surface)
		if sub == 0 {
			wlSurfaceDestroyReq(surf)
			continue
		}
		wlSubsurfaceSetDesyncReq(sub)

		var vp uintptr
		if wl.viewporter != 0 {
			vp = wpViewporterGetViewportReq(wl.viewporter, surf)
		}

		// A single 1x1 fully transparent ARGB8888 pixel scaled via wp_viewport
		// (when available) or sized directly provides invisible resize hit areas.
		shm, err := wlAllocCSDSHMBuffer(1, 1, wlShmFormatARGB8888)
		if err != nil {
			if vp != 0 {
				wpViewportDestroyReq(vp)
			}
			wlSubsurfaceDestroyReq(sub)
			wlSurfaceDestroyReq(surf)
			continue
		}
		// Keep pixel completely transparent (0, 0, 0, 0).
		part.kind = kind
		part.surface = surf
		part.subsurface = sub
		part.viewport = vp
		part.shm = shm
		wl.surfaces[surf] = wlSurfaceTarget{window: w, kind: kind}
	}

	wlUpdateCSDBorders(w)
}

func wlUpdateCSDBorders(w *Window) {
	ex := wlCSDExtras[w]
	if ex == nil {
		return
	}
	logicalW := max(1, w.platform.wl.logicalWidth)
	logicalH := max(1, w.platform.wl.logicalHeight)
	showBorders := w.resizable && !w.platform.wl.maximized && !w.platform.wl.fullscreen

	type borderGeom struct {
		x, y, w, h int
	}
	geoms := [3]borderGeom{
		// Left
		{x: -wlCSDResizeBorder, y: -wlCSDTitlebarHeight, w: wlCSDResizeBorder, h: logicalH + wlCSDTitlebarHeight},
		// Right
		{x: logicalW, y: -wlCSDTitlebarHeight, w: wlCSDResizeBorder, h: logicalH + wlCSDTitlebarHeight},
		// Bottom
		{x: -wlCSDResizeBorder, y: logicalH, w: logicalW + 2*wlCSDResizeBorder, h: wlCSDResizeBorder},
	}

	for i := range ex.borders {
		part := &ex.borders[i]
		if part.surface == 0 || part.subsurface == 0 {
			continue
		}
		if !showBorders {
			wlSurfaceAttachReq(part.surface, 0, 0, 0)
			wlSurfaceCommitReq(part.surface)
			part.width = 0
			part.height = 0
			continue
		}

		g := geoms[i]
		wlSubsurfaceSetPositionReq(part.subsurface, int32(g.x), int32(g.y))
		part.width = g.w
		part.height = g.h

		if part.viewport != 0 && part.shm != nil {
			wpViewportSetDestinationReq(part.viewport, int32(g.w), int32(g.h))
			wlSurfaceAttachReq(part.surface, part.shm.buffer, 0, 0)
			wlSurfaceDamageBufferReq(part.surface, 0, 0, 1, 1)
			part.shm.busy = true
			wlSurfaceCommitReq(part.surface)
		} else {
			// Without wp_viewporter, size the transparent SHM buffer directly.
			if part.shm == nil || part.shm.width != g.w || part.shm.height != g.h {
				if part.shm != nil {
					ex.retireBuffer(part.shm)
				}
				shm, err := wlAllocCSDSHMBuffer(g.w, g.h, wlShmFormatARGB8888)
				if err != nil {
					part.shm = nil
					continue
				}
				part.shm = shm
			}
			wlSurfaceAttachReq(part.surface, part.shm.buffer, 0, 0)
			wlSurfaceDamageBufferReq(part.surface, 0, 0, int32(g.w), int32(g.h))
			part.shm.busy = true
			wlSurfaceCommitReq(part.surface)
		}
	}
}

func wlDestroyWindowCSD(w *Window) {
	if w == nil {
		return
	}
	wl := &_glfw.platformWindow.wl

	if ex := wlCSDExtras[w]; ex != nil {
		for i := range ex.borders {
			part := &ex.borders[i]
			if part.viewport != 0 {
				wpViewportDestroyReq(part.viewport)
				part.viewport = 0
			}
			if part.subsurface != 0 {
				wlSubsurfaceDestroyReq(part.subsurface)
				part.subsurface = 0
			}
			if part.surface != 0 {
				delete(wl.surfaces, part.surface)
				wlSurfaceDestroyReq(part.surface)
				part.surface = 0
			}
			if part.shm != nil {
				part.shm.destroyNow()
				part.shm = nil
			}
		}
		if ex.titlebarBuf != nil {
			ex.titlebarBuf.destroyNow()
			ex.titlebarBuf = nil
		}
		for _, rb := range ex.retired {
			rb.owner = nil
			rb.destroyNow()
		}
		ex.retired = nil
		delete(wlCSDExtras, w)
	}

	csd := &w.platform.wl.csd
	if csd.viewport != 0 {
		wpViewportDestroyReq(csd.viewport)
		csd.viewport = 0
	}
	if csd.subsurface != 0 {
		wlSubsurfaceDestroyReq(csd.subsurface)
		csd.subsurface = 0
	}
	if csd.surface != 0 {
		delete(wl.surfaces, csd.surface)
		wlSurfaceDestroyReq(csd.surface)
		csd.surface = 0
	}
	if csd.buffer != 0 {
		wlBufferDestroyReq(csd.buffer)
		csd.buffer = 0
	}
	if csd.shmPool != 0 {
		wlShmPoolDestroyReq(csd.shmPool)
		csd.shmPool = 0
	}
	if len(csd.shmData) > 0 {
		_ = unix.Munmap(csd.shmData)
		csd.shmData = nil
	}
	csd.enabled = false
	csd.width = 0
	csd.height = 0
	csd.scale = 0
	csd.dirty = false
	csd.hoveredButton = wlCSDButtonNone
	csd.pressedButton = wlCSDButtonNone
}

func wlUpdateWindowCSD(w *Window) {
	if w == nil {
		return
	}
	want := wlShouldUseCSD(w)
	if !want {
		if w.platform.wl.csd.enabled {
			wlDestroyWindowCSD(w)
		}
		w.wlApplyWindowGeometry()
		return
	}

	if !w.platform.wl.csd.enabled {
		wlCreateWindowCSD(w)
	} else {
		wlSubsurfaceSetPositionReq(w.platform.wl.csd.subsurface, 0, -int32(wlCSDTitlebarHeight))
		wlUpdateCSDBorders(w)
		w.platform.wl.csd.dirty = true
		wlRenderCSDTitlebar(w)
	}
	w.wlApplyWindowGeometry()
}

func wlRenderCSDTitlebar(w *Window) {
	if w == nil || !w.platform.wl.csd.enabled || w.platform.wl.csd.surface == 0 {
		return
	}

	csd := &w.platform.wl.csd
	ex := wlGetCSDExtra(w)

	logicalW := max(1, w.platform.wl.logicalWidth)
	logicalH := wlCSDTitlebarHeight
	scale := int(math.Round(w.wlEffectiveScale()))
	if scale < 1 {
		scale = 1
	}

	bufW := logicalW * scale
	bufH := logicalH * scale

	buf := ex.titlebarBuf
	if buf == nil || buf.busy || buf.width != bufW || buf.height != bufH {
		if buf != nil {
			ex.retireBuffer(buf)
		}
		var err error
		buf, err = wlAllocCSDSHMBuffer(bufW, bufH, wlShmFormatARGB8888)
		if err != nil {
			ex.titlebarBuf = nil
			return
		}
		ex.titlebarBuf = buf
	}

	wlDrawCSDTitlebarPixels(
		buf.data, bufW, bufH, scale,
		logicalW, w.platform.wl.activated, w.platform.wl.maximized,
		w.resizable, w.platform.wl.wmCapabilities,
		csd.hoveredButton, csd.pressedButton,
	)

	if csd.viewport != 0 {
		wlSurfaceSetBufferScaleReq(csd.surface, 1)
		wpViewportSetDestinationReq(csd.viewport, int32(logicalW), int32(logicalH))
	} else {
		wlSurfaceSetBufferScaleReq(csd.surface, int32(scale))
	}

	wlSurfaceAttachReq(csd.surface, buf.buffer, 0, 0)
	wlSurfaceDamageBufferReq(csd.surface, 0, 0, int32(bufW), int32(bufH))
	buf.busy = true
	wlSurfaceCommitReq(csd.surface)

	csd.width = logicalW
	csd.height = logicalH
	csd.scale = scale
	csd.dirty = false
}

// wlDrawCSDTitlebarPixels renders the procedural titlebar (background, border,
// and close/maximize/minimize glyphs) into an ARGB8888 buffer (little-endian
// B, G, R, A byte order).
func wlDrawCSDTitlebarPixels(
	data []byte, bufW, bufH, scale, logicalW int,
	activated, maximized, resizable bool,
	wmCaps uint32,
	hoveredButton, pressedButton int,
) {
	if len(data) < bufW*bufH*4 || bufW <= 0 || bufH <= 0 || scale <= 0 {
		return
	}

	// Little-endian ARGB8888 pixel helper (packed as uint32 0xAARRGGBB).
	pixels := unsafe.Slice((*uint32)(unsafe.Pointer(&data[0])), bufW*bufH)

	var bgColor, sepColor, fgColor uint32
	if activated {
		bgColor = 0xFF2B2D30
		sepColor = 0xFF1E1F22
		fgColor = 0xFFE6E8EB
	} else {
		bgColor = 0xFF3C3F41
		sepColor = 0xFF2B2D30
		fgColor = 0xFF9AA0A6
	}

	// Fill background.
	for i := range pixels {
		pixels[i] = bgColor
	}

	// Bottom 1 logical px separator line.
	sepStartY := max(0, bufH-scale)
	for y := sepStartY; y < bufH; y++ {
		row := pixels[y*bufW : (y+1)*bufW]
		for x := range row {
			row[x] = sepColor
		}
	}

	fillRect := func(x0, y0, x1, y1 int, col uint32) {
		px0 := max(0, x0)
		py0 := max(0, y0)
		px1 := min(bufW, x1)
		py1 := min(bufH, y1)
		for y := py0; y < py1; y++ {
			row := pixels[y*bufW:]
			for x := px0; x < px1; x++ {
				row[x] = col
			}
		}
	}

	stroke := max(1, scale)
	layout := wlCalcCSDButtonLayout(logicalW, resizable, wmCaps)

	drawButtonBG := func(r wlCSDRect, btnID int, isClose bool) uint32 {
		glyphCol := fgColor
		if pressedButton == btnID {
			if isClose {
				fillRect(r.x0*scale, r.y0*scale, r.x1*scale, r.y1*scale, 0xFFC50F1F)
				glyphCol = 0xFFFFFFFF
			} else {
				fillRect(r.x0*scale, r.y0*scale, r.x1*scale, r.y1*scale, 0xFF5D6168)
				glyphCol = 0xFFFFFFFF
			}
		} else if hoveredButton == btnID {
			if isClose {
				fillRect(r.x0*scale, r.y0*scale, r.x1*scale, r.y1*scale, 0xFFE81123)
				glyphCol = 0xFFFFFFFF
			} else {
				fillRect(r.x0*scale, r.y0*scale, r.x1*scale, r.y1*scale, 0xFF4E5157)
				glyphCol = 0xFFFFFFFF
			}
		}
		return glyphCol
	}

	// 1. Close button ('X')
	if layout.hasClose {
		r := layout.closeRect
		col := drawButtonBG(r, wlCSDButtonClose, true)
		pad := 7 * scale
		gx0 := r.x0*scale + pad
		gy0 := r.y0*scale + pad
		span := (r.x1-r.x0)*scale - 2*pad
		if span < 2 {
			span = 2
		}
		for i := 0; i < span; i++ {
			fillRect(gx0+i, gy0+i, gx0+i+stroke, gy0+i+stroke, col)
			fillRect(gx0+span-1-i, gy0+i, gx0+span-1-i+stroke, gy0+i+stroke, col)
		}
	}

	// 2. Maximize / Restore button
	if layout.hasMaximize {
		r := layout.maxRect
		col := drawButtonBG(r, wlCSDButtonMaximize, false)
		pad := 7 * scale
		gx0 := r.x0*scale + pad
		gy0 := r.y0*scale + pad
		gx1 := r.x1*scale - pad
		gy1 := r.y1*scale - pad
		if maximized {
			off := 2 * scale
			// Back box (top-right shifted)
			fillRect(gx0+off, gy0, gx1, gy0+stroke, col)
			fillRect(gx1-stroke, gy0, gx1, gy1-off, col)
			// Front box (bottom-left shifted)
			fillRect(gx0, gy0+off, gx1-off, gy0+off+stroke, col)
			fillRect(gx0, gy1-stroke, gx1-off, gy1, col)
			fillRect(gx0, gy0+off, gx0+stroke, gy1, col)
			fillRect(gx1-off-stroke, gy0+off, gx1-off, gy1, col)
		} else {
			fillRect(gx0, gy0, gx1, gy0+stroke, col)
			fillRect(gx0, gy1-stroke, gx1, gy1, col)
			fillRect(gx0, gy0, gx0+stroke, gy1, col)
			fillRect(gx1-stroke, gy0, gx1, gy1, col)
		}
	}

	// 3. Minimize button ('_')
	if layout.hasMinimize {
		r := layout.minRect
		col := drawButtonBG(r, wlCSDButtonMinimize, false)
		pad := 7 * scale
		gx0 := r.x0*scale + pad
		gx1 := r.x1*scale - pad
		gy := (r.y0+r.y1)*scale/2 + 2*scale
		fillRect(gx0, gy, gx1, gy+stroke, col)
	}
}

func wlCSDResizeEdgeCursorShape(edge uint32) uint32 {
	switch edge {
	case xdgToplevelResizeEdgeTop:
		return wpCursorShapeNResize
	case xdgToplevelResizeEdgeBottom:
		return wpCursorShapeSResize
	case xdgToplevelResizeEdgeLeft:
		return wpCursorShapeWResize
	case xdgToplevelResizeEdgeRight:
		return wpCursorShapeEResize
	case xdgToplevelResizeEdgeTopLeft:
		return wpCursorShapeNWResize
	case xdgToplevelResizeEdgeTopRight:
		return wpCursorShapeNEResize
	case xdgToplevelResizeEdgeBottomLeft:
		return wpCursorShapeSWResize
	case xdgToplevelResizeEdgeBottomRight:
		return wpCursorShapeSEResize
	default:
		return wpCursorShapeDefault
	}
}

func wlCursorShapeToStandardCursor(shape uint32) StandardCursor {
	switch shape {
	case wpCursorShapeNResize, wpCursorShapeSResize, wpCursorShapeNSResize:
		return VResizeCursor
	case wpCursorShapeWResize, wpCursorShapeEResize, wpCursorShapeEWResize:
		return HResizeCursor
	case wpCursorShapeNWResize, wpCursorShapeSEResize, wpCursorShapeNWSEResize:
		return ResizeNWSECursor
	case wpCursorShapeNEResize, wpCursorShapeSWResize, wpCursorShapeNESWResize:
		return ResizeNESWCursor
	default:
		return ArrowCursor
	}
}

func wlCSDSetCursorShape(w *Window, serial uint32, shape uint32) {
	ex := wlGetCSDExtra(w)
	if ex.lastShape == shape && serial == 0 {
		return
	}
	ex.lastShape = shape
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat
	if seat.cursorShapeDev == 0 && wl.cursorShapeMgr != 0 && seat.pointer != 0 {
		seat.cursorShapeDev = wpCursorShapeMgrGetPointerReq(wl.cursorShapeMgr, seat.pointer)
	}
	if seat.cursorShapeDev != 0 {
		if serial == 0 {
			serial = seat.pointerEnterSer
		}
		if serial != 0 {
			wpCursorShapeDevSetShapeReq(seat.cursorShapeDev, serial, shape)
		}
		return
	}
	wlApplyThemeCursor(w, wlCursorShapeToStandardCursor(shape))
}

func wlCSDPartSize(w *Window, kind wlSurfaceKind) (int, int) {
	if kind == wlSurfaceCSDTitlebar {
		return max(1, w.platform.wl.logicalWidth), wlCSDTitlebarHeight
	}
	if ex := wlCSDExtras[w]; ex != nil {
		for i := range ex.borders {
			if ex.borders[i].kind == kind {
				return max(1, ex.borders[i].width), max(1, ex.borders[i].height)
			}
		}
	}
	return max(1, w.platform.wl.logicalWidth), max(1, w.platform.wl.logicalHeight)
}

// CSD pointer event hooks called by W3 (wl_input_linbsd.go).

func wlCSDHandlePointerEnter(w *Window, kind wlSurfaceKind, serial uint32, x, y float64) {
	if w == nil || !w.platform.wl.csd.enabled {
		return
	}
	ex := wlGetCSDExtra(w)
	ex.pointerKind = kind
	ex.pointerX = x
	ex.pointerY = y

	pw, ph := wlCSDPartSize(w, kind)
	hit := wlCSDHitTest(kind, pw, ph, x, y, w.resizable, w.platform.wl.maximized, w.platform.wl.wmCapabilities)

	shape := uint32(wpCursorShapeDefault)
	if hit.kind == wlCSDHitResize {
		shape = wlCSDResizeEdgeCursorShape(hit.resizeEdge)
	}
	wlCSDSetCursorShape(w, serial, shape)

	if w.platform.wl.csd.hoveredButton != hit.button {
		w.platform.wl.csd.hoveredButton = hit.button
		wlRenderCSDTitlebar(w)
	}
}

func wlCSDHandlePointerLeave(w *Window, kind wlSurfaceKind, serial uint32) {
	if w == nil || !w.platform.wl.csd.enabled {
		return
	}
	if ex := wlCSDExtras[w]; ex != nil {
		ex.lastShape = 0
	}
	changed := w.platform.wl.csd.hoveredButton != wlCSDButtonNone || w.platform.wl.csd.pressedButton != wlCSDButtonNone
	w.platform.wl.csd.hoveredButton = wlCSDButtonNone
	w.platform.wl.csd.pressedButton = wlCSDButtonNone
	if changed {
		wlRenderCSDTitlebar(w)
	}
}

func wlCSDHandlePointerMotion(w *Window, kind wlSurfaceKind, time uint32, x, y float64) {
	if w == nil || !w.platform.wl.csd.enabled {
		return
	}
	ex := wlGetCSDExtra(w)
	ex.pointerKind = kind
	ex.pointerX = x
	ex.pointerY = y

	pw, ph := wlCSDPartSize(w, kind)
	hit := wlCSDHitTest(kind, pw, ph, x, y, w.resizable, w.platform.wl.maximized, w.platform.wl.wmCapabilities)

	shape := uint32(wpCursorShapeDefault)
	if hit.kind == wlCSDHitResize {
		shape = wlCSDResizeEdgeCursorShape(hit.resizeEdge)
	}
	wlCSDSetCursorShape(w, 0, shape)

	if w.platform.wl.csd.hoveredButton != hit.button {
		w.platform.wl.csd.hoveredButton = hit.button
		wlRenderCSDTitlebar(w)
	}
}

func wlCSDHandlePointerButton(w *Window, kind wlSurfaceKind, serial, time, button, state uint32) {
	if w == nil || !w.platform.wl.csd.enabled {
		return
	}
	if button != wlEvdevBtnLeft {
		return
	}
	ex := wlGetCSDExtra(w)
	pw, ph := wlCSDPartSize(w, kind)
	hit := wlCSDHitTest(kind, pw, ph, ex.pointerX, ex.pointerY, w.resizable, w.platform.wl.maximized, w.platform.wl.wmCapabilities)

	seat := _glfw.platformWindow.wl.seat.proxy
	toplevel := w.platform.wl.xdgToplevel

	if state == wlPointerButtonStatePressed {
		switch hit.kind {
		case wlCSDHitResize:
			if toplevel != 0 && seat != 0 && hit.resizeEdge != xdgToplevelResizeEdgeNone {
				xdgToplevelResizeReq(toplevel, seat, serial, hit.resizeEdge)
				wlDisplayFlush(_glfw.platformWindow.wl.display)
			}
		case wlCSDHitClose, wlCSDHitMaximize, wlCSDHitMinimize:
			if w.platform.wl.csd.pressedButton != hit.button {
				w.platform.wl.csd.pressedButton = hit.button
				wlRenderCSDTitlebar(w)
			}
		case wlCSDHitTitlebar:
			csd := &w.platform.wl.csd
			dx := math.Abs(ex.pointerX - csd.lastClickX)
			dy := math.Abs(ex.pointerY - csd.lastClickY)
			if csd.lastClickTime != 0 && time-csd.lastClickTime <= wlCSDDoubleClickMS && dx <= 5 && dy <= 5 {
				csd.lastClickTime = 0
				w.wlTitlebarDoubleClick()
				return
			}
			csd.lastClickTime = time
			csd.lastClickX = ex.pointerX
			csd.lastClickY = ex.pointerY
			if toplevel != 0 && seat != 0 {
				xdgToplevelMoveReq(toplevel, seat, serial)
				wlDisplayFlush(_glfw.platformWindow.wl.display)
			}
		}
		return
	}

	if state == wlPointerButtonStateReleased {
		pressed := w.platform.wl.csd.pressedButton
		if pressed == wlCSDButtonNone {
			return
		}
		w.platform.wl.csd.pressedButton = wlCSDButtonNone
		wlRenderCSDTitlebar(w)

		if hit.button != pressed {
			return
		}
		switch pressed {
		case wlCSDButtonClose:
			w.inputWindowCloseRequest()
		case wlCSDButtonMaximize:
			w.wlTitlebarDoubleClick()
		case wlCSDButtonMinimize:
			w.wlIconifyWindow()
		}
	}
}
