// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"runtime"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWLNegotiateVersion(t *testing.T) {
	tests := []struct {
		name      string
		server    uint32
		iface     uint32
		supported uint32
		want      uint32
	}{
		{"server lowest", 2, 6, 6, 2},
		{"iface lowest", 6, 4, 6, 4},
		{"supported lowest", 8, 8, 4, 4},
		{"all equal", 3, 3, 3, 3},
		{"server zero", 0, 6, 6, 0},
		{"iface zero", 6, 0, 6, 0},
		{"supported zero", 6, 6, 0, 0},
		{"xdg_wm_base v5", 5, 6, 6, 5},
		{"wl_seat v9 clamped to 8", 9, 9, 8, 8},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := wlNegotiateVersion(tc.server, tc.iface, tc.supported); got != tc.want {
				t.Errorf("wlNegotiateVersion(%d, %d, %d) = %d, want %d",
					tc.server, tc.iface, tc.supported, got, tc.want)
			}
		})
	}
}

func TestWLRefreshMHzToHz(t *testing.T) {
	tests := []struct {
		mhz  int32
		want int
	}{
		{0, 0},
		{-60000, 0},
		{59499, 59},
		{59500, 60},
		{59940, 60},
		{59950, 60},
		{60000, 60},
		{119982, 120},
		{143998, 144},
		{239760, 240},
	}

	for _, tc := range tests {
		if got := wlRefreshMHzToHz(tc.mhz); got != tc.want {
			t.Errorf("wlRefreshMHzToHz(%d) = %d, want %d", tc.mhz, got, tc.want)
		}
	}
}

func TestWLMonitorScaleEstimation(t *testing.T) {
	tests := []struct {
		name      string
		rawW      int
		rawH      int
		transform int32
		logicalW  int
		logicalH  int
		intScale  int32
		want      float32
	}{
		{"4k 1.5x fractional", 3840, 2160, 0, 2560, 1440, 2, 1.5},
		{"qhd 1.25x fractional", 2560, 1440, 0, 2048, 1152, 2, 1.25},
		{"4k 2x integer via logical", 3840, 2160, 0, 1920, 1080, 2, 2.0},
		{"1080p 1x via logical", 1920, 1080, 0, 1920, 1080, 1, 1.0},
		{"rotated 90 4k 2x", 3840, 2160, 1, 1080, 1920, 2, 2.0},
		{"rotated 270 4k 1.5x", 3840, 2160, 3, 1440, 2560, 2, 1.5},
		{"flipped 90 1080p 1x", 1920, 1080, 5, 1080, 1920, 1, 1.0},
		{"flipped 270 4k 2x", 3840, 2160, 7, 1080, 1920, 2, 2.0},
		{"no xdg_output uses int scale 2", 3840, 2160, 0, 0, 0, 2, 2.0},
		{"no xdg_output uses int scale 1", 1920, 1080, 0, 0, 0, 1, 1.0},
		{"invalid int scale defaults to 1", 1920, 1080, 0, 0, 0, 0, 1.0},
		{"negative int scale defaults to 1", 1920, 1080, 0, 0, 0, -2, 1.0},
		{"missing mode uses int scale", 0, 0, 0, 1920, 1080, 2, 2.0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := wlComputeMonitorScale(tc.rawW, tc.rawH, tc.transform, tc.logicalW, tc.logicalH, tc.intScale)
			if math.Abs(float64(got-tc.want)) > 1e-5 {
				t.Errorf("wlComputeMonitorScale(...) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWLMonitorNameAndID(t *testing.T) {
	if got := wlFormatMonitorName("DP-1", "Dell Inc.", "U2720Q"); got != "DP-1" {
		t.Errorf("name with outputName = %q, want %q", got, "DP-1")
	}
	if got := wlFormatMonitorName("", "Dell Inc.", "U2720Q"); got != "Dell Inc. U2720Q" {
		t.Errorf("name with make+model = %q, want %q", got, "Dell Inc. U2720Q")
	}
	if got := wlFormatMonitorName("", "", "U2720Q"); got != "U2720Q" {
		t.Errorf("name with model only = %q, want %q", got, "U2720Q")
	}
	if got := wlFormatMonitorName("", "Dell Inc.", ""); got != "Dell Inc." {
		t.Errorf("name with make only = %q, want %q", got, "Dell Inc.")
	}
	if got := wlFormatMonitorName("", "", ""); got != "Wayland Output" {
		t.Errorf("empty name = %q, want %q", got, "Wayland Output")
	}

	if got := wlFormatMonitorID("DP-1", "Dell Inc.", "U2720Q", "fallback"); got != "DP-1" {
		t.Errorf("id with outputName = %q, want %q", got, "DP-1")
	}
	if got := wlFormatMonitorID("", "Dell Inc.", "U2720Q", "fallback"); got != "Dell Inc.:U2720Q" {
		t.Errorf("id with make+model = %q, want %q", got, "Dell Inc.:U2720Q")
	}
	if got := wlFormatMonitorID("", "", "", "fallback"); got != "fallback" {
		t.Errorf("id fallback = %q, want %q", got, "fallback")
	}
}

func TestWLOutputEventStateMachine(t *testing.T) {
	origGLFW := _glfw
	origXdg := wlMonitorsByXdgOutput
	origExtras := wlMonitorExtras
	defer func() {
		_glfw = origGLFW
		wlMonitorsByXdgOutput = origXdg
		wlMonitorExtras = origExtras
	}()

	_glfw = library{}
	_glfw.platformWindow.wl.monitorsByOutput = map[uintptr]*Monitor{}
	_glfw.platformWindow.wl.monitorsByName = map[uint32]*Monitor{}
	wlMonitorsByXdgOutput = map[uintptr]*Monitor{}
	wlMonitorExtras = map[*Monitor]*wlMonitorExtra{}

	const fakeOut uintptr = 0x1001
	const fakeXdgOut uintptr = 0x2001

	m := &Monitor{}
	m.platform.wl.output = fakeOut
	m.platform.wl.xdgOutput = fakeXdgOut
	m.platform.wl.name = 42
	m.platform.wl.version = 4
	m.platform.wl.scale = 1

	_glfw.platformWindow.wl.monitorsByOutput[fakeOut] = m
	_glfw.platformWindow.wl.monitorsByName[42] = m
	wlMonitorsByXdgOutput[fakeXdgOut] = m

	makeStr := wlCString("Dell Inc.")
	modelStr := wlCString("U2720Q")
	outNameStr := wlCString("DP-2")
	descStr := wlCString("Dell 4K Display")

	// 1. wl_output.geometry (rotated 90 degrees, initial pos 100,200)
	wlHandleOutputEvent(fakeOut, wlOutputEventGeometry, []wlArg{
		wlArgInt(100), wlArgInt(200),
		wlArgInt(600), wlArgInt(340),
		wlArgInt(0),
		wlArgStr(makeStr), wlArgStr(modelStr),
		wlArgInt(1), // 90-degree rotation
	})

	// 2. wl_output.mode (non-current + current)
	wlHandleOutputEvent(fakeOut, wlOutputEventMode, []wlArg{
		wlArgUint(0), wlArgInt(1920), wlArgInt(1080), wlArgInt(60000),
	})
	wlHandleOutputEvent(fakeOut, wlOutputEventMode, []wlArg{
		wlArgUint(wlOutputModeCurrent | wlOutputModePreferred),
		wlArgInt(3840), wlArgInt(2160), wlArgInt(59950),
	})

	// 3. wl_output.scale, name, description
	wlHandleOutputEvent(fakeOut, wlOutputEventScale, []wlArg{wlArgInt(2)})
	wlHandleOutputEvent(fakeOut, wlOutputEventName, []wlArg{wlArgStr(outNameStr)})
	wlHandleOutputEvent(fakeOut, wlOutputEventDescription, []wlArg{wlArgStr(descStr)})
	runtime.KeepAlive(makeStr)
	runtime.KeepAlive(modelStr)
	runtime.KeepAlive(outNameStr)
	runtime.KeepAlive(descStr)

	// 4. zxdg_output_v1 logical_position (overrides geometry x,y) and logical_size (1.5x rotated)
	wlHandleXdgOutputEvent(fakeXdgOut, zxdgOutputEventLogicalPos, []wlArg{wlArgInt(2560), wlArgInt(0)})
	wlHandleXdgOutputEvent(fakeXdgOut, zxdgOutputEventLogicalSize, []wlArg{wlArgInt(1440), wlArgInt(2560)})

	// 5. wl_output.done registers monitor once
	wlHandleOutputEvent(fakeOut, wlOutputEventDone, nil)
	if len(_glfw.monitors) != 1 || _glfw.monitors[0] != m {
		t.Fatalf("monitors after done = %v, want [m]", _glfw.monitors)
	}
	if m.name != "DP-2" {
		t.Errorf("m.name = %q, want %q", m.name, "DP-2")
	}
	if gotID := m.wlGetMonitorID(); gotID != "DP-2" {
		t.Errorf("wlGetMonitorID() = %q, want %q", gotID, "DP-2")
	}

	// Option B GLFW pixel space: round(logicalPos * monitorScale) = round(2560 * 1.5) = 3840.
	x, y, ok := m.wlGetMonitorPos()
	if !ok || x != 3840 || y != 0 {
		t.Errorf("wlGetMonitorPos() = (%d, %d, %v), want (3840, 0, true)", x, y, ok)
	}

	// Rotated 90°: 3840x2160 -> effective 2160x3840; logicalW=1440 -> scale = 2160/1440 = 1.5
	sx, sy, err := m.wlGetMonitorContentScale()
	if err != nil || math.Abs(float64(sx-1.5)) > 1e-5 || sx != sy {
		t.Errorf("wlGetMonitorContentScale() = (%v, %v, %v), want (1.5, 1.5, nil)", sx, sy, err)
	}

	wx, wy, ww, wh := m.wlGetMonitorWorkarea()
	if wx != 3840 || wy != 0 || ww != 2160 || wh != 3840 {
		t.Errorf("wlGetMonitorWorkarea() = (%d, %d, %d, %d), want (3840, 0, 2160, 3840)", wx, wy, ww, wh)
	}

	vm := m.wlGetVideoMode()
	if vm.Width != 2160 || vm.Height != 3840 || vm.RefreshRate != 60 || vm.RedBits != 8 {
		t.Errorf("wlGetVideoMode() = %+v, want 2160x3840@60Hz 8bpp", *vm)
	}

	modes, err := m.wlAppendVideoModes(nil)
	if err != nil || len(modes) != 2 {
		t.Fatalf("wlAppendVideoModes() len=%d err=%v, want 2 modes", len(modes), err)
	}

	// 6. Second done should notify config change without duplicating monitor.
	_glfw.initialized = true
	configCalls := 0
	_glfw.callbacks.monitorConfig = func() { configCalls++ }
	wlHandleOutputEvent(fakeOut, wlOutputEventDone, nil)
	if len(_glfw.monitors) != 1 {
		t.Errorf("monitors duplicated on second done: len=%d", len(_glfw.monitors))
	}
	if configCalls != 1 {
		t.Errorf("monitorConfig callback calls = %d, want 1", configCalls)
	}
}

func TestWLTimeoutSecondsToMs(t *testing.T) {
	tests := []struct {
		name string
		in   float64
		want int
	}{
		{"zero", 0, 0},
		{"negative", -0.5, 0},
		{"nan", math.NaN(), 0},
		{"pos inf", math.Inf(1), -1},
		{"neg inf", math.Inf(-1), 0},
		{"sub-ms rounds up to 1", 0.0001, 1},
		{"16ms", 0.016, 16},
		{"1.5s", 1.5, 1500},
		{"huge clamps to MaxInt32", 1e15, math.MaxInt32},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := wlTimeoutSecondsToMs(tc.in); got != tc.want {
				t.Errorf("wlTimeoutSecondsToMs(%v) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestWLComputePollTimeout(t *testing.T) {
	tests := []struct {
		name      string
		timeoutMs int
		repeatMs  int
		want      int
	}{
		{"infinite wait, no repeat", -1, -1, -1},
		{"infinite wait, repeat in 40ms", -1, 40, 40},
		{"infinite wait, repeat due now", -1, 0, 0},
		{"finite wait, no repeat", 100, -1, 100},
		{"finite wait shorter than repeat", 30, 50, 30},
		{"repeat shorter than finite wait", 100, 25, 25},
		{"finite wait, repeat due now", 100, 0, 0},
		{"non-blocking poll, no repeat", 0, -1, 0},
		{"non-blocking poll, repeat in 40ms", 0, 40, 0},
		{"non-blocking poll, repeat due now", 0, 0, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := wlComputePollTimeout(tc.timeoutMs, tc.repeatMs); got != tc.want {
				t.Errorf("wlComputePollTimeout(%d, %d) = %d, want %d",
					tc.timeoutMs, tc.repeatMs, got, tc.want)
			}
		})
	}
}

func TestWLEmptyEventPipeLifecycle(t *testing.T) {
	if err := wlCreateEmptyEventPipe(); err != nil {
		t.Fatalf("wlCreateEmptyEventPipe: %v", err)
	}
	defer wlCloseEmptyEventPipe()

	readFD := wlEmptyEventReadFD()
	if readFD < 0 {
		t.Fatalf("wlEmptyEventReadFD() = %d, want >= 0", readFD)
	}

	// Post concurrently from multiple goroutines.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := wlPostEmptyEvent(); err != nil {
				t.Errorf("wlPostEmptyEvent: %v", err)
			}
		}()
	}
	wg.Wait()

	fds := []unix.PollFd{{Fd: int32(readFD), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 100)
	if err != nil || n != 1 || fds[0].Revents&unix.POLLIN == 0 {
		t.Fatalf("expected readable pipe after wlPostEmptyEvent: n=%d revents=%#x err=%v", n, fds[0].Revents, err)
	}

	wlDrainEmptyEvents()

	fds[0].Revents = 0
	n, err = unix.Poll(fds, 0)
	if err != nil || n != 0 {
		t.Fatalf("expected empty pipe after wlDrainEmptyEvents: n=%d revents=%#x err=%v", n, fds[0].Revents, err)
	}

	// Closing must be idempotent and subsequent PostEmptyEvent must be a safe no-op.
	wlCloseEmptyEventPipe()
	wlCloseEmptyEventPipe()
	if err := wlPostEmptyEvent(); err != nil {
		t.Errorf("wlPostEmptyEvent after close returned error: %v", err)
	}
}
