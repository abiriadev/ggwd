// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"fmt"
	"math"
	"runtime"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// C ABI mirrors of <wayland-util.h>, <wayland-client-core.h>, and <wayland-cursor.h>.
// Verified against real C headers by wlcheck_linbsd_test.go (//go:build ggwdwlcheck && cgo).

type wlMessage struct {
	_         structs.HostLayout
	name      uintptr // const char *
	signature uintptr // const char *
	types     uintptr // const struct wl_interface **
}

type wlInterface struct {
	_           structs.HostLayout
	name        uintptr // const char *
	version     int32
	methodCount int32
	methods     uintptr // const struct wl_message *
	eventCount  int32
	events      uintptr // const struct wl_message *
}

type wlArray struct {
	_     structs.HostLayout
	size  uintptr // size_t
	alloc uintptr // size_t
	data  uintptr // void *
}

// wlArg mirrors C's `union wl_argument`. Its size and alignment match a
// pointer word on both LP64 and ILP32. Scalar 32-bit members are read and
// written at byte offset 0 so access is endian-safe on every architecture.
type wlArg struct {
	_   structs.HostLayout
	raw uintptr
}

// wlCursorImage mirrors `struct wl_cursor_image` from <wayland-cursor.h>.
type wlCursorImage struct {
	_        structs.HostLayout
	width    uint32
	height   uint32
	hotspotX uint32
	hotspotY uint32
	delay    uint32
}

// wlCursor mirrors `struct wl_cursor` from <wayland-cursor.h>.
type wlCursor struct {
	_          structs.HostLayout
	imageCount uint32
	images     uintptr // struct wl_cursor_image **
	name       uintptr // char *
}

const (
	wlMarshalFlagDestroy uint32 = 1 << 0
)

// xkbcommon constants.
const (
	xkbContextNoFlags        uint32 = 0
	xkbKeymapFormatTextV1    uint32 = 1
	xkbKeymapCompileNoFlags  uint32 = 0
	xkbStateModsDepressed    uint32 = 1 << 0
	xkbStateModsLatched      uint32 = 1 << 1
	xkbStateModsLocked       uint32 = 1 << 2
	xkbStateModsEffective    uint32 = 1 << 3
	xkbModInvalid            uint32 = 0xffffffff
	xkbComposeCompileNoFlags uint32 = 0
	xkbComposeStateNoFlags   uint32 = 0

	xkbComposeNothing   uint32 = 0
	xkbComposeComposing uint32 = 1
	xkbComposeComposed  uint32 = 2
	xkbComposeCancelled uint32 = 3
)

// Endian-safe wlArg constructors.

func wlArgInt(v int32) wlArg {
	var a wlArg
	*(*int32)(unsafe.Pointer(&a)) = v
	return a
}

func wlArgUint(v uint32) wlArg {
	var a wlArg
	*(*uint32)(unsafe.Pointer(&a)) = v
	return a
}

func wlArgFixed(v int32) wlArg {
	return wlArgInt(v)
}

func wlArgFD(fd int32) wlArg {
	return wlArgInt(fd)
}

func wlArgNewID(id uint32) wlArg {
	return wlArgUint(id)
}

func wlArgObj(proxy uintptr) wlArg {
	return wlArg{raw: proxy}
}

func wlArgStrPtr(p uintptr) wlArg {
	return wlArg{raw: p}
}

// wlArgStr creates a string wlArg pointing to NUL-terminated b (or NULL if empty).
// Callers MUST keep b alive across the wl_proxy_marshal_array_flags call.
func wlArgStr(b []byte) wlArg {
	if len(b) == 0 {
		return wlArg{raw: 0}
	}
	return wlArg{raw: uintptr(unsafe.Pointer(&b[0]))}
}

// wlArgArray creates an array wlArg pointing to arr.
// Callers MUST keep arr (and its backing buffer) alive across the marshal call.
func wlArgArray(arr *wlArray) wlArg {
	return wlArg{raw: uintptr(unsafe.Pointer(arr))}
}

// Endian-safe wlArg readers (for event handlers).

func (a wlArg) Int32() int32   { return *(*int32)(unsafe.Pointer(&a)) }
func (a wlArg) Uint32() uint32 { return *(*uint32)(unsafe.Pointer(&a)) }
func (a wlArg) Fixed() int32   { return *(*int32)(unsafe.Pointer(&a)) }
func (a wlArg) FD() int32      { return *(*int32)(unsafe.Pointer(&a)) }
func (a wlArg) NewID() uint32  { return *(*uint32)(unsafe.Pointer(&a)) }

// Object returns the wl_proxy* pointer (also used for server-created new_id
// arguments in incoming events such as wl_data_device.data_offer).
func (a wlArg) Object() uintptr    { return a.raw }
func (a wlArg) StringPtr() uintptr { return a.raw }
func (a wlArg) String() string     { return goString(a.raw) }
func (a wlArg) FixedFloat64() float64 {
	return wlFixedToFloat64(a.Fixed())
}

// Array returns a copied byte slice of the wl_array contents, or nil if empty.
func (a wlArg) Array() []byte {
	if a.raw == 0 {
		return nil
	}
	arr := (*wlArray)(unsafe.Pointer(a.raw))
	if arr.size == 0 || arr.data == 0 {
		return nil
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(arr.data)), arr.size)
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

// ArrayUint32 decodes a wl_array of native-endian uint32 elements (such as
// xdg_toplevel.configure states or wl_keyboard.enter keys).
func (a wlArg) ArrayUint32() []uint32 {
	if a.raw == 0 {
		return nil
	}
	arr := (*wlArray)(unsafe.Pointer(a.raw))
	if arr.size < 4 || arr.data == 0 {
		return nil
	}
	n := arr.size / 4
	src := unsafe.Slice((*uint32)(unsafe.Pointer(arr.data)), n)
	out := make([]uint32, n)
	copy(out, src)
	return out
}

// ForEachUint32 iterates a wl_array of native-endian uint32 elements without
// allocating a Go slice copy.
func (a wlArg) ForEachUint32(fn func(uint32)) {
	if a.raw == 0 {
		return
	}
	arr := (*wlArray)(unsafe.Pointer(a.raw))
	if arr.size < 4 || arr.data == 0 {
		return
	}
	src := unsafe.Slice((*uint32)(unsafe.Pointer(arr.data)), arr.size/4)
	for _, v := range src {
		fn(v)
	}
}

// wlFixedToFloat64 converts a Wayland 24.8 signed fixed-point value to float64.
func wlFixedToFloat64(f int32) float64 {
	return float64(f) / 256.0
}

// wlFloat64ToFixed converts a float64 to a Wayland 24.8 signed fixed-point value.
func wlFloat64ToFixed(v float64) int32 {
	return int32(math.Round(v * 256.0))
}

// wlCString returns a NUL-terminated byte slice for s.
func wlCString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// wlArena manages an anonymous read/write mmap region outside the Go heap for
// static extension wl_interface/wl_message/types tables and NUL strings.
// Keeping these C-visible descriptors in non-Go memory prevents the Go garbage
// collector from ever moving or freeing them while libwayland-client holds
// pointers to them.
type wlArena struct {
	buf []byte
	off uintptr
}

func newWLArena(size int) (*wlArena, error) {
	ps := unix.Getpagesize()
	if ps <= 0 {
		ps = 4096
	}
	allocSize := (size + ps - 1) &^ (ps - 1)
	if allocSize == 0 {
		allocSize = ps
	}
	buf, err := unix.Mmap(-1, 0, allocSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		return nil, fmt.Errorf("glfw: wayland: mmap protocol arena failed: %w", err)
	}
	return &wlArena{buf: buf}, nil
}

func (a *wlArena) base() uintptr {
	if a == nil || len(a.buf) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&a.buf[0]))
}

func (a *wlArena) alloc(size, align uintptr) uintptr {
	if align == 0 {
		align = 1
	}
	off := (a.off + align - 1) &^ (align - 1)
	if off+size > uintptr(len(a.buf)) {
		panic("glfw: wayland: protocol mmap arena exhausted")
	}
	ptr := a.base() + off
	a.off = off + size
	return ptr
}

func (a *wlArena) cstr(s string) uintptr {
	n := uintptr(len(s) + 1)
	ptr := a.alloc(n, 1)
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n)
	copy(dst, s)
	dst[len(s)] = 0
	return ptr
}

func (a *wlArena) free() {
	if a == nil || len(a.buf) == 0 {
		return
	}
	_ = unix.Munmap(a.buf)
	a.buf = nil
	a.off = 0
}

// Dynamic library handles and function pointers.
var (
	libWaylandClient uintptr
	libWaylandEGL    uintptr
	libXKBCommon     uintptr
	libWaylandCursor uintptr

	// libwayland-client.so.0 functions.
	wlDisplayConnect          func(name uintptr) uintptr
	wlDisplayDisconnect       func(display uintptr)
	wlDisplayGetFD            func(display uintptr) int32
	wlDisplayDispatch         func(display uintptr) int32
	wlDisplayDispatchPending  func(display uintptr) int32
	wlDisplayPrepareRead      func(display uintptr) int32
	wlDisplayReadEvents       func(display uintptr) int32
	wlDisplayCancelRead       func(display uintptr)
	wlDisplayFlush            func(display uintptr) int32
	wlDisplayRoundtrip        func(display uintptr) int32
	wlDisplayGetError         func(display uintptr) int32
	wlDisplayGetProtocolError func(display uintptr, iface *uintptr, id *uint32) uint32
	wlProxyMarshalArrayFlags  func(proxy uintptr, opcode uint32, iface uintptr, version uint32, flags uint32, args *wlArg) uintptr
	wlProxyAddDispatcher      func(proxy uintptr, dispatcher uintptr, dispatcherData uintptr, data uintptr) int32
	wlProxyDestroy            func(proxy uintptr)
	wlProxyGetVersion         func(proxy uintptr) uint32
	wlProxyGetID              func(proxy uintptr) uint32
	wlProxySetUserData        func(proxy uintptr, data uintptr)
	wlProxyGetUserData        func(proxy uintptr) uintptr

	// Core 20 wl_*_interface data symbols from libwayland-client.so.0.
	wlDisplayInterface           uintptr
	wlRegistryInterface          uintptr
	wlCallbackInterface          uintptr
	wlCompositorInterface        uintptr
	wlSubcompositorInterface     uintptr
	wlSubsurfaceInterface        uintptr
	wlShmInterface               uintptr
	wlShmPoolInterface           uintptr
	wlBufferInterface            uintptr
	wlSurfaceInterface           uintptr
	wlRegionInterface            uintptr
	wlSeatInterface              uintptr
	wlPointerInterface           uintptr
	wlKeyboardInterface          uintptr
	wlTouchInterface             uintptr
	wlOutputInterface            uintptr
	wlDataDeviceManagerInterface uintptr
	wlDataDeviceInterface        uintptr
	wlDataSourceInterface        uintptr
	wlDataOfferInterface         uintptr

	// libwayland-egl.so.1 functions.
	wlEGLWindowCreate          func(surface uintptr, width, height int32) uintptr
	wlEGLWindowDestroy         func(eglWindow uintptr)
	wlEGLWindowResize          func(eglWindow uintptr, width, height, dx, dy int32)
	wlEGLWindowGetAttachedSize func(eglWindow uintptr, width, height *int32)

	// libxkbcommon.so.0 functions.
	xkbContextNew                func(flags uint32) uintptr
	xkbContextUnref              func(ctx uintptr)
	xkbKeymapNewFromString       func(ctx uintptr, str uintptr, format uint32, flags uint32) uintptr
	xkbKeymapNewFromBuffer       func(ctx uintptr, buf uintptr, length uintptr, format uint32, flags uint32) uintptr
	xkbKeymapUnref               func(keymap uintptr)
	xkbKeymapModGetIndex         func(keymap uintptr, name string) uint32
	xkbKeymapKeyRepeats          func(keymap uintptr, key uint32) int32
	xkbKeymapKeyGetSymsByLevel   func(keymap uintptr, key uint32, layout uint32, level uint32, symsOut *uintptr) int32
	xkbStateNew                  func(keymap uintptr) uintptr
	xkbStateUnref                func(state uintptr)
	xkbStateKeyGetOneSym         func(state uintptr, key uint32) uint32
	xkbStateKeyGetUTF8           func(state uintptr, key uint32, buf *byte, size uintptr) int32
	xkbStateKeyGetUTF32          func(state uintptr, key uint32) uint32
	xkbStateUpdateMask           func(state uintptr, depressedMods, latchedMods, lockedMods, depressedLayout, latchedLayout, lockedLayout uint32) uint32
	xkbStateModIndexIsActive     func(state uintptr, idx uint32, typ uint32) int32
	xkbStateKeyGetLayout         func(state uintptr, key uint32) uint32
	xkbKeysymToUTF32             func(keysym uint32) uint32
	xkbKeysymToUTF8              func(keysym uint32, buf *byte, size uintptr) int32
	xkbComposeTableNewFromLocale func(ctx uintptr, locale string, flags uint32) uintptr
	xkbComposeTableUnref         func(table uintptr)
	xkbComposeStateNew           func(table uintptr, flags uint32) uintptr
	xkbComposeStateUnref         func(state uintptr)
	xkbComposeStateFeed          func(state uintptr, keysym uint32) uint32
	xkbComposeStateReset         func(state uintptr)
	xkbComposeStateGetStatus     func(state uintptr) uint32
	xkbComposeStateGetOneSym     func(state uintptr) uint32
	xkbComposeStateGetUTF8       func(state uintptr, buf *byte, size uintptr) int32

	// Optional libwayland-cursor.so.0 functions.
	wlCursorThemeLoad      func(name uintptr, size int32, shm uintptr) uintptr
	wlCursorThemeDestroy   func(theme uintptr)
	wlCursorThemeGetCursor func(theme uintptr, name string) uintptr
	wlCursorImageGetBuffer func(image uintptr) uintptr

	// libc errno accessor (__errno_location on Linux, __error on FreeBSD, __errno on NetBSD).
	wlErrnoLocation func() uintptr

	wlDispatcherOnce sync.Once
	wlDispatcherCB   uintptr
)

func openWLLibrary(names ...string) (uintptr, error) {
	var firstErr error
	for _, name := range names {
		lib, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err == nil {
			return lib, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return 0, fmt.Errorf("glfw: wayland: failed to load %v: %w", names, firstErr)
}

func initWLErrno() error {
	if wlErrnoLocation != nil {
		return nil
	}
	var candidates []string
	switch runtime.GOOS {
	case "freebsd":
		candidates = []string{"__error", "__errno_location", "__errno"}
	case "netbsd":
		candidates = []string{"__errno", "__error", "__errno_location"}
	default:
		candidates = []string{"__errno_location", "__error", "__errno"}
	}
	for _, sym := range candidates {
		if ptr, err := purego.Dlsym(purego.RTLD_DEFAULT, sym); err == nil && ptr != 0 {
			purego.RegisterFunc(&wlErrnoLocation, ptr)
			return nil
		}
	}
	return fmt.Errorf("glfw: wayland: failed to resolve libc errno accessor %v: %w", candidates, PlatformError)
}

// wlErrno reads the thread-local C errno value set by libwayland-client.
func wlErrno() unix.Errno {
	if wlErrnoLocation == nil {
		return 0
	}
	p := wlErrnoLocation()
	if p == 0 {
		return 0
	}
	return unix.Errno(*(*int32)(unsafe.Pointer(p)))
}

// initLibWayland loads libwayland-client.so.0, libxkbcommon.so.0, libc errno,
// and optionally libwayland-cursor.so.0, and resolves the 20 core Wayland
// interface symbols.
func initLibWayland() error {
	if err := initWLErrno(); err != nil {
		return err
	}

	if libWaylandClient == 0 {
		lib, err := openWLLibrary("libwayland-client.so.0", "libwayland-client.so")
		if err != nil {
			return fmt.Errorf("%v: %w", err, PlatformError)
		}

		// Require libwayland >= 1.20 for wl_proxy_marshal_array_flags.
		if _, err := purego.Dlsym(lib, "wl_proxy_marshal_array_flags"); err != nil {
			return fmt.Errorf("glfw: wayland: libwayland-client >= 1.20 required (missing wl_proxy_marshal_array_flags): %w", PlatformError)
		}

		purego.RegisterLibFunc(&wlDisplayConnect, lib, "wl_display_connect")
		purego.RegisterLibFunc(&wlDisplayDisconnect, lib, "wl_display_disconnect")
		purego.RegisterLibFunc(&wlDisplayGetFD, lib, "wl_display_get_fd")
		purego.RegisterLibFunc(&wlDisplayDispatch, lib, "wl_display_dispatch")
		purego.RegisterLibFunc(&wlDisplayDispatchPending, lib, "wl_display_dispatch_pending")
		purego.RegisterLibFunc(&wlDisplayPrepareRead, lib, "wl_display_prepare_read")
		purego.RegisterLibFunc(&wlDisplayReadEvents, lib, "wl_display_read_events")
		purego.RegisterLibFunc(&wlDisplayCancelRead, lib, "wl_display_cancel_read")
		purego.RegisterLibFunc(&wlDisplayFlush, lib, "wl_display_flush")
		purego.RegisterLibFunc(&wlDisplayRoundtrip, lib, "wl_display_roundtrip")
		purego.RegisterLibFunc(&wlDisplayGetError, lib, "wl_display_get_error")
		purego.RegisterLibFunc(&wlDisplayGetProtocolError, lib, "wl_display_get_protocol_error")
		purego.RegisterLibFunc(&wlProxyMarshalArrayFlags, lib, "wl_proxy_marshal_array_flags")
		purego.RegisterLibFunc(&wlProxyAddDispatcher, lib, "wl_proxy_add_dispatcher")
		purego.RegisterLibFunc(&wlProxyDestroy, lib, "wl_proxy_destroy")
		purego.RegisterLibFunc(&wlProxyGetVersion, lib, "wl_proxy_get_version")
		purego.RegisterLibFunc(&wlProxyGetID, lib, "wl_proxy_get_id")
		purego.RegisterLibFunc(&wlProxySetUserData, lib, "wl_proxy_set_user_data")
		purego.RegisterLibFunc(&wlProxyGetUserData, lib, "wl_proxy_get_user_data")

		coreIfaces := []struct {
			dst *uintptr
			sym string
		}{
			{&wlDisplayInterface, "wl_display_interface"},
			{&wlRegistryInterface, "wl_registry_interface"},
			{&wlCallbackInterface, "wl_callback_interface"},
			{&wlCompositorInterface, "wl_compositor_interface"},
			{&wlSubcompositorInterface, "wl_subcompositor_interface"},
			{&wlSubsurfaceInterface, "wl_subsurface_interface"},
			{&wlShmInterface, "wl_shm_interface"},
			{&wlShmPoolInterface, "wl_shm_pool_interface"},
			{&wlBufferInterface, "wl_buffer_interface"},
			{&wlSurfaceInterface, "wl_surface_interface"},
			{&wlRegionInterface, "wl_region_interface"},
			{&wlSeatInterface, "wl_seat_interface"},
			{&wlPointerInterface, "wl_pointer_interface"},
			{&wlKeyboardInterface, "wl_keyboard_interface"},
			{&wlTouchInterface, "wl_touch_interface"},
			{&wlOutputInterface, "wl_output_interface"},
			{&wlDataDeviceManagerInterface, "wl_data_device_manager_interface"},
			{&wlDataDeviceInterface, "wl_data_device_interface"},
			{&wlDataSourceInterface, "wl_data_source_interface"},
			{&wlDataOfferInterface, "wl_data_offer_interface"},
		}
		for _, item := range coreIfaces {
			ptr, err := purego.Dlsym(lib, item.sym)
			if err != nil {
				return fmt.Errorf("glfw: wayland: missing symbol %s: %w", item.sym, PlatformError)
			}
			*item.dst = ptr
		}

		libWaylandClient = lib
	}

	if err := initLibXKBCommon(); err != nil {
		return err
	}

	// libwayland-cursor is optional (wp_cursor_shape_v1 is preferred).
	_ = initLibWaylandCursor()

	wlDispatcherOnce.Do(func() {
		wlDispatcherCB = purego.NewCallback(wlGlobalDispatcher)
	})
	_glfw.platformWindow.wl.dispatcherCB = wlDispatcherCB

	return nil
}

// initLibWaylandEGL loads libwayland-egl.so.1 for Wayland EGL surfaces.
func initLibWaylandEGL() error {
	if libWaylandEGL != 0 {
		return nil
	}
	lib, err := openWLLibrary("libwayland-egl.so.1", "libwayland-egl.so")
	if err != nil {
		return fmt.Errorf("%v: %w", err, APIUnavailable)
	}
	purego.RegisterLibFunc(&wlEGLWindowCreate, lib, "wl_egl_window_create")
	purego.RegisterLibFunc(&wlEGLWindowDestroy, lib, "wl_egl_window_destroy")
	purego.RegisterLibFunc(&wlEGLWindowResize, lib, "wl_egl_window_resize")
	purego.RegisterLibFunc(&wlEGLWindowGetAttachedSize, lib, "wl_egl_window_get_attached_size")
	libWaylandEGL = lib
	return nil
}

// initLibXKBCommon loads libxkbcommon.so.0 and registers keyboard & compose entry points.
func initLibXKBCommon() error {
	if libXKBCommon != 0 {
		return nil
	}
	lib, err := openWLLibrary("libxkbcommon.so.0", "libxkbcommon.so")
	if err != nil {
		return fmt.Errorf("%v: %w", err, PlatformError)
	}
	purego.RegisterLibFunc(&xkbContextNew, lib, "xkb_context_new")
	purego.RegisterLibFunc(&xkbContextUnref, lib, "xkb_context_unref")
	purego.RegisterLibFunc(&xkbKeymapNewFromString, lib, "xkb_keymap_new_from_string")
	if _, err := purego.Dlsym(lib, "xkb_keymap_new_from_buffer"); err == nil {
		purego.RegisterLibFunc(&xkbKeymapNewFromBuffer, lib, "xkb_keymap_new_from_buffer")
	}
	purego.RegisterLibFunc(&xkbKeymapUnref, lib, "xkb_keymap_unref")
	purego.RegisterLibFunc(&xkbKeymapModGetIndex, lib, "xkb_keymap_mod_get_index")
	purego.RegisterLibFunc(&xkbKeymapKeyRepeats, lib, "xkb_keymap_key_repeats")
	purego.RegisterLibFunc(&xkbKeymapKeyGetSymsByLevel, lib, "xkb_keymap_key_get_syms_by_level")
	purego.RegisterLibFunc(&xkbStateNew, lib, "xkb_state_new")
	purego.RegisterLibFunc(&xkbStateUnref, lib, "xkb_state_unref")
	purego.RegisterLibFunc(&xkbStateKeyGetOneSym, lib, "xkb_state_key_get_one_sym")
	purego.RegisterLibFunc(&xkbStateKeyGetUTF8, lib, "xkb_state_key_get_utf8")
	purego.RegisterLibFunc(&xkbStateKeyGetUTF32, lib, "xkb_state_key_get_utf32")
	purego.RegisterLibFunc(&xkbStateUpdateMask, lib, "xkb_state_update_mask")
	purego.RegisterLibFunc(&xkbStateModIndexIsActive, lib, "xkb_state_mod_index_is_active")
	purego.RegisterLibFunc(&xkbStateKeyGetLayout, lib, "xkb_state_key_get_layout")
	purego.RegisterLibFunc(&xkbKeysymToUTF32, lib, "xkb_keysym_to_utf32")
	purego.RegisterLibFunc(&xkbKeysymToUTF8, lib, "xkb_keysym_to_utf8")

	// Compose APIs (present in libxkbcommon >= 0.5.0).
	if _, err := purego.Dlsym(lib, "xkb_compose_table_new_from_locale"); err == nil {
		purego.RegisterLibFunc(&xkbComposeTableNewFromLocale, lib, "xkb_compose_table_new_from_locale")
		purego.RegisterLibFunc(&xkbComposeTableUnref, lib, "xkb_compose_table_unref")
		purego.RegisterLibFunc(&xkbComposeStateNew, lib, "xkb_compose_state_new")
		purego.RegisterLibFunc(&xkbComposeStateUnref, lib, "xkb_compose_state_unref")
		purego.RegisterLibFunc(&xkbComposeStateFeed, lib, "xkb_compose_state_feed")
		purego.RegisterLibFunc(&xkbComposeStateReset, lib, "xkb_compose_state_reset")
		purego.RegisterLibFunc(&xkbComposeStateGetStatus, lib, "xkb_compose_state_get_status")
		purego.RegisterLibFunc(&xkbComposeStateGetOneSym, lib, "xkb_compose_state_get_one_sym")
		purego.RegisterLibFunc(&xkbComposeStateGetUTF8, lib, "xkb_compose_state_get_utf8")
	}

	libXKBCommon = lib
	return nil
}

// initLibWaylandCursor optionally loads libwayland-cursor.so.0 for fallback cursor themes.
func initLibWaylandCursor() error {
	if libWaylandCursor != 0 {
		return nil
	}
	lib, err := openWLLibrary("libwayland-cursor.so.0", "libwayland-cursor.so")
	if err != nil {
		return err
	}
	purego.RegisterLibFunc(&wlCursorThemeLoad, lib, "wl_cursor_theme_load")
	purego.RegisterLibFunc(&wlCursorThemeDestroy, lib, "wl_cursor_theme_destroy")
	purego.RegisterLibFunc(&wlCursorThemeGetCursor, lib, "wl_cursor_theme_get_cursor")
	purego.RegisterLibFunc(&wlCursorImageGetBuffer, lib, "wl_cursor_image_get_buffer")
	libWaylandCursor = lib
	return nil
}

// Single purego.NewCallback Wayland event dispatcher.

// wlMessageArgCount counts the number of arguments described by msg.signature.
func wlMessageArgCount(msg uintptr) int {
	if msg == 0 {
		return 0
	}
	m := (*wlMessage)(unsafe.Pointer(msg))
	if m.signature == 0 {
		return 0
	}
	count := 0
	for p := m.signature; ; p++ {
		c := *(*byte)(unsafe.Pointer(p))
		if c == 0 {
			break
		}
		switch c {
		case 'i', 'u', 'f', 's', 'o', 'n', 'a', 'h':
			count++
		}
	}
	return count
}

// wlCloseUnhandledFDs closes any file descriptor ('h') arguments in an event
// that has no registered Go handler, preventing FD leaks.
func wlCloseUnhandledFDs(msg, args uintptr) {
	if msg == 0 || args == 0 {
		return
	}
	m := (*wlMessage)(unsafe.Pointer(msg))
	if m.signature == 0 {
		return
	}
	idx := 0
	for p := m.signature; ; p++ {
		c := *(*byte)(unsafe.Pointer(p))
		if c == 0 {
			break
		}
		switch c {
		case 'h':
			arg := *(*wlArg)(unsafe.Pointer(args + uintptr(idx)*unsafe.Sizeof(wlArg{})))
			if fd := int(arg.FD()); fd >= 0 {
				_ = unix.Close(fd)
			}
			idx++
		case 'i', 'u', 'f', 's', 'o', 'n', 'a':
			idx++
		}
	}
}

// wlGlobalDispatcher is the single C-callable wl_dispatcher_func_t trampoline.
// It masks opcode to uint32, routes events through the Go proxy map, closes FDs
// on unhandled events, and recovers panics so they never cross the C ABI boundary.
func wlGlobalDispatcher(impl, target, opcode, msg, args uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			if _glfw.platformWindow.wl.dispatchErr == nil {
				_glfw.platformWindow.wl.dispatchErr = fmt.Errorf("glfw: wayland: panic in event dispatcher: %v", r)
			}
			ret = 0
		}
	}()

	op := uint32(opcode)
	handler := _glfw.platformWindow.wl.dispatchers[target]
	if handler == nil {
		wlCloseUnhandledFDs(msg, args)
		return 0
	}

	var argSlice []wlArg
	if msg != 0 && args != 0 {
		counts := _glfw.platformWindow.wl.msgArgCounts
		n, ok := counts[msg]
		if !ok {
			n = wlMessageArgCount(msg)
			if counts == nil {
				counts = map[uintptr]int{}
				_glfw.platformWindow.wl.msgArgCounts = counts
			}
			counts[msg] = n
		}
		if n > 0 {
			argSlice = unsafe.Slice((*wlArg)(unsafe.Pointer(args)), n)
		}
	}
	handler(target, op, argSlice)
	return 0
}

// wlTakeDispatchErr returns and clears any error captured inside wlGlobalDispatcher.
func wlTakeDispatchErr() error {
	err := _glfw.platformWindow.wl.dispatchErr
	_glfw.platformWindow.wl.dispatchErr = nil
	return err
}

// wlAddDispatcher registers handler for proxy with libwayland-client.
func wlAddDispatcher(proxy uintptr, handler wlEventHandler) error {
	if proxy == 0 {
		return nil
	}
	if _glfw.platformWindow.wl.dispatchers == nil {
		_glfw.platformWindow.wl.dispatchers = map[uintptr]wlEventHandler{}
	}
	_glfw.platformWindow.wl.dispatchers[proxy] = handler
	if rc := wlProxyAddDispatcher(proxy, _glfw.platformWindow.wl.dispatcherCB, 0, 0); rc < 0 {
		delete(_glfw.platformWindow.wl.dispatchers, proxy)
		return fmt.Errorf("glfw: wayland: wl_proxy_add_dispatcher failed: %w", PlatformError)
	}
	return nil
}

// wlRemoveDispatcher unregisters handler for proxy without destroying the proxy.
func wlRemoveDispatcher(proxy uintptr) {
	if proxy == 0 {
		return
	}
	delete(_glfw.platformWindow.wl.dispatchers, proxy)
}

// wlDestroyProxy unregisters handler and calls wl_proxy_destroy.
func wlDestroyProxy(proxy uintptr) {
	if proxy == 0 {
		return
	}
	delete(_glfw.platformWindow.wl.dispatchers, proxy)
	wlProxyDestroy(proxy)
}

// Low-level marshal helpers built on wl_proxy_marshal_array_flags.

func wlMarshal(proxy uintptr, opcode uint32, args ...wlArg) {
	if proxy == 0 {
		return
	}
	var argPtr *wlArg
	if len(args) > 0 {
		argPtr = &args[0]
	}
	wlProxyMarshalArrayFlags(proxy, opcode, 0, wlProxyGetVersion(proxy), 0, argPtr)
}

func wlMarshalDestroy(proxy uintptr, opcode uint32, args ...wlArg) {
	if proxy == 0 {
		return
	}
	delete(_glfw.platformWindow.wl.dispatchers, proxy)
	var argPtr *wlArg
	if len(args) > 0 {
		argPtr = &args[0]
	}
	wlProxyMarshalArrayFlags(proxy, opcode, 0, wlProxyGetVersion(proxy), wlMarshalFlagDestroy, argPtr)
}

func wlMarshalConstructor(proxy uintptr, opcode uint32, iface uintptr, args ...wlArg) uintptr {
	if proxy == 0 {
		return 0
	}
	var argPtr *wlArg
	if len(args) > 0 {
		argPtr = &args[0]
	}
	return wlProxyMarshalArrayFlags(proxy, opcode, iface, wlProxyGetVersion(proxy), 0, argPtr)
}

func wlMarshalConstructorVersioned(proxy uintptr, opcode uint32, iface uintptr, version uint32, args ...wlArg) uintptr {
	if proxy == 0 {
		return 0
	}
	var argPtr *wlArg
	if len(args) > 0 {
		argPtr = &args[0]
	}
	return wlProxyMarshalArrayFlags(proxy, opcode, iface, version, 0, argPtr)
}
