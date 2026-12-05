// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"fmt"
	"os"
	"strconv"
	"unsafe"
)

const (
	wlProtocolArenaSize = 65536

	wlSupportedCompositorVersion      uint32 = 6
	wlSupportedShmVersion             uint32 = 1
	wlSupportedSubcompositorVersion   uint32 = 1
	wlSupportedDataDeviceMgrVersion   uint32 = 3
	wlSupportedOutputVersion          uint32 = 4
	wlSupportedSeatVersion            uint32 = 8
	wlSupportedXdgWmBaseVersion       uint32 = 6
	wlSupportedDecorationMgrVersion   uint32 = 1
	wlSupportedFractionalScaleVersion uint32 = 1
	wlSupportedViewporterVersion      uint32 = 1
	wlSupportedCursorShapeVersion     uint32 = 1
	wlSupportedTextInputVersion       uint32 = 1
	wlSupportedActivationVersion      uint32 = 1
	wlSupportedXdgOutputMgrVersion    uint32 = 3
	wlSupportedRelPointerMgrVersion   uint32 = 1
	wlSupportedPtrConstraintsVersion  uint32 = 1
	wlSupportedXdgExporterV2Version   uint32 = 1
)

// wlNegotiateVersion returns the safe bind version:
// min(serverVersion, ifaceVersion, supportedVersion).
func wlNegotiateVersion(serverVersion, ifaceVersion, supportedVersion uint32) uint32 {
	v := serverVersion
	if ifaceVersion < v {
		v = ifaceVersion
	}
	if supportedVersion < v {
		v = supportedVersion
	}
	return v
}

func wlInterfaceVersion(iface uintptr) uint32 {
	if iface == 0 {
		return 0
	}
	v := (*wlInterface)(unsafe.Pointer(iface)).version
	if v <= 0 {
		return 0
	}
	return uint32(v)
}

func wlBindGlobal(name, serverVersion uint32, iface uintptr, supportedMax uint32) (uintptr, uint32) {
	v := wlNegotiateVersion(serverVersion, wlInterfaceVersion(iface), supportedMax)
	if v == 0 {
		return 0, 0
	}
	proxy := wlRegistryBindReq(_glfw.platformWindow.wl.registry, name, iface, v)
	if proxy == 0 {
		return 0, 0
	}
	return proxy, v
}

// wlLoadLibraries loads libwayland-client (and its 20 core wl_*_interface
// symbols), libxkbcommon, and optionally libwayland-cursor. libwayland-egl is
// loaded lazily on EGL context creation so Vulkan-only environments do not
// fail when libwayland-egl is absent.
func wlLoadLibraries() error {
	return initLibWayland()
}

func wlHandleXdgWmBaseEvent(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode == xdgWmBaseEventPing && len(args) >= 1 {
		xdgWmBasePongReq(proxy, args[0].Uint32())
	}
}

func wlHandleRegistryEvent(proxy uintptr, opcode uint32, args []wlArg) {
	wl := &_glfw.platformWindow.wl

	switch opcode {
	case wlRegistryEventGlobal:
		if len(args) < 3 {
			return
		}
		name := args[0].Uint32()
		ifaceName := args[1].String()
		version := args[2].Uint32()

		switch ifaceName {
		case "wl_compositor":
			if wl.compositor == 0 {
				wl.compositor, wl.compositorVersion = wlBindGlobal(name, version, wlCompositorInterface, wlSupportedCompositorVersion)
			}
		case "wl_shm":
			if wl.shm == 0 {
				wl.shm, _ = wlBindGlobal(name, version, wlShmInterface, wlSupportedShmVersion)
			}
		case "wl_subcompositor":
			if wl.subcompositor == 0 {
				wl.subcompositor, _ = wlBindGlobal(name, version, wlSubcompositorInterface, wlSupportedSubcompositorVersion)
			}
		case "wl_data_device_manager":
			if wl.dataDeviceManager == 0 {
				wl.dataDeviceManager, wl.dataDeviceManagerVersion = wlBindGlobal(name, version, wlDataDeviceManagerInterface, wlSupportedDataDeviceMgrVersion)
				if wl.dataDeviceManager != 0 && wl.seat.proxy != 0 && wl.seat.data.device == 0 {
					wlInitDataDevice()
				}
			}
		case "xdg_wm_base":
			if wl.xdgWmBase == 0 {
				wl.xdgWmBase, wl.xdgWmBaseVersion = wlBindGlobal(name, version, wl.ext.xdgWmBase, wlSupportedXdgWmBaseVersion)
				if wl.xdgWmBase != 0 {
					if err := wlAddDispatcher(wl.xdgWmBase, wlHandleXdgWmBaseEvent); err != nil && wl.dispatchErr == nil {
						wl.dispatchErr = err
					}
				}
			}
		case "zxdg_decoration_manager_v1":
			if wl.decorationManager == 0 {
				wl.decorationManager, _ = wlBindGlobal(name, version, wl.ext.zxdgDecorationManagerV1, wlSupportedDecorationMgrVersion)
			}
		case "wp_fractional_scale_manager_v1":
			if wl.fractionalScaleMgr == 0 {
				wl.fractionalScaleMgr, _ = wlBindGlobal(name, version, wl.ext.wpFractionalScaleManagerV1, wlSupportedFractionalScaleVersion)
			}
		case "wp_viewporter":
			if wl.viewporter == 0 {
				wl.viewporter, _ = wlBindGlobal(name, version, wl.ext.wpViewporter, wlSupportedViewporterVersion)
			}
		case "wp_cursor_shape_manager_v1":
			if wl.cursorShapeMgr == 0 {
				wl.cursorShapeMgr, _ = wlBindGlobal(name, version, wl.ext.wpCursorShapeManagerV1, wlSupportedCursorShapeVersion)
			}
		case "zwp_text_input_manager_v3":
			if wl.textInputMgr == 0 {
				wl.textInputMgr, _ = wlBindGlobal(name, version, wl.ext.zwpTextInputManagerV3, wlSupportedTextInputVersion)
				if wl.textInputMgr != 0 && wl.seat.proxy != 0 && wl.seat.ime.textInput == 0 {
					wlInitTextInput()
				}
			}
		case "xdg_activation_v1":
			if wl.activationMgr == 0 {
				wl.activationMgr, _ = wlBindGlobal(name, version, wl.ext.xdgActivationV1, wlSupportedActivationVersion)
			}
		case "zxdg_output_manager_v1":
			if wl.xdgOutputMgr == 0 {
				wl.xdgOutputMgr, _ = wlBindGlobal(name, version, wl.ext.zxdgOutputManagerV1, wlSupportedXdgOutputMgrVersion)
				if wl.xdgOutputMgr != 0 {
					wlAttachXdgOutputsToAll()
				}
			}
		case "zwp_relative_pointer_manager_v1":
			if wl.relativePointerMgr == 0 {
				wl.relativePointerMgr, _ = wlBindGlobal(name, version, wl.ext.zwpRelativePointerManagerV1, wlSupportedRelPointerMgrVersion)
			}
		case "zwp_pointer_constraints_v1":
			if wl.pointerConstraints == 0 {
				wl.pointerConstraints, _ = wlBindGlobal(name, version, wl.ext.zwpPointerConstraintsV1, wlSupportedPtrConstraintsVersion)
			}
		case "zxdg_exporter_v2":
			if wl.xdgExporterV2 == 0 {
				wl.xdgExporterV2, _ = wlBindGlobal(name, version, wl.ext.zxdgExporterV2, wlSupportedXdgExporterV2Version)
			}
		case "wl_output":
			wlAddOutput(name, version)
		case "wl_seat":
			if wl.seat.proxy == 0 {
				if v := wlNegotiateVersion(version, wlInterfaceVersion(wlSeatInterface), wlSupportedSeatVersion); v > 0 {
					wlOnSeatGlobal(name, v)
				}
			}
		}

	case wlRegistryEventRemove:
		if len(args) < 1 {
			return
		}
		name := args[0].Uint32()
		if _, ok := wl.monitorsByName[name]; ok {
			wlRemoveOutputByName(name)
			return
		}
		if wl.seat.proxy != 0 && wl.seat.name == name {
			wlOnSeatRemoved()
		}
	}
}

func wlInitCursorThemeDefaults() {
	wl := &_glfw.platformWindow.wl
	wl.cursorThemeName = os.Getenv("XCURSOR_THEME")
	wl.cursorThemeSize = 24
	if raw := os.Getenv("XCURSOR_SIZE"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			wl.cursorThemeSize = int32(n)
		}
	}
}

func wlPlatformInit() (err error) {
	wl := &_glfw.platformWindow.wl
	wl.displayFD = -1
	wl.emptyEventPipe = [2]int{-1, -1}

	defer func() {
		if err != nil {
			_ = wlPlatformTerminate()
		}
	}()

	if err = wlLoadLibraries(); err != nil {
		return err
	}

	arena, err := newWLArena(wlProtocolArenaSize)
	if err != nil {
		return fmt.Errorf("%v: %w", err, PlatformError)
	}
	wl.arena = arena
	wl.ext = buildExtensionInterfaces(arena)

	wl.dispatchers = map[uintptr]wlEventHandler{}
	wl.msgArgCounts = map[uintptr]int{}
	wl.surfaces = map[uintptr]wlSurfaceTarget{}
	wl.monitorsByOutput = map[uintptr]*Monitor{}
	wl.monitorsByName = map[uint32]*Monitor{}
	wl.monitorsByXdgOutput = map[uintptr]*Monitor{}
	wlInitCursorThemeDefaults()

	// Passing NULL (0) lets libwayland-client follow standard WAYLAND_SOCKET /
	// WAYLAND_DISPLAY / XDG_RUNTIME_DIR resolution rules.
	wl.display = wlDisplayConnect(0)
	if wl.display == 0 {
		if sock := os.Getenv("WAYLAND_SOCKET"); sock != "" {
			return fmt.Errorf("glfw: wayland: failed to connect via WAYLAND_SOCKET=%s: %w", sock, PlatformError)
		}
		if disp := os.Getenv("WAYLAND_DISPLAY"); disp != "" {
			return fmt.Errorf("glfw: wayland: failed to connect to display %q: %w", disp, PlatformError)
		}
		return fmt.Errorf("glfw: wayland: failed to connect to compositor (WAYLAND_DISPLAY / WAYLAND_SOCKET unset or unavailable): %w", PlatformError)
	}
	wl.displayFD = int(wlDisplayGetFD(wl.display))

	if err = wlCreateEmptyEventPipe(); err != nil {
		return err
	}

	wl.registry = wlDisplayGetRegistryReq(wl.display)
	if wl.registry == 0 {
		return fmt.Errorf("glfw: wayland: wl_display_get_registry failed: %w", PlatformError)
	}
	if err = wlAddDispatcher(wl.registry, wlHandleRegistryEvent); err != nil {
		return err
	}

	// Roundtrip 1: discover and bind advertised globals.
	if wlDisplayRoundtrip(wl.display) < 0 {
		return wlDisplayError("initial roundtrip", wlErrno())
	}
	if err = wlTakeDispatchErr(); err != nil {
		return err
	}

	if wl.compositor == 0 {
		return fmt.Errorf("glfw: wayland: compositor did not advertise wl_compositor: %w", PlatformError)
	}
	if wl.xdgWmBase == 0 {
		return fmt.Errorf("glfw: wayland: compositor did not advertise xdg_wm_base: %w", PlatformError)
	}

	if wl.xdgOutputMgr != 0 {
		wlAttachXdgOutputsToAll()
	}
	wlInitDataDevice()
	wlInitTextInput()

	// Roundtrip 2: receive initial output mode/scale/name/xdg_output and seat capabilities.
	if wlDisplayRoundtrip(wl.display) < 0 {
		return wlDisplayError("second roundtrip", wlErrno())
	}
	if err = wlTakeDispatchErr(); err != nil {
		return err
	}

	// Register any v1 wl_output that never emits wl_output.done.
	wlFinalizePendingOutputs()

	return nil
}

func wlPlatformTerminate() error {
	wl := &_glfw.platformWindow.wl

	// 1. Terminate EGL FIRST so Mesa releases its wl_display references before
	// wl_display_disconnect (opposite of X11 teardown order).
	terminateEGL()

	// 2. Destroy Wayland protocol objects while wl_display is still alive.
	wlDestroyTextInput()
	wlDestroyDataDevice()
	wlOnSeatRemoved()
	wlDestroyAllOutputs()

	if wl.xdgExporterV2 != 0 {
		zxdgExporterV2DestroyReq(wl.xdgExporterV2)
		wl.xdgExporterV2 = 0
	}
	if wl.pointerConstraints != 0 {
		wlMarshalDestroy(wl.pointerConstraints, zwpPointerConstraintsDestroy)
		wl.pointerConstraints = 0
	}
	if wl.relativePointerMgr != 0 {
		wlMarshalDestroy(wl.relativePointerMgr, zwpRelativePointerMgrDestroy)
		wl.relativePointerMgr = 0
	}
	if wl.xdgOutputMgr != 0 {
		wlMarshalDestroy(wl.xdgOutputMgr, zxdgOutputMgrDestroy)
		wl.xdgOutputMgr = 0
	}
	if wl.activationMgr != 0 {
		wlMarshalDestroy(wl.activationMgr, xdgActivationDestroy)
		wl.activationMgr = 0
	}
	if wl.textInputMgr != 0 {
		wlMarshalDestroy(wl.textInputMgr, zwpTextInputMgrDestroy)
		wl.textInputMgr = 0
	}
	if wl.cursorShapeMgr != 0 {
		wlMarshalDestroy(wl.cursorShapeMgr, wpCursorShapeMgrDestroy)
		wl.cursorShapeMgr = 0
	}
	if wl.viewporter != 0 {
		wlMarshalDestroy(wl.viewporter, wpViewporterDestroy)
		wl.viewporter = 0
	}
	if wl.fractionalScaleMgr != 0 {
		wlMarshalDestroy(wl.fractionalScaleMgr, wpFractionalScaleMgrDestroy)
		wl.fractionalScaleMgr = 0
	}
	if wl.decorationManager != 0 {
		wlMarshalDestroy(wl.decorationManager, zxdgDecorationManagerDestroy)
		wl.decorationManager = 0
	}
	if wl.xdgWmBase != 0 {
		xdgWmBaseDestroyReq(wl.xdgWmBase)
		wl.xdgWmBase = 0
	}
	wl.xdgWmBaseVersion = 0

	if wl.dataDeviceManager != 0 {
		wlDestroyProxy(wl.dataDeviceManager)
		wl.dataDeviceManager = 0
	}
	wl.dataDeviceManagerVersion = 0
	if wl.shm != 0 {
		if wlProxyGetVersion(wl.shm) >= 2 {
			wlMarshalDestroy(wl.shm, wlShmRelease)
		} else {
			wlDestroyProxy(wl.shm)
		}
		wl.shm = 0
	}
	if wl.subcompositor != 0 {
		wlMarshalDestroy(wl.subcompositor, wlSubcompositorDestroy)
		wl.subcompositor = 0
	}
	if wl.compositor != 0 {
		wlDestroyProxy(wl.compositor)
		wl.compositor = 0
	}
	wl.compositorVersion = 0

	if wl.registry != 0 {
		wlDestroyProxy(wl.registry)
		wl.registry = 0
	}

	clear(wl.dispatchers)
	wl.dispatchers = nil
	clear(wl.msgArgCounts)
	wl.msgArgCounts = nil
	clear(wl.surfaces)
	wl.surfaces = nil
	wl.monitorsByOutput = nil
	wl.monitorsByName = nil
	wl.monitorsByXdgOutput = nil
	wl.dispatchErr = nil
	wl.disabledCursorWindow = nil

	// 3. Flush and disconnect wl_display.
	if wl.display != 0 {
		_ = wlDisplayFlush(wl.display)
		wlDisplayDisconnect(wl.display)
		wl.display = 0
	}
	wl.displayFD = -1

	// 4. Close the empty-event pipe safely.
	wlCloseEmptyEventPipe()

	// 5. Release the anonymous mmap protocol arena after disconnect so
	// libwayland-client no longer references any extension wl_interface tables.
	if wl.arena != nil {
		wl.arena.free()
		wl.arena = nil
	}
	wl.ext = wlExtInterfaces{}

	// NOTE: Never dlclose libwayland-client, libwayland-egl, libxkbcommon,
	// libwayland-cursor, or libEGL — Mesa/GL drivers register process-lifetime
	// atexit/TLS hooks inside these shared objects.
	return nil
}
