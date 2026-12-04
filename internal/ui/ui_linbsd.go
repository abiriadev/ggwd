// Copyright 2016 Hajime Hoshi
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build (freebsd || (linux && !android) || netbsd) && !nintendosdk && !playstation5

package ui

import (
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/ironpark/ggfx/host"
	"github.com/ironpark/ggwd/internal/colormode"
	"github.com/ironpark/ggwd/internal/glfw"
)

func init() {
	isWaylandPlatformFunc = isWayland
	setWaylandAppIDFunc = glfw.SetWaylandAppID
	setForcedPlatformX11Func = func() {
		glfw.SetForcedPlatform(glfw.PlatformX11)
	}
	canFallbackWaylandToX11Func = canFallbackWaylandToX11
}

func isWayland() bool {
	return glfw.GetPlatform() == glfw.PlatformWayland
}

func isX11() bool {
	return glfw.GetPlatform() == glfw.PlatformX11 && ensureX11()
}

func canFallbackWaylandToX11() bool {
	return canFallbackWaylandToX11Env(isWayland(), os.Getenv("GGWD_PLATFORM"), os.Getenv("DISPLAY"))
}

func canFallbackWaylandToX11Env(wayland bool, ggwdPlatform, display string) bool {
	if !wayland || display == "" {
		return false
	}
	env := strings.ToLower(strings.TrimSpace(ggwdPlatform))
	return env == "" || env == "auto"
}

func (u *UserInterface) initializePlatform() error {
	return nil
}

func setApplePressAndHoldEnabled(enabled bool) {
	// Do nothing.
}

func isGLXExtensionForGL2Available() bool {
	out, err := exec.Command("glxinfo").Output()
	if err != nil {
		return false
	}

	const (
		indent = "    "
		ext    = "GLX_EXT_create_context_es2_profile"
	)

	var listingExtensions bool
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if !listingExtensions {
			if line == "GLX extensions:" {
				listingExtensions = true
			}
			continue
		}

		if !strings.HasPrefix(line, indent) {
			listingExtensions = false
			break
		}

		for len(line) > 0 {
			head, tail, _ := strings.Cut(line, ",")
			if strings.TrimSpace(head) == ext {
				return true
			}
			line = tail
		}
	}
	return false
}

// setOpenGLWindowHints sets the GLFW hints to create a window with an OpenGL context.
//
// setOpenGLWindowHints must be called from the main thread.
func (u *UserInterface) setOpenGLWindowHints() error {
	if isWayland() {
		// Wayland always uses EGL; never invoke glxinfo.
		if err := glfw.WindowHint(glfw.ContextCreationAPI, glfw.EGLContextAPI); err != nil {
			return err
		}
		if host.CurrentDriver().OpenGLES {
			if err := glfw.WindowHint(glfw.ClientAPI, glfw.OpenGLESAPI); err != nil {
				return err
			}
			if err := glfw.WindowHint(glfw.ContextVersionMajor, 3); err != nil {
				return err
			}
			if err := glfw.WindowHint(glfw.ContextVersionMinor, 0); err != nil {
				return err
			}
			return nil
		}
		if err := glfw.WindowHint(glfw.ClientAPI, glfw.OpenGLAPI); err != nil {
			return err
		}
		if err := glfw.WindowHint(glfw.ContextVersionMajor, 3); err != nil {
			return err
		}
		if err := glfw.WindowHint(glfw.ContextVersionMinor, 2); err != nil {
			return err
		}
		return nil
	}

	if host.CurrentDriver().OpenGLES {
		if err := glfw.WindowHint(glfw.ClientAPI, glfw.OpenGLESAPI); err != nil {
			return err
		}
		if err := glfw.WindowHint(glfw.ContextVersionMajor, 3); err != nil {
			return err
		}
		if err := glfw.WindowHint(glfw.ContextVersionMinor, 0); err != nil {
			return err
		}
		// Use GLX if the extension allows, or use EGL otherwise.
		// Prefer GLX since EGL might not work well on Wayland (#3152).
		if !isGLXExtensionForGL2Available() {
			if err := glfw.WindowHint(glfw.ContextCreationAPI, glfw.EGLContextAPI); err != nil {
				return err
			}
		}
		return nil
	}

	if err := glfw.WindowHint(glfw.ClientAPI, glfw.OpenGLAPI); err != nil {
		return err
	}
	if err := glfw.WindowHint(glfw.ContextVersionMajor, 3); err != nil {
		return err
	}
	if err := glfw.WindowHint(glfw.ContextVersionMinor, 2); err != nil {
		return err
	}
	return nil
}

// glfwMonitorSizeInGLFWPixels must be called from the main thread.
func glfwMonitorSizeInGLFWPixels(m *glfw.Monitor) (int, int, error) {
	vm, err := m.GetVideoMode()
	if err != nil {
		return 0, 0, err
	}
	physWidth, physHeight := vm.Width, vm.Height

	// TODO: if glfw/glfw#1961 gets fixed, this function may need revising.
	// In case GLFW decides to switch to returning logical pixels, we can just return 1.

	// Note: GLFW currently returns physical pixel sizes,
	// but we need to predict the window system-side size of the fullscreen window
	// for ggwd's `(*Monitor).Size()` public API.
	// Also at the moment we need this prior to switching to fullscreen, but that might be replaceable.
	// So this function computes the ratio of physical per logical pixels.
	if !isX11() {
		// Not running on X11 (e.g. Wayland or no libX11).
		// GLFW/Wayland shouldn't be having this issue.
		return physWidth, physHeight, nil
	}

	display, err := glfw.GetX11Display()
	if err != nil || display == 0 {
		return physWidth, physHeight, nil
	}

	crtc, err := m.GetX11Adapter()
	if err != nil || crtc == 0 {
		return physWidth, physHeight, nil
	}

	w, h, ok := x11CrtcSize(display, uint(crtc))
	if !ok {
		// Monitor not known to XRandR. Weird.
		return physWidth, physHeight, nil
	}
	return w, h, nil
}

func dipFromGLFWPixel(x float64, deviceScaleFactor float64) float64 {
	return x / deviceScaleFactor
}

func dipToGLFWPixel(x float64, deviceScaleFactor float64) float64 {
	return x * deviceScaleFactor
}

func (u *glfwBackend) adjustWindowPosition(x, y int, monitor *Monitor) (int, int, error) {
	return x, y, nil
}

// withAutoreleasePool runs f; only macOS has autorelease pools.
func withAutoreleasePool(f func()) { f() }

func initialMonitorByOS() (*Monitor, error) {
	if !isX11() {
		// Wayland does not expose global pointer coordinates.
		return nil, nil
	}

	display, err := glfw.GetX11Display()
	if err != nil || display == 0 {
		return nil, nil
	}

	x, y, _, ok := x11QueryPointer(display)
	if !ok {
		return nil, nil
	}

	// Find the monitor including the cursor.
	return theMonitors.monitorFromPosition(x, y), nil
}

func monitorFromWindowByOS(w *glfw.Window) (*Monitor, error) {
	if w == nil {
		return nil, nil
	}
	mons := theMonitors.append(nil)
	if len(mons) == 0 {
		return nil, nil
	}
	if gm, err := w.GetMonitor(); err == nil && gm != nil {
		for _, m := range mons {
			if m.m == gm {
				return m, nil
			}
		}
	}
	if isWayland() {
		if gm, err := w.GetCurrentMonitor(); err == nil && gm != nil {
			for _, m := range mons {
				if m.m == gm {
					return m, nil
				}
			}
		}
		return nil, nil
	}

	wx, wy, err := w.GetPos()
	if err != nil {
		return nil, err
	}
	ww, wh, err := w.GetSize()
	if err != nil {
		return nil, err
	}
	if ww <= 0 || wh <= 0 {
		return nil, nil
	}

	rects := make([]image.Rectangle, len(mons))
	for i, m := range mons {
		rects[i] = m.boundsInGLFWPixels
	}
	if idx := monitorIndexForWindowRect(image.Rect(wx, wy, wx+ww, wy+wh), rects); idx >= 0 {
		return mons[idx], nil
	}
	return nil, nil
}

func (u *glfwBackend) nativeWindow() (uintptr, error) {
	if isWayland() {
		// native.Handle preserves the X11 XID contract; Wayland pointers are exposed via native.WaylandSurface.
		return 0, nil
	}
	return u.window.GetX11Window()
}

// surfaceTarget returns what a surface other than OpenGL's presents to:
// the Wayland display/surface or X11 display/window for Vulkan.
func (u *glfwBackend) surfaceTarget() (host.SurfaceTarget, error) {
	if isWayland() {
		dpy, err := glfw.GetWaylandDisplay()
		if err != nil {
			return nil, err
		}
		if dpy == 0 {
			return nil, errors.New("ui: Wayland display is not available")
		}
		surf, err := u.window.GetWaylandSurface()
		if err != nil {
			return nil, err
		}
		if surf == 0 {
			return nil, errors.New("ui: Wayland surface is not available")
		}
		return host.WaylandSurface{Display: dpy, Surface: surf}, nil
	}
	dpy, err := glfw.GetX11Display()
	if err != nil {
		return nil, err
	}
	if dpy == 0 {
		return nil, errors.New("ui: X11 display is not available")
	}
	win, err := u.window.GetX11Window()
	if err != nil {
		return nil, err
	}
	if win == 0 {
		return nil, errors.New("ui: X11 window is not available")
	}
	return host.X11Window{Display: dpy, Window: win}, nil
}

// updateSurfaceWindowState tells the surface whether the window is hidden, unmapped,
// suspended, or waiting for a Wayland frame callback so drivers skip presenting to it.
func (u *glfwBackend) updateSurfaceWindowState() error {
	if u.surface == nil || !isWayland() {
		return nil
	}
	hidden := !u.window.IsMapped() || u.window.IsSuspended() || !u.window.CanPresent()
	u.surface.SetWindowState(host.WindowState{Hidden: hidden})
	return nil
}

func (u *glfwBackend) isWindowOccluded() (bool, error) {
	if isWayland() {
		return u.window.IsSuspended(), nil
	}
	// The tick rate doesn't drop for an occluded window on X11, so skipping the present is not
	// needed to keep the app running. Occlusion is reported only as VisibilityNotify events,
	// which a compositing manager suppresses by redirecting windows to offscreen storage.
	return false, errors.ErrUnsupported
}

func (u *glfwBackend) isNativeFullscreen() (bool, error) {
	return false, nil
}

func (u *glfwBackend) isNativeFullscreenAvailable() bool {
	return false
}

func (u *glfwBackend) setNativeFullscreen(fullscreen bool) error {
	panic(fmt.Sprintf("ui: setNativeFullscreen is not implemented in this environment: %s", runtime.GOOS))
}

func (u *glfwBackend) setWindowResizingModeForOS(mode WindowResizingMode) error {
	return nil
}

func (u *glfwBackend) initializeWindowAfterCreation(w *glfw.Window) error {
	// A window that must stay invisible is never shown (#3495).
	// Its position stays unreliable, which doesn't matter as the window is not on the screen.
	if !u.settings.isInitWindowVisible() {
		return nil
	}

	// Show the window once before getting the position of the window.
	// On Linux/Unix, the window position is not reliable before showing.
	if err := w.Show(); err != nil {
		return err
	}

	// Hiding the window makes the position unreliable again. Do not call w.Hide() here (#1829)
	// Calling Hide is problematic especially on XWayland and/or Sway.
	// Apparently the window state is inconsistent just after the window is created, but we are not sure.
	// For more details, see the discussion in #1829.
	return nil
}

func (u *glfwBackend) skipTaskbar() error {
	return nil
}

func (u *glfwBackend) afterWindowCreation() error {
	return nil
}

// setWindowColorModeImpl must be called from the main thread.
func (u *glfwBackend) setWindowColorModeImpl(mode colormode.ColorMode) error {
	if !isX11() {
		return nil
	}

	display, err := glfw.GetX11Display()
	if err != nil {
		return err
	}
	if display == 0 {
		return nil
	}

	// Get the X11 window ID from GLFW
	window, err := u.window.GetX11Window()
	if err != nil {
		return err
	}

	var themeVariant string
	switch mode {
	case colormode.Light:
		themeVariant = "light"
	case colormode.Dark:
		themeVariant = "dark"
	case colormode.Unknown:
		// Keep themeVariant empty.
	}

	x11SetWindowThemeVariant(display, window, themeVariant)
	return nil
}

// SetDockIcon does nothing locally: only macOS has a Dock. In remote mode it forwards to the viewer.
func (u *UserInterface) SetDockIcon(visible bool) {
	if u.remote != nil {
		u.remote.setDockIcon(visible)
	}
}

func (u *UserInterface) currentPlatform() Platform {
	switch glfw.GetPlatform() {
	case glfw.PlatformWayland:
		return PlatformWayland
	case glfw.PlatformX11:
		return PlatformX11
	default:
		return PlatformUnknown
	}
}

func capabilitiesForPlatform(p glfw.Platform, serverDecorations bool) PlatformCapabilities {
	if p == glfw.PlatformWayland {
		return PlatformCapabilities{
			WindowPosition:    false,
			WindowIcon:        false,
			GlobalFocus:       false,
			CursorWarp:        false,
			AlwaysOnTop:       false,
			ServerDecorations: serverDecorations,
		}
	}
	return PlatformCapabilities{
		WindowPosition:    true,
		WindowIcon:        true,
		GlobalFocus:       true,
		CursorWarp:        true,
		AlwaysOnTop:       true,
		ServerDecorations: true,
	}
}

func (u *UserInterface) platformCapabilities() PlatformCapabilities {
	return capabilitiesForPlatform(glfw.GetPlatform(), glfw.HasWaylandServerDecorations())
}

func (u *UserInterface) waylandDisplay() uintptr {
	dpy, err := glfw.GetWaylandDisplay()
	if err != nil {
		return 0
	}
	return dpy
}

func (u *glfwBackend) waylandSurface() (uintptr, error) {
	if u.window == nil {
		return 0, nil
	}
	return u.window.GetWaylandSurface()
}
