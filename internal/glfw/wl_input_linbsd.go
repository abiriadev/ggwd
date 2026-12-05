// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Linux input-event-codes.h mouse button constants.
const (
	wlBtnLeft    uint32 = 0x110
	wlBtnRight   uint32 = 0x111
	wlBtnMiddle  uint32 = 0x112
	wlBtnSide    uint32 = 0x113
	wlBtnExtra   uint32 = 0x114
	wlBtnForward uint32 = 0x115
	wlBtnBack    uint32 = 0x116
	wlBtnTask    uint32 = 0x117
)

// wlBuildEvdevKeyTables constructs the Linux evdev keycode <-> GLFW Key lookup tables.
func wlBuildEvdevKeyTables() (keycodes [256]Key, scancodes [KeyLast + 1]int) {
	for i := range keycodes {
		keycodes[i] = KeyUnknown
	}
	for i := range scancodes {
		scancodes[i] = -1
	}

	keycodes[1] = KeyEscape
	keycodes[2] = Key1
	keycodes[3] = Key2
	keycodes[4] = Key3
	keycodes[5] = Key4
	keycodes[6] = Key5
	keycodes[7] = Key6
	keycodes[8] = Key7
	keycodes[9] = Key8
	keycodes[10] = Key9
	keycodes[11] = Key0
	keycodes[12] = KeyMinus
	keycodes[13] = KeyEqual
	keycodes[14] = KeyBackspace
	keycodes[15] = KeyTab
	keycodes[16] = KeyQ
	keycodes[17] = KeyW
	keycodes[18] = KeyE
	keycodes[19] = KeyR
	keycodes[20] = KeyT
	keycodes[21] = KeyY
	keycodes[22] = KeyU
	keycodes[23] = KeyI
	keycodes[24] = KeyO
	keycodes[25] = KeyP
	keycodes[26] = KeyLeftBracket
	keycodes[27] = KeyRightBracket
	keycodes[28] = KeyEnter
	keycodes[29] = KeyLeftControl
	keycodes[30] = KeyA
	keycodes[31] = KeyS
	keycodes[32] = KeyD
	keycodes[33] = KeyF
	keycodes[34] = KeyG
	keycodes[35] = KeyH
	keycodes[36] = KeyJ
	keycodes[37] = KeyK
	keycodes[38] = KeyL
	keycodes[39] = KeySemicolon
	keycodes[40] = KeyApostrophe
	keycodes[41] = KeyGraveAccent
	keycodes[42] = KeyLeftShift
	keycodes[43] = KeyBackslash
	keycodes[44] = KeyZ
	keycodes[45] = KeyX
	keycodes[46] = KeyC
	keycodes[47] = KeyV
	keycodes[48] = KeyB
	keycodes[49] = KeyN
	keycodes[50] = KeyM
	keycodes[51] = KeyComma
	keycodes[52] = KeyPeriod
	keycodes[53] = KeySlash
	keycodes[54] = KeyRightShift
	keycodes[55] = KeyKPMultiply
	keycodes[56] = KeyLeftAlt
	keycodes[57] = KeySpace
	keycodes[58] = KeyCapsLock
	keycodes[59] = KeyF1
	keycodes[60] = KeyF2
	keycodes[61] = KeyF3
	keycodes[62] = KeyF4
	keycodes[63] = KeyF5
	keycodes[64] = KeyF6
	keycodes[65] = KeyF7
	keycodes[66] = KeyF8
	keycodes[67] = KeyF9
	keycodes[68] = KeyF10
	keycodes[69] = KeyNumLock
	keycodes[70] = KeyScrollLock
	keycodes[71] = KeyKP7
	keycodes[72] = KeyKP8
	keycodes[73] = KeyKP9
	keycodes[74] = KeyKPSubtract
	keycodes[75] = KeyKP4
	keycodes[76] = KeyKP5
	keycodes[77] = KeyKP6
	keycodes[78] = KeyKPAdd
	keycodes[79] = KeyKP1
	keycodes[80] = KeyKP2
	keycodes[81] = KeyKP3
	keycodes[82] = KeyKP0
	keycodes[83] = KeyKPDecimal
	keycodes[86] = KeyWorld2
	keycodes[87] = KeyF11
	keycodes[88] = KeyF12
	keycodes[96] = KeyKPEnter
	keycodes[97] = KeyRightControl
	keycodes[98] = KeyKPDivide
	keycodes[99] = KeyPrintScreen
	keycodes[100] = KeyRightAlt
	keycodes[102] = KeyHome
	keycodes[103] = KeyUp
	keycodes[104] = KeyPageUp
	keycodes[105] = KeyLeft
	keycodes[106] = KeyRight
	keycodes[107] = KeyEnd
	keycodes[108] = KeyDown
	keycodes[109] = KeyPageDown
	keycodes[110] = KeyInsert
	keycodes[111] = KeyDelete
	keycodes[117] = KeyKPEqual
	keycodes[119] = KeyPause
	keycodes[125] = KeyLeftSuper
	keycodes[126] = KeyRightSuper
	keycodes[127] = KeyMenu
	keycodes[183] = KeyF13
	keycodes[184] = KeyF14
	keycodes[185] = KeyF15
	keycodes[186] = KeyF16
	keycodes[187] = KeyF17
	keycodes[188] = KeyF18
	keycodes[189] = KeyF19
	keycodes[190] = KeyF20
	keycodes[191] = KeyF21
	keycodes[192] = KeyF22
	keycodes[193] = KeyF23
	keycodes[194] = KeyF24

	for sc, k := range keycodes {
		if k >= 0 && int(k) < len(scancodes) {
			scancodes[k] = sc
		}
	}

	return keycodes, scancodes
}

func wlEnsureKeyTables() {
	if _glfw.platformWindow.wl.keycodes[1] == KeyEscape {
		return
	}
	_glfw.platformWindow.wl.keycodes, _glfw.platformWindow.wl.scancodes = wlBuildEvdevKeyTables()
}

func wlTranslateEvdevKey(scancode uint32) Key {
	wlEnsureKeyTables()
	if int(scancode) >= len(_glfw.platformWindow.wl.keycodes) {
		return KeyUnknown
	}
	return _glfw.platformWindow.wl.keycodes[scancode]
}

func wlEvdevButtonToGLFW(button uint32) (MouseButton, bool) {
	if button < wlBtnLeft || button > wlBtnTask {
		return 0, false
	}
	return MouseButton(button - wlBtnLeft), true
}

func wlWindowScale(w *Window) float64 {
	if w == nil {
		return 1
	}
	if w.platform.wl.contentScale > 0 {
		return w.platform.wl.contentScale
	}
	if w.platform.wl.fractionalScale120 > 0 {
		return float64(w.platform.wl.fractionalScale120) / 120.0
	}
	if w.platform.wl.bufferScale > 0 {
		return float64(w.platform.wl.bufferScale)
	}
	return 1
}

// wlSurfaceLookup resolves a wl_surface proxy to its owning Window and surface kind.
func wlSurfaceLookup(surface uintptr) (wlSurfaceTarget, bool) {
	if surface == 0 {
		return wlSurfaceTarget{}, false
	}
	if t, ok := _glfw.platformWindow.wl.surfaces[surface]; ok && t.window != nil {
		return t, true
	}
	for _, w := range _glfw.windows {
		if w.platform.wl.surface == surface {
			return wlSurfaceTarget{window: w, kind: wlSurfaceContent}, true
		}
		if w.platform.wl.csd.surface != 0 && w.platform.wl.csd.surface == surface {
			return wlSurfaceTarget{window: w, kind: wlSurfaceCSDTitlebar}, true
		}
	}
	return wlSurfaceTarget{}, false
}

// --- Seat lifecycle ---

// wlOnSeatGlobal binds wl_seat when advertised by wl_registry.global (called by W1).
func wlOnSeatGlobal(name, version uint32) {
	wlEnsureKeyTables()
	wl := &_glfw.platformWindow.wl
	if wl.registry == 0 || wlSeatInterface == 0 {
		return
	}

	if wl.seat.proxy != 0 {
		wlOnSeatRemoved()
	}

	maxClientVer := uint32((*wlInterface)(unsafe.Pointer(wlSeatInterface)).version)
	bindVer := version
	if bindVer > 8 {
		bindVer = 8
	}
	if maxClientVer > 0 && bindVer > maxClientVer {
		bindVer = maxClientVer
	}
	if bindVer == 0 {
		bindVer = 1
	}

	proxy := wlRegistryBindReq(wl.registry, name, wlSeatInterface, bindVer)
	if proxy == 0 {
		return
	}

	seat := &wl.seat
	seat.proxy = proxy
	seat.name = name
	seat.version = bindVer
	seat.repeatRate = 25
	seat.repeatDelay = 600

	if seat.xkbContext == 0 && xkbContextNew != nil {
		seat.xkbContext = xkbContextNew(xkbContextNoFlags)
	}

	_ = wlAddDispatcher(proxy, wlHandleSeatEvent)

	wlInitDataDevice()
	wlInitTextInput()
}

// wlOnSeatRemoved cleans up seat, pointer, keyboard, touch, data device, and IME
// when wl_registry.global_remove withdraws the seat (called by W1).
func wlOnSeatRemoved() {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat

	wlDestroyDataDevice()
	wlDestroyTextInput()
	wlReleasePointer()
	wlReleaseKeyboard()

	if seat.touch != 0 {
		wlTouchReleaseReq(seat.touch)
		seat.touch = 0
	}

	wlDestroyCursorResources()
	wlDestroyXKBState()

	if seat.xkbContext != 0 {
		xkbContextUnref(seat.xkbContext)
		seat.xkbContext = 0
	}

	if seat.proxy != 0 {
		wlSeatReleaseReq(seat.proxy)
		seat.proxy = 0
	}

	seat.name = 0
	seat.version = 0
	seat.capabilities = 0
	seat.serials = wlSerialState{}
	wl.disabledCursorWindow = nil
}

func wlHandleSeatEvent(proxy uintptr, opcode uint32, args []wlArg) {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat
	if proxy != seat.proxy {
		return
	}

	switch opcode {
	case wlSeatEventCapabilities:
		if len(args) < 1 {
			return
		}
		caps := args[0].Uint32()
		seat.capabilities = caps

		if caps&wlSeatCapabilityPointer != 0 {
			if seat.pointer == 0 {
				seat.pointer = wlSeatGetPointerReq(seat.proxy)
				if seat.pointer != 0 {
					_ = wlAddDispatcher(seat.pointer, wlHandlePointerEvent)
					if wl.cursorShapeMgr != 0 {
						seat.cursorShapeDev = wpCursorShapeMgrGetPointerReq(wl.cursorShapeMgr, seat.pointer)
					}
				}
			}
		} else if seat.pointer != 0 {
			wlReleasePointer()
		}

		if caps&wlSeatCapabilityKeyboard != 0 {
			if seat.keyboard == 0 {
				seat.keyboard = wlSeatGetKeyboardReq(seat.proxy)
				if seat.keyboard != 0 {
					_ = wlAddDispatcher(seat.keyboard, wlHandleKeyboardEvent)
				}
			}
		} else if seat.keyboard != 0 {
			wlReleaseKeyboard()
		}

	case wlSeatEventName:
		// Informational seat name; no action needed.
	}
}

func wlReleasePointer() {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat

	wlDisablePointerLock()

	if seat.cursorShapeDev != 0 {
		wpCursorShapeDevDestroyReq(seat.cursorShapeDev)
		seat.cursorShapeDev = 0
	}

	if w := seat.pointerFocus; w != nil {
		if seat.pointerTarget.kind != wlSurfaceContent {
			wlCSDHandlePointerLeave(w, seat.pointerTarget.kind, 0)
		} else {
			w.platform.wl.hovered = false
			w.inputCursorEnter(false)
		}
	}

	if seat.pointer != 0 {
		wlPointerReleaseReq(seat.pointer)
		seat.pointer = 0
	}

	seat.pointerFocus = nil
	seat.pointerTarget = wlSurfaceTarget{}
	seat.pointerEnterSer = 0
	seat.serials.lastPointerEnter = 0
	seat.serials.lastPointerButton = 0
	seat.serials.lastPointerButtonSeat = 0
	seat.serials.lastPointerButtonWin = nil
	wlResetPointerAxisFrame(seat)
	seat.scrollFingerActive = false
	seat.pointerHasLastLogical = false
}

func wlReleaseKeyboard() {
	seat := &_glfw.platformWindow.wl.seat

	wlCancelKeyRepeat()

	if w := seat.keyboardFocus; w != nil {
		seat.keyboardFocus = nil
		wlOnWindowFocusChanged(w, false)
		w.inputWindowFocus(false)
	}

	if seat.keyboard != 0 {
		wlKeyboardReleaseReq(seat.keyboard)
		seat.keyboard = 0
	}

	if seat.xkbComposeState != 0 {
		xkbComposeStateReset(seat.xkbComposeState)
	}
	seat.xkbMods = 0
	seat.xkbGroup = 0
}

func wlDestroyXKBState() {
	seat := &_glfw.platformWindow.wl.seat
	if seat.xkbComposeState != 0 {
		xkbComposeStateUnref(seat.xkbComposeState)
		seat.xkbComposeState = 0
	}
	if seat.xkbComposeTable != 0 {
		xkbComposeTableUnref(seat.xkbComposeTable)
		seat.xkbComposeTable = 0
	}
	if seat.xkbState != 0 {
		xkbStateUnref(seat.xkbState)
		seat.xkbState = 0
	}
	if seat.xkbKeymap != 0 {
		xkbKeymapUnref(seat.xkbKeymap)
		seat.xkbKeymap = 0
	}
}

func wlDestroyCursorResources() {
	seat := &_glfw.platformWindow.wl.seat
	if seat.cursorViewport != 0 {
		wpViewportDestroyReq(seat.cursorViewport)
		seat.cursorViewport = 0
	}
	if seat.cursorSurface != 0 {
		wlSurfaceDestroyReq(seat.cursorSurface)
		seat.cursorSurface = 0
	}
	if seat.cursorTheme != 0 && wlCursorThemeDestroy != nil {
		wlCursorThemeDestroy(seat.cursorTheme)
		seat.cursorTheme = 0
		seat.cursorThemeSize = 0
	}
	seat.cursorSurfaceScale = 0
}

// --- Pointer event handling ---

func wlResetPointerAxisFrame(seat *wlSeatState) {
	seat.pointerFrameAxis = [2]float64{}
	seat.pointerAxisDisc = [2]int32{}
	seat.pointerAxisVal120 = [2]int32{}
	seat.pointerAxisStop = [2]bool{}
	seat.pointerAxisSrc = 0
	seat.pointerHasAxis = false
	seat.pointerHasAxisSrc = false
}

// wlScrollFrameParams captures accumulated Wayland pointer axis events for one frame.
type wlScrollFrameParams struct {
	axis      [2]float64 // [0]=vertical, [1]=horizontal in Wayland surface-local coords
	discrete  [2]int32
	value120  [2]int32
	stop      [2]bool
	source    uint32
	hasSource bool
	wasFinger bool
}

// wlScrollFrameResult is the GLFW scroll event derived from a Wayland pointer frame.
type wlScrollFrameResult struct {
	xoff       float64
	yoff       float64
	line       float64
	phase      ScrollPhase
	precise    bool
	emit       bool
	nextFinger bool
}

// wlComputeScrollFrame translates accumulated Wayland axis events into GLFW scroll parameters.
// Wayland positive vertical = down, positive horizontal = right; GLFW negates both axes.
func wlComputeScrollFrame(p wlScrollFrameParams) wlScrollFrameResult {
	res := wlScrollFrameResult{nextFinger: p.wasFinger}

	isFinger := p.hasSource && p.source == wlPointerAxisSourceFinger
	isContinuous := p.hasSource && p.source == wlPointerAxisSourceContinuous
	hasAnyStop := p.stop[0] || p.stop[1]
	hasAxisDelta := p.axis[0] != 0 || p.axis[1] != 0
	hasV120 := p.value120[0] != 0 || p.value120[1] != 0
	hasDisc := p.discrete[0] != 0 || p.discrete[1] != 0

	if isFinger || isContinuous {
		res.line = PreciseLine
		res.precise = true
		res.xoff = -p.axis[wlPointerAxisHorizontalScroll] / PreciseLine
		res.yoff = -p.axis[wlPointerAxisVerticalScroll] / PreciseLine

		if isFinger {
			if hasAnyStop && !hasAxisDelta {
				if p.wasFinger {
					res.phase = ScrollPhaseEnded
					res.emit = true
					res.nextFinger = false
				}
				return res
			}
			if hasAxisDelta {
				if !p.wasFinger {
					res.phase = ScrollPhaseBegan
				} else {
					res.phase = ScrollPhaseChanged
				}
				res.nextFinger = !hasAnyStop
				res.emit = true
			}
			return res
		}

		// Continuous non-finger source (e.g. trackpoint / continuous wheel).
		res.phase = ScrollPhaseNone
		res.emit = hasAxisDelta
		return res
	}

	// Wheel / WheelTilt / unspecified source (v1..v4 compositors).
	if hasV120 {
		vV := p.value120[wlPointerAxisVerticalScroll]
		vH := p.value120[wlPointerAxisHorizontalScroll]
		if vV%120 != 0 || vH%120 != 0 {
			// High-resolution / free-spinning wheel: report precise points.
			res.precise = true
			res.line = PreciseLine
			res.xoff = (-float64(vH) / 120.0) * (float64(x11WheelLine) / PreciseLine)
			res.yoff = (-float64(vV) / 120.0) * (float64(x11WheelLine) / PreciseLine)
		} else {
			res.precise = false
			res.line = x11WheelLine
			res.xoff = -float64(vH) / 120.0
			res.yoff = -float64(vV) / 120.0
		}
		res.phase = ScrollPhaseNone
		res.emit = true
		return res
	}

	if hasDisc {
		res.precise = false
		res.line = x11WheelLine
		res.xoff = -float64(p.discrete[wlPointerAxisHorizontalScroll])
		res.yoff = -float64(p.discrete[wlPointerAxisVerticalScroll])
		res.phase = ScrollPhaseNone
		res.emit = true
		return res
	}

	if hasAxisDelta {
		// Fallback for older compositors or wheel events without discrete/value120.
		res.precise = false
		res.line = x11WheelLine
		res.xoff = -p.axis[wlPointerAxisHorizontalScroll] / 10.0
		res.yoff = -p.axis[wlPointerAxisVerticalScroll] / 10.0
		res.phase = ScrollPhaseNone
		res.emit = true
		return res
	}

	// Axis stop without source (rare): end any active finger gesture.
	if hasAnyStop && p.wasFinger {
		res.line = PreciseLine
		res.precise = true
		res.phase = ScrollPhaseEnded
		res.emit = true
		res.nextFinger = false
	}

	return res
}

func wlFlushPointerAxisFrame(seat *wlSeatState) {
	if !seat.pointerHasAxis {
		return
	}
	p := wlScrollFrameParams{
		axis:      seat.pointerFrameAxis,
		discrete:  seat.pointerAxisDisc,
		value120:  seat.pointerAxisVal120,
		stop:      seat.pointerAxisStop,
		source:    seat.pointerAxisSrc,
		hasSource: seat.pointerHasAxisSrc,
		wasFinger: seat.scrollFingerActive,
	}
	wlResetPointerAxisFrame(seat)

	res := wlComputeScrollFrame(p)
	seat.scrollFingerActive = res.nextFinger

	if !res.emit {
		return
	}
	if seat.pointerFocus != nil && seat.pointerTarget.kind == wlSurfaceContent {
		seat.pointerFocus.inputScroll(res.xoff, res.yoff, res.line, seat.xkbMods, res.phase, res.precise)
	}
}

func wlHandlePointerEvent(proxy uintptr, opcode uint32, args []wlArg) {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat
	if proxy != seat.pointer {
		return
	}

	switch opcode {
	case wlPointerEventEnter:
		if len(args) < 4 {
			return
		}
		serial := args[0].Uint32()
		surface := args[1].Object()
		sx := args[2].FixedFloat64()
		sy := args[3].FixedFloat64()

		target, ok := wlSurfaceLookup(surface)
		if !ok || target.window == nil {
			seat.pointerFocus = nil
			seat.pointerTarget = wlSurfaceTarget{}
			seat.pointerEnterSer = 0
			return
		}

		// Recovery safety net: receiving a normal pointer enter after the
		// post-start_drag sync completed means the compositor is no longer
		// holding an active drag grab.
		if drag := seat.data.activeDrag; drag != nil && drag.syncDone && !drag.dropPerformed {
			wlFinishActiveDrag(false)
		}

		seat.pointerEnterSer = serial
		seat.serials.lastPointerEnter = serial
		seat.pointerTarget = target
		seat.pointerFocus = target.window
		seat.pointerX = sx
		seat.pointerY = sy
		seat.pointerLastLogicalX = sx
		seat.pointerLastLogicalY = sy
		seat.pointerHasLastLogical = true

		if target.kind != wlSurfaceContent {
			wlCSDHandlePointerEnter(target.window, target.kind, serial, sx, sy)
			return
		}

		w := target.window
		w.platform.wl.hovered = true
		wlSyncCursorOnWindow(w)

		scale := wlWindowScale(w)
		px, py := sx*scale, sy*scale
		w.platform.wl.cursorPosX = px
		w.platform.wl.cursorPosY = py

		w.inputCursorEnter(true)
		if w.cursorMode == CursorDisabled {
			wlEnablePointerLock(w)
		} else {
			w.inputCursorPos(px, py, seat.xkbMods)
		}

	case wlPointerEventLeave:
		if len(args) < 2 {
			return
		}
		serial := args[0].Uint32()
		surface := args[1].Object()

		target, ok := wlSurfaceLookup(surface)
		if !ok {
			target = seat.pointerTarget
		}

		wlResetPointerAxisFrame(seat)
		seat.scrollFingerActive = false
		seat.pointerHasLastLogical = false

		if target.window != nil {
			if seat.serials.lastPointerButtonWin == target.window {
				seat.serials.lastPointerButton = 0
				seat.serials.lastPointerButtonSeat = 0
				seat.serials.lastPointerButtonWin = nil
				clear(seat.serials.pressedButtons)
			}
			if target.kind != wlSurfaceContent {
				wlCSDHandlePointerLeave(target.window, target.kind, serial)
			} else {
				target.window.platform.wl.hovered = false
				target.window.inputCursorEnter(false)
			}
		}

		seat.pointerFocus = nil
		seat.pointerTarget = wlSurfaceTarget{}
		seat.pointerEnterSer = 0

	case wlPointerEventMotion:
		if len(args) < 3 {
			return
		}
		timeMs := args[0].Uint32()
		sx := args[1].FixedFloat64()
		sy := args[2].FixedFloat64()

		target := seat.pointerTarget
		if target.window == nil {
			return
		}

		dx := sx - seat.pointerLastLogicalX
		dy := sy - seat.pointerLastLogicalY
		seat.pointerLastLogicalX = sx
		seat.pointerLastLogicalY = sy
		hasPrev := seat.pointerHasLastLogical
		seat.pointerHasLastLogical = true

		seat.pointerX = sx
		seat.pointerY = sy

		if target.kind != wlSurfaceContent {
			wlCSDHandlePointerMotion(target.window, target.kind, timeMs, sx, sy)
			return
		}

		w := target.window
		scale := wlWindowScale(w)
		if w.cursorMode == CursorDisabled {
			if seat.relativePointer == 0 && hasPrev {
				// Fallback virtual cursor when relative pointer protocol is unavailable.
				w.inputCursorPos(w.virtualCursorPosX+dx*scale, w.virtualCursorPosY+dy*scale, seat.xkbMods)
			}
			return
		}

		px, py := sx*scale, sy*scale
		w.platform.wl.cursorPosX = px
		w.platform.wl.cursorPosY = py
		w.inputCursorPos(px, py, seat.xkbMods)

	case wlPointerEventButton:
		if len(args) < 4 {
			return
		}
		serial := args[0].Uint32()
		timeMs := args[1].Uint32()
		button := args[2].Uint32()
		state := args[3].Uint32()

		target := seat.pointerTarget
		if target.window == nil {
			return
		}

		seat.serials.lastInputSerial = serial

		// Recovery safety net: receiving a pointer button event after the
		// post-start_drag sync completed means no compositor drag grab is active.
		if drag := seat.data.activeDrag; drag != nil && drag.syncDone && !drag.dropPerformed {
			wlFinishActiveDrag(false)
		}

		if target.kind != wlSurfaceContent {
			wlCSDHandlePointerButton(target.window, target.kind, serial, timeMs, button, state)
			return
		}

		// Track content-surface implicit pointer grab: the grab begins on the
		// first pressed button (0 -> 1) and lasts until all buttons release
		// (1 -> 0), so pressing/releasing a second button does not overwrite or
		// clear the initial grab serial required by start_drag / move / resize.
		if state == wlPointerButtonStatePressed {
			if seat.serials.pressedButtons == nil {
				seat.serials.pressedButtons = map[uint32]struct{}{}
			}
			if len(seat.serials.pressedButtons) == 0 || seat.serials.lastPointerButtonWin != target.window {
				clear(seat.serials.pressedButtons)
				seat.serials.lastPointerButton = serial
				seat.serials.lastPointerButtonSeat = seat.proxy
				seat.serials.lastPointerButtonWin = target.window
			}
			seat.serials.pressedButtons[button] = struct{}{}
		} else if seat.serials.lastPointerButtonWin == target.window {
			delete(seat.serials.pressedButtons, button)
			if len(seat.serials.pressedButtons) == 0 {
				seat.serials.lastPointerButton = 0
				seat.serials.lastPointerButtonSeat = 0
				seat.serials.lastPointerButtonWin = nil
			}
		}

		mb, ok := wlEvdevButtonToGLFW(button)
		if !ok {
			return
		}
		action := Release
		if state == wlPointerButtonStatePressed {
			action = Press
		}
		target.window.inputMouseClick(mb, action, seat.xkbMods)

	case wlPointerEventAxis:
		if len(args) < 3 {
			return
		}
		axis := args[1].Uint32()
		val := args[2].FixedFloat64()
		if axis > wlPointerAxisHorizontalScroll {
			return
		}
		seat.pointerFrameAxis[axis] += val
		seat.pointerHasAxis = true
		if wlProxyGetVersion(seat.pointer) < 5 {
			wlFlushPointerAxisFrame(seat)
		}

	case wlPointerEventAxisSource:
		if len(args) < 1 {
			return
		}
		seat.pointerAxisSrc = args[0].Uint32()
		seat.pointerHasAxisSrc = true

	case wlPointerEventAxisStop:
		if len(args) < 2 {
			return
		}
		axis := args[1].Uint32()
		if axis > wlPointerAxisHorizontalScroll {
			return
		}
		seat.pointerAxisStop[axis] = true
		seat.pointerHasAxis = true

	case wlPointerEventAxisDiscrete:
		if len(args) < 2 {
			return
		}
		axis := args[0].Uint32()
		disc := args[1].Int32()
		if axis > wlPointerAxisHorizontalScroll {
			return
		}
		seat.pointerAxisDisc[axis] += disc
		seat.pointerHasAxis = true

	case wlPointerEventAxisValue120:
		if len(args) < 2 {
			return
		}
		axis := args[0].Uint32()
		v120 := args[1].Int32()
		if axis > wlPointerAxisHorizontalScroll {
			return
		}
		seat.pointerAxisVal120[axis] += v120
		seat.pointerHasAxis = true

	case wlPointerEventFrame:
		wlFlushPointerAxisFrame(seat)

	case wlPointerEventAxisRelativeDir:
		// Informational only; axis value sign already encodes direction.
	}
}

// --- Pointer constraints & relative pointer ---

func wlEnablePointerLock(w *Window) {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat
	if w == nil || seat.pointer == 0 || w.platform.wl.surface == 0 {
		return
	}

	if wl.relativePointerMgr != 0 && seat.relativePointer == 0 {
		rp := zwpRelativePointerMgrGetReq(wl.relativePointerMgr, seat.pointer)
		if rp != 0 {
			seat.relativePointer = rp
			_ = wlAddDispatcher(rp, wlHandleRelativePointerEvent)
		}
	}

	if wl.pointerConstraints != 0 && seat.lockedPointer == 0 {
		lp := zwpPointerConstraintsLockReq(wl.pointerConstraints, w.platform.wl.surface, seat.pointer, 0, zwpPointerConstraintsLifetimePersist)
		if lp != 0 {
			seat.lockedPointer = lp
			_ = wlAddDispatcher(lp, wlHandleLockedPointerEvent)
		}
	}
}

func wlDisablePointerLock() {
	seat := &_glfw.platformWindow.wl.seat
	if seat.relativePointer != 0 {
		zwpRelativePointerDestroyReq(seat.relativePointer)
		seat.relativePointer = 0
	}
	if seat.lockedPointer != 0 {
		zwpLockedPointerDestroyReq(seat.lockedPointer)
		seat.lockedPointer = 0
	}
	if seat.confinedPointer != 0 {
		zwpConfinedPointerDestroyReq(seat.confinedPointer)
		seat.confinedPointer = 0
	}
}

func wlHandleRelativePointerEvent(proxy uintptr, opcode uint32, args []wlArg) {
	if opcode != zwpRelativePointerEventRelMotion || len(args) < 6 {
		return
	}
	wl := &_glfw.platformWindow.wl
	w := wl.disabledCursorWindow
	if w == nil || w.cursorMode != CursorDisabled {
		return
	}

	var dx, dy float64
	if w.rawMouseMotion {
		dx = args[4].FixedFloat64()
		dy = args[5].FixedFloat64()
	} else {
		dx = args[2].FixedFloat64()
		dy = args[3].FixedFloat64()
	}

	scale := wlWindowScale(w)
	w.inputCursorPos(w.virtualCursorPosX+dx*scale, w.virtualCursorPosY+dy*scale, wl.seat.xkbMods)
}

func wlHandleLockedPointerEvent(proxy uintptr, opcode uint32, args []wlArg) {
	// locked / unlocked notifications require no additional protocol action.
}

func (w *Window) wlSetRawMouseMotion(enabled bool) error {
	// relative_motion always provides both accelerated and unaccelerated deltas.
	return nil
}

func wlRawMouseMotionSupported() bool {
	return _glfw.platformWindow.wl.relativePointerMgr != 0
}

func (w *Window) wlGetCursorPos() (xpos, ypos float64, err error) {
	return w.platform.wl.cursorPosX, w.platform.wl.cursorPosY, nil
}

// wlSetCursorPos is unsupported on Wayland (compositor controls cursor warping).
func (w *Window) wlSetCursorPos(xpos, ypos float64) error { return nil }

func (w *Window) wlSetCursorMode(mode int) error {
	wl := &_glfw.platformWindow.wl
	if mode == CursorDisabled {
		wl.disabledCursorWindow = w
		wlEnablePointerLock(w)
	} else {
		if wl.disabledCursorWindow == w {
			wlDisablePointerLock()
			wl.disabledCursorWindow = nil
		}
	}

	if wl.seat.pointerFocus == w && wl.seat.pointerTarget.kind == wlSurfaceContent {
		wlSyncCursorOnWindow(w)
	}
	return nil
}

// --- Cursor creation & application ---

// wlPadCursorDimensions pads cursor dimensions up to exact integer multiples of scale
// so wl_surface.set_buffer_scale(scale) never violates Wayland's buffer size constraint.
func wlPadCursorDimensions(width, height, scale int) (bufW, bufH int) {
	if scale <= 1 {
		return width, height
	}
	bufW = ((width + scale - 1) / scale) * scale
	bufH = ((height + scale - 1) / scale) * scale
	return bufW, bufH
}

// wlLogicalCursorHotspot converts pixel hotspot coordinates into Wayland logical coordinates.
func wlLogicalCursorHotspot(xhot, yhot int, scale float64) (int32, int32) {
	if scale <= 0 {
		scale = 1
	}
	return int32(math.Round(float64(xhot) / scale)), int32(math.Round(float64(yhot) / scale))
}

func wlStandardCursorToShape(shape StandardCursor) uint32 {
	switch shape {
	case ArrowCursor:
		return wpCursorShapeDefault
	case IBeamCursor:
		return wpCursorShapeText
	case CrosshairCursor:
		return wpCursorShapeCrosshair
	case HandCursor:
		return wpCursorShapePointer
	case HResizeCursor:
		return wpCursorShapeEWResize
	case VResizeCursor:
		return wpCursorShapeNSResize
	case ResizeNWSECursor:
		return wpCursorShapeNWSEResize
	case ResizeNESWCursor:
		return wpCursorShapeNESWResize
	case ResizeAllCursor:
		return wpCursorShapeAllScroll
	case NotAllowedCursor:
		return wpCursorShapeNotAllowed
	default:
		return wpCursorShapeDefault
	}
}

func wlStandardCursorThemeNames(shape StandardCursor) []string {
	switch shape {
	case IBeamCursor:
		return []string{"text", "xterm", "ibeam"}
	case CrosshairCursor:
		return []string{"crosshair", "tcross"}
	case HandCursor:
		return []string{"pointer", "hand2", "hand1"}
	case HResizeCursor:
		return []string{"ew-resize", "sb_h_double_arrow", "h_double_arrow", "size_hor"}
	case VResizeCursor:
		return []string{"ns-resize", "sb_v_double_arrow", "v_double_arrow", "size_ver"}
	case ResizeNWSECursor:
		return []string{"nwse-resize", "bd_double_arrow", "size_fdiag"}
	case ResizeNESWCursor:
		return []string{"nesw-resize", "fd_double_arrow", "size_bdiag"}
	case ResizeAllCursor:
		return []string{"all-scroll", "fleur", "move"}
	case NotAllowedCursor:
		return []string{"not-allowed", "crossed_circle", "forbidden"}
	default:
		return []string{"default", "left_ptr"}
	}
}

func wlCreateSHMBuffer(width, height int) (buffer, pool uintptr, data []byte, err error) {
	shm := _glfw.platformWindow.wl.shm
	if shm == 0 {
		return 0, 0, nil, fmt.Errorf("glfw: wayland: wl_shm unavailable: %w", PlatformError)
	}
	if width <= 0 || height <= 0 {
		return 0, 0, nil, fmt.Errorf("glfw: wayland: invalid shm buffer size %dx%d: %w", width, height, InvalidValue)
	}

	stride := width * 4
	size := stride * height

	fd, err := wlCreateSHMFD(size)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("glfw: wayland: failed to create shm fd: %w", PlatformError)
	}
	defer unix.Close(fd)

	mapped, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("glfw: wayland: mmap shm failed: %w", PlatformError)
	}

	pool = wlShmCreatePoolReq(shm, int32(fd), int32(size))
	if pool == 0 {
		_ = unix.Munmap(mapped)
		return 0, 0, nil, fmt.Errorf("glfw: wayland: wl_shm.create_pool failed: %w", PlatformError)
	}

	buffer = wlShmPoolCreateBufferReq(pool, 0, int32(width), int32(height), int32(stride), wlShmFormatARGB8888)
	if buffer == 0 {
		wlShmPoolDestroyReq(pool)
		_ = unix.Munmap(mapped)
		return 0, 0, nil, fmt.Errorf("glfw: wayland: wl_shm_pool.create_buffer failed: %w", PlatformError)
	}

	return buffer, pool, mapped, nil
}

func (c *Cursor) wlCreateCursor(img *image.NRGBA, xhot, yhot int) error {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return fmt.Errorf("glfw: wayland: invalid cursor dimensions %dx%d: %w", w, h, InvalidValue)
	}

	scale := 1
	bufW, bufH := wlPadCursorDimensions(w, h, scale)
	buffer, pool, data, err := wlCreateSHMBuffer(bufW, bufH)
	if err != nil {
		return err
	}

	// Copy NRGBA pixels into premultiplied ARGB8888 (native-endian uint32).
	dstStride := bufW * 4
	for y := range h {
		srcRow := img.PixOffset(b.Min.X, b.Min.Y+y)
		dstRow := y * dstStride
		for x := range w {
			s := srcRow + x*4
			r := uint32(img.Pix[s+0])
			g := uint32(img.Pix[s+1])
			bl := uint32(img.Pix[s+2])
			a := uint32(img.Pix[s+3])
			pr := (r*a + 127) / 255
			pg := (g*a + 127) / 255
			pb := (bl*a + 127) / 255
			argb := (a << 24) | (pr << 16) | (pg << 8) | pb
			*(*uint32)(unsafe.Pointer(&data[dstRow+x*4])) = argb
		}
	}

	c.platform.wl = wlCursorState{
		isStandard: false,
		buffer:     buffer,
		shmPool:    pool,
		shmData:    data,
		width:      bufW,
		height:     bufH,
		xhot:       xhot,
		yhot:       yhot,
		scale:      scale,
	}
	return nil
}

func (c *Cursor) wlCreateStandardCursor(shape StandardCursor) error {
	c.platform.wl = wlCursorState{
		shape:      shape,
		isStandard: true,
	}
	return nil
}

func (c *Cursor) wlDestroyCursor() error {
	st := &c.platform.wl
	if st.buffer != 0 {
		wlBufferDestroyReq(st.buffer)
		st.buffer = 0
	}
	if st.shmPool != 0 {
		wlShmPoolDestroyReq(st.shmPool)
		st.shmPool = 0
	}
	if len(st.shmData) > 0 {
		_ = unix.Munmap(st.shmData)
		st.shmData = nil
	}
	return nil
}

func (w *Window) wlSetCursor(cursor *Cursor) error {
	seat := &_glfw.platformWindow.wl.seat
	if seat.pointerFocus == w && seat.pointerTarget.kind == wlSurfaceContent {
		wlSyncCursorOnWindow(w)
	}
	return nil
}

func wlEnsureCursorSurface() uintptr {
	wl := &_glfw.platformWindow.wl
	if wl.seat.cursorSurface == 0 && wl.compositor != 0 {
		wl.seat.cursorSurface = wlCompositorCreateSurfaceReq(wl.compositor)
	}
	return wl.seat.cursorSurface
}

func wlEnsureCursorTheme(intScale int32) uintptr {
	if wlCursorThemeLoad == nil || _glfw.platformWindow.wl.shm == 0 {
		return 0
	}
	if intScale < 1 {
		intScale = 1
	}

	baseSize := _glfw.platformWindow.wl.cursorThemeSize
	if baseSize <= 0 {
		baseSize = 24
		if s := os.Getenv("XCURSOR_SIZE"); s != "" {
			if parsed, err := strconv.Atoi(s); err == nil && parsed > 0 {
				baseSize = int32(parsed)
			}
		}
		_glfw.platformWindow.wl.cursorThemeSize = baseSize
	}

	targetSize := baseSize * intScale
	seat := &_glfw.platformWindow.wl.seat
	if seat.cursorTheme != 0 && seat.cursorThemeSize == targetSize {
		return seat.cursorTheme
	}

	if seat.cursorTheme != 0 && wlCursorThemeDestroy != nil {
		wlCursorThemeDestroy(seat.cursorTheme)
		seat.cursorTheme = 0
		seat.cursorThemeSize = 0
	}

	themeName := _glfw.platformWindow.wl.cursorThemeName
	if themeName == "" {
		themeName = os.Getenv("XCURSOR_THEME")
		_glfw.platformWindow.wl.cursorThemeName = themeName
	}

	var namePtr uintptr
	var nameBuf []byte
	if themeName != "" {
		nameBuf = wlCString(themeName)
		namePtr = uintptr(unsafe.Pointer(&nameBuf[0]))
	}
	theme := wlCursorThemeLoad(namePtr, targetSize, _glfw.platformWindow.wl.shm)
	runtime.KeepAlive(nameBuf)
	if theme != 0 {
		seat.cursorTheme = theme
		seat.cursorThemeSize = targetSize
	}
	return theme
}

func wlApplyThemeCursor(w *Window, shape StandardCursor) {
	seat := &_glfw.platformWindow.wl.seat
	if seat.pointer == 0 || seat.pointerEnterSer == 0 || wlCursorThemeGetCursor == nil || wlCursorImageGetBuffer == nil {
		return
	}

	intScale := int32(math.Ceil(wlWindowScale(w)))
	if intScale < 1 {
		intScale = 1
	}

	theme := wlEnsureCursorTheme(intScale)
	if theme == 0 {
		return
	}

	var cursorPtr uintptr
	for _, name := range wlStandardCursorThemeNames(shape) {
		cursorPtr = wlCursorThemeGetCursor(theme, name)
		if cursorPtr != 0 {
			break
		}
	}
	if cursorPtr == 0 && shape != ArrowCursor {
		for _, name := range wlStandardCursorThemeNames(ArrowCursor) {
			cursorPtr = wlCursorThemeGetCursor(theme, name)
			if cursorPtr != 0 {
				break
			}
		}
	}
	if cursorPtr == 0 {
		return
	}

	cur := (*wlCursor)(unsafe.Pointer(cursorPtr))
	if cur.imageCount == 0 || cur.images == 0 {
		return
	}
	imgPtr := *(*uintptr)(unsafe.Pointer(cur.images))
	if imgPtr == 0 {
		return
	}
	img := (*wlCursorImage)(unsafe.Pointer(imgPtr))
	buf := wlCursorImageGetBuffer(imgPtr)
	if buf == 0 {
		return
	}

	surf := wlEnsureCursorSurface()
	if surf == 0 {
		return
	}

	// Ensure buffer dimensions are compatible with intScale; if not, fall back to scale 1.
	applyScale := intScale
	if applyScale > 1 && (int32(img.width)%applyScale != 0 || int32(img.height)%applyScale != 0) {
		applyScale = 1
	}
	wlSurfaceSetBufferScaleReq(surf, applyScale)
	seat.cursorSurfaceScale = applyScale
	wlSurfaceAttachReq(surf, buf, 0, 0)
	wlSurfaceDamageBufferReq(surf, 0, 0, int32(img.width), int32(img.height))
	wlSurfaceCommitReq(surf)

	hotX, hotY := wlLogicalCursorHotspot(int(img.hotspotX), int(img.hotspotY), float64(applyScale))
	wlPointerSetCursorReq(seat.pointer, seat.pointerEnterSer, surf, hotX, hotY)
}

func wlApplyCustomCursor(w *Window, c *Cursor) {
	seat := &_glfw.platformWindow.wl.seat
	st := &c.platform.wl
	if seat.pointer == 0 || seat.pointerEnterSer == 0 || st.buffer == 0 {
		return
	}

	surf := wlEnsureCursorSurface()
	if surf == 0 {
		return
	}

	scale := int32(st.scale)
	if scale < 1 {
		scale = 1
	}
	wlSurfaceSetBufferScaleReq(surf, scale)
	seat.cursorSurfaceScale = scale
	wlSurfaceAttachReq(surf, st.buffer, 0, 0)
	wlSurfaceDamageBufferReq(surf, 0, 0, int32(st.width), int32(st.height))
	wlSurfaceCommitReq(surf)

	hotX, hotY := wlLogicalCursorHotspot(st.xhot, st.yhot, float64(scale))
	wlPointerSetCursorReq(seat.pointer, seat.pointerEnterSer, surf, hotX, hotY)
}

// wlSyncCursorOnWindow re-applies the window's cursor when pointer focus or
// scale changes (called by W2 and W3).
func wlSyncCursorOnWindow(w *Window) {
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat
	if w == nil || seat.pointer == 0 || seat.pointerEnterSer == 0 {
		return
	}
	if seat.pointerFocus != w || seat.pointerTarget.kind != wlSurfaceContent {
		return
	}

	if w.cursorMode == CursorHidden || w.cursorMode == CursorDisabled {
		wlPointerSetCursorReq(seat.pointer, seat.pointerEnterSer, 0, 0, 0)
		seat.hiddenCursor = true
		return
	}
	seat.hiddenCursor = false

	if w.cursor != nil && !w.cursor.platform.wl.isStandard {
		wlApplyCustomCursor(w, w.cursor)
		return
	}

	shape := ArrowCursor
	if w.cursor != nil {
		shape = w.cursor.platform.wl.shape
	}

	if seat.cursorShapeDev == 0 && wl.cursorShapeMgr != 0 {
		seat.cursorShapeDev = wpCursorShapeMgrGetPointerReq(wl.cursorShapeMgr, seat.pointer)
	}
	if seat.cursorShapeDev != 0 {
		wpCursorShapeDevSetShapeReq(seat.cursorShapeDev, seat.pointerEnterSer, wlStandardCursorToShape(shape))
		return
	}

	wlApplyThemeCursor(w, shape)
}

// --- Keyboard, libxkbcommon, xkb_compose, and key repeat ---

func wlXKBModBit(keymap uintptr, name string) uint32 {
	if keymap == 0 || xkbKeymapModGetIndex == nil {
		return 0
	}
	idx := xkbKeymapModGetIndex(keymap, name)
	if idx == xkbModInvalid || idx >= 32 {
		return 0
	}
	return 1 << idx
}

func wlCurrentLocale() string {
	for _, env := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return "C"
}

func wlHandleKeyboardEvent(proxy uintptr, opcode uint32, args []wlArg) {
	seat := &_glfw.platformWindow.wl.seat
	if proxy != seat.keyboard {
		return
	}

	switch opcode {
	case wlKeyboardEventKeymap:
		if len(args) < 3 {
			return
		}
		format := args[0].Uint32()
		fd := int(args[1].FD())
		size := int(args[2].Uint32())
		if fd >= 0 {
			defer unix.Close(fd)
		}

		if format != wlKeyboardKeymapFormatXKB1 || fd < 0 || size <= 0 {
			return
		}
		if xkbKeymapNewFromString == nil || xkbStateNew == nil {
			return
		}

		data, err := unix.Mmap(fd, 0, size, unix.PROT_READ, unix.MAP_PRIVATE)
		if err != nil {
			return
		}
		defer unix.Munmap(data)

		if seat.xkbContext == 0 && xkbContextNew != nil {
			seat.xkbContext = xkbContextNew(xkbContextNoFlags)
		}
		if seat.xkbContext == 0 {
			return
		}

		var keymap uintptr
		if xkbKeymapNewFromBuffer != nil {
			bufLen := len(data)
			for bufLen > 0 && data[bufLen-1] == 0 {
				bufLen--
			}
			if bufLen > 0 {
				keymap = xkbKeymapNewFromBuffer(seat.xkbContext, uintptr(unsafe.Pointer(&data[0])), uintptr(bufLen), xkbKeymapFormatTextV1, xkbKeymapCompileNoFlags)
			}
		} else if data[len(data)-1] == 0 {
			keymap = xkbKeymapNewFromString(seat.xkbContext, uintptr(unsafe.Pointer(&data[0])), xkbKeymapFormatTextV1, xkbKeymapCompileNoFlags)
		} else {
			nulCopy := make([]byte, len(data)+1)
			copy(nulCopy, data)
			keymap = xkbKeymapNewFromString(seat.xkbContext, uintptr(unsafe.Pointer(&nulCopy[0])), xkbKeymapFormatTextV1, xkbKeymapCompileNoFlags)
			runtime.KeepAlive(nulCopy)
		}
		if keymap == 0 {
			return
		}
		state := xkbStateNew(keymap)
		if state == 0 {
			xkbKeymapUnref(keymap)
			return
		}

		wlDestroyXKBState()
		seat.xkbKeymap = keymap
		seat.xkbState = state
		seat.xkbShiftMask = wlXKBModBit(keymap, "Shift")
		seat.xkbCtrlMask = wlXKBModBit(keymap, "Control")
		seat.xkbAltMask = wlXKBModBit(keymap, "Mod1")
		seat.xkbSuperMask = wlXKBModBit(keymap, "Mod4")
		seat.xkbCapsLockMask = wlXKBModBit(keymap, "Lock")
		seat.xkbNumLockMask = wlXKBModBit(keymap, "Mod2")

		if xkbComposeTableNewFromLocale != nil && xkbComposeStateNew != nil {
			table := xkbComposeTableNewFromLocale(seat.xkbContext, wlCurrentLocale(), xkbComposeCompileNoFlags)
			if table != 0 {
				seat.xkbComposeTable = table
				seat.xkbComposeState = xkbComposeStateNew(table, xkbComposeStateNoFlags)
			}
		}

	case wlKeyboardEventEnter:
		if len(args) < 3 {
			return
		}
		serial := args[0].Uint32()
		surface := args[1].Object()
		target, ok := wlSurfaceLookup(surface)
		if !ok || target.window == nil {
			return
		}
		w := target.window

		seat.serials.lastKeyboardEnter = serial
		seat.serials.lastInputSerial = serial

		if seat.keyboardFocus != nil && seat.keyboardFocus != w {
			prev := seat.keyboardFocus
			wlCancelKeyRepeat()
			seat.keyboardFocus = nil
			wlOnWindowFocusChanged(prev, false)
			prev.inputWindowFocus(false)
		}

		wasFocused := seat.keyboardFocus == w
		seat.keyboardFocus = w
		if !wasFocused {
			w.inputWindowFocus(true)
			wlOnWindowFocusChanged(w, true)
		}
		if w.cursorMode == CursorDisabled {
			wlEnablePointerLock(w)
		}

	case wlKeyboardEventLeave:
		if len(args) < 2 {
			return
		}
		surface := args[1].Object()
		wlCancelKeyRepeat()

		var w *Window
		if target, ok := wlSurfaceLookup(surface); ok && target.window != nil {
			w = target.window
		} else {
			w = seat.keyboardFocus
		}

		if w != nil && seat.keyboardFocus == w {
			seat.keyboardFocus = nil
			wlOnWindowFocusChanged(w, false)
			w.inputWindowFocus(false)
		}
		if seat.xkbComposeState != 0 {
			xkbComposeStateReset(seat.xkbComposeState)
		}

	case wlKeyboardEventModifiers:
		if len(args) < 5 || seat.xkbState == 0 {
			return
		}
		depressed := args[1].Uint32()
		latched := args[2].Uint32()
		locked := args[3].Uint32()
		group := args[4].Uint32()

		xkbStateUpdateMask(seat.xkbState, depressed, latched, locked, 0, 0, group)
		seat.xkbGroup = group

		effective := depressed | latched | locked
		var mods ModifierKey
		if effective&seat.xkbShiftMask != 0 {
			mods |= ModShift
		}
		if effective&seat.xkbCtrlMask != 0 {
			mods |= ModControl
		}
		if effective&seat.xkbAltMask != 0 {
			mods |= ModAlt
		}
		if effective&seat.xkbSuperMask != 0 {
			mods |= ModSuper
		}
		if locked&seat.xkbCapsLockMask != 0 {
			mods |= ModCapsLock
		}
		if locked&seat.xkbNumLockMask != 0 {
			mods |= ModNumLock
		}
		seat.xkbMods = mods

	case wlKeyboardEventKey:
		if len(args) < 4 {
			return
		}
		serial := args[0].Uint32()
		scancode := args[2].Uint32()
		state := args[3].Uint32()

		seat.serials.lastKeySerial = serial
		seat.serials.lastInputSerial = serial

		w := seat.keyboardFocus
		if w == nil {
			return
		}

		glfwKey := wlTranslateEvdevKey(scancode)
		action := Release
		if state == wlKeyboardKeyStatePressed {
			action = Press
		}
		xkbKeycode := scancode + 8

		if action == Press {
			if seat.repeatRate > 0 && seat.xkbKeymap != 0 && xkbKeymapKeyRepeats(seat.xkbKeymap, xkbKeycode) != 0 {
				delay := seat.repeatDelay
				if delay < 0 {
					delay = 0
				}
				seat.repeatKey = glfwKey
				seat.repeatScancode = int(scancode)
				seat.repeatKeycode = xkbKeycode
				seat.repeatActive = true
				seat.repeatNextAt = time.Now().Add(time.Duration(delay) * time.Millisecond).UnixNano()
			} else if seat.repeatActive && seat.repeatKeycode == xkbKeycode {
				seat.repeatActive = false
			}
		} else if seat.repeatActive && seat.repeatKeycode == xkbKeycode {
			seat.repeatActive = false
		}

		w.inputKey(glfwKey, int(scancode), action, seat.xkbMods)

		if action == Press && seat.keyboardFocus == w {
			wlEmitKeyText(w, xkbKeycode)
		}

	case wlKeyboardEventRepeatInfo:
		if len(args) < 2 {
			return
		}
		seat.repeatRate = args[0].Int32()
		seat.repeatDelay = args[1].Int32()
		if seat.repeatRate <= 0 {
			seat.repeatActive = false
		}
	}
}

func wlEmitKeyText(w *Window, xkbKeycode uint32) {
	seat := &_glfw.platformWindow.wl.seat
	if w == nil || seat.xkbState == 0 {
		return
	}
	// Do not synthesize xkb characters while zwp_text_input_v3 is actively composing.
	if w.native.composing {
		return
	}

	plain := seat.xkbMods&(ModControl|ModAlt) == 0

	if seat.xkbComposeState != 0 && xkbStateKeyGetOneSym != nil {
		sym := xkbStateKeyGetOneSym(seat.xkbState, xkbKeycode)
		if sym != 0 {
			xkbComposeStateFeed(seat.xkbComposeState, sym)
			switch xkbComposeStateGetStatus(seat.xkbComposeState) {
			case xkbComposeComposing:
				return
			case xkbComposeCancelled:
				xkbComposeStateReset(seat.xkbComposeState)
				return
			case xkbComposeComposed:
				var buf [64]byte
				n := xkbComposeStateGetUTF8(seat.xkbComposeState, &buf[0], uintptr(len(buf)))
				xkbComposeStateReset(seat.xkbComposeState)
				if n > 0 {
					if int(n) >= len(buf) {
						n = int32(len(buf) - 1)
					}
					text := string(buf[:n])
					for _, r := range text {
						w.inputChar(r, seat.xkbMods, plain)
					}
					w.inputText(text, plain)
				}
				return
			}
		}
	}

	if xkbStateKeyGetUTF32 != nil {
		if cp := xkbStateKeyGetUTF32(seat.xkbState, xkbKeycode); cp != 0 {
			r := rune(cp)
			w.inputChar(r, seat.xkbMods, plain)
			w.inputText(string(r), plain)
		}
	}
}

func wlCancelKeyRepeat() {
	seat := &_glfw.platformWindow.wl.seat
	seat.repeatActive = false
	seat.repeatKey = KeyUnknown
	seat.repeatScancode = 0
	seat.repeatKeycode = 0
	seat.repeatNextAt = 0
}

// wlNextKeyRepeatTimeoutAt computes milliseconds until the next repeat relative to now,
// returning -1 if key repeat is inactive.
func wlNextKeyRepeatTimeoutAt(seat *wlSeatState, now time.Time) int {
	if !seat.repeatActive || seat.repeatRate <= 0 || seat.keyboardFocus == nil {
		return -1
	}
	diff := seat.repeatNextAt - now.UnixNano()
	if diff <= 0 {
		return 0
	}
	ms := int((diff + int64(time.Millisecond) - 1) / int64(time.Millisecond))
	if ms < 1 {
		return 1
	}
	return ms
}

// wlNextKeyRepeatTimeout returns the milliseconds until the next key repeat
// event is due, or -1 if no key repeat is active (called by W1 poll loop).
func wlNextKeyRepeatTimeout() int {
	return wlNextKeyRepeatTimeoutAt(&_glfw.platformWindow.wl.seat, time.Now())
}

func wlDispatchKeyRepeatAt(seat *wlSeatState, now time.Time) {
	if !seat.repeatActive || seat.repeatRate <= 0 || seat.keyboardFocus == nil {
		return
	}
	nowNano := now.UnixNano()
	if nowNano < seat.repeatNextAt {
		return
	}

	interval := int64(time.Second) / int64(seat.repeatRate)
	if interval < int64(time.Millisecond) {
		interval = int64(time.Millisecond)
	}
	next := seat.repeatNextAt + interval
	if next <= nowNano {
		// Prevent a repeat storm if the event loop stalled.
		next = nowNano + interval
	}
	seat.repeatNextAt = next

	w := seat.keyboardFocus
	// Pass Press while w.keys[key] == Press so inputKey keeps w.keys[key] == Press
	// and reports Action Repeat to the key callback.
	w.inputKey(seat.repeatKey, seat.repeatScancode, Press, seat.xkbMods)
	if seat.repeatActive && seat.keyboardFocus == w {
		wlEmitKeyText(w, seat.repeatKeycode)
	}
}

// wlDispatchKeyRepeat emits any due synthetic key repeat events (called by W1).
func wlDispatchKeyRepeat() {
	wlDispatchKeyRepeatAt(&_glfw.platformWindow.wl.seat, time.Now())
}

func wlGetScancodeName(scancode int) (string, error) {
	if scancode < 0 || scancode > 255 {
		return "", fmt.Errorf("glfw: wayland: invalid scancode %d: %w", scancode, InvalidValue)
	}

	seat := &_glfw.platformWindow.wl.seat
	if seat.xkbKeymap == 0 || xkbKeymapKeyGetSymsByLevel == nil {
		return "", nil
	}

	var symsPtr uintptr
	n := xkbKeymapKeyGetSymsByLevel(seat.xkbKeymap, uint32(scancode+8), seat.xkbGroup, 0, &symsPtr)
	if n <= 0 || symsPtr == 0 {
		return "", nil
	}
	sym := *(*uint32)(unsafe.Pointer(symsPtr))
	if sym == 0 {
		return "", nil
	}

	if xkbKeysymToUTF8 != nil {
		var buf [16]byte
		written := xkbKeysymToUTF8(sym, &buf[0], uintptr(len(buf)))
		if written > 1 { // xkb_keysym_to_utf8 includes the trailing NUL byte in its count.
			return string(buf[:written-1]), nil
		}
	}
	if cp, ok := keySym2Unicode(sym); ok {
		return string(cp), nil
	}
	return "", nil
}

func wlGetKeyScancode(key Key) int {
	wlEnsureKeyTables()
	if key < 0 || int(key) >= len(_glfw.platformWindow.wl.scancodes) {
		return -1
	}
	return _glfw.platformWindow.wl.scancodes[key]
}

// --- Window lifecycle & grab hooks ---

func (w *Window) wlCancelMousePress() {
	s := &_glfw.platformWindow.wl.seat.serials
	if s.lastPointerButtonWin == w {
		s.lastPointerButton = 0
		s.lastPointerButtonSeat = 0
		s.lastPointerButtonWin = nil
		clear(s.pressedButtons)
	}
	for i := MouseButton(0); i <= MouseButtonLast; i++ {
		w.mouseButtons[i] = Release
	}
}

// wlLastImplicitGrabSerial returns the seat and serial of the most recent
// pointer button press or touch down on w, for xdg_toplevel.move / resize.
func wlLastImplicitGrabSerial(w *Window) (seat uintptr, serial uint32, ok bool) {
	s := &_glfw.platformWindow.wl.seat.serials
	if s.lastPointerButtonWin == w && s.lastPointerButtonSeat != 0 && s.lastPointerButton != 0 {
		return s.lastPointerButtonSeat, s.lastPointerButton, true
	}
	if s.lastTouchDownWin == w && s.lastTouchDownSeat != 0 && s.lastTouchDown != 0 {
		return s.lastTouchDownSeat, s.lastTouchDown, true
	}
	return 0, 0, false
}

func wlClearWindowInputRefs(w *Window) {
	if w == nil {
		return
	}
	wl := &_glfw.platformWindow.wl
	seat := &wl.seat

	if seat.keyboardFocus == w {
		wlCancelKeyRepeat()
		seat.keyboardFocus = nil
		wlOnWindowFocusChanged(w, false)
		w.inputWindowFocus(false)
	}

	if seat.pointerFocus == w || seat.pointerTarget.window == w {
		seat.pointerFocus = nil
		seat.pointerTarget = wlSurfaceTarget{}
		seat.pointerEnterSer = 0
		w.platform.wl.hovered = false
		wlResetPointerAxisFrame(seat)
		seat.scrollFingerActive = false
		seat.pointerHasLastLogical = false
	}

	if seat.serials.lastPointerButtonWin == w {
		seat.serials.lastPointerButton = 0
		seat.serials.lastPointerButtonSeat = 0
		seat.serials.lastPointerButtonWin = nil
		clear(seat.serials.pressedButtons)
	}
	if seat.serials.lastTouchDownWin == w {
		seat.serials.lastTouchDown = 0
		seat.serials.lastTouchDownSeat = 0
		seat.serials.lastTouchDownWin = nil
	}

	if wl.disabledCursorWindow == w {
		wlDisablePointerLock()
		wl.disabledCursorWindow = nil
	}

	wlClearWindowDragRef(w)
	wlClearWindowIMERef(w)
}

// wlOnWindowHidden clears focus, pointer, grab, and IME references to w when w
// is hidden (called by W2).
func wlOnWindowHidden(w *Window) {
	wlClearWindowInputRefs(w)
}

// wlOnWindowDestroyed clears all input/DnD/IME references to w before its
// wl_surface is destroyed (called by W2).
func wlOnWindowDestroyed(w *Window) {
	wlClearWindowInputRefs(w)
}
