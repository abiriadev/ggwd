// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"sync"
	"sync/atomic"
	"time"
)

// wlEventHandler is invoked by wlGlobalDispatcher when a Wayland event arrives
// for proxy with the given opcode and decoded arguments slice.
type wlEventHandler func(proxy uintptr, opcode uint32, args []wlArg)

// wlSurfaceKind identifies which role a wl_surface plays for pointer/hit routing.
type wlSurfaceKind int

const (
	wlSurfaceContent wlSurfaceKind = iota
	wlSurfaceCSDTitlebar
	wlSurfaceCSDBorderTop
	wlSurfaceCSDBorderBottom
	wlSurfaceCSDBorderLeft
	wlSurfaceCSDBorderRight
	wlSurfaceCSDClose
	wlSurfaceCSDMaximize
	wlSurfaceCSDMinimize
)

// wlSurfaceTarget maps a wl_surface proxy to its owning Window and role.
type wlSurfaceTarget struct {
	window *Window
	kind   wlSurfaceKind
}

// wlFrameCallbackTimeout is the safety timeout after which CanPresent allows
// rendering even if a compositor did not emit wl_callback.done (e.g. occluded
// or misbehaving compositor).
const wlFrameCallbackTimeout = 50 * time.Millisecond

// wlCSDTitlebarHeight is the logical height of the procedural client-side
// decoration title bar in Wayland logical units.
const wlCSDTitlebarHeight = 32

// wlSerialState records recent input serials needed for compositor requests
// such as xdg_toplevel.move/resize, wl_data_device.set_selection,
// wl_pointer.set_cursor, and xdg_activation_v1.
type wlSerialState struct {
	lastInputSerial       uint32
	lastPointerEnter      uint32
	lastPointerButton     uint32
	lastPointerButtonSeat uintptr
	lastPointerButtonWin  *Window
	pressedButtons        map[uint32]struct{}
	lastKeyboardEnter     uint32
	lastKeySerial         uint32
	lastTouchDown         uint32
	lastTouchDownSeat     uintptr
	lastTouchDownWin      *Window
}

// wlCSDSHMBuffer holds a Wayland SHM pool and buffer used by CSD titlebar and
// resize borders.
type wlCSDSHMBuffer struct {
	owner   *wlCSDState
	pool    uintptr
	buffer  uintptr
	data    []byte
	width   int // buffer pixels
	height  int // buffer pixels
	busy    bool
	retired bool
}

// wlCSDBorderPart represents one invisible resize border subsurface.
type wlCSDBorderPart struct {
	kind       wlSurfaceKind
	surface    uintptr
	subsurface uintptr
	viewport   uintptr
	shm        *wlCSDSHMBuffer
	width      int
	height     int
}

// wlCSDState holds the procedural client-side decoration state for a window.
// The primary wl_surface stays at origin (0, 0), and the title bar subsurface
// is positioned at (0, -height) with window geometry (0, -height, w, h+height).
type wlCSDState struct {
	enabled       bool
	surface       uintptr // wl_surface
	subsurface    uintptr // wl_subsurface
	viewport      uintptr // wp_viewport (optional)
	titlebarBufs  [2]*wlCSDSHMBuffer
	borders       [3]wlCSDBorderPart // 0=left, 1=right, 2=bottom
	retired       []*wlCSDSHMBuffer
	width         int // logical width
	height        int // logical height
	scale         int // integer buffer scale for SHM rendering
	dirty         bool
	hoveredButton int // 0=none, 1=close, 2=maximize, 3=minimize
	pressedButton int
	lastClickTime uint32
	lastClickX    float64
	lastClickY    float64
	pointerKind   wlSurfaceKind
	pointerX      float64
	pointerY      float64
	lastShape     uint32
}

// wlIMEState holds zwp_text_input_v3 state for the active seat.
type wlIMEState struct {
	textInput         uintptr // zwp_text_input_v3
	focusedWindow     *Window
	enabled           bool
	active            bool // true between enter and leave on focusedWindow
	serial            uint32
	pendingPreedit    string
	pendingCursorBeg  int32
	pendingCursorEnd  int32
	hasPendingPreedit bool
	pendingCommit     string
	hasPendingCommit  bool
	pendingDelBefore  uint32
	pendingDelAfter   uint32
	hasPendingDelete  bool
}

// wlCompletedDrop carries the asynchronously read payload of a Wayland DnD drop
// back to the main thread so wlHandleDataDeviceEvent never blocks inside a
// libwayland dispatch callback.
type wlCompletedDrop struct {
	generation uint64
	window     *Window
	offer      uintptr
	action     uint32
	px, py     float64
	raw        string
	err        error
}

// wlDropQueue is a mutex-guarded queue of completed async DnD drops. Held by
// pointer inside wlDataState so _glfw remains free of embedded lock values.
type wlDropQueue struct {
	mu    sync.Mutex
	items []wlCompletedDrop
}

// wlOutboundDrag holds the active outbound Wayland drag-and-drop session
// initiated via wl_data_device.start_drag.
type wlOutboundDrag struct {
	source        uintptr // wl_data_source
	syncCallback  uintptr // wl_callback from post-start_drag wl_display.sync
	syncDone      bool
	window        *Window
	offers        map[string][]byte
	dropPerformed bool
	action        uint32
	onEnd         func(dropped bool)
}

// wlDataState holds wl_data_device clipboard and drag-and-drop state.
type wlDataState struct {
	device             uintptr // wl_data_device
	selectionSource    uintptr // wl_data_source (when we own clipboard)
	selectionOffer     uintptr // wl_data_offer (current remote clipboard offer)
	selectionOfferMIME []string
	clipboardText      string

	activeDrag *wlOutboundDrag

	dragOffer     uintptr // wl_data_offer (active DnD offer)
	dragOfferMIME []string
	dragWindow    *Window
	dragX, dragY  float64
	dragSerial    uint32
	dragAction    uint32
	dragEntered   bool
	dragPaths     []string

	// offerMIMEs accumulates MIME types advertised by wl_data_offer.offer
	// before wl_data_device.selection or wl_data_device.enter classifies the offer.
	offerMIMEs     map[uintptr][]string
	offerActions   map[uintptr]uint32
	sourcePayloads map[uintptr][]byte

	// Async drop completion state (main thread owns pendingDropOffers and
	// generation; worker goroutines append to completedDrops.items).
	generation        uint64
	pendingDropOffers map[uintptr]struct{}
	completedDrops    *wlDropQueue
}

// wlSeatState holds input device, xkbcommon, cursor, clipboard, and IME state
// for the bound wl_seat.
type wlSeatState struct {
	proxy        uintptr // wl_seat
	name         uint32  // registry global name
	version      uint32
	capabilities uint32

	pointer         uintptr // wl_pointer
	keyboard        uintptr // wl_keyboard
	touch           uintptr // wl_touch
	relativePointer uintptr // zwp_relative_pointer_v1
	lockedPointer   uintptr // zwp_locked_pointer_v1
	confinedPointer uintptr // zwp_confined_pointer_v1
	cursorShapeDev  uintptr // wp_cursor_shape_device_v1

	pointerFocus          *Window
	pointerTarget         wlSurfaceTarget
	pointerX              float64 // surface-local logical coordinates
	pointerY              float64
	pointerMods           ModifierKey
	pointerEnterSer       uint32
	pointerFrameAxis      [2]float64
	pointerAxisDisc       [2]int32
	pointerAxisVal120     [2]int32
	pointerAxisStop       [2]bool
	pointerAxisSrc        uint32
	pointerHasAxis        bool
	pointerHasAxisSrc     bool
	scrollFingerActive    bool
	pointerLastLogicalX   float64
	pointerLastLogicalY   float64
	pointerHasLastLogical bool

	keyboardFocus   *Window
	xkbContext      uintptr
	xkbKeymap       uintptr
	xkbState        uintptr
	xkbComposeTable uintptr
	xkbComposeState uintptr
	xkbMods         ModifierKey
	xkbGroup        uint32
	xkbShiftMask    uint32
	xkbCtrlMask     uint32
	xkbAltMask      uint32
	xkbSuperMask    uint32
	xkbCapsLockMask uint32
	xkbNumLockMask  uint32

	repeatRate     int32 // keys per second; 0 disables repeat
	repeatDelay    int32 // initial delay in milliseconds
	repeatKey      Key
	repeatScancode int
	repeatKeycode  uint32
	repeatNextAt   int64 // UnixNano timestamp for next repeat
	repeatActive   bool

	cursorSurface      uintptr // wl_surface for software/custom cursors
	cursorViewport     uintptr // wp_viewport for software cursor (optional)
	cursorTheme        uintptr // wl_cursor_theme
	cursorThemeSize    int32
	cursorSurfaceScale int32
	currentCursor      *Cursor
	hiddenCursor       bool

	serials wlSerialState
	data    wlDataState
	ime     wlIMEState
}

type wlRawOutputMode struct {
	width   int
	height  int
	refresh int
}

// wlMonitorState holds per-output Wayland state embedded in platformMonitorState.
type wlMonitorState struct {
	output         uintptr // wl_output
	xdgOutput      uintptr // zxdg_output_v1
	name           uint32  // registry global name
	version        uint32
	outputName     string // wl_output.name / zxdg_output.name
	description    string
	makeName       string
	modelName      string
	x, y           int // logical position
	width, height  int // physical pixel mode size
	logicalW       int // zxdg_output logical size
	logicalH       int
	hasLogical     bool
	hasXdgPos      bool
	refresh        int // Hz
	physWidthMM    int
	physHeightMM   int
	scale          int32 // integer wl_output.scale (default 1)
	transform      int32
	currentMode    VidMode
	rawModes       []wlRawOutputMode
	currentRawW    int
	currentRawH    int
	currentRefresh int
	hasCurrentRaw  bool
	modes          []*VidMode
	registered     bool
	done           bool
}

// wlCursorState holds per-cursor Wayland state embedded in platformCursorState.
type wlCursorState struct {
	shape      StandardCursor
	isStandard bool
	buffer     uintptr // wl_buffer for custom cursor
	shmPool    uintptr // wl_shm_pool
	shmData    []byte
	width      int
	height     int
	xhot       int
	yhot       int
	scale      int
}

// wlExportedHandle uniquely identifies one zxdg_exported_v2 export so pointer
// address reuse after window hide/re-export cannot release a newer handle.
type wlExportedHandle struct {
	proxy uintptr
}

// wlWindowState holds per-window Wayland state embedded in platformWindowState.
type wlWindowState struct {
	surface         uintptr // wl_surface
	xdgSurface      uintptr // xdg_surface
	xdgToplevel     uintptr // xdg_toplevel
	xdgDecoration   uintptr // zxdg_toplevel_decoration_v1
	fractionalScale uintptr // wp_fractional_scale_v1
	viewport        uintptr // wp_viewport
	eglWindow       uintptr // wl_egl_window
	frameCallback   uintptr // wl_callback
	activationToken uintptr // xdg_activation_token_v1
	exportedHandles map[*wlExportedHandle]struct{}

	title string
	appID string

	// Client-area dimensions: logicalWidth/Height are in Wayland logical units
	// (excluding CSD); fbWidth/Height are buffer pixels.
	logicalWidth       int
	logicalHeight      int
	fbWidth            int
	fbHeight           int
	pendingWidth       int
	pendingHeight      int
	pendingStates      uint32 // bitmask of xdg_toplevel_state
	hasPendingToplevel bool
	wmCapabilities     uint32 // bitmask of xdg_toplevel_wm_capabilities

	// Per-window scale: fractionalScale120 is preferred_scale (120 = 1.0) when
	// wp_fractional_scale_v1 is active; bufferScale is the integer fallback.
	fractionalScale120 uint32
	bufferScale        int32
	contentScale       float64

	visible               bool
	mapped                atomic.Bool
	configured            atomic.Bool
	maximized             bool
	fullscreen            bool
	activated             bool
	suspended             atomic.Bool
	resizing              bool
	transparent           bool
	serverDecorated       bool
	decorationMode        uint32 // zxdg_toplevel_decoration_v1_mode
	pendingDecorationMode uint32
	hasPendingDecoration  bool
	configureSerial       uint32
	hasConfigureSerial    bool

	// swapMu serializes swapBuffersEGL on the render thread against window
	// resize/map/unmap/destroy operations on the main thread, and guards
	// deferred buffer_scale application on non-viewporter EGL surfaces.
	swapMu                sync.Mutex
	pendingBufferScale    int32
	hasPendingBufferScale bool

	// Frame callback presentation gate (read from render/loop goroutine).
	framePending      atomic.Bool
	framePendingSince atomic.Int64 // UnixNano

	// Outputs the surface currently overlaps.
	outputs []*Monitor

	// Cursor position in buffer pixel coordinates.
	cursorPosX float64
	cursorPosY float64
	hovered    bool

	csd wlCSDState
}

// wlLibraryState holds process-wide Wayland state embedded in platformLibraryWindowState.
type wlLibraryState struct {
	display                  uintptr // wl_display
	displayFD                int
	registry                 uintptr // wl_registry
	compositor               uintptr // wl_compositor
	compositorVersion        uint32
	subcompositor            uintptr // wl_subcompositor
	shm                      uintptr // wl_shm
	dataDeviceManager        uintptr // wl_data_device_manager
	dataDeviceManagerVersion uint32
	xdgWmBase                uintptr // xdg_wm_base
	xdgWmBaseVersion         uint32
	decorationManager        uintptr // zxdg_decoration_manager_v1
	fractionalScaleMgr       uintptr // wp_fractional_scale_manager_v1
	viewporter               uintptr // wp_viewporter
	cursorShapeMgr           uintptr // wp_cursor_shape_manager_v1
	textInputMgr             uintptr // zwp_text_input_manager_v3
	activationMgr            uintptr // xdg_activation_v1
	xdgOutputMgr             uintptr // zxdg_output_manager_v1
	relativePointerMgr       uintptr // zwp_relative_pointer_manager_v1
	pointerConstraints       uintptr // zwp_pointer_constraints_v1
	xdgExporterV2            uintptr // zxdg_exporter_v2

	// Anonymous mmap arena and built extension wl_interface pointers.
	arena *wlArena
	ext   wlExtInterfaces

	// Proxy dispatch and lookup tables.
	dispatchers         map[uintptr]wlEventHandler
	msgArgCounts        map[uintptr]int
	surfaces            map[uintptr]wlSurfaceTarget
	monitorsByOutput    map[uintptr]*Monitor
	monitorsByName      map[uint32]*Monitor
	monitorsByXdgOutput map[uintptr]*Monitor

	// Non-blocking pipe used by wlPostEmptyEvent to wake poll(2).
	emptyEventPipe [2]int

	seat wlSeatState

	// evdev keycode <-> GLFW Key lookup tables.
	keycodes  [256]Key
	scancodes [KeyLast + 1]int

	// First panic/error recovered inside wlGlobalDispatcher.
	dispatchErr error

	cursorThemeName string
	cursorThemeSize int32

	disabledCursorWindow *Window

	// Single purego.NewCallback trampoline shared by all proxies.
	dispatcherCB uintptr
}

// wlAppID stores the process-wide Wayland xdg_toplevel app_id configured via
// SetWaylandAppID. Kept outside _glfw so it survives Init().
var wlAppID string
