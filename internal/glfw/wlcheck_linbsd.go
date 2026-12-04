// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build (freebsd || linux || netbsd) && cgo && ggwdwlcheck

package glfw

// This file holds the C compiler's sizeof and offsetof values for Wayland
// client ABI structs. cgo lives here because Go rejects `import "C"` in
// _test.go files. wlcheck_linbsd_test.go compares these values against our
// pure-Go mirrors in wl_api_linbsd.go.

/*
#cgo pkg-config: wayland-client wayland-cursor

#include <stddef.h>
#include <wayland-client.h>
#include <wayland-cursor.h>

enum {
	goff_wl_interface_name         = offsetof(struct wl_interface, name),
	goff_wl_interface_version      = offsetof(struct wl_interface, version),
	goff_wl_interface_method_count = offsetof(struct wl_interface, method_count),
	goff_wl_interface_methods      = offsetof(struct wl_interface, methods),
	goff_wl_interface_event_count  = offsetof(struct wl_interface, event_count),
	goff_wl_interface_events       = offsetof(struct wl_interface, events),

	goff_wl_message_name           = offsetof(struct wl_message, name),
	goff_wl_message_signature      = offsetof(struct wl_message, signature),
	goff_wl_message_types          = offsetof(struct wl_message, types),

	goff_wl_array_size             = offsetof(struct wl_array, size),
	goff_wl_array_alloc            = offsetof(struct wl_array, alloc),
	goff_wl_array_data             = offsetof(struct wl_array, data),

	goff_wl_cursor_image_count     = offsetof(struct wl_cursor, image_count),
	goff_wl_cursor_images          = offsetof(struct wl_cursor, images),
	goff_wl_cursor_name            = offsetof(struct wl_cursor, name),

	goff_wl_cursor_image_width     = offsetof(struct wl_cursor_image, width),
	goff_wl_cursor_image_height    = offsetof(struct wl_cursor_image, height),
	goff_wl_cursor_image_hotspot_x = offsetof(struct wl_cursor_image, hotspot_x),
	goff_wl_cursor_image_hotspot_y = offsetof(struct wl_cursor_image, hotspot_y),
	goff_wl_cursor_image_delay     = offsetof(struct wl_cursor_image, delay),
};
*/
import "C"

var (
	sizeofWLInterface   = uintptr(C.sizeof_struct_wl_interface)
	sizeofWLMessage     = uintptr(C.sizeof_struct_wl_message)
	sizeofWLArray       = uintptr(C.sizeof_struct_wl_array)
	sizeofWLArgument    = uintptr(C.sizeof_union_wl_argument)
	sizeofWLCursor      = uintptr(C.sizeof_struct_wl_cursor)
	sizeofWLCursorImage = uintptr(C.sizeof_struct_wl_cursor_image)

	offsetofWLInterfaceName        = uintptr(C.goff_wl_interface_name)
	offsetofWLInterfaceVersion     = uintptr(C.goff_wl_interface_version)
	offsetofWLInterfaceMethodCount = uintptr(C.goff_wl_interface_method_count)
	offsetofWLInterfaceMethods     = uintptr(C.goff_wl_interface_methods)
	offsetofWLInterfaceEventCount  = uintptr(C.goff_wl_interface_event_count)
	offsetofWLInterfaceEvents      = uintptr(C.goff_wl_interface_events)

	offsetofWLMessageName      = uintptr(C.goff_wl_message_name)
	offsetofWLMessageSignature = uintptr(C.goff_wl_message_signature)
	offsetofWLMessageTypes     = uintptr(C.goff_wl_message_types)

	offsetofWLArraySize  = uintptr(C.goff_wl_array_size)
	offsetofWLArrayAlloc = uintptr(C.goff_wl_array_alloc)
	offsetofWLArrayData  = uintptr(C.goff_wl_array_data)

	offsetofWLCursorImageCount = uintptr(C.goff_wl_cursor_image_count)
	offsetofWLCursorImages     = uintptr(C.goff_wl_cursor_images)
	offsetofWLCursorName       = uintptr(C.goff_wl_cursor_name)

	offsetofWLCursorImageWidth    = uintptr(C.goff_wl_cursor_image_width)
	offsetofWLCursorImageHeight   = uintptr(C.goff_wl_cursor_image_height)
	offsetofWLCursorImageHotspotX = uintptr(C.goff_wl_cursor_image_hotspot_x)
	offsetofWLCursorImageHotspotY = uintptr(C.goff_wl_cursor_image_hotspot_y)
	offsetofWLCursorImageDelay    = uintptr(C.goff_wl_cursor_image_delay)
)
