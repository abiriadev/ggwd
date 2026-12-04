// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build (freebsd || (linux && !android) || netbsd) && !nintendosdk && !playstation5

package ui

import (
	"image"
	"testing"

	"github.com/ironpark/ggwd/internal/colormode"
	"github.com/ironpark/ggwd/internal/glfw"
)

func TestIsWaylandPlatformDefault(t *testing.T) {
	if glfw.GetPlatform() != glfw.PlatformUnknown {
		t.Skip("GLFW platform already initialized in this process")
	}
	if isWayland() {
		t.Fatal("isWayland() = true before GLFW init; want false")
	}
	if isWaylandPlatform() {
		t.Fatal("isWaylandPlatform() = true before GLFW init; want false")
	}
}

func TestCapabilitiesForPlatform(t *testing.T) {
	wlSSD := capabilitiesForPlatform(glfw.PlatformWayland, true)
	wantWLSSD := PlatformCapabilities{
		WindowPosition:    false,
		WindowIcon:        false,
		GlobalFocus:       false,
		CursorWarp:        false,
		AlwaysOnTop:       false,
		ServerDecorations: true,
	}
	if wlSSD != wantWLSSD {
		t.Errorf("capabilitiesForPlatform(Wayland, true) = %+v; want %+v", wlSSD, wantWLSSD)
	}

	wlCSD := capabilitiesForPlatform(glfw.PlatformWayland, false)
	wantWLCSD := PlatformCapabilities{
		WindowPosition:    false,
		WindowIcon:        false,
		GlobalFocus:       false,
		CursorWarp:        false,
		AlwaysOnTop:       false,
		ServerDecorations: false,
	}
	if wlCSD != wantWLCSD {
		t.Errorf("capabilitiesForPlatform(Wayland, false) = %+v; want %+v", wlCSD, wantWLCSD)
	}

	x11Caps := capabilitiesForPlatform(glfw.PlatformX11, false)
	wantX11 := PlatformCapabilities{
		WindowPosition:    true,
		WindowIcon:        true,
		GlobalFocus:       true,
		CursorWarp:        true,
		AlwaysOnTop:       true,
		ServerDecorations: true,
	}
	if x11Caps != wantX11 {
		t.Errorf("capabilitiesForPlatform(X11, false) = %+v; want %+v", x11Caps, wantX11)
	}
}

func TestShouldPresentFrame(t *testing.T) {
	tests := []struct {
		name              string
		windowOnScreen    bool
		bufferOnceSwapped bool
		initWindowVisible bool
		want              bool
	}{
		{
			name:              "visible on screen",
			windowOnScreen:    true,
			bufferOnceSwapped: true,
			initWindowVisible: true,
			want:              true,
		},
		{
			name:              "first frame of visible window before show",
			windowOnScreen:    false,
			bufferOnceSwapped: false,
			initWindowVisible: true,
			want:              true,
		},
		{
			name:              "offscreen hidden window never presents",
			windowOnScreen:    false,
			bufferOnceSwapped: false,
			initWindowVisible: false,
			want:              false,
		},
		{
			name:              "occluded or suspended after first swap",
			windowOnScreen:    false,
			bufferOnceSwapped: true,
			initWindowVisible: true,
			want:              false,
		},
		{
			name:              "initially hidden window later shown",
			windowOnScreen:    true,
			bufferOnceSwapped: false,
			initWindowVisible: false,
			want:              true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldPresentFrame(tc.windowOnScreen, tc.bufferOnceSwapped, tc.initWindowVisible)
			if got != tc.want {
				t.Errorf("shouldPresentFrame(%v, %v, %v) = %v; want %v",
					tc.windowOnScreen, tc.bufferOnceSwapped, tc.initWindowVisible, got, tc.want)
			}
		})
	}
}

func TestCanFallbackWaylandToX11Env(t *testing.T) {
	tests := []struct {
		name         string
		wayland      bool
		ggwdPlatform string
		display      string
		want         bool
	}{
		{"auto with display", true, "", ":0", true},
		{"explicit auto with display", true, "auto", ":1", true},
		{"auto uppercase with whitespace", true, " AUTO ", ":0", true},
		{"forced wayland never falls back", true, "wayland", ":0", false},
		{"forced x11 does not fallback", true, "x11", ":0", false},
		{"pure wayland without display", true, "", "", false},
		{"not on wayland", false, "", ":0", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := canFallbackWaylandToX11Env(tc.wayland, tc.ggwdPlatform, tc.display); got != tc.want {
				t.Errorf("canFallbackWaylandToX11Env(%v, %q, %q) = %v; want %v",
					tc.wayland, tc.ggwdPlatform, tc.display, got, tc.want)
			}
		})
	}
}

func TestWindowDeviceScaleFactorFallback(t *testing.T) {
	b := &glfwBackend{}
	if got := b.windowDeviceScaleFactor(nil); got != 1 {
		t.Errorf("windowDeviceScaleFactor(nil) = %v; want 1", got)
	}
	m := NewMonitorForTest(image.Rect(0, 0, 1920, 1080), 1.5)
	if got := b.windowDeviceScaleFactor(m); got != 1.5 {
		t.Errorf("windowDeviceScaleFactor(1.5x monitor) = %v; want 1.5", got)
	}
}

func TestParsePortalColorScheme(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want colormode.ColorMode
	}{
		{
			name: "gdbus nested variant dark",
			out:  "(<<uint32 1>>,)\n",
			want: colormode.Dark,
		},
		{
			name: "gdbus nested variant light",
			out:  "(<<uint32 2>>,)\n",
			want: colormode.Light,
		},
		{
			name: "gdbus nested variant no preference",
			out:  "(<<uint32 0>>,)\n",
			want: colormode.Unknown,
		},
		{
			name: "gdbus single variant dark",
			out:  "(<uint32 1>,)\n",
			want: colormode.Dark,
		},
		{
			name: "gdbus untyped tuple dark",
			out:  "(<<1>>,)\n",
			want: colormode.Dark,
		},
		{
			name: "dbus-send literal dark",
			out:  "   variant       variant          uint32 1\n",
			want: colormode.Dark,
		},
		{
			name: "dbus-send full reply light",
			out:  "method return time=1700000000.123 sender=:1.42 -> destination=:1.99 serial=10 reply_serial=2\n   variant       variant          uint32 2\n",
			want: colormode.Light,
		},
		{
			name: "dbus-send no preference",
			out:  "   variant       uint32 0\n",
			want: colormode.Unknown,
		},
		{
			name: "multi-digit unknown value",
			out:  "(<<uint32 10>>,)\n",
			want: colormode.Unknown,
		},
		{
			name: "error message",
			out:  "Error: GDBus.Error:org.freedesktop.portal.Error.NotFound\n",
			want: colormode.Unknown,
		},
		{
			name: "empty output",
			out:  "",
			want: colormode.Unknown,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := colormode.ParsePortalColorScheme(tc.out); got != tc.want {
				t.Errorf("ParsePortalColorScheme(%q) = %v; want %v", tc.out, got, tc.want)
			}
		})
	}
}
