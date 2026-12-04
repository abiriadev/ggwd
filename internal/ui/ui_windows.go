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

package ui

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/ironpark/ggfx/host"
	"github.com/ironpark/ggwd/internal/colormode"
	"github.com/ironpark/ggwd/internal/glfw"
	"github.com/ironpark/ggwd/internal/microsoftgdk"
	"github.com/ironpark/ggwd/internal/winver"
)

var procGetSystemMetricsForDpi = user32.NewProc("GetSystemMetricsForDpi")

func monitorDPI(deviceScaleFactor float64) uint32 {
	if deviceScaleFactor <= 0 || math.IsNaN(deviceScaleFactor) || math.IsInf(deviceScaleFactor, 0) {
		return 0
	}
	dpi := math.Round(deviceScaleFactor * 96)
	if dpi < 1 {
		return 0
	}
	return uint32(dpi)
}

func getSystemMetricsForDPI(nIndex int, dpi uint32) (int32, error) {
	if dpi > 0 && winver.IsWindows10AnniversaryUpdateOrGreater() && procGetSystemMetricsForDpi.Find() == nil {
		r, _, _ := procGetSystemMetricsForDpi.Call(uintptr(nIndex), uintptr(dpi))
		if int32(r) != 0 {
			return int32(r), nil
		}
	}
	return _GetSystemMetrics(nIndex)
}

func (u *UserInterface) initializePlatform() error {
	return nil
}

func setApplePressAndHoldEnabled(enabled bool) {
	// Do nothing.
}

// setOpenGLWindowHints sets the GLFW hints to create a window with an OpenGL context.
//
// setOpenGLWindowHints must be called from the main thread.
func (u *UserInterface) setOpenGLWindowHints() error {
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
	return vm.Width, vm.Height, nil
}

func dipFromGLFWPixel(x float64, deviceScaleFactor float64) float64 {
	return x / deviceScaleFactor
}

func dipToGLFWPixel(x float64, deviceScaleFactor float64) float64 {
	return x * deviceScaleFactor
}

func (u *glfwBackend) adjustWindowPosition(x, y int, monitor *Monitor) (int, int, error) {
	if microsoftgdk.IsXbox() {
		return x, y, nil
	}

	// If a window is not decorated, the window should be able to reach the top of the screen (#3118).
	d, err := u.window.GetAttrib(glfw.Decorated)
	if err != nil {
		return 0, 0, err
	}
	if d == glfw.False {
		return x, y, nil
	}

	mx := monitor.boundsInGLFWPixels.Min.X
	my := monitor.boundsInGLFWPixels.Min.Y
	// As the video width/height might be wrong,
	// adjust x/y at least to enable to handle the window (#328)
	if x < mx {
		x = mx
	}
	t, err := getSystemMetricsForDPI(_SM_CYCAPTION, monitorDPI(monitor.DeviceScaleFactor()))
	if err != nil {
		return 0, 0, err
	}
	if y < my+int(t) {
		y = my + int(t)
	}
	return x, y, nil
}

// withAutoreleasePool runs f; only macOS has autorelease pools.
func withAutoreleasePool(f func()) { f() }

func initialMonitorByOS() (*Monitor, error) {
	if microsoftgdk.IsXbox() {
		return theMonitors.primaryMonitor(), nil
	}

	px, py, err := _GetCursorPos()
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, nil
		}
		return nil, err
	}
	x, y := int(px), int(py)

	// Find the monitor including the cursor.
	return theMonitors.monitorFromPosition(x, y), nil
}

func monitorFromWindowByOS(w *glfw.Window) (*Monitor, error) {
	if microsoftgdk.IsXbox() {
		return theMonitors.primaryMonitor(), nil
	}
	window, err := w.GetWin32Window()
	if err != nil {
		return nil, err
	}
	return monitorFromWin32Window(window), nil
}

func monitorFromWin32Window(w windows.HWND) *Monitor {
	// Get the current monitor by the window handle instead of the window position. It is because the window
	// position is not reliable in some cases e.g. when the window is put across multiple monitors.

	m := _MonitorFromWindow(w, _MONITOR_DEFAULTTONEAREST)
	if m == 0 {
		// monitorFromWindow can return error on Wine. Ignore this.
		return nil
	}

	mi, err := _GetMonitorInfoW(m)
	if err != nil {
		panic(err)
	}

	x, y := int(mi.rcMonitor.left), int(mi.rcMonitor.top)
	for _, m := range theMonitors.append(nil) {
		mx := m.boundsInGLFWPixels.Min.X
		my := m.boundsInGLFWPixels.Min.Y
		if mx == x && my == y {
			return m
		}
	}
	return nil
}

func (u *glfwBackend) nativeWindow() (uintptr, error) {
	w, err := u.window.GetWin32Window()
	return uintptr(w), err
}

// surfaceTarget returns what a surface other than OpenGL's presents to: the window's HWND.
func (u *glfwBackend) surfaceTarget() (host.SurfaceTarget, error) {
	w, err := u.nativeWindow()
	return host.HWND(w), err
}

// updateSurfaceWindowState does nothing: only Metal asks what the window is doing.
func (u *glfwBackend) updateSurfaceWindowState() error {
	return nil
}

func (u *glfwBackend) isWindowOccluded() (bool, error) {
	// An invisible screen is detected by the DirectX driver and paced by the frame loop instead.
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
	return nil
}

func (u *glfwBackend) skipTaskbar() error {
	// S_FALSE is returned when CoInitializeEx is nested. This is a successful case.
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return err
	}
	// CoUninitialize should be called even when CoInitializeEx returns S_FALSE.
	defer windows.CoUninitialize()

	ptr, err := _CoCreateInstance(&_CLSID_TaskbarList, nil, _CLSCTX_SERVER, &_IID_ITaskbarList)
	if err != nil {
		return err
	}

	t := (*_ITaskbarList)(ptr)
	defer t.Release()

	w, err := u.window.GetWin32Window()
	if err != nil {
		return err
	}
	if err := t.DeleteTab(w); err != nil {
		return err
	}

	return nil
}

func (u *glfwBackend) afterWindowCreation() error {
	if microsoftgdk.IsXbox() {
		return nil
	}

	// By default, IME should be disabled (#2918).
	w, err := u.window.GetWin32Window()
	if err != nil {
		return err
	}
	c, err := _ImmAssociateContext(w, 0)
	if err != nil {
		return err
	}
	u.immContext = c
	return nil
}

// RestoreIMMContextOnMainThread is called from the main thread.
// The textinput package invokes RestoreIMMContextOnMainThread to enable IME inputting in the
// focused window.
func (u *UserInterface) RestoreIMMContextOnMainThread() error {
	b := u.focusedWindow()
	if b == nil {
		return nil
	}
	return b.RestoreIMMContextOnMainThread()
}

// RestoreIMMContextOnMainThread is called from the main thread.
// The textinput package invokes RestoreIMMContextOnMainThread to enable IME inputting.
func (u *glfwBackend) RestoreIMMContextOnMainThread() error {
	w, err := u.window.GetWin32Window()
	if err != nil {
		return err
	}
	if _, err := _ImmAssociateContext(w, u.immContext); err != nil {
		return err
	}
	u.immContext = 0
	return nil
}

func init() {
	if microsoftgdk.IsXbox() {
		// TimeBeginPeriod might not be defined in Xbox.
		return
	}
	// Use a better timer resolution (golang/go#44343).
	// An error is ignored. The application is still valid even if a higher resolution timer is not available.
	// TODO: This might not be necessary from Go 1.23.
	_ = windows.TimeBeginPeriod(1)
}

// setWindowColorModeImpl must be called from the main thread.
func (u *glfwBackend) setWindowColorModeImpl(mode colormode.ColorMode) error {
	if microsoftgdk.IsXbox() {
		return nil
	}

	w, err := u.window.GetWin32Window()
	if err != nil {
		return err
	}

	var useImmersiveDarkMode uint32
	if mode == colormode.Dark {
		useImmersiveDarkMode = 1
	}
	if err := _DwmSetWindowAttribute(w, _DWMWA_USE_IMMERSIVE_DARK_MODE, unsafe.Pointer(&useImmersiveDarkMode), uint32(unsafe.Sizeof(useImmersiveDarkMode))); err != nil {
		// DwmSetWindowAttribute can fail if the Windows version is old.
		// Ignore this error.
		return nil
	}

	return nil
}

// SetDockIcon does nothing locally: only macOS has a Dock. In remote mode it forwards to the viewer.
func (u *UserInterface) SetDockIcon(visible bool) {
	if u.remote != nil {
		u.remote.setDockIcon(visible)
	}
}

func (u *UserInterface) currentPlatform() Platform {
	return PlatformWin32
}

func (u *UserInterface) platformCapabilities() PlatformCapabilities {
	return PlatformCapabilities{
		WindowPosition:    true,
		WindowIcon:        true,
		GlobalFocus:       true,
		CursorWarp:        true,
		AlwaysOnTop:       true,
		ServerDecorations: true,
	}
}

func (u *UserInterface) waylandDisplay() uintptr {
	return 0
}

func (u *glfwBackend) waylandSurface() (uintptr, error) {
	return 0, nil
}
