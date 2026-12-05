// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"testing"
	"time"
)

func TestWLOptionBFractionalScaleRoundtrip(t *testing.T) {
	cases := []struct {
		name     string
		logicalW int
		logicalH int
		scale120 uint32
		wantFBW  int
		wantFBH  int
	}{
		{"1.0x", 800, 600, 120, 800, 600},
		{"1.25x", 800, 600, 150, 1000, 750},
		{"1.5x", 800, 600, 180, 1200, 900},
		{"1.75x", 640, 480, 210, 1120, 840},
		{"2.0x", 1024, 768, 240, 2048, 1536},
		{"1.333x", 900, 600, 160, 1200, 800},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scale := float64(tc.scale120) / 120.0
			fbW, fbH, bufScale, useVP := wlDeriveBufferSize(tc.logicalW, tc.logicalH, scale, true)
			if !useVP {
				t.Fatalf("expected useViewport=true with viewporter")
			}
			if bufScale != 1 {
				t.Fatalf("expected bufferScale=1 with viewporter, got %d", bufScale)
			}
			if fbW != tc.wantFBW || fbH != tc.wantFBH {
				t.Fatalf("wlDeriveBufferSize(%dx%d, %.4f, true) = (%d, %d), want (%d, %d)",
					tc.logicalW, tc.logicalH, scale, fbW, fbH, tc.wantFBW, tc.wantFBH)
			}

			gotLW, gotLH := wlBufferToLogicalSize(fbW, fbH, scale, true)
			if gotLW != tc.logicalW || gotLH != tc.logicalH {
				t.Fatalf("roundtrip logical = (%d, %d), want (%d, %d)", gotLW, gotLH, tc.logicalW, tc.logicalH)
			}
		})
	}
}

func TestWLOptionBIntegerScaleFallback(t *testing.T) {
	cases := []struct {
		name      string
		logicalW  int
		logicalH  int
		scale     float64
		wantScale int32
		wantFBW   int
		wantFBH   int
	}{
		{"1.0x", 800, 600, 1.0, 1, 800, 600},
		{"1.25x rounds to 1", 800, 600, 1.25, 1, 800, 600},
		{"1.5x rounds to 2", 801, 601, 1.5, 2, 1602, 1202},
		{"2.0x", 640, 480, 2.0, 2, 1280, 960},
		{"2.5x rounds to 3", 500, 300, 2.5, 3, 1500, 900},
		{"invalid zero clamped to 1", 400, 300, 0, 1, 400, 300},
		{"invalid NaN clamped to 1", 400, 300, math.NaN(), 1, 400, 300},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fbW, fbH, bufScale, useVP := wlDeriveBufferSize(tc.logicalW, tc.logicalH, tc.scale, false)
			if useVP {
				t.Fatalf("expected useViewport=false without viewporter")
			}
			if bufScale != tc.wantScale {
				t.Fatalf("bufferScale = %d, want %d", bufScale, tc.wantScale)
			}
			if fbW != tc.wantFBW || fbH != tc.wantFBH {
				t.Fatalf("fb = (%d, %d), want (%d, %d)", fbW, fbH, tc.wantFBW, tc.wantFBH)
			}
			// Must always be an exact multiple of bufferScale to avoid Wayland invalid_size.
			if fbW%int(bufScale) != 0 || fbH%int(bufScale) != 0 {
				t.Fatalf("fb (%d, %d) is not a multiple of bufferScale %d", fbW, fbH, bufScale)
			}

			gotLW, gotLH := wlBufferToLogicalSize(fbW, fbH, tc.scale, false)
			if gotLW != tc.logicalW || gotLH != tc.logicalH {
				t.Fatalf("roundtrip logical = (%d, %d), want (%d, %d)", gotLW, gotLH, tc.logicalW, tc.logicalH)
			}
		})
	}
}

func TestWLCalcSizeLimits(t *testing.T) {
	t.Run("DontCare maps to zero", func(t *testing.T) {
		minW, minH, maxW, maxH := wlCalcSizeLimits(DontCare, DontCare, DontCare, DontCare, 800, 600, true, 1.5, true, false)
		if minW != 0 || minH != 0 || maxW != 0 || maxH != 0 {
			t.Fatalf("got (%d,%d,%d,%d), want (0,0,0,0)", minW, minH, maxW, maxH)
		}
	})

	t.Run("CSD adds titlebar height to non-zero limits", func(t *testing.T) {
		// 600x450 buffer px at 1.5x -> 400x300 logical; 1200x900 -> 800x600 logical.
		minW, minH, maxW, maxH := wlCalcSizeLimits(600, 450, 1200, 900, 600, 400, true, 1.5, true, true)
		wantMinH := int32(300 + wlCSDTitlebarHeight)
		wantMaxH := int32(600 + wlCSDTitlebarHeight)
		if minW != 400 || minH != wantMinH || maxW != 800 || maxH != wantMaxH {
			t.Fatalf("got (%d,%d,%d,%d), want (400,%d,800,%d)", minW, minH, maxW, maxH, wantMinH, wantMaxH)
		}
	})

	t.Run("CSD keeps unconstrained max height at zero", func(t *testing.T) {
		minW, minH, maxW, maxH := wlCalcSizeLimits(400, 300, DontCare, DontCare, 800, 600, true, 1.0, true, true)
		if minW != 400 || minH != int32(300+wlCSDTitlebarHeight) || maxW != 0 || maxH != 0 {
			t.Fatalf("got (%d,%d,%d,%d), want (400,%d,0,0)", minW, minH, maxW, maxH, 300+wlCSDTitlebarHeight)
		}
	})

	t.Run("max < min clamped to min", func(t *testing.T) {
		minW, minH, maxW, maxH := wlCalcSizeLimits(500, 400, 300, 200, 800, 600, true, 1.0, true, false)
		if minW != 500 || minH != 400 || maxW != 500 || maxH != 400 {
			t.Fatalf("got (%d,%d,%d,%d), want (500,400,500,400)", minW, minH, maxW, maxH)
		}
	})

	t.Run("non-resizable locks min and max to logical size plus CSD", func(t *testing.T) {
		minW, minH, maxW, maxH := wlCalcSizeLimits(DontCare, DontCare, DontCare, DontCare, 800, 600, false, 2.0, true, true)
		wantH := int32(600 + wlCSDTitlebarHeight)
		if minW != 800 || minH != wantH || maxW != 800 || maxH != wantH {
			t.Fatalf("got (%d,%d,%d,%d), want (800,%d,800,%d)", minW, minH, maxW, maxH, wantH, wantH)
		}
	})
}

func TestWLCalcWindowGeometry(t *testing.T) {
	gx, gy, gw, gh := wlCalcWindowGeometry(800, 600, false)
	if gx != 0 || gy != 0 || gw != 800 || gh != 600 {
		t.Fatalf("SSD geometry = (%d,%d,%d,%d), want (0,0,800,600)", gx, gy, gw, gh)
	}

	gx, gy, gw, gh = wlCalcWindowGeometry(800, 600, true)
	if gx != 0 || gy != -wlCSDTitlebarHeight || gw != 800 || gh != 600+wlCSDTitlebarHeight {
		t.Fatalf("CSD geometry = (%d,%d,%d,%d), want (0,%d,800,%d)",
			gx, gy, gw, gh, -wlCSDTitlebarHeight, 600+wlCSDTitlebarHeight)
	}
}

func TestWLCSDHitTest(t *testing.T) {
	const w = 400
	const h = wlCSDTitlebarHeight

	layout := wlCalcCSDButtonLayout(w, true, 0)
	if !layout.hasClose || !layout.hasMaximize || !layout.hasMinimize {
		t.Fatalf("expected all 3 CSD buttons when resizable & wmCaps==0, got %+v", layout)
	}

	center := func(r wlCSDRect) (float64, float64) {
		return float64(r.x0+r.x1) / 2, float64(r.y0+r.y1) / 2
	}

	// Close button hit
	cx, cy := center(layout.closeRect)
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, cx, cy, true, false, 0); hit.kind != wlCSDHitClose || hit.button != wlCSDButtonClose {
		t.Fatalf("close hit = %+v, want close", hit)
	}

	// Maximize button hit
	mx, my := center(layout.maxRect)
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, mx, my, true, false, 0); hit.kind != wlCSDHitMaximize || hit.button != wlCSDButtonMaximize {
		t.Fatalf("maximize hit = %+v, want maximize", hit)
	}

	// Minimize button hit
	nx, ny := center(layout.minRect)
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, nx, ny, true, false, 0); hit.kind != wlCSDHitMinimize || hit.button != wlCSDButtonMinimize {
		t.Fatalf("minimize hit = %+v, want minimize", hit)
	}

	// Draggable titlebar center
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, 150, 16, true, false, 0); hit.kind != wlCSDHitTitlebar {
		t.Fatalf("titlebar drag hit = %+v, want titlebar", hit)
	}

	// Top/corner resize edges on titlebar
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, 2, 2, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeTopLeft {
		t.Fatalf("top-left hit = %+v, want TopLeft", hit)
	}
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, 200, 1, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeTop {
		t.Fatalf("top edge hit = %+v, want Top", hit)
	}
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, w-2, 2, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeTopRight {
		t.Fatalf("top-right hit = %+v, want TopRight", hit)
	}

	// Maximized window disables resize edges
	if hit := wlCSDHitTest(wlSurfaceCSDTitlebar, w, h, 200, 1, true, true, 0); hit.kind != wlCSDHitTitlebar {
		t.Fatalf("maximized top edge hit = %+v, want titlebar", hit)
	}

	// Side and bottom border subsurfaces
	if hit := wlCSDHitTest(wlSurfaceCSDBorderLeft, wlCSDResizeBorder, 600, 2, 300, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeLeft {
		t.Fatalf("left border hit = %+v, want Left", hit)
	}
	if hit := wlCSDHitTest(wlSurfaceCSDBorderRight, wlCSDResizeBorder, 600, 2, 595, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeBottomRight {
		t.Fatalf("bottom-right border hit = %+v, want BottomRight", hit)
	}
	if hit := wlCSDHitTest(wlSurfaceCSDBorderBottom, 410, wlCSDResizeBorder, 200, 2, true, false, 0); hit.kind != wlCSDHitResize || hit.resizeEdge != xdgToplevelResizeEdgeBottom {
		t.Fatalf("bottom border hit = %+v, want Bottom", hit)
	}

	// wm_capabilities v5 omitting maximize & minimize leaves only close
	onlyCloseCaps := wlWMCapKnownBit | (1 << xdgToplevelWMCapWindowMenu)
	layoutRestricted := wlCalcCSDButtonLayout(w, true, onlyCloseCaps)
	if !layoutRestricted.hasClose || layoutRestricted.hasMaximize || layoutRestricted.hasMinimize {
		t.Fatalf("restricted wm_capabilities layout = %+v, want only close", layoutRestricted)
	}
}

func TestWLAtomicScaleUpdateCallbackOrder(t *testing.T) {
	w := &Window{}
	w.platform.wl.logicalWidth = 800
	w.platform.wl.logicalHeight = 600
	w.platform.wl.fbWidth = 800
	w.platform.wl.fbHeight = 600
	w.platform.wl.bufferScale = 1
	w.platform.wl.contentScale = 1.0
	// Simulate viewport present (surface==0 so no Wayland C calls are made).
	w.platform.wl.viewport = 1

	var order []string
	w.callbacks.scale = func(win *Window, xs, ys float32) {
		order = append(order, "scale")
		// Verify fbWidth/fbHeight are ALREADY updated atomically before callback fires.
		if win.platform.wl.fbWidth != 1200 || win.platform.wl.fbHeight != 900 {
			t.Errorf("inside scale callback: fb=(%d,%d), want (1200,900)", win.platform.wl.fbWidth, win.platform.wl.fbHeight)
		}
		if math.Abs(float64(xs)-1.5) > 1e-4 {
			t.Errorf("scale callback xs=%v, want 1.5", xs)
		}
	}
	w.callbacks.size = func(win *Window, width, height int) {
		order = append(order, "size")
		if width != 1200 || height != 900 {
			t.Errorf("size callback = (%d,%d), want (1200,900)", width, height)
		}
	}
	w.callbacks.fbsize = func(win *Window, width, height int) {
		order = append(order, "fbsize")
		if width != 1200 || height != 900 {
			t.Errorf("fbsize callback = (%d,%d), want (1200,900)", width, height)
		}
	}

	w.wlUpdateScale(1.5)

	want := []string{"scale", "size", "fbsize"}
	if len(order) != len(want) {
		t.Fatalf("callback order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("callback order[%d] = %q, want %q (full: %v)", i, order[i], want[i], order)
		}
	}
}

func TestWLCanPresentGate(t *testing.T) {
	w := &Window{}
	if wlCanPresent(w) {
		t.Fatalf("unmapped window must not be presentable")
	}

	w.platform.wl.mapped.Store(true)
	if wlCanPresent(w) {
		t.Fatalf("unconfigured window must not be presentable")
	}

	w.platform.wl.configured.Store(true)
	if !wlCanPresent(w) {
		t.Fatalf("mapped & configured window should be presentable")
	}

	w.platform.wl.suspended.Store(true)
	if wlCanPresent(w) {
		t.Fatalf("suspended window must not be presentable")
	}
	w.platform.wl.suspended.Store(false)

	w.platform.wl.framePending.Store(true)
	w.platform.wl.framePendingSince.Store(time.Now().UnixNano())
	if wlCanPresent(w) {
		t.Fatalf("window with recent pending frame callback must wait")
	}

	w.platform.wl.framePendingSince.Store(time.Now().Add(-60 * time.Millisecond).UnixNano())
	if !wlCanPresent(w) {
		t.Fatalf("window past 50ms frame callback safety timeout must be presentable")
	}
}

func TestWLDrawCSDTitlebarPixelsSmoke(t *testing.T) {
	const logicalW = 320
	for _, scale := range []int{1, 2} {
		bufW := logicalW * scale
		bufH := wlCSDTitlebarHeight * scale
		data := make([]byte, bufW*bufH*4)
		wlDrawCSDTitlebarPixels(data, bufW, bufH, scale, logicalW, true, false, true, 0, wlCSDButtonClose, wlCSDButtonNone)
		// Verify alpha channel is opaque across the rendered titlebar.
		if data[3] != 0xFF || data[len(data)-1] != 0xFF {
			t.Fatalf("scale %d: expected opaque ARGB8888 pixels", scale)
		}
	}
}

func TestWLWindowCanPresentMatchesGate(t *testing.T) {
	origPlatform := activePlatform
	activePlatform = PlatformWayland
	defer func() { activePlatform = origPlatform }()

	w := &Window{}
	w.platform.wl.mapped.Store(true)
	// Must be false when not yet configured.
	if w.CanPresent() {
		t.Fatalf("CanPresent() = true when configured=false, want false")
	}
	w.platform.wl.configured.Store(true)
	if !w.CanPresent() {
		t.Fatalf("CanPresent() = false when mapped=true configured=true, want true")
	}
	w.platform.wl.suspended.Store(true)
	if w.CanPresent() {
		t.Fatalf("CanPresent() = true when suspended=true, want false")
	}
}

func TestWLWindowFocusedSeparateFromActivated(t *testing.T) {
	origFocus := _glfw.platformWindow.wl.seat.keyboardFocus
	defer func() { _glfw.platformWindow.wl.seat.keyboardFocus = origFocus }()

	w := &Window{}
	w.platform.wl.activated = true
	_glfw.platformWindow.wl.seat.keyboardFocus = nil
	if w.wlWindowFocused() {
		t.Fatalf("wlWindowFocused() = true when keyboardFocus is nil, want false")
	}

	w.platform.wl.activated = false
	_glfw.platformWindow.wl.seat.keyboardFocus = w
	if !w.wlWindowFocused() {
		t.Fatalf("wlWindowFocused() = false when keyboardFocus == w, want true")
	}
}

func TestWLCSDRetiredBufferTracking(t *testing.T) {
	csd := &wlCSDState{}
	idleBuf := &wlCSDSHMBuffer{busy: false}
	csd.retireBuffer(idleBuf)
	if len(csd.retired) != 0 {
		t.Fatalf("idle retired buffer should be destroyed immediately, retired len = %d", len(csd.retired))
	}

	busyBuf := &wlCSDSHMBuffer{busy: true}
	csd.retireBuffer(busyBuf)
	if len(csd.retired) != 1 || csd.retired[0] != busyBuf || busyBuf.owner != csd {
		t.Fatalf("busy retired buffer not tracked properly: retired=%v owner=%p", csd.retired, busyBuf.owner)
	}

	csd.removeRetired(busyBuf)
	if len(csd.retired) != 0 || busyBuf.owner != nil {
		t.Fatalf("removeRetired did not clean up: retired=%v owner=%p", csd.retired, busyBuf.owner)
	}
}

func TestWLDecorationConfigureDeferredToXdgSurface(t *testing.T) {
	w := &Window{decorated: true}
	w.platform.wl.serverDecorated = true

	// zxdg_toplevel_decoration_v1.configure must only stage the pending mode,
	// not mutate serverDecorated before xdg_surface.configure arrives.
	w.wlHandleDecorationEvent(0, zxdgToplevelDecorationEventConfigure, []wlArg{wlArgUint(zxdgToplevelDecorationModeClientSide)})
	if !w.platform.wl.hasPendingDecoration {
		t.Fatalf("expected hasPendingDecoration=true")
	}
	if !w.platform.wl.serverDecorated {
		t.Fatalf("serverDecorated mutated prematurely before xdg_surface.configure")
	}

	// Now deliver xdg_surface.configure (with proxy=0 so ack_configure is a no-op).
	w.platform.wl.logicalWidth = 800
	w.platform.wl.logicalHeight = 600
	w.wlHandleXdgSurfaceEvent(0, xdgSurfaceEventConfigure, []wlArg{wlArgUint(42)})
	if w.platform.wl.hasPendingDecoration {
		t.Fatalf("expected hasPendingDecoration=false after xdg_surface.configure")
	}
	if w.platform.wl.serverDecorated {
		t.Fatalf("expected serverDecorated=false after xdg_surface.configure")
	}
}

// With wp_viewporter the buffer scale stays 1 whatever the output's scale is,
// so the size a window is set to in buffer pixels must be read against its
// content scale: 280 logical pixels at 2x are 560, not 560 logical pixels.
func TestWLSetWindowSizeWithViewportKeepsScale(t *testing.T) {
	// The window as wlCreateWindow leaves it on a 2x output, before the
	// compositor has sent a fractional scale.
	w := &Window{}
	w.platform.wl.logicalWidth = 224
	w.platform.wl.logicalHeight = 240
	w.platform.wl.fbWidth = 448
	w.platform.wl.fbHeight = 480
	w.platform.wl.bufferScale = 1
	w.platform.wl.contentScale = 2.0
	// Simulate viewport present (surface==0 so no Wayland C calls are made).
	w.platform.wl.viewport = 1

	if got := w.wlRawScale(); got != 2.0 {
		t.Fatalf("wlRawScale() = %v, want the content scale 2", got)
	}

	if err := w.wlSetWindowSize(560, 600); err != nil {
		t.Fatal(err)
	}
	if lw, lh := w.platform.wl.logicalWidth, w.platform.wl.logicalHeight; lw != 280 || lh != 300 {
		t.Errorf("logical size = %dx%d, want 280x300", lw, lh)
	}
	if fw, fh, _ := w.wlGetWindowSize(); fw != 560 || fh != 600 {
		t.Errorf("window size = %dx%d, want 560x600", fw, fh)
	}
	if xs, _, _ := w.wlGetWindowContentScale(); xs != 2 {
		t.Errorf("content scale = %v, want 2", xs)
	}

	// The fractional scale then arrives: the logical size stays, the buffer follows.
	w.platform.wl.fractionalScale120 = 192
	w.wlUpdateScale(1.6)
	if lw, lh := w.platform.wl.logicalWidth, w.platform.wl.logicalHeight; lw != 280 || lh != 300 {
		t.Errorf("logical size at 1.6x = %dx%d, want 280x300", lw, lh)
	}
	if fw, fh, _ := w.wlGetWindowSize(); fw != 448 || fh != 480 {
		t.Errorf("window size at 1.6x = %dx%d, want 448x480", fw, fh)
	}
}
