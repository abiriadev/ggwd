// Copyright 2026 The ggfx Authors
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
	"image"
	"io/fs"
	"sync/atomic"

	"github.com/ironpark/ggfx"
	"github.com/ironpark/ggfx/host"

	"github.com/ironpark/ggwd/internal/colormode"
)

// DragOffer pairs a MIME type with its payload bytes for an outbound Wayland
// drag-and-drop operation.
type DragOffer struct {
	MIME string
	Data []byte
}

var (
	// ErrDragUnsupported indicates that Wayland outbound drag-and-drop is not
	// supported on the active platform or window.
	ErrDragUnsupported = fmt.Errorf("ui: wayland outbound drag unsupported: %w", errors.ErrUnsupported)
	// ErrNoDragGesture indicates that no active pointer press or touch gesture
	// serial exists on the window to initiate a drag.
	ErrNoDragGesture = errors.New("ui: no active drag gesture")
	// ErrDragInProgress indicates that an outbound Wayland drag is already active.
	ErrDragInProgress = errors.New("ui: wayland drag already in progress")
)

// App is what RunApp drives: it receives every event.
type App interface {
	// HandleEvent handles one event. Returning RegularTermination ends the loop without an error.
	HandleEvent(ev Event) error
}

// AppWindow is a window created by NewWindow. Sizes and positions are in device-independent
// pixels. Its methods do nothing once the window is closed.
type AppWindow interface {
	// Close asks the window to close. It closes after the current event is handled.
	Close()

	// RequestFrame asks for one FrameEvent.
	RequestFrame()

	SetTitle(title string)
	Size() (int, int)
	SetSize(width, height int)
	Position() (int, int)
	SetPosition(x, y int)
	// SetPositionOn moves the window to x, y on monitor m, in device-independent pixels.
	SetPositionOn(m *Monitor, x, y int)
	// SetSizeLimits sets the size limits. A negative limit is no limit.
	SetSizeLimits(minw, minh, maxw, maxh int)
	SetResizingMode(mode WindowResizingMode)
	IsVisible() bool
	SetVisible(visible bool)
	SetDecorated(decorated bool)
	SetFloating(floating bool)
	SetTitlebarHidden(hidden bool)
	SetTrafficLights(x, y int, set bool)
	// StartDrag moves the window with the pointer from the press of its left button that is
	// still down, as a press on its title bar would; see WindowOptions.TitlebarHidden.
	StartDrag()
	// TitlebarDoubleClick does what a double-click on the title bar does.
	TitlebarDoubleClick()
	IsMaximized() bool
	Maximize()
	IsMinimized() bool
	Minimize()
	Restore()
	SetIcon(iconImages []image.Image)
	SetMousePassthrough(enabled bool)
	RequestAttention()

	IsFocused() bool
	Focus()
	IsFullscreen() bool
	SetFullscreen(fullscreen bool)
	CursorShape() CursorShape
	SetCursorShape(shape CursorShape)
	CursorMode() CursorMode
	SetCursorMode(mode CursorMode)
	DeviceScaleFactor() float64
	Monitor() *Monitor

	// NativeHandle is the platform's window object: an NSWindow, an HWND or an X11 window.
	NativeHandle() uintptr
	// WaylandSurface is the window's wl_surface* on Wayland, or 0 elsewhere.
	WaylandSurface() uintptr
	SetTextInputEnabled(bool)
	SetTextInputContext(before, after string)
	SetTextInputRect(x, y, width, height float64)
	AccessibilityView() uintptr
	SetAccessibilityHandlers(children func() uintptr, hitTest func(x, y float64) uintptr)
	SetGetObjectHandler(func(wparam, lparam uintptr) (uintptr, bool))
	MouseDownEvent() uintptr
	CancelMousePress()
	ExportWaylandHandle() (string, func())
	StartWaylandDrag(offers []DragOffer, onEnd func(dropped bool)) error
	ActivateWithToken(token string) bool

	// Handle is a value the app attaches to the window, and gets back from the window in events.
	Handle() any
	SetHandle(handle any)
}

// WindowOptions describes a window to create.
type WindowOptions struct {
	Title string

	// Width and Height are the client area size in device-independent pixels. 0 uses 640x480.
	Width  int
	Height int

	// X and Y are the position on the monitor in device-independent pixels, used when
	// PositionSet is true. Otherwise the window is centered.
	X           int
	Y           int
	PositionSet bool

	// Monitor is the monitor the window opens on, and X and Y are on; nil, or one that is no
	// longer connected, is the one a window opens on by default.
	Monitor *Monitor

	Decorated   bool
	Resizable   bool
	Floating    bool
	Visible     bool
	Maximized   bool
	Transparent bool
	Unfocused   bool

	// TitlebarHidden runs a decorated window's content under its title bar, which is then
	// transparent with no title, on macOS; elsewhere it is ignored. TrafficLights, with
	// TrafficLightsSet, is where the close button's top-left corner goes, in device-independent
	// pixels from the window's top-left corner.
	TitlebarHidden   bool
	TrafficLights    image.Point
	TrafficLightsSet bool

	MinWidth  int
	MinHeight int
	MaxWidth  int
	MaxHeight int
}

// Event is what an App receives. Every event but StartEvent, WakeEvent, SystemColorModeEvent and
// MonitorEvent belongs to a window.
type Event interface {
	isEvent()
}

// StartEvent is the first event. The app creates its windows here.
type StartEvent struct{}

// WakeEvent is delivered once for every call to Wake. It is for no window.
type WakeEvent struct{}

// FrameEvent asks the app to draw Screen, which is in physical pixels. Scale converts
// device-independent pixels to physical pixels.
type FrameEvent struct {
	Window    AppWindow
	Screen    *ggfx.Image
	Scale     float64
	Kept      bool
	SetDamage func(rects []image.Rectangle)
}

// ResizeEvent reports that the client area size or the scale changed. Width and Height are in
// device-independent pixels.
type ResizeEvent struct {
	Window AppWindow
	Width  float64
	Height float64
	Scale  float64
}

// SystemColorModeEvent reports that the system's color mode changed.
type SystemColorModeEvent struct {
	Mode colormode.ColorMode
}

// MonitorEvent reports that a monitor was connected or disconnected, or changed its resolution,
// scale or arrangement.
type MonitorEvent struct{}

// QuitEvent reports that the user asked the app to quit. Every window's CloseEvent follows it.
type QuitEvent struct{}

// ReopenEvent reports that the user opened the running app again, as by clicking its Dock icon.
type ReopenEvent struct{}

// MoveEvent reports that the window moved. X and Y are its position on its monitor in
// device-independent pixels.
type MoveEvent struct {
	Window AppWindow
	X      float64
	Y      float64
}

// ClosedEvent reports that the window closed. It is the window's last event.
type ClosedEvent struct {
	Window AppWindow
}

// FocusEvent reports that the window gained or lost the keyboard focus.
type FocusEvent struct {
	Window  AppWindow
	Focused bool
}

// WindowState is whether a window is minimized, maximized or fullscreen.
type WindowState int

const (
	WindowStateNormal WindowState = iota
	WindowStateMinimized
	WindowStateMaximized
	WindowStateFullscreen
)

// WindowStateEvent reports that the window's state changed.
type WindowStateEvent struct {
	Window AppWindow
	State  WindowState
}

func (WindowStateEvent) isEvent() {}

// CloseEvent reports that the user asked to close the window. The window closes after the event
// is handled unless KeepOpen is called.
type CloseEvent struct {
	Window   AppWindow
	keepOpen *bool
}

// KeepOpen keeps the window open.
func (c CloseEvent) KeepOpen() {
	*c.keepOpen = true
}

// KeyEvent reports a key press or release. Repeat is set for the presses the OS generates while
// the key is held.
type KeyEvent struct {
	Window    AppWindow
	Key       Key
	Pressed   bool
	Repeat    bool
	Modifiers KeyModifiers
}

type KeyModifiers struct{ Shift, Ctrl, Alt, Meta bool }

// TextEvent carries the characters the user typed.
type TextEvent struct {
	Window                           AppWindow
	Text                             string
	ReplacementStart, ReplacementEnd int
	HasReplacement                   bool
	Passthrough                      bool
}

type CompositionEvent struct {
	Window     AppWindow
	Text       string
	Start, End int
	Done       bool
}

type DragEvent struct {
	Window AppWindow
	Phase  int
	X, Y   float64
	Files  fs.FS
}

func (CompositionEvent) isEvent() {}
func (DragEvent) isEvent()        {}

// MouseMoveEvent reports the cursor position in device-independent pixels relative to the client
// area.
type MouseMoveEvent struct {
	Window    AppWindow
	X         float64
	Y         float64
	Modifiers KeyModifiers
}

// MouseEnterEvent reports that the cursor entered or left the client area.
type MouseEnterEvent struct {
	Window  AppWindow
	Entered bool
}

// MouseButtonEvent reports a button press or release at the cursor position.
type MouseButtonEvent struct {
	Window    AppWindow
	Button    MouseButton
	Pressed   bool
	X         float64
	Y         float64
	Modifiers KeyModifiers
}

// ScrollEvent reports a wheel or trackpad scroll, in lines of Line points.
type ScrollEvent struct {
	Window    AppWindow
	X         float64
	Y         float64
	Line      float64
	Modifiers KeyModifiers
	Phase     ScrollPhase
	Precise   bool
}

// ScrollPhase is where a scroll is in the trackpad gesture that makes it.
type ScrollPhase int

const (
	ScrollPhaseNone ScrollPhase = iota
	ScrollPhaseBegan
	ScrollPhaseChanged
	ScrollPhaseEnded
	ScrollPhaseMomentum
	ScrollPhaseMomentumEnded
)

// TouchPhase is what happened to a touch.
type TouchPhase int

const (
	TouchPhaseBegan TouchPhase = iota
	TouchPhaseMoved
	TouchPhaseEnded
)

// TouchEvent reports a touch in device-independent pixels.
type TouchEvent struct {
	Window AppWindow
	ID     TouchID
	Phase  TouchPhase
	X      float64
	Y      float64
}

// DropEvent reports files dropped on the window.
type DropEvent struct {
	Window AppWindow
	Files  fs.FS
}

func (StartEvent) isEvent()           {}
func (WakeEvent) isEvent()            {}
func (SystemColorModeEvent) isEvent() {}
func (MonitorEvent) isEvent()         {}
func (QuitEvent) isEvent()            {}
func (ReopenEvent) isEvent()          {}
func (FrameEvent) isEvent()           {}
func (ResizeEvent) isEvent()          {}
func (MoveEvent) isEvent()            {}
func (FocusEvent) isEvent()           {}
func (CloseEvent) isEvent()           {}
func (ClosedEvent) isEvent()          {}
func (KeyEvent) isEvent()             {}
func (TextEvent) isEvent()            {}
func (MouseMoveEvent) isEvent()       {}
func (MouseEnterEvent) isEvent()      {}
func (MouseButtonEvent) isEvent()     {}
func (ScrollEvent) isEvent()          {}
func (TouchEvent) isEvent()           {}
func (DropEvent) isEvent()            {}

// Wake queues a WakeEvent and wakes the loop, which dispatches events on every iteration
// whether or not a window draws. It can be called from any thread.
func (u *UserInterface) Wake() {
	u.pushEvent(WakeEvent{})
	u.wakeLoop()
}

// BackgroundFrameEvent is a frame of the renderer that belongs to no window: images can be drawn
// to and read back in it, and nothing is presented. It comes after RequestBackgroundFrame, whether
// or not any window is shown.
type BackgroundFrameEvent struct{}

func (BackgroundFrameEvent) isEvent() {}

// RequestBackgroundFrame asks for one BackgroundFrameEvent, in the next iteration of the loop. A
// window that is hidden, occluded or minimized draws no frames; work that must still reach the
// GPU, as a remote app's frames do, which a viewer replays and the app waits for, runs in one of
// these. It can be called from any thread.
func (u *UserInterface) RequestBackgroundFrame() {
	u.backgroundFrame.Store(true)
	u.wakeLoop()
}

// runBackgroundFrame runs the BackgroundFrameEvent requested, if any. The loop's flush that
// follows runs its commands.
func (u *UserInterface) runBackgroundFrame() error {
	if !u.backgroundFrame.Swap(false) {
		return nil
	}
	f, err := host.BeginFrame()
	if err != nil {
		return err
	}
	herr := u.app.HandleEvent(BackgroundFrameEvent{})
	if err := f.End(); err != nil {
		return err
	}
	return herr
}

// pushEvent queues an event for the app. It can be called from any thread.
func (u *UserInterface) pushEvent(ev Event) {
	u.eventsMu.Lock()
	u.events = append(u.events, ev)
	u.eventsMu.Unlock()
}

// dispatchEvents hands the queued events to the app, in order. A window whose CloseEvent was not
// kept open is closed.
func (u *UserInterface) dispatchEvents() error {
	for {
		u.eventsMu.Lock()
		events := u.events
		u.events = nil
		u.eventsMu.Unlock()
		if len(events) == 0 {
			return nil
		}
		for _, ev := range events {
			if c, ok := ev.(CloseEvent); ok {
				var keep bool
				c.keepOpen = &keep
				if err := u.app.HandleEvent(c); err != nil {
					return err
				}
				if !keep {
					c.Window.Close()
				}
				continue
			}
			if err := u.app.HandleEvent(ev); err != nil {
				return err
			}
		}
	}
}

// eventContext is the frame driver of an app window: it hands the screen image to the app in a
// FrameEvent when a frame was requested.
type eventContext struct {
	app    App
	window AppWindow

	surface   *host.Surface
	setDamage func([]image.Rectangle) // surface.SetDamage, made when the surface is set

	frameRequested atomic.Bool
}

func newEventContext(app App, window AppWindow) *eventContext {
	c := &eventContext{app: app, window: window}
	// The first frame shows the window.
	c.frameRequested.Store(true)
	return c
}

func (c *eventContext) requestFrame() {
	c.frameRequested.Store(true)
}

func (c *eventContext) wantsFrame() bool {
	return c.frameRequested.Load()
}

func (c *eventContext) setSurface(surface *host.Surface) {
	c.surface = surface
	// Made once, not in every frame's event.
	c.setDamage = nil
	if surface != nil {
		c.setDamage = surface.SetDamage
	}
}

// renderFrame runs one frame if one was requested, or regardless when force is set. It returns
// whether the frame ran; the caller decides whether that frame is presented.
func (c *eventContext) renderFrame(screenWidth, screenHeight int, deviceScaleFactor float64, force bool) (ran bool, err error) {
	if screenWidth == 0 || screenHeight == 0 {
		return false, nil
	}
	if !force && !c.frameRequested.Load() {
		return false, nil
	}
	c.frameRequested.Store(false)

	f, err := host.BeginFrame()
	if err != nil {
		return false, err
	}
	defer func() {
		if renderErr := f.End(); renderErr != nil {
			ran = false
			err = renderErr
		}
	}()

	screen := f.Screen(c.surface, screenWidth, screenHeight)
	if err := c.app.HandleEvent(FrameEvent{
		Window:    c.window,
		Screen:    screen,
		Scale:     deviceScaleFactor,
		Kept:      c.surface.Kept(),
		SetDamage: c.setDamage,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (c *eventContext) forceUpdateFrame(screenWidth, screenHeight int, deviceScaleFactor float64, ui *UserInterface) error {
	// The size change is queued as a ResizeEvent; hand it over before the frame.
	if err := ui.dispatchEvents(); err != nil {
		return err
	}
	needsSwapBuffers, err := c.renderFrame(screenWidth, screenHeight, deviceScaleFactor, true)
	if err != nil {
		return err
	}
	// The forced frame is presented between the loop's own, and is paced by them.
	if err := ui.pacer.flushCommandsAndWait(needsSwapBuffers, 0); err != nil {
		return err
	}
	return host.FinishForcedFrame()
}
