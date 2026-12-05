// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"runtime"
	"unsafe"
)

// wlExtInterfaces holds the non-moving C `struct wl_interface*` pointers built
// in the anonymous mmap arena for every Wayland protocol extension we use.
type wlExtInterfaces struct {
	xdgWmBase                   uintptr
	xdgPositioner               uintptr
	xdgSurface                  uintptr
	xdgToplevel                 uintptr
	xdgPopup                    uintptr
	zxdgDecorationManagerV1     uintptr
	zxdgToplevelDecorationV1    uintptr
	wpFractionalScaleManagerV1  uintptr
	wpFractionalScaleV1         uintptr
	wpViewporter                uintptr
	wpViewport                  uintptr
	wpCursorShapeManagerV1      uintptr
	wpCursorShapeDeviceV1       uintptr
	zwpTextInputManagerV3       uintptr
	zwpTextInputV3              uintptr
	xdgActivationV1             uintptr
	xdgActivationTokenV1        uintptr
	zxdgOutputManagerV1         uintptr
	zxdgOutputV1                uintptr
	zwpRelativePointerManagerV1 uintptr
	zwpRelativePointerV1        uintptr
	zwpPointerConstraintsV1     uintptr
	zwpLockedPointerV1          uintptr
	zwpConfinedPointerV1        uintptr
	zxdgExporterV2              uintptr
	zxdgExportedV2              uintptr
}

type wlMessageSpec struct {
	name      string
	signature string
	types     []uintptr
}

func arenaWriteMessages(arena *wlArena, specs []wlMessageSpec) uintptr {
	if len(specs) == 0 {
		return 0
	}
	msgSize := unsafe.Sizeof(wlMessage{})
	msgAlign := unsafe.Alignof(wlMessage{})
	ptrSize := unsafe.Sizeof(uintptr(0))

	base := arena.alloc(uintptr(len(specs))*msgSize, msgAlign)
	msgs := unsafe.Slice((*wlMessage)(unsafe.Pointer(base)), len(specs))

	for i, spec := range specs {
		var typesPtr uintptr
		if len(spec.types) > 0 {
			typesPtr = arena.alloc(uintptr(len(spec.types))*ptrSize, ptrSize)
			dst := unsafe.Slice((*uintptr)(unsafe.Pointer(typesPtr)), len(spec.types))
			copy(dst, spec.types)
		}
		msgs[i] = wlMessage{
			name:      arena.cstr(spec.name),
			signature: arena.cstr(spec.signature),
			types:     typesPtr,
		}
	}
	return base
}

func arenaInitInterface(arena *wlArena, ifacePtr uintptr, name string, version int32, methods, events []wlMessageSpec) {
	iface := (*wlInterface)(unsafe.Pointer(ifacePtr))
	iface.name = arena.cstr(name)
	iface.version = version
	iface.methodCount = int32(len(methods))
	iface.methods = arenaWriteMessages(arena, methods)
	iface.eventCount = int32(len(events))
	iface.events = arenaWriteMessages(arena, events)
}

// buildExtensionInterfaces allocates and populates all extension wl_interface
// descriptors in arena using a two-pass layout so self- and mutually-recursive
// interface references resolve to their final non-moving C addresses.
//
// Every interface version, opcode order, signature, `since` prefix, nullable
// `?`, and `types` entry matches the official Wayland protocol XML specs.
func buildExtensionInterfaces(arena *wlArena) wlExtInterfaces {
	ifaceSize := unsafe.Sizeof(wlInterface{})
	ifaceAlign := unsafe.Alignof(wlInterface{})
	allocIface := func() uintptr {
		return arena.alloc(ifaceSize, ifaceAlign)
	}

	// Pass 1: reserve every wl_interface slot in the arena.
	ext := wlExtInterfaces{
		xdgWmBase:                   allocIface(),
		xdgPositioner:               allocIface(),
		xdgSurface:                  allocIface(),
		xdgToplevel:                 allocIface(),
		xdgPopup:                    allocIface(),
		zxdgDecorationManagerV1:     allocIface(),
		zxdgToplevelDecorationV1:    allocIface(),
		wpFractionalScaleManagerV1:  allocIface(),
		wpFractionalScaleV1:         allocIface(),
		wpViewporter:                allocIface(),
		wpViewport:                  allocIface(),
		wpCursorShapeManagerV1:      allocIface(),
		wpCursorShapeDeviceV1:       allocIface(),
		zwpTextInputManagerV3:       allocIface(),
		zwpTextInputV3:              allocIface(),
		xdgActivationV1:             allocIface(),
		xdgActivationTokenV1:        allocIface(),
		zxdgOutputManagerV1:         allocIface(),
		zxdgOutputV1:                allocIface(),
		zwpRelativePointerManagerV1: allocIface(),
		zwpRelativePointerV1:        allocIface(),
		zwpPointerConstraintsV1:     allocIface(),
		zwpLockedPointerV1:          allocIface(),
		zwpConfinedPointerV1:        allocIface(),
		zxdgExporterV2:              allocIface(),
		zxdgExportedV2:              allocIface(),
	}

	// Pass 2: populate methods, events, signatures, and type arrays.

	// 1. xdg-shell (v1..v6)
	arenaInitInterface(arena, ext.xdgWmBase, "xdg_wm_base", 6,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "create_positioner", signature: "n", types: []uintptr{ext.xdgPositioner}},
			{name: "get_xdg_surface", signature: "no", types: []uintptr{ext.xdgSurface, wlSurfaceInterface}},
			{name: "pong", signature: "u", types: []uintptr{0}},
		},
		[]wlMessageSpec{
			{name: "ping", signature: "u", types: []uintptr{0}},
		},
	)

	arenaInitInterface(arena, ext.xdgPositioner, "xdg_positioner", 6,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_size", signature: "ii", types: []uintptr{0, 0}},
			{name: "set_anchor_rect", signature: "iiii", types: []uintptr{0, 0, 0, 0}},
			{name: "set_anchor", signature: "u", types: []uintptr{0}},
			{name: "set_gravity", signature: "u", types: []uintptr{0}},
			{name: "set_constraint_adjustment", signature: "u", types: []uintptr{0}},
			{name: "set_offset", signature: "ii", types: []uintptr{0, 0}},
			{name: "set_reactive", signature: "3"},
			{name: "set_parent_size", signature: "3ii", types: []uintptr{0, 0}},
			{name: "set_parent_configure", signature: "3u", types: []uintptr{0}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.xdgSurface, "xdg_surface", 6,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_toplevel", signature: "n", types: []uintptr{ext.xdgToplevel}},
			{name: "get_popup", signature: "n?oo", types: []uintptr{ext.xdgPopup, ext.xdgSurface, ext.xdgPositioner}},
			{name: "set_window_geometry", signature: "iiii", types: []uintptr{0, 0, 0, 0}},
			{name: "ack_configure", signature: "u", types: []uintptr{0}},
		},
		[]wlMessageSpec{
			{name: "configure", signature: "u", types: []uintptr{0}},
		},
	)

	arenaInitInterface(arena, ext.xdgToplevel, "xdg_toplevel", 6,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_parent", signature: "?o", types: []uintptr{ext.xdgToplevel}},
			{name: "set_title", signature: "s", types: []uintptr{0}},
			{name: "set_app_id", signature: "s", types: []uintptr{0}},
			{name: "show_window_menu", signature: "ouii", types: []uintptr{wlSeatInterface, 0, 0, 0}},
			{name: "move", signature: "ou", types: []uintptr{wlSeatInterface, 0}},
			{name: "resize", signature: "ouu", types: []uintptr{wlSeatInterface, 0, 0}},
			{name: "set_max_size", signature: "ii", types: []uintptr{0, 0}},
			{name: "set_min_size", signature: "ii", types: []uintptr{0, 0}},
			{name: "set_maximized", signature: ""},
			{name: "unset_maximized", signature: ""},
			{name: "set_fullscreen", signature: "?o", types: []uintptr{wlOutputInterface}},
			{name: "unset_fullscreen", signature: ""},
			{name: "set_minimized", signature: ""},
		},
		[]wlMessageSpec{
			{name: "configure", signature: "iia", types: []uintptr{0, 0, 0}},
			{name: "close", signature: ""},
			{name: "configure_bounds", signature: "4ii", types: []uintptr{0, 0}},
			{name: "wm_capabilities", signature: "5a", types: []uintptr{0}},
		},
	)

	arenaInitInterface(arena, ext.xdgPopup, "xdg_popup", 6,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "grab", signature: "ou", types: []uintptr{wlSeatInterface, 0}},
			{name: "reposition", signature: "3ou", types: []uintptr{ext.xdgPositioner, 0}},
		},
		[]wlMessageSpec{
			{name: "configure", signature: "iiii", types: []uintptr{0, 0, 0, 0}},
			{name: "popup_done", signature: ""},
			{name: "repositioned", signature: "3u", types: []uintptr{0}},
		},
	)

	// 2. xdg-decoration-unstable-v1 (v1)
	arenaInitInterface(arena, ext.zxdgDecorationManagerV1, "zxdg_decoration_manager_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_toplevel_decoration", signature: "no", types: []uintptr{ext.zxdgToplevelDecorationV1, ext.xdgToplevel}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zxdgToplevelDecorationV1, "zxdg_toplevel_decoration_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_mode", signature: "u", types: []uintptr{0}},
			{name: "unset_mode", signature: ""},
		},
		[]wlMessageSpec{
			{name: "configure", signature: "u", types: []uintptr{0}},
		},
	)

	// 3. fractional-scale-v1 (v1)
	arenaInitInterface(arena, ext.wpFractionalScaleManagerV1, "wp_fractional_scale_manager_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_fractional_scale", signature: "no", types: []uintptr{ext.wpFractionalScaleV1, wlSurfaceInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.wpFractionalScaleV1, "wp_fractional_scale_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
		},
		[]wlMessageSpec{
			{name: "preferred_scale", signature: "u", types: []uintptr{0}},
		},
	)

	// 4. viewporter (v1)
	arenaInitInterface(arena, ext.wpViewporter, "wp_viewporter", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_viewport", signature: "no", types: []uintptr{ext.wpViewport, wlSurfaceInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.wpViewport, "wp_viewport", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_source", signature: "ffff", types: []uintptr{0, 0, 0, 0}},
			{name: "set_destination", signature: "ii", types: []uintptr{0, 0}},
		},
		nil,
	)

	// 5. cursor-shape-v1 (v1)
	arenaInitInterface(arena, ext.wpCursorShapeManagerV1, "wp_cursor_shape_manager_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_pointer", signature: "no", types: []uintptr{ext.wpCursorShapeDeviceV1, wlPointerInterface}},
			{name: "get_tablet_tool_v2", signature: "no", types: []uintptr{ext.wpCursorShapeDeviceV1, 0}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.wpCursorShapeDeviceV1, "wp_cursor_shape_device_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_shape", signature: "uu", types: []uintptr{0, 0}},
		},
		nil,
	)

	// 6. text-input-unstable-v3 (v1)
	arenaInitInterface(arena, ext.zwpTextInputManagerV3, "zwp_text_input_manager_v3", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_text_input", signature: "no", types: []uintptr{ext.zwpTextInputV3, wlSeatInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zwpTextInputV3, "zwp_text_input_v3", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "enable", signature: ""},
			{name: "disable", signature: ""},
			{name: "set_surrounding_text", signature: "sii", types: []uintptr{0, 0, 0}},
			{name: "set_text_change_cause", signature: "u", types: []uintptr{0}},
			{name: "set_content_type", signature: "uu", types: []uintptr{0, 0}},
			{name: "set_cursor_rectangle", signature: "iiii", types: []uintptr{0, 0, 0, 0}},
			{name: "commit", signature: ""},
		},
		[]wlMessageSpec{
			{name: "enter", signature: "o", types: []uintptr{wlSurfaceInterface}},
			{name: "leave", signature: "o", types: []uintptr{wlSurfaceInterface}},
			{name: "preedit_string", signature: "?sii", types: []uintptr{0, 0, 0}},
			{name: "commit_string", signature: "?s", types: []uintptr{0}},
			{name: "delete_surrounding_text", signature: "uu", types: []uintptr{0, 0}},
			{name: "done", signature: "u", types: []uintptr{0}},
		},
	)

	// 7. xdg-activation-v1 (v1)
	arenaInitInterface(arena, ext.xdgActivationV1, "xdg_activation_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_activation_token", signature: "n", types: []uintptr{ext.xdgActivationTokenV1}},
			{name: "activate", signature: "so", types: []uintptr{0, wlSurfaceInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.xdgActivationTokenV1, "xdg_activation_token_v1", 1,
		[]wlMessageSpec{
			{name: "set_serial", signature: "uo", types: []uintptr{0, wlSeatInterface}},
			{name: "set_app_id", signature: "s", types: []uintptr{0}},
			{name: "set_surface", signature: "o", types: []uintptr{wlSurfaceInterface}},
			{name: "commit", signature: ""},
			{name: "destroy", signature: ""},
		},
		[]wlMessageSpec{
			{name: "done", signature: "s", types: []uintptr{0}},
		},
	)

	// 8. xdg-output-unstable-v1 (v3)
	arenaInitInterface(arena, ext.zxdgOutputManagerV1, "zxdg_output_manager_v1", 3,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_xdg_output", signature: "no", types: []uintptr{ext.zxdgOutputV1, wlOutputInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zxdgOutputV1, "zxdg_output_v1", 3,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
		},
		[]wlMessageSpec{
			{name: "logical_position", signature: "ii", types: []uintptr{0, 0}},
			{name: "logical_size", signature: "ii", types: []uintptr{0, 0}},
			{name: "done", signature: ""},
			{name: "name", signature: "2s", types: []uintptr{0}},
			{name: "description", signature: "2s", types: []uintptr{0}},
		},
	)

	// 9. relative-pointer-unstable-v1 (v1)
	arenaInitInterface(arena, ext.zwpRelativePointerManagerV1, "zwp_relative_pointer_manager_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "get_relative_pointer", signature: "no", types: []uintptr{ext.zwpRelativePointerV1, wlPointerInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zwpRelativePointerV1, "zwp_relative_pointer_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
		},
		[]wlMessageSpec{
			{name: "relative_motion", signature: "uuffff", types: []uintptr{0, 0, 0, 0, 0, 0}},
		},
	)

	// 10. pointer-constraints-unstable-v1 (v1)
	arenaInitInterface(arena, ext.zwpPointerConstraintsV1, "zwp_pointer_constraints_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "lock_pointer", signature: "noo?ou", types: []uintptr{ext.zwpLockedPointerV1, wlSurfaceInterface, wlPointerInterface, wlRegionInterface, 0}},
			{name: "confine_pointer", signature: "noo?ou", types: []uintptr{ext.zwpConfinedPointerV1, wlSurfaceInterface, wlPointerInterface, wlRegionInterface, 0}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zwpLockedPointerV1, "zwp_locked_pointer_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_cursor_position_hint", signature: "ff", types: []uintptr{0, 0}},
			{name: "set_region", signature: "?o", types: []uintptr{wlRegionInterface}},
		},
		[]wlMessageSpec{
			{name: "locked", signature: ""},
			{name: "unlocked", signature: ""},
		},
	)

	arenaInitInterface(arena, ext.zwpConfinedPointerV1, "zwp_confined_pointer_v1", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "set_region", signature: "?o", types: []uintptr{wlRegionInterface}},
		},
		[]wlMessageSpec{
			{name: "confined", signature: ""},
			{name: "unconfined", signature: ""},
		},
	)

	// 11. xdg-foreign-unstable-v2 (v1)
	arenaInitInterface(arena, ext.zxdgExporterV2, "zxdg_exporter_v2", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
			{name: "export_toplevel", signature: "no", types: []uintptr{ext.zxdgExportedV2, wlSurfaceInterface}},
		},
		nil,
	)

	arenaInitInterface(arena, ext.zxdgExportedV2, "zxdg_exported_v2", 1,
		[]wlMessageSpec{
			{name: "destroy", signature: ""},
		},
		[]wlMessageSpec{
			{name: "handle", signature: "s", types: []uintptr{0}},
		},
	)

	return ext
}

// --- Core & Extension Protocol Opcodes and Constants ---

const (
	// wl_display requests
	wlDisplaySync        uint32 = 0
	wlDisplayGetRegistry uint32 = 1

	// wl_registry requests & events
	wlRegistryBind        uint32 = 0
	wlRegistryEventGlobal uint32 = 0
	wlRegistryEventRemove uint32 = 1

	// wl_callback events
	wlCallbackEventDone uint32 = 0

	// wl_compositor requests
	wlCompositorCreateSurface uint32 = 0
	wlCompositorCreateRegion  uint32 = 1

	// wl_subcompositor requests
	wlSubcompositorDestroy       uint32 = 0
	wlSubcompositorGetSubsurface uint32 = 1

	// wl_subsurface requests
	wlSubsurfaceDestroy     uint32 = 0
	wlSubsurfaceSetPosition uint32 = 1
	wlSubsurfacePlaceAbove  uint32 = 2
	wlSubsurfacePlaceBelow  uint32 = 3
	wlSubsurfaceSetSync     uint32 = 4
	wlSubsurfaceSetDesync   uint32 = 5

	// wl_shm requests, events, and pixel formats
	wlShmCreatePool     uint32 = 0
	wlShmRelease        uint32 = 1
	wlShmEventFormat    uint32 = 0
	wlShmFormatARGB8888 uint32 = 0
	wlShmFormatXRGB8888 uint32 = 1

	// wl_shm_pool requests
	wlShmPoolCreateBuffer uint32 = 0
	wlShmPoolDestroy      uint32 = 1
	wlShmPoolResize       uint32 = 2

	// wl_buffer requests & events
	wlBufferDestroy      uint32 = 0
	wlBufferEventRelease uint32 = 0

	// wl_surface requests & events
	wlSurfaceDestroy                 uint32 = 0
	wlSurfaceAttach                  uint32 = 1
	wlSurfaceDamage                  uint32 = 2
	wlSurfaceFrame                   uint32 = 3
	wlSurfaceSetOpaqueRegion         uint32 = 4
	wlSurfaceSetInputRegion          uint32 = 5
	wlSurfaceCommit                  uint32 = 6
	wlSurfaceSetBufferTransform      uint32 = 7
	wlSurfaceSetBufferScale          uint32 = 8
	wlSurfaceDamageBuffer            uint32 = 9
	wlSurfaceOffset                  uint32 = 10
	wlSurfaceEventEnter              uint32 = 0
	wlSurfaceEventLeave              uint32 = 1
	wlSurfaceEventPreferredScale     uint32 = 2
	wlSurfaceEventPreferredTransform uint32 = 3

	// wl_region requests
	wlRegionDestroy  uint32 = 0
	wlRegionAdd      uint32 = 1
	wlRegionSubtract uint32 = 2

	// wl_seat requests, events & capabilities
	wlSeatGetPointer         uint32 = 0
	wlSeatGetKeyboard        uint32 = 1
	wlSeatGetTouch           uint32 = 2
	wlSeatRelease            uint32 = 3
	wlSeatEventCapabilities  uint32 = 0
	wlSeatEventName          uint32 = 1
	wlSeatCapabilityPointer  uint32 = 1
	wlSeatCapabilityKeyboard uint32 = 2
	wlSeatCapabilityTouch    uint32 = 4

	// wl_pointer requests, events & enums
	wlPointerSetCursor            uint32 = 0
	wlPointerRelease              uint32 = 1
	wlPointerEventEnter           uint32 = 0
	wlPointerEventLeave           uint32 = 1
	wlPointerEventMotion          uint32 = 2
	wlPointerEventButton          uint32 = 3
	wlPointerEventAxis            uint32 = 4
	wlPointerEventFrame           uint32 = 5
	wlPointerEventAxisSource      uint32 = 6
	wlPointerEventAxisStop        uint32 = 7
	wlPointerEventAxisDiscrete    uint32 = 8
	wlPointerEventAxisValue120    uint32 = 9
	wlPointerEventAxisRelativeDir uint32 = 10
	wlPointerButtonStateReleased  uint32 = 0
	wlPointerButtonStatePressed   uint32 = 1
	wlPointerAxisVerticalScroll   uint32 = 0
	wlPointerAxisHorizontalScroll uint32 = 1
	wlPointerAxisSourceWheel      uint32 = 0
	wlPointerAxisSourceFinger     uint32 = 1
	wlPointerAxisSourceContinuous uint32 = 2
	wlPointerAxisSourceWheelTilt  uint32 = 3

	// wl_keyboard requests, events & enums
	wlKeyboardRelease          uint32 = 0
	wlKeyboardEventKeymap      uint32 = 0
	wlKeyboardEventEnter       uint32 = 1
	wlKeyboardEventLeave       uint32 = 2
	wlKeyboardEventKey         uint32 = 3
	wlKeyboardEventModifiers   uint32 = 4
	wlKeyboardEventRepeatInfo  uint32 = 5
	wlKeyboardKeymapFormatNone uint32 = 0
	wlKeyboardKeymapFormatXKB1 uint32 = 1
	wlKeyboardKeyStateReleased uint32 = 0
	wlKeyboardKeyStatePressed  uint32 = 1

	// wl_touch requests & events
	wlTouchRelease     uint32 = 0
	wlTouchEventDown   uint32 = 0
	wlTouchEventUp     uint32 = 1
	wlTouchEventMotion uint32 = 2
	wlTouchEventFrame  uint32 = 3
	wlTouchEventCancel uint32 = 4

	// wl_output requests, events & flags
	wlOutputRelease          uint32 = 0
	wlOutputEventGeometry    uint32 = 0
	wlOutputEventMode        uint32 = 1
	wlOutputEventDone        uint32 = 2
	wlOutputEventScale       uint32 = 3
	wlOutputEventName        uint32 = 4
	wlOutputEventDescription uint32 = 5
	wlOutputModeCurrent      uint32 = 0x1
	wlOutputModePreferred    uint32 = 0x2

	// wl_data_device_manager requests & DnD actions
	wlDataDeviceManagerCreateDataSource uint32 = 0
	wlDataDeviceManagerGetDataDevice    uint32 = 1
	wlDataDeviceManagerDndActionNone    uint32 = 0
	wlDataDeviceManagerDndActionCopy    uint32 = 1
	wlDataDeviceManagerDndActionMove    uint32 = 2
	wlDataDeviceManagerDndActionAsk     uint32 = 4

	// wl_data_device requests & events
	wlDataDeviceStartDrag      uint32 = 0
	wlDataDeviceSetSelection   uint32 = 1
	wlDataDeviceRelease        uint32 = 2
	wlDataDeviceEventDataOffer uint32 = 0
	wlDataDeviceEventEnter     uint32 = 1
	wlDataDeviceEventLeave     uint32 = 2
	wlDataDeviceEventMotion    uint32 = 3
	wlDataDeviceEventDrop      uint32 = 4
	wlDataDeviceEventSelection uint32 = 5

	// wl_data_source requests & events
	wlDataSourceOffer                 uint32 = 0
	wlDataSourceDestroy               uint32 = 1
	wlDataSourceSetActions            uint32 = 2
	wlDataSourceEventTarget           uint32 = 0
	wlDataSourceEventSend             uint32 = 1
	wlDataSourceEventCancelled        uint32 = 2
	wlDataSourceEventDndDropPerformed uint32 = 3
	wlDataSourceEventDndFinished      uint32 = 4
	wlDataSourceEventAction           uint32 = 5

	// wl_data_offer requests & events
	wlDataOfferAccept             uint32 = 0
	wlDataOfferReceive            uint32 = 1
	wlDataOfferDestroy            uint32 = 2
	wlDataOfferFinish             uint32 = 3
	wlDataOfferSetActions         uint32 = 4
	wlDataOfferEventOffer         uint32 = 0
	wlDataOfferEventSourceActions uint32 = 1
	wlDataOfferEventAction        uint32 = 2

	// xdg_wm_base requests & events
	xdgWmBaseDestroy          uint32 = 0
	xdgWmBaseCreatePositioner uint32 = 1
	xdgWmBaseGetXdgSurface    uint32 = 2
	xdgWmBasePong             uint32 = 3
	xdgWmBaseEventPing        uint32 = 0

	// xdg_surface requests & events
	xdgSurfaceDestroy           uint32 = 0
	xdgSurfaceGetToplevel       uint32 = 1
	xdgSurfaceGetPopup          uint32 = 2
	xdgSurfaceSetWindowGeometry uint32 = 3
	xdgSurfaceAckConfigure      uint32 = 4
	xdgSurfaceEventConfigure    uint32 = 0

	// xdg_toplevel requests, events & enums
	xdgToplevelDestroy              uint32 = 0
	xdgToplevelSetParent            uint32 = 1
	xdgToplevelSetTitle             uint32 = 2
	xdgToplevelSetAppID             uint32 = 3
	xdgToplevelShowWindowMenu       uint32 = 4
	xdgToplevelMove                 uint32 = 5
	xdgToplevelResize               uint32 = 6
	xdgToplevelSetMaxSize           uint32 = 7
	xdgToplevelSetMinSize           uint32 = 8
	xdgToplevelSetMaximized         uint32 = 9
	xdgToplevelUnsetMaximized       uint32 = 10
	xdgToplevelSetFullscreen        uint32 = 11
	xdgToplevelUnsetFullscreen      uint32 = 12
	xdgToplevelSetMinimized         uint32 = 13
	xdgToplevelEventConfigure       uint32 = 0
	xdgToplevelEventClose           uint32 = 1
	xdgToplevelEventConfigureBounds uint32 = 2
	xdgToplevelEventWMCapabilities  uint32 = 3

	xdgToplevelStateMaximized   uint32 = 1
	xdgToplevelStateFullscreen  uint32 = 2
	xdgToplevelStateResizing    uint32 = 3
	xdgToplevelStateActivated   uint32 = 4
	xdgToplevelStateTiledLeft   uint32 = 5
	xdgToplevelStateTiledRight  uint32 = 6
	xdgToplevelStateTiledTop    uint32 = 7
	xdgToplevelStateTiledBottom uint32 = 8
	xdgToplevelStateSuspended   uint32 = 9

	xdgToplevelResizeEdgeNone        uint32 = 0
	xdgToplevelResizeEdgeTop         uint32 = 1
	xdgToplevelResizeEdgeBottom      uint32 = 2
	xdgToplevelResizeEdgeLeft        uint32 = 4
	xdgToplevelResizeEdgeTopLeft     uint32 = 5
	xdgToplevelResizeEdgeBottomLeft  uint32 = 6
	xdgToplevelResizeEdgeRight       uint32 = 8
	xdgToplevelResizeEdgeTopRight    uint32 = 9
	xdgToplevelResizeEdgeBottomRight uint32 = 10

	xdgToplevelWMCapWindowMenu uint32 = 1
	xdgToplevelWMCapMaximize   uint32 = 2
	xdgToplevelWMCapFullscreen uint32 = 3
	xdgToplevelWMCapMinimize   uint32 = 4

	// zxdg_decoration_manager_v1 & zxdg_toplevel_decoration_v1
	zxdgDecorationManagerDestroy         uint32 = 0
	zxdgDecorationManagerGetToplevel     uint32 = 1
	zxdgToplevelDecorationDestroy        uint32 = 0
	zxdgToplevelDecorationSetMode        uint32 = 1
	zxdgToplevelDecorationUnsetMode      uint32 = 2
	zxdgToplevelDecorationEventConfigure uint32 = 0
	zxdgToplevelDecorationModeClientSide uint32 = 1
	zxdgToplevelDecorationModeServerSide uint32 = 2

	// wp_fractional_scale_manager_v1 & wp_fractional_scale_v1
	wpFractionalScaleMgrDestroy            uint32 = 0
	wpFractionalScaleMgrGetFractionalScale uint32 = 1
	wpFractionalScaleDestroy               uint32 = 0
	wpFractionalScaleEventPreferredScale   uint32 = 0

	// wp_viewporter & wp_viewport
	wpViewporterDestroy      uint32 = 0
	wpViewporterGetViewport  uint32 = 1
	wpViewportDestroy        uint32 = 0
	wpViewportSetSource      uint32 = 1
	wpViewportSetDestination uint32 = 2

	// wp_cursor_shape_manager_v1 & wp_cursor_shape_device_v1
	wpCursorShapeMgrDestroy    uint32 = 0
	wpCursorShapeMgrGetPointer uint32 = 1
	wpCursorShapeDevDestroy    uint32 = 0
	wpCursorShapeDevSetShape   uint32 = 1
	wpCursorShapeDefault       uint32 = 1
	wpCursorShapeContextMenu   uint32 = 2
	wpCursorShapeHelp          uint32 = 3
	wpCursorShapePointer       uint32 = 4
	wpCursorShapeProgress      uint32 = 5
	wpCursorShapeWait          uint32 = 6
	wpCursorShapeCell          uint32 = 7
	wpCursorShapeCrosshair     uint32 = 8
	wpCursorShapeText          uint32 = 9
	wpCursorShapeVerticalText  uint32 = 10
	wpCursorShapeAlias         uint32 = 11
	wpCursorShapeCopy          uint32 = 12
	wpCursorShapeMove          uint32 = 13
	wpCursorShapeNoDrop        uint32 = 14
	wpCursorShapeNotAllowed    uint32 = 15
	wpCursorShapeGrab          uint32 = 16
	wpCursorShapeGrabbing      uint32 = 17
	wpCursorShapeEResize       uint32 = 18
	wpCursorShapeNResize       uint32 = 19
	wpCursorShapeNEResize      uint32 = 20
	wpCursorShapeNWResize      uint32 = 21
	wpCursorShapeSResize       uint32 = 22
	wpCursorShapeSEResize      uint32 = 23
	wpCursorShapeSWResize      uint32 = 24
	wpCursorShapeWResize       uint32 = 25
	wpCursorShapeEWResize      uint32 = 26
	wpCursorShapeNSResize      uint32 = 27
	wpCursorShapeNESWResize    uint32 = 28
	wpCursorShapeNWSEResize    uint32 = 29
	wpCursorShapeColResize     uint32 = 30
	wpCursorShapeRowResize     uint32 = 31
	wpCursorShapeAllScroll     uint32 = 32
	wpCursorShapeZoomIn        uint32 = 33
	wpCursorShapeZoomOut       uint32 = 34

	// zwp_text_input_manager_v3 & zwp_text_input_v3
	zwpTextInputMgrDestroy             uint32 = 0
	zwpTextInputMgrGetTextInput        uint32 = 1
	zwpTextInputDestroy                uint32 = 0
	zwpTextInputEnable                 uint32 = 1
	zwpTextInputDisable                uint32 = 2
	zwpTextInputSetSurroundingText     uint32 = 3
	zwpTextInputSetTextChangeCause     uint32 = 4
	zwpTextInputSetContentType         uint32 = 5
	zwpTextInputSetCursorRectangle     uint32 = 6
	zwpTextInputCommit                 uint32 = 7
	zwpTextInputEventEnter             uint32 = 0
	zwpTextInputEventLeave             uint32 = 1
	zwpTextInputEventPreeditString     uint32 = 2
	zwpTextInputEventCommitString      uint32 = 3
	zwpTextInputEventDeleteSurrounding uint32 = 4
	zwpTextInputEventDone              uint32 = 5
	zwpTextInputChangeCauseInputMethod uint32 = 0
	zwpTextInputChangeCauseOther       uint32 = 1

	// xdg_activation_v1 & xdg_activation_token_v1
	xdgActivationDestroy            uint32 = 0
	xdgActivationGetActivationToken uint32 = 1
	xdgActivationActivate           uint32 = 2
	xdgActivationTokenSetSerial     uint32 = 0
	xdgActivationTokenSetAppID      uint32 = 1
	xdgActivationTokenSetSurface    uint32 = 2
	xdgActivationTokenCommit        uint32 = 3
	xdgActivationTokenDestroy       uint32 = 4
	xdgActivationTokenEventDone     uint32 = 0

	// zxdg_output_manager_v1 & zxdg_output_v1
	zxdgOutputMgrDestroy       uint32 = 0
	zxdgOutputMgrGetXdgOutput  uint32 = 1
	zxdgOutputDestroy          uint32 = 0
	zxdgOutputEventLogicalPos  uint32 = 0
	zxdgOutputEventLogicalSize uint32 = 1
	zxdgOutputEventDone        uint32 = 2
	zxdgOutputEventName        uint32 = 3
	zxdgOutputEventDescription uint32 = 4

	// zwp_relative_pointer_manager_v1 & zwp_relative_pointer_v1
	zwpRelativePointerMgrDestroy       uint32 = 0
	zwpRelativePointerMgrGetRelPointer uint32 = 1
	zwpRelativePointerDestroy          uint32 = 0
	zwpRelativePointerEventRelMotion   uint32 = 0

	// zwp_pointer_constraints_v1 & locked/confined pointer
	zwpPointerConstraintsDestroy         uint32 = 0
	zwpPointerConstraintsLockPointer     uint32 = 1
	zwpPointerConstraintsConfinePointer  uint32 = 2
	zwpPointerConstraintsLifetimeOneshot uint32 = 1
	zwpPointerConstraintsLifetimePersist uint32 = 2
	zwpLockedPointerDestroy              uint32 = 0
	zwpLockedPointerSetCursorPosHint     uint32 = 1
	zwpLockedPointerSetRegion            uint32 = 2
	zwpLockedPointerEventLocked          uint32 = 0
	zwpLockedPointerEventUnlocked        uint32 = 1
	zwpConfinedPointerDestroy            uint32 = 0
	zwpConfinedPointerSetRegion          uint32 = 1
	zwpConfinedPointerEventConfined      uint32 = 0
	zwpConfinedPointerEventUnconfined    uint32 = 1

	// zxdg_exporter_v2 & zxdg_exported_v2
	zxdgExporterV2Destroy        uint32 = 0
	zxdgExporterV2ExportToplevel uint32 = 1
	zxdgExportedV2Destroy        uint32 = 0
	zxdgExportedV2EventHandle    uint32 = 0
)

// --- GC-Safe Protocol Request Wrappers ---

func wlDisplayGetRegistryReq(display uintptr) uintptr {
	return wlMarshalConstructor(display, wlDisplayGetRegistry, wlRegistryInterface, wlArgNewID(0))
}

func wlDisplaySyncReq(display uintptr) uintptr {
	return wlMarshalConstructor(display, wlDisplaySync, wlCallbackInterface, wlArgNewID(0))
}

func wlRegistryBindReq(registry uintptr, name uint32, iface uintptr, version uint32) uintptr {
	if registry == 0 || iface == 0 {
		return 0
	}
	ifaceName := (*wlInterface)(unsafe.Pointer(iface)).name
	return wlMarshalConstructorVersioned(
		registry, wlRegistryBind, iface, version,
		wlArgUint(name), wlArgStrPtr(ifaceName), wlArgUint(version), wlArgNewID(0),
	)
}

func wlCompositorCreateSurfaceReq(compositor uintptr) uintptr {
	return wlMarshalConstructor(compositor, wlCompositorCreateSurface, wlSurfaceInterface, wlArgNewID(0))
}

func wlCompositorCreateRegionReq(compositor uintptr) uintptr {
	return wlMarshalConstructor(compositor, wlCompositorCreateRegion, wlRegionInterface, wlArgNewID(0))
}

func wlSubcompositorGetSubsurfaceReq(subcompositor, surface, parent uintptr) uintptr {
	return wlMarshalConstructor(subcompositor, wlSubcompositorGetSubsurface, wlSubsurfaceInterface,
		wlArgNewID(0), wlArgObj(surface), wlArgObj(parent))
}

func wlSubsurfaceDestroyReq(subsurface uintptr) {
	wlMarshalDestroy(subsurface, wlSubsurfaceDestroy)
}

func wlSubsurfaceSetPositionReq(subsurface uintptr, x, y int32) {
	wlMarshal(subsurface, wlSubsurfaceSetPosition, wlArgInt(x), wlArgInt(y))
}

func wlSubsurfaceSetDesyncReq(subsurface uintptr) {
	wlMarshal(subsurface, wlSubsurfaceSetDesync)
}

func wlSubsurfaceSetSyncReq(subsurface uintptr) {
	wlMarshal(subsurface, wlSubsurfaceSetSync)
}

func wlShmCreatePoolReq(shm uintptr, fd int32, size int32) uintptr {
	return wlMarshalConstructor(shm, wlShmCreatePool, wlShmPoolInterface,
		wlArgNewID(0), wlArgFD(fd), wlArgInt(size))
}

func wlShmPoolCreateBufferReq(pool uintptr, offset, width, height, stride int32, format uint32) uintptr {
	return wlMarshalConstructor(pool, wlShmPoolCreateBuffer, wlBufferInterface,
		wlArgNewID(0), wlArgInt(offset), wlArgInt(width), wlArgInt(height), wlArgInt(stride), wlArgUint(format))
}

func wlShmPoolDestroyReq(pool uintptr) {
	wlMarshalDestroy(pool, wlShmPoolDestroy)
}

func wlBufferDestroyReq(buffer uintptr) {
	wlMarshalDestroy(buffer, wlBufferDestroy)
}

func wlSurfaceDestroyReq(surface uintptr) {
	wlMarshalDestroy(surface, wlSurfaceDestroy)
}

func wlSurfaceAttachReq(surface, buffer uintptr, x, y int32) {
	wlMarshal(surface, wlSurfaceAttach, wlArgObj(buffer), wlArgInt(x), wlArgInt(y))
}

func wlSurfaceDamageReq(surface uintptr, x, y, width, height int32) {
	wlMarshal(surface, wlSurfaceDamage, wlArgInt(x), wlArgInt(y), wlArgInt(width), wlArgInt(height))
}

func wlSurfaceDamageBufferReq(surface uintptr, x, y, width, height int32) {
	if wlProxyGetVersion(surface) >= 4 {
		wlMarshal(surface, wlSurfaceDamageBuffer, wlArgInt(x), wlArgInt(y), wlArgInt(width), wlArgInt(height))
		return
	}
	wlSurfaceDamageReq(surface, x, y, width, height)
}

func wlSurfaceFrameReq(surface uintptr) uintptr {
	return wlMarshalConstructor(surface, wlSurfaceFrame, wlCallbackInterface, wlArgNewID(0))
}

func wlSurfaceSetOpaqueRegionReq(surface, region uintptr) {
	wlMarshal(surface, wlSurfaceSetOpaqueRegion, wlArgObj(region))
}

func wlSurfaceSetInputRegionReq(surface, region uintptr) {
	wlMarshal(surface, wlSurfaceSetInputRegion, wlArgObj(region))
}

func wlSurfaceCommitReq(surface uintptr) {
	wlMarshal(surface, wlSurfaceCommit)
}

func wlSurfaceSetBufferScaleReq(surface uintptr, scale int32) {
	if wlProxyGetVersion(surface) >= 3 {
		wlMarshal(surface, wlSurfaceSetBufferScale, wlArgInt(scale))
	}
}

func wlRegionDestroyReq(region uintptr) {
	wlMarshalDestroy(region, wlRegionDestroy)
}

func wlRegionAddReq(region uintptr, x, y, width, height int32) {
	wlMarshal(region, wlRegionAdd, wlArgInt(x), wlArgInt(y), wlArgInt(width), wlArgInt(height))
}

func wlSeatGetPointerReq(seat uintptr) uintptr {
	return wlMarshalConstructor(seat, wlSeatGetPointer, wlPointerInterface, wlArgNewID(0))
}

func wlSeatGetKeyboardReq(seat uintptr) uintptr {
	return wlMarshalConstructor(seat, wlSeatGetKeyboard, wlKeyboardInterface, wlArgNewID(0))
}

func wlSeatGetTouchReq(seat uintptr) uintptr {
	return wlMarshalConstructor(seat, wlSeatGetTouch, wlTouchInterface, wlArgNewID(0))
}

func wlSeatReleaseReq(seat uintptr) {
	if seat == 0 {
		return
	}
	if wlProxyGetVersion(seat) >= 5 {
		wlMarshalDestroy(seat, wlSeatRelease)
		return
	}
	wlDestroyProxy(seat)
}

func wlPointerSetCursorReq(pointer uintptr, serial uint32, surface uintptr, hotX, hotY int32) {
	wlMarshal(pointer, wlPointerSetCursor, wlArgUint(serial), wlArgObj(surface), wlArgInt(hotX), wlArgInt(hotY))
}

func wlPointerReleaseReq(pointer uintptr) {
	if pointer == 0 {
		return
	}
	if wlProxyGetVersion(pointer) >= 3 {
		wlMarshalDestroy(pointer, wlPointerRelease)
		return
	}
	wlDestroyProxy(pointer)
}

func wlKeyboardReleaseReq(keyboard uintptr) {
	if keyboard == 0 {
		return
	}
	if wlProxyGetVersion(keyboard) >= 3 {
		wlMarshalDestroy(keyboard, wlKeyboardRelease)
		return
	}
	wlDestroyProxy(keyboard)
}

func wlTouchReleaseReq(touch uintptr) {
	if touch == 0 {
		return
	}
	if wlProxyGetVersion(touch) >= 3 {
		wlMarshalDestroy(touch, wlTouchRelease)
		return
	}
	wlDestroyProxy(touch)
}

func wlOutputReleaseReq(output uintptr) {
	if output == 0 {
		return
	}
	if wlProxyGetVersion(output) >= 3 {
		wlMarshalDestroy(output, wlOutputRelease)
		return
	}
	wlDestroyProxy(output)
}

func wlDataDeviceManagerCreateSourceReq(mgr uintptr) uintptr {
	return wlMarshalConstructor(mgr, wlDataDeviceManagerCreateDataSource, wlDataSourceInterface, wlArgNewID(0))
}

func wlDataDeviceManagerGetDeviceReq(mgr, seat uintptr) uintptr {
	return wlMarshalConstructor(mgr, wlDataDeviceManagerGetDataDevice, wlDataDeviceInterface, wlArgNewID(0), wlArgObj(seat))
}

func wlDataDeviceStartDragReq(dev, source, origin, icon uintptr, serial uint32) {
	wlMarshal(dev, wlDataDeviceStartDrag, wlArgObj(source), wlArgObj(origin), wlArgObj(icon), wlArgUint(serial))
}

func wlDataDeviceSetSelectionReq(dev, source uintptr, serial uint32) {
	wlMarshal(dev, wlDataDeviceSetSelection, wlArgObj(source), wlArgUint(serial))
}

func wlDataDeviceReleaseReq(dev uintptr) {
	if dev == 0 {
		return
	}
	if wlProxyGetVersion(dev) >= 2 {
		wlMarshalDestroy(dev, wlDataDeviceRelease)
		return
	}
	wlDestroyProxy(dev)
}

func wlDataSourceOfferReq(src uintptr, mimeType string) {
	b := wlCString(mimeType)
	wlMarshal(src, wlDataSourceOffer, wlArgStr(b))
	runtime.KeepAlive(b)
}

func wlDataSourceDestroyReq(src uintptr) {
	wlMarshalDestroy(src, wlDataSourceDestroy)
}

func wlDataSourceSetActionsReq(src uintptr, dndActions uint32) {
	if wlProxyGetVersion(src) >= 3 {
		wlMarshal(src, wlDataSourceSetActions, wlArgUint(dndActions))
	}
}

func wlDataOfferAcceptReq(offer uintptr, serial uint32, mimeType string) {
	if mimeType == "" {
		wlMarshal(offer, wlDataOfferAccept, wlArgUint(serial), wlArgStrPtr(0))
		return
	}
	b := wlCString(mimeType)
	wlMarshal(offer, wlDataOfferAccept, wlArgUint(serial), wlArgStr(b))
	runtime.KeepAlive(b)
}

func wlDataOfferReceiveReq(offer uintptr, mimeType string, fd int32) {
	b := wlCString(mimeType)
	wlMarshal(offer, wlDataOfferReceive, wlArgStr(b), wlArgFD(fd))
	runtime.KeepAlive(b)
}

func wlDataOfferDestroyReq(offer uintptr) {
	wlMarshalDestroy(offer, wlDataOfferDestroy)
}

func wlDataOfferFinishReq(offer uintptr) {
	if wlProxyGetVersion(offer) >= 3 {
		wlMarshal(offer, wlDataOfferFinish)
	}
}

func wlDataOfferSetActionsReq(offer uintptr, dndActions, preferredAction uint32) {
	if wlProxyGetVersion(offer) >= 3 {
		wlMarshal(offer, wlDataOfferSetActions, wlArgUint(dndActions), wlArgUint(preferredAction))
	}
}

// xdg-shell wrappers

func xdgWmBaseDestroyReq(wmBase uintptr) {
	wlMarshalDestroy(wmBase, xdgWmBaseDestroy)
}

func xdgWmBaseGetXdgSurfaceReq(wmBase, surface uintptr) uintptr {
	return wlMarshalConstructor(wmBase, xdgWmBaseGetXdgSurface, _glfw.platformWindow.wl.ext.xdgSurface,
		wlArgNewID(0), wlArgObj(surface))
}

func xdgWmBasePongReq(wmBase uintptr, serial uint32) {
	wlMarshal(wmBase, xdgWmBasePong, wlArgUint(serial))
}

func xdgSurfaceDestroyReq(xdgSurface uintptr) {
	wlMarshalDestroy(xdgSurface, xdgSurfaceDestroy)
}

func xdgSurfaceGetToplevelReq(xdgSurface uintptr) uintptr {
	return wlMarshalConstructor(xdgSurface, xdgSurfaceGetToplevel, _glfw.platformWindow.wl.ext.xdgToplevel, wlArgNewID(0))
}

func xdgSurfaceSetWindowGeometryReq(xdgSurface uintptr, x, y, width, height int32) {
	wlMarshal(xdgSurface, xdgSurfaceSetWindowGeometry, wlArgInt(x), wlArgInt(y), wlArgInt(width), wlArgInt(height))
}

func xdgSurfaceAckConfigureReq(xdgSurface uintptr, serial uint32) {
	wlMarshal(xdgSurface, xdgSurfaceAckConfigure, wlArgUint(serial))
}

func xdgToplevelDestroyReq(toplevel uintptr) {
	wlMarshalDestroy(toplevel, xdgToplevelDestroy)
}

func xdgToplevelSetTitleReq(toplevel uintptr, title string) {
	b := wlCString(title)
	wlMarshal(toplevel, xdgToplevelSetTitle, wlArgStr(b))
	runtime.KeepAlive(b)
}

func xdgToplevelSetAppIDReq(toplevel uintptr, appID string) {
	b := wlCString(appID)
	wlMarshal(toplevel, xdgToplevelSetAppID, wlArgStr(b))
	runtime.KeepAlive(b)
}

func xdgToplevelMoveReq(toplevel, seat uintptr, serial uint32) {
	wlMarshal(toplevel, xdgToplevelMove, wlArgObj(seat), wlArgUint(serial))
}

func xdgToplevelResizeReq(toplevel, seat uintptr, serial, edges uint32) {
	wlMarshal(toplevel, xdgToplevelResize, wlArgObj(seat), wlArgUint(serial), wlArgUint(edges))
}

func xdgToplevelSetMaxSizeReq(toplevel uintptr, width, height int32) {
	wlMarshal(toplevel, xdgToplevelSetMaxSize, wlArgInt(width), wlArgInt(height))
}

func xdgToplevelSetMinSizeReq(toplevel uintptr, width, height int32) {
	wlMarshal(toplevel, xdgToplevelSetMinSize, wlArgInt(width), wlArgInt(height))
}

func xdgToplevelSetMaximizedReq(toplevel uintptr)   { wlMarshal(toplevel, xdgToplevelSetMaximized) }
func xdgToplevelUnsetMaximizedReq(toplevel uintptr) { wlMarshal(toplevel, xdgToplevelUnsetMaximized) }
func xdgToplevelSetFullscreenReq(toplevel, output uintptr) {
	wlMarshal(toplevel, xdgToplevelSetFullscreen, wlArgObj(output))
}
func xdgToplevelUnsetFullscreenReq(toplevel uintptr) { wlMarshal(toplevel, xdgToplevelUnsetFullscreen) }
func xdgToplevelSetMinimizedReq(toplevel uintptr)    { wlMarshal(toplevel, xdgToplevelSetMinimized) }

// xdg-decoration wrappers

func zxdgDecorationManagerGetToplevelReq(mgr, toplevel uintptr) uintptr {
	return wlMarshalConstructor(mgr, zxdgDecorationManagerGetToplevel, _glfw.platformWindow.wl.ext.zxdgToplevelDecorationV1,
		wlArgNewID(0), wlArgObj(toplevel))
}

func zxdgToplevelDecorationSetModeReq(dec uintptr, mode uint32) {
	wlMarshal(dec, zxdgToplevelDecorationSetMode, wlArgUint(mode))
}

func zxdgToplevelDecorationUnsetModeReq(dec uintptr) {
	wlMarshal(dec, zxdgToplevelDecorationUnsetMode)
}

func zxdgToplevelDecorationDestroyReq(dec uintptr) {
	wlMarshalDestroy(dec, zxdgToplevelDecorationDestroy)
}

// fractional-scale wrappers

func wpFractionalScaleMgrGetReq(mgr, surface uintptr) uintptr {
	return wlMarshalConstructor(mgr, wpFractionalScaleMgrGetFractionalScale, _glfw.platformWindow.wl.ext.wpFractionalScaleV1,
		wlArgNewID(0), wlArgObj(surface))
}

func wpFractionalScaleDestroyReq(fs uintptr) {
	wlMarshalDestroy(fs, wpFractionalScaleDestroy)
}

// viewporter wrappers

func wpViewporterGetViewportReq(vpMgr, surface uintptr) uintptr {
	return wlMarshalConstructor(vpMgr, wpViewporterGetViewport, _glfw.platformWindow.wl.ext.wpViewport,
		wlArgNewID(0), wlArgObj(surface))
}

func wpViewportSetDestinationReq(vp uintptr, width, height int32) {
	wlMarshal(vp, wpViewportSetDestination, wlArgInt(width), wlArgInt(height))
}

func wpViewportDestroyReq(vp uintptr) {
	wlMarshalDestroy(vp, wpViewportDestroy)
}

// cursor-shape wrappers

func wpCursorShapeMgrGetPointerReq(mgr, pointer uintptr) uintptr {
	return wlMarshalConstructor(mgr, wpCursorShapeMgrGetPointer, _glfw.platformWindow.wl.ext.wpCursorShapeDeviceV1,
		wlArgNewID(0), wlArgObj(pointer))
}

func wpCursorShapeDevSetShapeReq(dev uintptr, serial, shape uint32) {
	wlMarshal(dev, wpCursorShapeDevSetShape, wlArgUint(serial), wlArgUint(shape))
}

func wpCursorShapeDevDestroyReq(dev uintptr) {
	wlMarshalDestroy(dev, wpCursorShapeDevDestroy)
}

// text-input-unstable-v3 wrappers

func zwpTextInputMgrGetReq(mgr, seat uintptr) uintptr {
	return wlMarshalConstructor(mgr, zwpTextInputMgrGetTextInput, _glfw.platformWindow.wl.ext.zwpTextInputV3,
		wlArgNewID(0), wlArgObj(seat))
}

func zwpTextInputDestroyReq(ti uintptr) { wlMarshalDestroy(ti, zwpTextInputDestroy) }
func zwpTextInputEnableReq(ti uintptr)  { wlMarshal(ti, zwpTextInputEnable) }
func zwpTextInputDisableReq(ti uintptr) { wlMarshal(ti, zwpTextInputDisable) }
func zwpTextInputCommitReq(ti uintptr)  { wlMarshal(ti, zwpTextInputCommit) }

func zwpTextInputSetSurroundingTextReq(ti uintptr, text string, cursor, anchor int32) {
	b := wlCString(text)
	wlMarshal(ti, zwpTextInputSetSurroundingText, wlArgStr(b), wlArgInt(cursor), wlArgInt(anchor))
	runtime.KeepAlive(b)
}

func zwpTextInputSetChangeCauseReq(ti uintptr, cause uint32) {
	wlMarshal(ti, zwpTextInputSetTextChangeCause, wlArgUint(cause))
}

func zwpTextInputSetContentTypeReq(ti uintptr, hint, purpose uint32) {
	wlMarshal(ti, zwpTextInputSetContentType, wlArgUint(hint), wlArgUint(purpose))
}

func zwpTextInputSetCursorRectReq(ti uintptr, x, y, width, height int32) {
	wlMarshal(ti, zwpTextInputSetCursorRectangle, wlArgInt(x), wlArgInt(y), wlArgInt(width), wlArgInt(height))
}

// xdg-activation-v1 wrappers

func xdgActivationGetTokenReq(mgr uintptr) uintptr {
	return wlMarshalConstructor(mgr, xdgActivationGetActivationToken, _glfw.platformWindow.wl.ext.xdgActivationTokenV1, wlArgNewID(0))
}

func xdgActivationActivateReq(mgr uintptr, token string, surface uintptr) {
	b := wlCString(token)
	wlMarshal(mgr, xdgActivationActivate, wlArgStr(b), wlArgObj(surface))
	runtime.KeepAlive(b)
}

func xdgActivationTokenSetSerialReq(tok uintptr, serial uint32, seat uintptr) {
	wlMarshal(tok, xdgActivationTokenSetSerial, wlArgUint(serial), wlArgObj(seat))
}

func xdgActivationTokenSetAppIDReq(tok uintptr, appID string) {
	b := wlCString(appID)
	wlMarshal(tok, xdgActivationTokenSetAppID, wlArgStr(b))
	runtime.KeepAlive(b)
}

func xdgActivationTokenSetSurfaceReq(tok, surface uintptr) {
	wlMarshal(tok, xdgActivationTokenSetSurface, wlArgObj(surface))
}

func xdgActivationTokenCommitReq(tok uintptr)  { wlMarshal(tok, xdgActivationTokenCommit) }
func xdgActivationTokenDestroyReq(tok uintptr) { wlMarshalDestroy(tok, xdgActivationTokenDestroy) }

// xdg-output-unstable-v1 wrappers

func zxdgOutputMgrGetReq(mgr, output uintptr) uintptr {
	return wlMarshalConstructor(mgr, zxdgOutputMgrGetXdgOutput, _glfw.platformWindow.wl.ext.zxdgOutputV1,
		wlArgNewID(0), wlArgObj(output))
}

func zxdgOutputDestroyReq(out uintptr) { wlMarshalDestroy(out, zxdgOutputDestroy) }

// relative-pointer-unstable-v1 wrappers

func zwpRelativePointerMgrGetReq(mgr, pointer uintptr) uintptr {
	return wlMarshalConstructor(mgr, zwpRelativePointerMgrGetRelPointer, _glfw.platformWindow.wl.ext.zwpRelativePointerV1,
		wlArgNewID(0), wlArgObj(pointer))
}

func zwpRelativePointerDestroyReq(rp uintptr) { wlMarshalDestroy(rp, zwpRelativePointerDestroy) }

// pointer-constraints-unstable-v1 wrappers

func zwpPointerConstraintsLockReq(mgr, surface, pointer, region uintptr, lifetime uint32) uintptr {
	return wlMarshalConstructor(mgr, zwpPointerConstraintsLockPointer, _glfw.platformWindow.wl.ext.zwpLockedPointerV1,
		wlArgNewID(0), wlArgObj(surface), wlArgObj(pointer), wlArgObj(region), wlArgUint(lifetime))
}

func zwpPointerConstraintsConfineReq(mgr, surface, pointer, region uintptr, lifetime uint32) uintptr {
	return wlMarshalConstructor(mgr, zwpPointerConstraintsConfinePointer, _glfw.platformWindow.wl.ext.zwpConfinedPointerV1,
		wlArgNewID(0), wlArgObj(surface), wlArgObj(pointer), wlArgObj(region), wlArgUint(lifetime))
}

func zwpLockedPointerDestroyReq(lp uintptr) { wlMarshalDestroy(lp, zwpLockedPointerDestroy) }
func zwpLockedPointerSetCursorPosHintReq(lp uintptr, sx, sy float64) {
	wlMarshal(lp, zwpLockedPointerSetCursorPosHint, wlArgFixed(wlFloat64ToFixed(sx)), wlArgFixed(wlFloat64ToFixed(sy)))
}
func zwpConfinedPointerDestroyReq(cp uintptr) { wlMarshalDestroy(cp, zwpConfinedPointerDestroy) }

// xdg-foreign-unstable-v2 wrappers

func zxdgExporterV2DestroyReq(exp uintptr) { wlMarshalDestroy(exp, zxdgExporterV2Destroy) }

func zxdgExporterV2ExportToplevelReq(exp, surface uintptr) uintptr {
	return wlMarshalConstructor(exp, zxdgExporterV2ExportToplevel, _glfw.platformWindow.wl.ext.zxdgExportedV2,
		wlArgNewID(0), wlArgObj(surface))
}

func zxdgExportedV2DestroyReq(exported uintptr) { wlMarshalDestroy(exported, zxdgExportedV2Destroy) }
