// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2002-2006 Marcus Geelnard
// SPDX-FileCopyrightText: 2006-2019 Camilla Löwy <elmindreda@glfw.org>
// SPDX-FileCopyrightText: 2026 The Ebitengine Authors

//go:build freebsd || linux || netbsd

package glfw

import (
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	_EGL_PLATFORM_WAYLAND_KHR = 0x31D8
	_EGL_PRESENT_OPAQUE_EXT   = 0x31DF
	_EGL_HEIGHT               = 0x3056
	_EGL_WIDTH                = 0x3057
)

// EGL 1.5 / optional entry points kept as package vars because
// platformLibraryContextState is frozen in x11_platform_linbsd.go.
var (
	eglGetPlatformDisplay func(platform uint32, nativeDisplay uintptr, attribList *uintptr) uintptr
	eglQuerySurface       func(display, surface uintptr, attribute int32, value *int32) bool
)

// wlLoadEGL lazily loads libwayland-egl.so.1.
func wlLoadEGL() error {
	return initLibWaylandEGL()
}

// getEGLErrorString returns a description of the specified EGL error.
func getEGLErrorString(err int32) string {
	switch err {
	case _EGL_SUCCESS:
		return "Success"
	case _EGL_NOT_INITIALIZED:
		return "EGL is not or could not be initialized"
	case _EGL_BAD_ACCESS:
		return "EGL cannot access a requested resource"
	case _EGL_BAD_ALLOC:
		return "EGL failed to allocate resources for the requested operation"
	case _EGL_BAD_ATTRIBUTE:
		return "An unrecognized attribute or attribute value was passed in the attribute list"
	case _EGL_BAD_CONTEXT:
		return "An EGLContext argument does not name a valid EGL rendering context"
	case _EGL_BAD_CONFIG:
		return "An EGLConfig argument does not name a valid EGL frame buffer configuration"
	case _EGL_BAD_CURRENT_SURFACE:
		return "The current surface of the calling thread is a window, pixel buffer or pixmap that is no longer valid"
	case _EGL_BAD_DISPLAY:
		return "An EGLDisplay argument does not name a valid EGL display connection"
	case _EGL_BAD_SURFACE:
		return "An EGLSurface argument does not name a valid surface configured for GL rendering"
	case _EGL_BAD_MATCH:
		return "Arguments are inconsistent"
	case _EGL_BAD_PARAMETER:
		return "One or more argument values are invalid"
	case _EGL_BAD_NATIVE_PIXMAP:
		return "A NativePixmapType argument does not refer to a valid native pixmap"
	case _EGL_BAD_NATIVE_WINDOW:
		return "A NativeWindowType argument does not refer to a valid native window"
	case _EGL_CONTEXT_LOST:
		return "The application must destroy all contexts and reinitialise"
	default:
		return "ERROR: UNKNOWN EGL ERROR"
	}
}

// getEGLConfigAttrib returns the specified attribute of the specified
// EGLConfig.
func getEGLConfigAttrib(config uintptr, attrib int32) int32 {
	var value int32
	_glfw.platformContext.egl.GetConfigAttrib(_glfw.platformContext.egl.display, config, attrib, &value)
	return value
}

// chooseEGLConfig returns the EGLConfig most closely matching the specified
// hints.
func chooseEGLConfig(ctxconfig *ctxconfig, fbconfig_ *fbconfig) (uintptr, error) {
	egl := &_glfw.platformContext.egl

	var apiBit int32
	if ctxconfig.client == OpenGLESAPI {
		if ctxconfig.major == 1 {
			apiBit = _EGL_OPENGL_ES_BIT
		} else {
			apiBit = _EGL_OPENGL_ES2_BIT
		}
	} else {
		apiBit = _EGL_OPENGL_BIT
	}

	if fbconfig_.stereo {
		return 0, fmt.Errorf("glfw: egl: stereo rendering not supported: %w", FormatUnavailable)
	}

	var nativeCount int32
	egl.GetConfigs(egl.display, nil, 0, &nativeCount)
	if nativeCount == 0 {
		return 0, fmt.Errorf("glfw: egl: no EGLConfigs returned: %w", APIUnavailable)
	}

	nativeConfigs := make([]uintptr, nativeCount)
	egl.GetConfigs(egl.display, &nativeConfigs[0], nativeCount, &nativeCount)
	nativeConfigs = nativeConfigs[:nativeCount]

	usableConfigs := make([]*fbconfig, 0, nativeCount)
	var wrongApiAvailable bool

	for _, n := range nativeConfigs {
		var u fbconfig

		// Only consider RGB(A) EGLConfigs
		if getEGLConfigAttrib(n, _EGL_COLOR_BUFFER_TYPE) != _EGL_RGB_BUFFER {
			continue
		}

		// Only consider window EGLConfigs
		if getEGLConfigAttrib(n, _EGL_SURFACE_TYPE)&_EGL_WINDOW_BIT == 0 {
			continue
		}

		if activePlatform == PlatformX11 {
			// Only consider EGLConfigs with associated X11 Visuals
			visualID := getEGLConfigAttrib(n, _EGL_NATIVE_VISUAL_ID)
			if visualID == 0 {
				continue
			}

			if fbconfig_.transparent {
				var vi _XVisualInfo
				vi.Visualid = _VisualID(visualID)
				var count int32
				visPtr := xGetVisualInfo(_glfw.platformWindow.display, _VisualIDMask, &vi, &count)
				if visPtr != 0 {
					u.transparent = isVisualTransparentX11((*_XVisualInfo)(unsafe.Pointer(visPtr)).Visual)
					xFree(visPtr)
				}
			}
		}

		if getEGLConfigAttrib(n, _EGL_RENDERABLE_TYPE)&apiBit == 0 {
			wrongApiAvailable = true
			continue
		}

		u.redBits = int(getEGLConfigAttrib(n, _EGL_RED_SIZE))
		u.greenBits = int(getEGLConfigAttrib(n, _EGL_GREEN_SIZE))
		u.blueBits = int(getEGLConfigAttrib(n, _EGL_BLUE_SIZE))

		u.alphaBits = int(getEGLConfigAttrib(n, _EGL_ALPHA_SIZE))
		u.depthBits = int(getEGLConfigAttrib(n, _EGL_DEPTH_SIZE))
		u.stencilBits = int(getEGLConfigAttrib(n, _EGL_STENCIL_SIZE))

		if activePlatform == PlatformWayland && fbconfig_.transparent {
			u.transparent = u.alphaBits >= 8
		}

		u.samples = int(getEGLConfigAttrib(n, _EGL_SAMPLES))
		u.doublebuffer = fbconfig_.doublebuffer

		u.handle = n
		usableConfigs = append(usableConfigs, &u)
	}

	closest := chooseFBConfig(fbconfig_, usableConfigs)
	if closest == nil {
		if wrongApiAvailable {
			if ctxconfig.client == OpenGLESAPI {
				if ctxconfig.major == 1 {
					return 0, fmt.Errorf("glfw: egl: failed to find support for OpenGL ES 1.x: %w", APIUnavailable)
				}
				return 0, fmt.Errorf("glfw: egl: failed to find support for OpenGL ES 2 or later: %w", APIUnavailable)
			}
			return 0, fmt.Errorf("glfw: egl: failed to find support for OpenGL: %w", APIUnavailable)
		}
		return 0, fmt.Errorf("glfw: egl: failed to find a suitable EGLConfig: %w", FormatUnavailable)
	}

	return closest.handle, nil
}

func makeContextCurrentEGL(window *Window) error {
	egl := &_glfw.platformContext.egl
	if window != nil {
		if !egl.MakeCurrent(egl.display,
			window.context.platform.egl.surface,
			window.context.platform.egl.surface,
			window.context.platform.egl.handle) {
			_glfw.currentContext = nil
			return fmt.Errorf("glfw: egl: failed to make context current: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
		}
		_glfw.currentContext = window
	} else {
		_glfw.currentContext = nil
		if !egl.MakeCurrent(egl.display, _EGL_NO_SURFACE, _EGL_NO_SURFACE, _EGL_NO_CONTEXT) {
			return fmt.Errorf("glfw: egl: failed to clear current context: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
		}
	}
	return nil
}

func swapBuffersEGL(window *Window) error {
	egl := &_glfw.platformContext.egl
	if window != _glfw.currentContext {
		return fmt.Errorf("glfw: egl: the context must be current on the calling thread when swapping buffers: %w", PlatformError)
	}
	if activePlatform == PlatformWayland {
		window.platform.wl.swapMu.Lock()
		defer window.platform.wl.swapMu.Unlock()
		if !window.wlCanPresentNow() || window.context.platform.egl.surface == _EGL_NO_SURFACE {
			return nil
		}
		if window.platform.wl.hasPendingBufferScale && window.platform.wl.surface != 0 {
			bs := window.platform.wl.pendingBufferScale
			if bs < 1 {
				bs = 1
			}
			apply := true
			if bs > 1 && eglQuerySurface != nil {
				var sw, sh int32
				if eglQuerySurface(egl.display, window.context.platform.egl.surface, _EGL_WIDTH, &sw) &&
					eglQuerySurface(egl.display, window.context.platform.egl.surface, _EGL_HEIGHT, &sh) &&
					sw > 0 && sh > 0 {
					apply = (sw%bs == 0 && sh%bs == 0)
				}
			}
			if apply {
				wlSurfaceSetBufferScaleReq(window.platform.wl.surface, bs)
				window.platform.wl.hasPendingBufferScale = false
				window.platform.wl.pendingBufferScale = 0
			}
		}
		if !egl.SwapBuffers(egl.display, window.context.platform.egl.surface) {
			return fmt.Errorf("glfw: egl: failed to swap buffers: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
		}
		return nil
	}
	if !egl.SwapBuffers(egl.display, window.context.platform.egl.surface) {
		return fmt.Errorf("glfw: egl: failed to swap buffers: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
	}
	if activePlatform == PlatformX11 {
		window.signalFrameSyncCounter()
	}
	return nil
}

func swapIntervalEGL(window *Window, interval int) error {
	egl := &_glfw.platformContext.egl
	if activePlatform == PlatformWayland {
		// Force interval=0 on Wayland to avoid Mesa's internal wl_surface.frame
		// FIFO blocking; presentation pacing is handled by ggwd's frame callback gate.
		interval = 0
	}
	if !egl.SwapInterval(egl.display, int32(interval)) {
		return fmt.Errorf("glfw: egl: failed to set swap interval: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
	}
	return nil
}

func extensionSupportedEGL(extension string) bool {
	egl := &_glfw.platformContext.egl
	extensions := goString(egl.QueryString(egl.display, _EGL_EXTENSIONS))
	if len(extensions) == 0 {
		return false
	}
	return slices.Contains(strings.Split(extensions, " "), extension)
}

func clientExtensionSupportedEGL(extension string) bool {
	egl := &_glfw.platformContext.egl
	if egl.QueryString == nil {
		return false
	}
	extensions := goString(egl.QueryString(_EGL_NO_DISPLAY, _EGL_EXTENSIONS))
	if len(extensions) == 0 {
		return false
	}
	return slices.Contains(strings.Split(extensions, " "), extension)
}

func getProcAddressEGL(procname string) uintptr {
	window := _glfw.currentContext

	if window != nil && window.context.platform.egl.client != 0 {
		if proc, err := purego.Dlsym(window.context.platform.egl.client, procname); err == nil && proc != 0 {
			return proc
		}
	}

	return _glfw.platformContext.egl.GetProcAddress(procname)
}

func destroyContextEGL(window *Window) error {
	egl := &_glfw.platformContext.egl

	// NOTE: Do not unload libGL.so.1 while the X11 display is still open,
	//       as it will make XCloseDisplay segfault
	if window.context.client != OpenGLAPI {
		if window.context.platform.egl.client != 0 {
			_ = purego.Dlclose(window.context.platform.egl.client)
			window.context.platform.egl.client = 0
		}
	}

	if window.context.platform.egl.surface != _EGL_NO_SURFACE {
		egl.DestroySurface(egl.display, window.context.platform.egl.surface)
		window.context.platform.egl.surface = _EGL_NO_SURFACE
	}

	if window.context.platform.egl.handle != _EGL_NO_CONTEXT {
		egl.DestroyContext(egl.display, window.context.platform.egl.handle)
		window.context.platform.egl.handle = _EGL_NO_CONTEXT
	}

	// Destroy wl_egl_window strictly AFTER eglDestroySurface and eglDestroyContext.
	if activePlatform == PlatformWayland && window.platform.wl.eglWindow != 0 {
		if wlEGLWindowDestroy != nil {
			wlEGLWindowDestroy(window.platform.wl.eglWindow)
		}
		window.platform.wl.eglWindow = 0
	}
	return nil
}

// initEGL initializes EGL.
func initEGL() error {
	egl := &_glfw.platformContext.egl

	if egl.display != _EGL_NO_DISPLAY {
		return nil
	}

	if egl.handle == 0 {
		sonames := []string{"libEGL.so.1", "libEGL.so"}
		var soname string
		for _, name := range sonames {
			handle, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err == nil {
				egl.handle = handle
				soname = name
				break
			}
		}

		if egl.handle == 0 {
			return fmt.Errorf("glfw: egl: library not found: %w", APIUnavailable)
		}

		egl.prefix = strings.HasPrefix(soname, "lib")

		registerRequired := func(fptr any, name string) bool {
			sym, err := purego.Dlsym(egl.handle, name)
			if err != nil || sym == 0 {
				return false
			}
			purego.RegisterFunc(fptr, sym)
			return true
		}

		if !registerRequired(&egl.GetConfigAttrib, "eglGetConfigAttrib") ||
			!registerRequired(&egl.GetConfigs, "eglGetConfigs") ||
			!registerRequired(&egl.GetDisplay, "eglGetDisplay") ||
			!registerRequired(&egl.GetError, "eglGetError") ||
			!registerRequired(&egl.Initialize, "eglInitialize") ||
			!registerRequired(&egl.Terminate, "eglTerminate") ||
			!registerRequired(&egl.BindAPI, "eglBindAPI") ||
			!registerRequired(&egl.CreateContext, "eglCreateContext") ||
			!registerRequired(&egl.DestroySurface, "eglDestroySurface") ||
			!registerRequired(&egl.DestroyContext, "eglDestroyContext") ||
			!registerRequired(&egl.CreateWindowSurface, "eglCreateWindowSurface") ||
			!registerRequired(&egl.MakeCurrent, "eglMakeCurrent") ||
			!registerRequired(&egl.SwapBuffers, "eglSwapBuffers") ||
			!registerRequired(&egl.SwapInterval, "eglSwapInterval") ||
			!registerRequired(&egl.QueryString, "eglQueryString") ||
			!registerRequired(&egl.GetProcAddress, "eglGetProcAddress") {
			egl.handle = 0
			terminateEGL()
			return fmt.Errorf("glfw: egl: failed to load required entry points: %w", PlatformError)
		}

		// Optional EGL 1.5 and platform extension entry points.
		registerOptional := func(fptr any, name string) {
			if sym, err := purego.Dlsym(egl.handle, name); err == nil && sym != 0 {
				purego.RegisterFunc(fptr, sym)
				return
			}
			if sym := egl.GetProcAddress(name); sym != 0 {
				purego.RegisterFunc(fptr, sym)
			}
		}
		registerOptional(&eglGetPlatformDisplay, "eglGetPlatformDisplay")
		registerOptional(&eglQuerySurface, "eglQuerySurface")
		registerOptional(&egl.GetPlatformDisplayEXT, "eglGetPlatformDisplayEXT")
		registerOptional(&egl.CreatePlatformWindowSurfaceEXT, "eglCreatePlatformWindowSurfaceEXT")
	}

	egl.EXT_platform_base = clientExtensionSupportedEGL("EGL_EXT_platform_base")
	egl.EXT_platform_wayland = clientExtensionSupportedEGL("EGL_EXT_platform_wayland") ||
		clientExtensionSupportedEGL("EGL_KHR_platform_wayland")

	if activePlatform == PlatformWayland {
		wlDisp := _glfw.platformWindow.wl.display
		if eglGetPlatformDisplay != nil {
			// EGL 1.5: attrib_list is const EGLAttrib* (pointer-sized uintptr).
			attribs := []uintptr{_EGL_NONE}
			egl.display = eglGetPlatformDisplay(_EGL_PLATFORM_WAYLAND_KHR, wlDisp, &attribs[0])
		}
		if egl.display == _EGL_NO_DISPLAY && egl.EXT_platform_base && egl.GetPlatformDisplayEXT != nil {
			// EGL_EXT_platform_base: attrib_list is const EGLint* (int32).
			attribs := []int32{_EGL_NONE}
			egl.display = egl.GetPlatformDisplayEXT(_EGL_PLATFORM_WAYLAND_KHR, wlDisp, &attribs[0])
		}
		if egl.display == _EGL_NO_DISPLAY {
			egl.display = egl.GetDisplay(wlDisp)
		}
	} else {
		egl.display = egl.GetDisplay(_glfw.platformWindow.display)
	}

	if egl.display == _EGL_NO_DISPLAY {
		err := fmt.Errorf("glfw: egl: failed to get EGL display: %s: %w", getEGLErrorString(egl.GetError()), APIUnavailable)
		terminateEGL()
		return err
	}

	if !egl.Initialize(egl.display, &egl.major, &egl.minor) {
		err := fmt.Errorf("glfw: egl: failed to initialize EGL: %s: %w", getEGLErrorString(egl.GetError()), APIUnavailable)
		terminateEGL()
		return err
	}

	egl.KHR_create_context = extensionSupportedEGL("EGL_KHR_create_context")
	egl.KHR_create_context_no_error = extensionSupportedEGL("EGL_KHR_create_context_no_error")
	egl.KHR_gl_colorspace = extensionSupportedEGL("EGL_KHR_gl_colorspace")
	egl.KHR_get_all_proc_addresses = extensionSupportedEGL("EGL_KHR_get_all_proc_addresses")
	egl.KHR_context_flush_control = extensionSupportedEGL("EGL_KHR_context_flush_control")
	egl.KHR_surfaceless_context = extensionSupportedEGL("EGL_KHR_surfaceless_context")
	egl.EXT_present_opaque = extensionSupportedEGL("EGL_EXT_present_opaque")

	return nil
}

// terminateEGL terminates EGL.
func terminateEGL() {
	egl := &_glfw.platformContext.egl

	if egl.display != _EGL_NO_DISPLAY {
		egl.Terminate(egl.display)
		egl.display = _EGL_NO_DISPLAY
	}

	// NOTE: Never dlclose libEGL — Mesa/GL drivers register process-lifetime
	// atexit/TLS hooks inside libEGL and its ICDs.
	egl.KHR_surfaceless_context = false
	egl.EXT_present_opaque = false
	egl.EXT_platform_base = false
	egl.EXT_platform_wayland = false
}

// createContextEGL creates the OpenGL or OpenGL ES context.
func createContextEGL(window *Window, ctxconfig *ctxconfig, fbconfig *fbconfig) error {
	egl := &_glfw.platformContext.egl

	if egl.display == _EGL_NO_DISPLAY {
		return fmt.Errorf("glfw: egl: API not available: %w", APIUnavailable)
	}

	if activePlatform == PlatformWayland {
		if err := wlLoadEGL(); err != nil {
			return err
		}
	}

	var share uintptr
	if ctxconfig.share != nil {
		share = ctxconfig.share.context.platform.egl.handle
	}

	config, err := chooseEGLConfig(ctxconfig, fbconfig)
	if err != nil {
		return err
	}

	if ctxconfig.client == OpenGLESAPI {
		if !egl.BindAPI(_EGL_OPENGL_ES_API) {
			return fmt.Errorf("glfw: egl: failed to bind OpenGL ES: %s: %w", getEGLErrorString(egl.GetError()), APIUnavailable)
		}
	} else {
		if !egl.BindAPI(_EGL_OPENGL_API) {
			return fmt.Errorf("glfw: egl: failed to bind OpenGL: %s: %w", getEGLErrorString(egl.GetError()), APIUnavailable)
		}
	}

	var attribs []int32
	setAttrib := func(a, v int32) {
		attribs = append(attribs, a, v)
	}

	if egl.KHR_create_context {
		var mask, flags int32

		if ctxconfig.client == OpenGLAPI {
			if ctxconfig.forward {
				flags |= _EGL_CONTEXT_OPENGL_FORWARD_COMPATIBLE_BIT_KHR
			}

			if ctxconfig.profile == OpenGLCoreProfile {
				mask |= _EGL_CONTEXT_OPENGL_CORE_PROFILE_BIT_KHR
			} else if ctxconfig.profile == OpenGLCompatProfile {
				mask |= _EGL_CONTEXT_OPENGL_COMPATIBILITY_PROFILE_BIT_KHR
			}
		}

		if ctxconfig.debug {
			flags |= _EGL_CONTEXT_OPENGL_DEBUG_BIT_KHR
		}

		if ctxconfig.robustness != 0 {
			if ctxconfig.robustness == NoResetNotification {
				setAttrib(_EGL_CONTEXT_OPENGL_RESET_NOTIFICATION_STRATEGY_KHR, _EGL_NO_RESET_NOTIFICATION_KHR)
			} else if ctxconfig.robustness == LoseContextOnReset {
				setAttrib(_EGL_CONTEXT_OPENGL_RESET_NOTIFICATION_STRATEGY_KHR, _EGL_LOSE_CONTEXT_ON_RESET_KHR)
			}

			flags |= _EGL_CONTEXT_OPENGL_ROBUST_ACCESS_BIT_KHR
		}

		if ctxconfig.major != 1 || ctxconfig.minor != 0 {
			setAttrib(_EGL_CONTEXT_MAJOR_VERSION_KHR, int32(ctxconfig.major))
			setAttrib(_EGL_CONTEXT_MINOR_VERSION_KHR, int32(ctxconfig.minor))
		}

		if ctxconfig.noerror {
			if egl.KHR_create_context_no_error {
				setAttrib(_EGL_CONTEXT_OPENGL_NO_ERROR_KHR, 1)
			}
		}

		if mask != 0 {
			setAttrib(_EGL_CONTEXT_OPENGL_PROFILE_MASK_KHR, mask)
		}

		if flags != 0 {
			setAttrib(_EGL_CONTEXT_FLAGS_KHR, flags)
		}
	} else {
		if ctxconfig.client == OpenGLESAPI {
			setAttrib(_EGL_CONTEXT_CLIENT_VERSION, int32(ctxconfig.major))
		}
	}

	if egl.KHR_context_flush_control {
		if ctxconfig.release == ReleaseBehaviorNone {
			setAttrib(_EGL_CONTEXT_RELEASE_BEHAVIOR_KHR, _EGL_CONTEXT_RELEASE_BEHAVIOR_NONE_KHR)
		} else if ctxconfig.release == ReleaseBehaviorFlush {
			setAttrib(_EGL_CONTEXT_RELEASE_BEHAVIOR_KHR, _EGL_CONTEXT_RELEASE_BEHAVIOR_FLUSH_KHR)
		}
	}

	setAttrib(_EGL_NONE, _EGL_NONE)

	window.context.platform.egl.handle = egl.CreateContext(egl.display, config, share, &attribs[0])

	if window.context.platform.egl.handle == _EGL_NO_CONTEXT {
		return fmt.Errorf("glfw: egl: failed to create context: %s: %w", getEGLErrorString(egl.GetError()), VersionUnavailable)
	}

	// Set the destroy function as soon as the context exists so that an error
	// in the remaining steps still releases it.
	window.context.destroy = destroyContextEGL

	if activePlatform == PlatformWayland {
		isHiddenHelper := !window.platform.wl.visible &&
			window.platform.wl.logicalWidth <= 1 &&
			window.platform.wl.logicalHeight <= 1 &&
			ctxconfig.share == nil

		if isHiddenHelper && egl.KHR_surfaceless_context {
			window.context.platform.egl.surface = _EGL_NO_SURFACE
		} else {
			fbW := window.platform.wl.fbWidth
			fbH := window.platform.wl.fbHeight
			if isHiddenHelper {
				fbW, fbH = 1, 1
			}
			if fbW < 1 {
				fbW = 1
			}
			if fbH < 1 {
				fbH = 1
			}

			eglWin := wlEGLWindowCreate(window.platform.wl.surface, int32(fbW), int32(fbH))
			if eglWin == 0 {
				return fmt.Errorf("glfw: egl: failed to create Wayland EGL window: %w", PlatformError)
			}
			window.platform.wl.eglWindow = eglWin

			attribs = attribs[:0]
			if fbconfig.sRGB && egl.KHR_gl_colorspace {
				setAttrib(_EGL_GL_COLORSPACE_KHR, _EGL_GL_COLORSPACE_SRGB_KHR)
			}
			if !fbconfig.doublebuffer {
				setAttrib(_EGL_RENDER_BUFFER, _EGL_SINGLE_BUFFER)
			}
			if !fbconfig.transparent && egl.EXT_present_opaque {
				setAttrib(_EGL_PRESENT_OPAQUE_EXT, 1)
			}
			setAttrib(_EGL_NONE, _EGL_NONE)

			if egl.EXT_platform_base && egl.CreatePlatformWindowSurfaceEXT != nil {
				window.context.platform.egl.surface =
					egl.CreatePlatformWindowSurfaceEXT(egl.display, config, eglWin, &attribs[0])
			}
			if window.context.platform.egl.surface == _EGL_NO_SURFACE {
				window.context.platform.egl.surface =
					egl.CreateWindowSurface(egl.display, config, _XID(eglWin), &attribs[0])
			}
			if window.context.platform.egl.surface == _EGL_NO_SURFACE {
				return fmt.Errorf("glfw: egl: failed to create Wayland window surface: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
			}
		}
	} else {
		// Set up attributes for X11 surface creation
		attribs = attribs[:0]

		if fbconfig.sRGB {
			if egl.KHR_gl_colorspace {
				setAttrib(_EGL_GL_COLORSPACE_KHR, _EGL_GL_COLORSPACE_SRGB_KHR)
			}
		}

		if !fbconfig.doublebuffer {
			setAttrib(_EGL_RENDER_BUFFER, _EGL_SINGLE_BUFFER)
		}

		setAttrib(_EGL_NONE, _EGL_NONE)

		window.context.platform.egl.surface =
			egl.CreateWindowSurface(egl.display, config, window.platform.handle, &attribs[0])
		if window.context.platform.egl.surface == _EGL_NO_SURFACE {
			return fmt.Errorf("glfw: egl: failed to create window surface: %s: %w", getEGLErrorString(egl.GetError()), PlatformError)
		}
	}

	window.context.platform.egl.config = config

	// Load the appropriate client library
	if !egl.KHR_get_all_proc_addresses {
		var sonames []string
		if ctxconfig.client == OpenGLESAPI {
			if ctxconfig.major == 1 {
				sonames = []string{"libGLESv1_CM.so.1", "libGLES_CM.so.1"}
			} else {
				sonames = []string{"libGLESv2.so.2"}
			}
		} else {
			sonames = []string{"libOpenGL.so.0", "libGL.so.1"}
		}

		for _, name := range sonames {
			// HACK: Match presence of lib prefix to increase chance of finding
			//       a matching pair in the jungle that is Win32 EGL/GLES
			if egl.prefix != strings.HasPrefix(name, "lib") {
				continue
			}

			handle, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err == nil {
				window.context.platform.egl.client = handle
				break
			}
		}

		if window.context.platform.egl.client == 0 {
			return fmt.Errorf("glfw: egl: failed to load client library: %w", APIUnavailable)
		}
	}

	window.context.makeCurrent = makeContextCurrentEGL
	window.context.swapBuffers = swapBuffersEGL
	window.context.swapInterval = swapIntervalEGL
	window.context.extensionSupported = extensionSupportedEGL
	window.context.getProcAddress = getProcAddressEGL

	return nil
}

// chooseVisualEGL returns the Visual and depth of the chosen EGLConfig.
func chooseVisualEGL(wndconfig *wndconfig, ctxconfig *ctxconfig, fbconfig *fbconfig) (visual uintptr, depth int32, err error) {
	native, err := chooseEGLConfig(ctxconfig, fbconfig)
	if err != nil {
		return 0, 0, err
	}

	var visualID int32
	_glfw.platformContext.egl.GetConfigAttrib(_glfw.platformContext.egl.display, native, _EGL_NATIVE_VISUAL_ID, &visualID)

	var desired _XVisualInfo
	desired.Screen = int32(_glfw.platformWindow.screen)
	desired.Visualid = _VisualID(visualID)

	var count int32
	resultPtr := xGetVisualInfo(_glfw.platformWindow.display, _VisualScreenMask|_VisualIDMask, &desired, &count)
	if resultPtr == 0 {
		return 0, 0, fmt.Errorf("glfw: egl: failed to retrieve Visual for EGLConfig: %w", PlatformError)
	}
	defer xFree(resultPtr)

	result := (*_XVisualInfo)(unsafe.Pointer(resultPtr))
	visual = result.Visual
	depth = result.Depth

	return visual, depth, nil
}
