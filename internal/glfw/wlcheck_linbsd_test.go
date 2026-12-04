// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build (freebsd || linux || netbsd) && cgo && ggwdwlcheck

package glfw

import (
	"testing"
	"unsafe"
)

func TestWaylandStructLayouts(t *testing.T) {
	sizes := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"wl_interface", unsafe.Sizeof(wlInterface{}), sizeofWLInterface},
		{"wl_message", unsafe.Sizeof(wlMessage{}), sizeofWLMessage},
		{"wl_array", unsafe.Sizeof(wlArray{}), sizeofWLArray},
		{"wl_argument", unsafe.Sizeof(wlArg{}), sizeofWLArgument},
		{"wl_cursor", unsafe.Sizeof(wlCursor{}), sizeofWLCursor},
		{"wl_cursor_image", unsafe.Sizeof(wlCursorImage{}), sizeofWLCursorImage},
	}
	for _, c := range sizes {
		if c.got != c.want {
			t.Errorf("sizeof %s: Go %d, C %d", c.name, c.got, c.want)
		}
	}

	offsets := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"wl_interface.name", unsafe.Offsetof(wlInterface{}.name), offsetofWLInterfaceName},
		{"wl_interface.version", unsafe.Offsetof(wlInterface{}.version), offsetofWLInterfaceVersion},
		{"wl_interface.method_count", unsafe.Offsetof(wlInterface{}.methodCount), offsetofWLInterfaceMethodCount},
		{"wl_interface.methods", unsafe.Offsetof(wlInterface{}.methods), offsetofWLInterfaceMethods},
		{"wl_interface.event_count", unsafe.Offsetof(wlInterface{}.eventCount), offsetofWLInterfaceEventCount},
		{"wl_interface.events", unsafe.Offsetof(wlInterface{}.events), offsetofWLInterfaceEvents},

		{"wl_message.name", unsafe.Offsetof(wlMessage{}.name), offsetofWLMessageName},
		{"wl_message.signature", unsafe.Offsetof(wlMessage{}.signature), offsetofWLMessageSignature},
		{"wl_message.types", unsafe.Offsetof(wlMessage{}.types), offsetofWLMessageTypes},

		{"wl_array.size", unsafe.Offsetof(wlArray{}.size), offsetofWLArraySize},
		{"wl_array.alloc", unsafe.Offsetof(wlArray{}.alloc), offsetofWLArrayAlloc},
		{"wl_array.data", unsafe.Offsetof(wlArray{}.data), offsetofWLArrayData},

		{"wl_cursor.image_count", unsafe.Offsetof(wlCursor{}.imageCount), offsetofWLCursorImageCount},
		{"wl_cursor.images", unsafe.Offsetof(wlCursor{}.images), offsetofWLCursorImages},
		{"wl_cursor.name", unsafe.Offsetof(wlCursor{}.name), offsetofWLCursorName},

		{"wl_cursor_image.width", unsafe.Offsetof(wlCursorImage{}.width), offsetofWLCursorImageWidth},
		{"wl_cursor_image.height", unsafe.Offsetof(wlCursorImage{}.height), offsetofWLCursorImageHeight},
		{"wl_cursor_image.hotspot_x", unsafe.Offsetof(wlCursorImage{}.hotspotX), offsetofWLCursorImageHotspotX},
		{"wl_cursor_image.hotspot_y", unsafe.Offsetof(wlCursorImage{}.hotspotY), offsetofWLCursorImageHotspotY},
		{"wl_cursor_image.delay", unsafe.Offsetof(wlCursorImage{}.delay), offsetofWLCursorImageDelay},
	}
	for _, c := range offsets {
		if c.got != c.want {
			t.Errorf("offsetof %s: Go %d, C %d", c.name, c.got, c.want)
		}
	}
}
