// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestWLPrepareDragOffersValidationAndClones(t *testing.T) {
	if _, _, err := wlPrepareDragOffers(nil); err == nil {
		t.Fatal("expected error for empty offers")
	}
	if _, _, err := wlPrepareDragOffers([]DragOffer{{MIME: "", Data: []byte("x")}}); err == nil {
		t.Fatal("expected error for empty MIME")
	}
	if _, _, err := wlPrepareDragOffers([]DragOffer{{MIME: "text/plain\x00x", Data: []byte("x")}}); err == nil {
		t.Fatal("expected error for NUL in MIME")
	}
	if _, _, err := wlPrepareDragOffers([]DragOffer{{MIME: "text/\xffbad", Data: []byte("x")}}); err == nil {
		t.Fatal("expected error for invalid UTF-8 MIME")
	}
	if _, _, err := wlPrepareDragOffers([]DragOffer{{MIME: string(bytes.Repeat([]byte("a"), wlMaxProtocolStringBytes+1)), Data: []byte("x")}}); err == nil {
		t.Fatal("expected error for oversized MIME")
	}
	if _, _, err := wlPrepareDragOffers([]DragOffer{
		{MIME: "text/uri-list", Data: []byte("a")},
		{MIME: "text/uri-list", Data: []byte("b")},
	}); err == nil {
		t.Fatal("expected error for duplicate MIME")
	}

	orig := []byte("file:///tmp/a.txt\r\n")
	order, byMIME, err := wlPrepareDragOffers([]DragOffer{
		{MIME: "application/vnd.portal.filetransfer", Data: []byte("key-1")},
		{MIME: "text/uri-list", Data: orig},
	})
	if err != nil {
		t.Fatalf("wlPrepareDragOffers: %v", err)
	}
	wantOrder := []string{"application/vnd.portal.filetransfer", "text/uri-list"}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("order = %q, want %q", order, wantOrder)
	}
	// Mutating caller's slice must not affect stored payload copy.
	orig[0] = 'X'
	if !bytes.Equal(byMIME["text/uri-list"], []byte("file:///tmp/a.txt\r\n")) {
		t.Fatalf("payload was aliased to caller slice: %q", byMIME["text/uri-list"])
	}
}

func TestWLOutboundDragDataSourceSendAndLifecycle(t *testing.T) {
	// Save & restore global Wayland drag state.
	prevActive := _glfw.platformWindow.wl.seat.data.activeDrag
	prevDisplay := _glfw.platformWindow.wl.display
	_glfw.platformWindow.wl.display = 0
	t.Cleanup(func() {
		_glfw.platformWindow.wl.seat.data.activeDrag = prevActive
		_glfw.platformWindow.wl.display = prevDisplay
	})

	const fakeSrc uintptr = 0x1234
	ended := make(chan bool, 2)
	_glfw.platformWindow.wl.seat.data.activeDrag = &wlOutboundDrag{
		source: fakeSrc,
		offers: map[string][]byte{
			"application/vnd.portal.filetransfer": []byte("xfer-key-9"),
			"text/uri-list":                       []byte("file:///tmp/demo.txt\r\n"),
		},
		onEnd: func(dropped bool) { ended <- dropped },
	}

	// 1. Send event for an offered MIME writes the exact payload and closes the FD.
	var pipeFDs [2]int
	if err := unix.Pipe2(pipeFDs[:], unix.O_CLOEXEC); err != nil {
		t.Fatalf("Pipe2: %v", err)
	}
	readFile := os.NewFile(uintptr(pipeFDs[0]), "drag-read")
	defer readFile.Close()

	mimeC := wlCString("application/vnd.portal.filetransfer")
	wlHandleDataSourceEvent(fakeSrc, wlDataSourceEventSend, []wlArg{wlArgStr(mimeC), wlArgFD(int32(pipeFDs[1]))})
	got, err := io.ReadAll(readFile)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(got) != "xfer-key-9" {
		t.Fatalf("sent payload = %q, want xfer-key-9", got)
	}

	// 2. Send event for an unknown MIME closes FD immediately (EOF).
	var pipe2 [2]int
	if err := unix.Pipe2(pipe2[:], unix.O_CLOEXEC); err != nil {
		t.Fatalf("Pipe2: %v", err)
	}
	read2 := os.NewFile(uintptr(pipe2[0]), "drag-read-2")
	defer read2.Close()
	unknownC := wlCString("application/x-unknown")
	wlHandleDataSourceEvent(fakeSrc, wlDataSourceEventSend, []wlArg{wlArgStr(unknownC), wlArgFD(int32(pipe2[1]))})
	got2, err := io.ReadAll(read2)
	if err != nil || len(got2) != 0 {
		t.Fatalf("unknown MIME read = (%q, %v), want empty EOF", got2, err)
	}

	// 3. DropPerformed sets dropPerformed without ending the drag yet.
	wlHandleDataSourceEvent(fakeSrc, wlDataSourceEventDndDropPerformed, nil)
	if !_glfw.platformWindow.wl.seat.data.activeDrag.dropPerformed {
		t.Fatal("expected dropPerformed=true")
	}

	// 4. Clear source to 0 before finish so wlDataSourceDestroyReq isn't called on fake proxy,
	//    and verify wlFinishActiveDrag delivers dropped=true once.
	_glfw.platformWindow.wl.seat.data.activeDrag.source = 0
	wlFinishActiveDrag(true)
	wlFinishActiveDrag(false) // second call must be a no-op
	select {
	case dropped := <-ended:
		if !dropped {
			t.Fatal("onEnd received dropped=false, want true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for onEnd")
	}
	select {
	case extra := <-ended:
		t.Fatalf("onEnd called twice (extra=%v)", extra)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestWLOutboundDragGuardsAndNonWaylandFallbacks(t *testing.T) {
	prevPlatform := activePlatform
	activePlatform = PlatformX11
	t.Cleanup(func() { activePlatform = prevPlatform })

	var w Window
	if h, rel := w.platformExportWaylandHandle(); h != "" || rel == nil {
		t.Fatalf("non-Wayland ExportWaylandHandle = (%q, relNil=%v), want empty + non-nil noop", h, rel == nil)
	} else {
		rel()
	}
	if err := w.platformStartWaylandDrag([]DragOffer{{MIME: "text/uri-list", Data: []byte("x")}}, nil); !errors.Is(err, ErrDragUnsupported) {
		t.Fatalf("non-Wayland StartWaylandDrag = %v, want ErrDragUnsupported", err)
	}
	if w.platformActivateWithToken("tok") {
		t.Fatal("non-Wayland ActivateWithToken = true, want false")
	}

	// On Wayland with dataDeviceManagerVersion < 3, returns ErrDragUnsupported.
	activePlatform = PlatformWayland
	prevWL := _glfw.platformWindow.wl
	t.Cleanup(func() { _glfw.platformWindow.wl = prevWL })
	_glfw.platformWindow.wl.display = 1
	_glfw.platformWindow.wl.dataDeviceManager = 1
	_glfw.platformWindow.wl.dataDeviceManagerVersion = 2
	_glfw.platformWindow.wl.seat.data.device = 1
	_glfw.platformWindow.wl.seat.data.activeDrag = nil
	_glfw.platformWindow.wl.seat.serials = wlSerialState{}
	w.platform.wl.surface = 1
	w.platform.wl.mapped.Store(true)

	if err := w.wlStartOutboundDrag([]DragOffer{{MIME: "text/uri-list", Data: []byte("file:///a\r\n")}}, nil); !errors.Is(err, ErrDragUnsupported) {
		t.Fatalf("v2 data_device_manager err = %v, want ErrDragUnsupported", err)
	}

	// On v3 without an implicit grab serial, wlStartOutboundDrag returns ErrNoDragGesture.
	_glfw.platformWindow.wl.dataDeviceManagerVersion = 3
	if err := w.wlStartOutboundDrag([]DragOffer{{MIME: "text/uri-list", Data: []byte("file:///a\r\n")}}, nil); !errors.Is(err, ErrNoDragGesture) {
		t.Fatalf("without grab serial err = %v, want ErrNoDragGesture", err)
	}

	// When a drag is already active, returns ErrDragInProgress.
	_glfw.platformWindow.wl.seat.data.activeDrag = &wlOutboundDrag{source: 1}
	if err := w.wlStartOutboundDrag([]DragOffer{{MIME: "text/uri-list", Data: []byte("file:///a\r\n")}}, nil); !errors.Is(err, ErrDragInProgress) {
		t.Fatalf("with active drag err = %v, want ErrDragInProgress", err)
	}

	// Reading clipboard must NOT cancel an active outbound drag (J-01).
	_glfw.platformWindow.wl.seat.data.selectionSource = 1
	_glfw.platformWindow.wl.seat.data.clipboardText = "hello"
	if got, err := wlGetClipboardString(); err != nil || got != "hello" {
		t.Fatalf("wlGetClipboardString = (%q, %v), want (hello, nil)", got, err)
	}
	if _glfw.platformWindow.wl.seat.data.activeDrag == nil {
		t.Fatal("wlGetClipboardString cancelled activeDrag")
	}

	// dropPerformed=true must survive wlClearWindowDragRef (only window ref cleared) (J-06).
	_glfw.platformWindow.wl.seat.data.activeDrag = &wlOutboundDrag{
		window:        &w,
		dropPerformed: true,
	}
	wlClearWindowDragRef(&w)
	if _glfw.platformWindow.wl.seat.data.activeDrag == nil || _glfw.platformWindow.wl.seat.data.activeDrag.window != nil {
		t.Fatalf("dropPerformed drag was destroyed or kept stale window ref: %+v", _glfw.platformWindow.wl.seat.data.activeDrag)
	}
}

func TestWLImplicitGrabSerialIgnoresCSDAndPreservesFirstButton(t *testing.T) {
	prevWL := _glfw.platformWindow.wl
	t.Cleanup(func() { _glfw.platformWindow.wl = prevWL })
	_glfw.platformWindow.wl = wlLibraryState{}

	var w Window
	seat := &_glfw.platformWindow.wl.seat
	seat.proxy = 10
	seat.pointer = 1
	seat.serials = wlSerialState{}

	// CSD subsurface button press must NOT set lastPointerButton.
	seat.pointerTarget = wlSurfaceTarget{window: &w, kind: wlSurfaceCSDTitlebar}
	wlHandlePointerEvent(1, wlPointerEventButton, []wlArg{
		wlArgUint(100), wlArgUint(1), wlArgUint(0x110), wlArgUint(wlPointerButtonStatePressed),
	})
	if _, _, ok := wlLastImplicitGrabSerial(&w); ok {
		t.Fatal("CSD subsurface press polluted lastPointerButton serial")
	}

	// Content surface button 1 press sets serial=200; button 2 press (serial=201)
	// must preserve initial grab serial=200; releasing button 2 keeps serial=200;
	// releasing button 1 clears serial.
	seat.pointerTarget = wlSurfaceTarget{window: &w, kind: wlSurfaceContent}
	wlHandlePointerEvent(1, wlPointerEventButton, []wlArg{
		wlArgUint(200), wlArgUint(2), wlArgUint(0x110), wlArgUint(wlPointerButtonStatePressed),
	})
	wlHandlePointerEvent(1, wlPointerEventButton, []wlArg{
		wlArgUint(201), wlArgUint(3), wlArgUint(0x111), wlArgUint(wlPointerButtonStatePressed),
	})
	if _, ser, ok := wlLastImplicitGrabSerial(&w); !ok || ser != 200 {
		t.Fatalf("after 2nd button press: serial=(%d, %v), want (200, true)", ser, ok)
	}
	wlHandlePointerEvent(1, wlPointerEventButton, []wlArg{
		wlArgUint(202), wlArgUint(4), wlArgUint(0x111), wlArgUint(wlPointerButtonStateReleased),
	})
	if _, ser, ok := wlLastImplicitGrabSerial(&w); !ok || ser != 200 {
		t.Fatalf("after releasing 2nd button: serial=(%d, %v), want (200, true)", ser, ok)
	}
	wlHandlePointerEvent(1, wlPointerEventButton, []wlArg{
		wlArgUint(203), wlArgUint(5), wlArgUint(0x110), wlArgUint(wlPointerButtonStateReleased),
	})
	if _, _, ok := wlLastImplicitGrabSerial(&w); ok {
		t.Fatal("after releasing all buttons, grab serial was still active")
	}
}

func TestWLExportedHandlesABASafety(t *testing.T) {
	prevDisplay := _glfw.platformWindow.wl.display
	_glfw.platformWindow.wl.display = 0
	t.Cleanup(func() { _glfw.platformWindow.wl.display = prevDisplay })

	var w Window
	recA := &wlExportedHandle{proxy: 0xbeef}
	w.platform.wl.exportedHandles = map[*wlExportedHandle]struct{}{recA: {}}

	// Hide/unmap destroys recA and clears map.
	w.wlDestroyExportedHandles()
	if recA.proxy != 0 || len(w.platform.wl.exportedHandles) != 0 {
		t.Fatalf("recA not invalidated on destroy: proxy=%#x len=%d", recA.proxy, len(w.platform.wl.exportedHandles))
	}

	// Re-export allocates a new proxy at the exact same C address (0xbeef).
	recB := &wlExportedHandle{proxy: 0xbeef}
	w.platform.wl.exportedHandles[recB] = struct{}{}

	// Late release of recA must NOT touch recB!
	w.wlReleaseExportedHandle(recA)
	if _, ok := w.platform.wl.exportedHandles[recB]; !ok || recB.proxy != 0xbeef {
		t.Fatalf("stale release(recA) clobbered recB: ok=%v proxy=%#x", ok, recB.proxy)
	}
}
