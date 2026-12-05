// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"testing"
	"unsafe"
)

func TestWLFixedConversion(t *testing.T) {
	cases := []float64{0, 1, -1, 1.5, -12.25, 1024.75, 0.00390625}
	for _, v := range cases {
		f := wlFloat64ToFixed(v)
		got := wlFixedToFloat64(f)
		if math.Abs(got-v) > 1.0/256.0 {
			t.Errorf("fixed roundtrip(%v): fixed=%d got=%v", v, f, got)
		}
	}
}

func TestWLArgRoundtrip(t *testing.T) {
	if got := wlArgInt(-42).Int32(); got != -42 {
		t.Fatalf("Int32 = %d, want -42", got)
	}
	if got := wlArgUint(0xdeadbeef).Uint32(); got != 0xdeadbeef {
		t.Fatalf("Uint32 = %#x, want 0xdeadbeef", got)
	}
	if got := wlArgFixed(wlFloat64ToFixed(12.5)).FixedFloat64(); got != 12.5 {
		t.Fatalf("FixedFloat64 = %v, want 12.5", got)
	}
	if got := wlArgFD(7).FD(); got != 7 {
		t.Fatalf("FD = %d, want 7", got)
	}
	if got := wlArgObj(0x123456).Object(); got != 0x123456 {
		t.Fatalf("Object = %#x, want 0x123456", got)
	}
	b := wlCString("wayland-test")
	if got := wlArgStr(b).String(); got != "wayland-test" {
		t.Fatalf("String = %q, want %q", got, "wayland-test")
	}

	vals := []uint32{1, 4, 9}
	arr := wlArray{
		size:  uintptr(len(vals) * 4),
		alloc: uintptr(len(vals) * 4),
		data:  uintptr(unsafe.Pointer(&vals[0])),
	}
	gotU32 := wlArgArray(&arr).ArrayUint32()
	if len(gotU32) != 3 || gotU32[0] != 1 || gotU32[1] != 4 || gotU32[2] != 9 {
		t.Fatalf("ArrayUint32 = %v, want [1 4 9]", gotU32)
	}
}

func TestBuildExtensionInterfaces(t *testing.T) {
	arena, err := newWLArena(65536)
	if err != nil {
		t.Fatalf("newWLArena: %v", err)
	}
	defer arena.free()

	ext := buildExtensionInterfaces(arena)

	checks := []struct {
		ptr     uintptr
		name    string
		version int32
		methods int32
		events  int32
	}{
		{ext.xdgWmBase, "xdg_wm_base", 6, 4, 1},
		{ext.xdgPositioner, "xdg_positioner", 6, 10, 0},
		{ext.xdgSurface, "xdg_surface", 6, 5, 1},
		{ext.xdgToplevel, "xdg_toplevel", 6, 14, 4},
		{ext.xdgPopup, "xdg_popup", 6, 3, 3},
		{ext.zxdgDecorationManagerV1, "zxdg_decoration_manager_v1", 1, 2, 0},
		{ext.zxdgToplevelDecorationV1, "zxdg_toplevel_decoration_v1", 1, 3, 1},
		{ext.wpFractionalScaleManagerV1, "wp_fractional_scale_manager_v1", 1, 2, 0},
		{ext.wpFractionalScaleV1, "wp_fractional_scale_v1", 1, 1, 1},
		{ext.wpViewporter, "wp_viewporter", 1, 2, 0},
		{ext.wpViewport, "wp_viewport", 1, 3, 0},
		{ext.wpCursorShapeManagerV1, "wp_cursor_shape_manager_v1", 1, 3, 0},
		{ext.wpCursorShapeDeviceV1, "wp_cursor_shape_device_v1", 1, 2, 0},
		{ext.zwpTextInputManagerV3, "zwp_text_input_manager_v3", 1, 2, 0},
		{ext.zwpTextInputV3, "zwp_text_input_v3", 1, 8, 6},
		{ext.xdgActivationV1, "xdg_activation_v1", 1, 3, 0},
		{ext.xdgActivationTokenV1, "xdg_activation_token_v1", 1, 5, 1},
		{ext.zxdgOutputManagerV1, "zxdg_output_manager_v1", 3, 2, 0},
		{ext.zxdgOutputV1, "zxdg_output_v1", 3, 1, 5},
		{ext.zwpRelativePointerManagerV1, "zwp_relative_pointer_manager_v1", 1, 2, 0},
		{ext.zwpRelativePointerV1, "zwp_relative_pointer_v1", 1, 1, 1},
		{ext.zwpPointerConstraintsV1, "zwp_pointer_constraints_v1", 1, 3, 0},
		{ext.zwpLockedPointerV1, "zwp_locked_pointer_v1", 1, 3, 2},
		{ext.zwpConfinedPointerV1, "zwp_confined_pointer_v1", 1, 2, 2},
		{ext.zxdgExporterV2, "zxdg_exporter_v2", 1, 2, 0},
		{ext.zxdgExportedV2, "zxdg_exported_v2", 1, 1, 1},
	}

	for _, c := range checks {
		if c.ptr == 0 {
			t.Fatalf("%s pointer is 0", c.name)
		}
		iface := (*wlInterface)(unsafe.Pointer(c.ptr))
		if got := goString(iface.name); got != c.name {
			t.Errorf("interface name = %q, want %q", got, c.name)
		}
		if iface.version != c.version {
			t.Errorf("%s version = %d, want %d", c.name, iface.version, c.version)
		}
		if iface.methodCount != c.methods {
			t.Errorf("%s methodCount = %d, want %d", c.name, iface.methodCount, c.methods)
		}
		if iface.eventCount != c.events {
			t.Errorf("%s eventCount = %d, want %d", c.name, iface.eventCount, c.events)
		}
		// Verify every message's signature argument count matches its types slice length.
		checkMsgs := func(kind string, base uintptr, count int32) {
			if count == 0 {
				return
			}
			msgs := unsafe.Slice((*wlMessage)(unsafe.Pointer(base)), count)
			for i := range msgs {
				msgPtr := base + uintptr(i)*unsafe.Sizeof(wlMessage{})
				n := wlMessageArgCount(msgPtr)
				if n > 0 && msgs[i].types == 0 {
					t.Errorf("%s.%s[%d] (%s) has %d args but nil types", c.name, kind, i, goString(msgs[i].name), n)
				}
			}
		}
		checkMsgs("method", iface.methods, iface.methodCount)
		checkMsgs("event", iface.events, iface.eventCount)
	}
}
