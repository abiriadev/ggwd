// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	wlClipboardReadTimeout  = 500 * time.Millisecond
	wlClipboardWriteTimeout = 5 * time.Second
	wlClipboardMaxBytes     = 16 << 20 // 16 MiB
)

var wlClipboardMIMEPriority = []string{
	"text/plain;charset=utf-8",
	"UTF8_STRING",
	"text/plain",
}

// wlSelectClipboardMIME picks the highest-priority supported text MIME type.
func wlSelectClipboardMIME(mimes []string) (string, bool) {
	for _, pref := range wlClipboardMIMEPriority {
		if slices.Contains(mimes, pref) {
			return pref, true
		}
	}
	return "", false
}

// wlInitDataDevice creates the wl_data_device once both wl_data_device_manager
// and wl_seat are bound (called by W1/W3).
func wlInitDataDevice() {
	wl := &_glfw.platformWindow.wl
	if wl.dataDeviceManager == 0 || wl.seat.proxy == 0 || wl.seat.data.device != 0 {
		return
	}

	dev := wlDataDeviceManagerGetDeviceReq(wl.dataDeviceManager, wl.seat.proxy)
	if dev == 0 {
		return
	}
	wl.seat.data.device = dev
	if wl.seat.data.offerMIMEs == nil {
		wl.seat.data.offerMIMEs = map[uintptr][]string{}
	}
	_ = wlAddDispatcher(dev, wlHandleDataDeviceEvent)
}

// wlDestroyDataDevice tears down wl_data_device and active offers/sources.
func wlDestroyDataDevice() {
	data := &_glfw.platformWindow.wl.seat.data

	if data.selectionOffer != 0 {
		wlDataOfferDestroyReq(data.selectionOffer)
		data.selectionOffer = 0
	}
	data.selectionOfferMIME = nil

	if data.dragOffer != 0 {
		wlDataOfferDestroyReq(data.dragOffer)
		data.dragOffer = 0
	}
	data.dragOfferMIME = nil
	data.dragWindow = nil
	data.dragAction = wlDataDeviceManagerDndActionNone
	data.dragEntered = false
	data.dragPaths = nil

	data.generation++
	for offer := range data.pendingDropOffers {
		if offer != 0 {
			wlDataOfferDestroyReq(offer)
		}
	}
	data.pendingDropOffers = nil
	if q := data.completedDrops; q != nil {
		q.mu.Lock()
		q.items = nil
		q.mu.Unlock()
	}

	for offer := range data.offerMIMEs {
		if offer != 0 {
			wlDataOfferDestroyReq(offer)
		}
	}
	data.offerMIMEs = nil
	data.offerActions = nil

	wlFinishActiveDrag(false)

	if data.selectionSource != 0 {
		delete(data.sourcePayloads, data.selectionSource)
		wlDataSourceDestroyReq(data.selectionSource)
		data.selectionSource = 0
	}
	for src := range data.sourcePayloads {
		if src != 0 {
			wlDataSourceDestroyReq(src)
		}
	}
	data.sourcePayloads = nil

	if data.device != 0 {
		wlDataDeviceReleaseReq(data.device)
		data.device = 0
	}
}

func wlClearWindowDragRef(w *Window) {
	data := &_glfw.platformWindow.wl.seat.data
	if data.activeDrag != nil && data.activeDrag.window == w {
		if data.activeDrag.dropPerformed {
			// Drop already occurred; keep wl_data_source alive so the target
			// can finish reading and emit dnd_finished/cancelled.
			data.activeDrag.window = nil
		} else {
			wlFinishActiveDrag(false)
		}
	}
	if data.dragWindow != w {
		return
	}
	if data.dragOffer != 0 {
		wlDataOfferDestroyReq(data.dragOffer)
		data.dragOffer = 0
	}
	data.dragOfferMIME = nil
	data.dragWindow = nil
	data.dragAction = wlDataDeviceManagerDndActionNone
	data.dragEntered = false
	data.dragPaths = nil
}

// --- wl_data_device / wl_data_offer / wl_data_source event handlers ---

func wlHandleDataOfferEvent(proxy uintptr, opcode uint32, args []wlArg) {
	data := &_glfw.platformWindow.wl.seat.data
	switch opcode {
	case wlDataOfferEventOffer:
		if len(args) < 1 {
			return
		}
		mime := args[0].String()
		if mime == "" {
			return
		}
		switch proxy {
		case data.selectionOffer:
			data.selectionOfferMIME = append(data.selectionOfferMIME, mime)
		case data.dragOffer:
			data.dragOfferMIME = append(data.dragOfferMIME, mime)
		default:
			if data.offerMIMEs == nil {
				data.offerMIMEs = map[uintptr][]string{}
			}
			data.offerMIMEs[proxy] = append(data.offerMIMEs[proxy], mime)
		}

	case wlDataOfferEventSourceActions:
		// Informational source actions mask.

	case wlDataOfferEventAction:
		if len(args) < 1 {
			return
		}
		action := args[0].Uint32()
		if proxy == data.dragOffer {
			data.dragAction = action
		} else {
			if data.offerActions == nil {
				data.offerActions = map[uintptr]uint32{}
			}
			data.offerActions[proxy] = action
		}
	}
}

func wlHandleDataDeviceEvent(proxy uintptr, opcode uint32, args []wlArg) {
	wl := &_glfw.platformWindow.wl
	data := &wl.seat.data
	if proxy != data.device {
		return
	}

	switch opcode {
	case wlDataDeviceEventDataOffer:
		if len(args) < 1 {
			return
		}
		offer := args[0].Object()
		if offer == 0 {
			return
		}
		// Immediately register the offer dispatcher before subsequent offer(mime) events arrive.
		if data.offerMIMEs == nil {
			data.offerMIMEs = map[uintptr][]string{}
		}
		data.offerMIMEs[offer] = nil
		_ = wlAddDispatcher(offer, wlHandleDataOfferEvent)

	case wlDataDeviceEventSelection:
		if len(args) < 1 {
			return
		}
		offer := args[0].Object()
		if data.selectionOffer != 0 && data.selectionOffer != offer {
			wlDataOfferDestroyReq(data.selectionOffer)
			delete(data.offerMIMEs, data.selectionOffer)
			delete(data.offerActions, data.selectionOffer)
		}
		data.selectionOffer = offer
		if offer != 0 {
			data.selectionOfferMIME = data.offerMIMEs[offer]
			delete(data.offerMIMEs, offer)
			delete(data.offerActions, offer)
		} else {
			data.selectionOfferMIME = nil
		}

	case wlDataDeviceEventEnter:
		if len(args) < 5 {
			return
		}
		serial := args[0].Uint32()
		surface := args[1].Object()
		sx := args[2].FixedFloat64()
		sy := args[3].FixedFloat64()
		offer := args[4].Object()

		if data.dragOffer != 0 && data.dragOffer != offer {
			wlDataOfferDestroyReq(data.dragOffer)
		}

		var mimes []string
		action := wlDataDeviceManagerDndActionNone
		if offer != 0 {
			mimes = data.offerMIMEs[offer]
			delete(data.offerMIMEs, offer)
			action = data.offerActions[offer]
			delete(data.offerActions, offer)
		}
		data.dragOffer = offer
		data.dragOfferMIME = mimes
		data.dragSerial = serial
		data.dragAction = action
		data.dragEntered = false
		data.dragWindow = nil
		data.dragPaths = nil

		target, ok := wlSurfaceLookup(surface)
		if !ok || target.window == nil || offer == 0 {
			if offer != 0 {
				wlDataOfferAcceptReq(offer, serial, "")
			}
			return
		}

		w := target.window
		scale := wlWindowScale(w)
		px, py := sx*scale, sy*scale
		data.dragWindow = w
		data.dragX = px
		data.dragY = py

		if slices.Contains(mimes, "text/uri-list") {
			wlDataOfferAcceptReq(offer, serial, "text/uri-list")
			wlDataOfferSetActionsReq(offer, wlDataDeviceManagerDndActionCopy, wlDataDeviceManagerDndActionCopy)
			data.dragEntered = true
			if f := w.native.drag; f != nil {
				f(DragEntered, px, py, nil)
			}
		} else {
			wlDataOfferAcceptReq(offer, serial, "")
		}

	case wlDataDeviceEventMotion:
		if len(args) < 3 {
			return
		}
		w := data.dragWindow
		if w == nil {
			return
		}
		sx := args[1].FixedFloat64()
		sy := args[2].FixedFloat64()
		scale := wlWindowScale(w)
		px, py := sx*scale, sy*scale
		data.dragX = px
		data.dragY = py
		if data.dragEntered {
			if f := w.native.drag; f != nil {
				f(DragMoved, px, py, nil)
			}
		}

	case wlDataDeviceEventLeave:
		if w := data.dragWindow; w != nil && data.dragEntered {
			if f := w.native.drag; f != nil {
				f(DragExited, data.dragX, data.dragY, nil)
			}
		}
		if data.dragOffer != 0 {
			wlDataOfferDestroyReq(data.dragOffer)
			data.dragOffer = 0
		}
		data.dragOfferMIME = nil
		data.dragWindow = nil
		data.dragAction = wlDataDeviceManagerDndActionNone
		data.dragEntered = false
		data.dragPaths = nil

	case wlDataDeviceEventDrop:
		w := data.dragWindow
		offer := data.dragOffer
		px, py := data.dragX, data.dragY
		entered := data.dragEntered
		action := data.dragAction

		data.dragOffer = 0
		data.dragOfferMIME = nil
		data.dragWindow = nil
		data.dragAction = wlDataDeviceManagerDndActionNone
		data.dragEntered = false
		data.dragPaths = nil

		if offer == 0 {
			return
		}
		if w == nil || !entered {
			wlDataOfferDestroyReq(offer)
			return
		}

		// Start the pipe transfer asynchronously so we never block inside a
		// libwayland dispatch callback (and never deadlock intra-process drops).
		var fds [2]int
		if err := unix.Pipe2(fds[:], unix.O_CLOEXEC); err != nil {
			wlDataOfferDestroyReq(offer)
			if f := w.native.drag; f != nil {
				f(DragEnded, px, py, nil)
			}
			return
		}
		readFD, writeFD := fds[0], fds[1]
		wlDataOfferReceiveReq(offer, "text/uri-list", int32(writeFD))
		_ = unix.Close(writeFD)
		_ = wlFlushDisplay()

		if data.pendingDropOffers == nil {
			data.pendingDropOffers = map[uintptr]struct{}{}
		}
		data.pendingDropOffers[offer] = struct{}{}
		if data.completedDrops == nil {
			data.completedDrops = &wlDropQueue{}
		}
		q := data.completedDrops
		gen := data.generation

		go func() {
			defer unix.Close(readFD)
			raw, err := wlReadPipeUntil(readFD, time.Now().Add(wlClipboardReadTimeout))
			q.mu.Lock()
			q.items = append(q.items, wlCompletedDrop{
				generation: gen,
				window:     w,
				offer:      offer,
				action:     action,
				px:         px,
				py:         py,
				raw:        raw,
				err:        err,
			})
			q.mu.Unlock()
			_ = wlPostEmptyEvent()
		}()
	}
}

// wlDispatchCompletedDrops finishes asynchronously read DnD drops on the main thread.
func wlDispatchCompletedDrops() {
	wl := &_glfw.platformWindow.wl
	data := &wl.seat.data
	q := data.completedDrops
	if q == nil {
		return
	}

	q.mu.Lock()
	if len(q.items) == 0 {
		q.mu.Unlock()
		return
	}
	drops := q.items
	q.items = nil
	q.mu.Unlock()

	for _, d := range drops {
		if d.generation != data.generation || wl.display == 0 {
			continue
		}
		if _, tracked := data.pendingDropOffers[d.offer]; tracked {
			delete(data.pendingDropOffers, d.offer)
			if d.action != wlDataDeviceManagerDndActionNone {
				wlDataOfferFinishReq(d.offer)
			}
			wlDataOfferDestroyReq(d.offer)
		}

		if d.window == nil || !slices.Contains(_glfw.windows, d.window) {
			continue
		}
		var paths []string
		if d.err == nil && d.raw != "" {
			paths = parseUriList(d.raw)
		}
		if len(paths) > 0 {
			d.window.inputCursorPos(d.px, d.py, wl.seat.xkbMods)
			d.window.inputDrop(paths)
		}
		if f := d.window.native.drag; f != nil {
			f(DragEnded, d.px, d.py, paths)
		}
	}
}

func wlFinishActiveDrag(dropped bool) {
	wl := &_glfw.platformWindow.wl
	data := &wl.seat.data
	drag := data.activeDrag
	if drag == nil {
		return
	}
	data.activeDrag = nil
	if drag.syncCallback != 0 {
		wlDestroyProxy(drag.syncCallback)
		drag.syncCallback = 0
	}
	if drag.source != 0 {
		wlDataSourceDestroyReq(drag.source)
		if wl.display != 0 {
			_ = wlFlushDisplay()
		}
	}
	if drag.onEnd != nil {
		go drag.onEnd(dropped)
	}
}

const wlMaxProtocolStringBytes = 1024

func wlValidProtocolString(s string) bool {
	return s != "" && len(s) <= wlMaxProtocolStringBytes &&
		strings.IndexByte(s, 0) < 0 && utf8.ValidString(s)
}

// wlPrepareDragOffers validates and copies the offered MIME payloads, preserving
// the caller's first-seen MIME order while rejecting empty, non-UTF-8, oversized,
// NUL-containing, or duplicate MIME types.
func wlPrepareDragOffers(offers []DragOffer) ([]string, map[string][]byte, error) {
	if len(offers) == 0 {
		return nil, nil, errors.New("glfw: wayland: drag requires at least one MIME offer")
	}
	order := make([]string, 0, len(offers))
	byMIME := make(map[string][]byte, len(offers))
	for _, o := range offers {
		if !wlValidProtocolString(o.MIME) {
			return nil, nil, fmt.Errorf("glfw: wayland: invalid drag MIME type %q", o.MIME)
		}
		if _, dup := byMIME[o.MIME]; dup {
			return nil, nil, fmt.Errorf("glfw: wayland: duplicate drag MIME type %q", o.MIME)
		}
		order = append(order, o.MIME)
		byMIME[o.MIME] = slices.Clone(o.Data)
	}
	return order, byMIME, nil
}

// wlStartOutboundDrag initiates an outbound copy-only Wayland drag-and-drop session on
// w using wl_data_device.start_drag and the window's active implicit pointer
// grab serial. Requires wl_data_device_manager v3+ so dnd_finished/cancelled
// termination events are guaranteed. Must be called on the main thread.
func (w *Window) wlStartOutboundDrag(offers []DragOffer, onEnd func(dropped bool)) error {
	if activePlatform != PlatformWayland {
		return ErrDragUnsupported
	}
	wl := &_glfw.platformWindow.wl
	data := &wl.seat.data
	if w == nil || wl.display == 0 || wl.dataDeviceManager == 0 || wl.dataDeviceManagerVersion < 3 ||
		data.device == 0 || w.platform.wl.surface == 0 || !w.platform.wl.mapped.Load() {
		return ErrDragUnsupported
	}
	if data.activeDrag != nil {
		return ErrDragInProgress
	}
	order, byMIME, err := wlPrepareDragOffers(offers)
	if err != nil {
		return err
	}
	_, serial, ok := wlLastImplicitGrabSerial(w)
	if !ok {
		return ErrNoDragGesture
	}

	src := wlDataDeviceManagerCreateSourceReq(wl.dataDeviceManager)
	if src == 0 {
		return fmt.Errorf("glfw: wayland: failed to create drag wl_data_source: %w", PlatformError)
	}
	if err := wlAddDispatcher(src, wlHandleDataSourceEvent); err != nil {
		wlDataSourceDestroyReq(src)
		return err
	}
	for _, mime := range order {
		wlDataSourceOfferReq(src, mime)
	}
	wlDataSourceSetActionsReq(src, wlDataDeviceManagerDndActionCopy)

	drag := &wlOutboundDrag{
		source: src,
		window: w,
		offers: byMIME,
		onEnd:  onEnd,
	}
	data.activeDrag = drag

	wlDataDeviceStartDragReq(data.device, src, w.platform.wl.surface, 0, serial)

	// Issue a wl_display.sync after start_drag so that if the compositor
	// silently ignores the request (e.g. stale serial in Mutter/KWin without
	// emitting wl_data_source.cancelled), we observe that pointer focus never
	// left and recover activeDrag cleanly.
	if syncCB := wlDisplaySyncReq(wl.display); syncCB != 0 {
		drag.syncCallback = syncCB
		if err := wlAddDispatcher(syncCB, func(proxy uintptr, opcode uint32, _ []wlArg) {
			if opcode != wlCallbackEventDone {
				return
			}
			wlDestroyProxy(proxy)
			if data.activeDrag != drag {
				return
			}
			if drag.syncCallback == proxy {
				drag.syncCallback = 0
			}
			drag.syncDone = true
			if !drag.dropPerformed && wl.seat.pointerFocus != nil {
				wlFinishActiveDrag(false)
			}
		}); err != nil {
			drag.syncCallback = 0
			wlDestroyProxy(syncCB)
		}
	}

	if err := wlFlushDisplay(); err != nil && !errors.Is(err, unix.EAGAIN) {
		data.activeDrag = nil
		if drag.syncCallback != 0 {
			wlDestroyProxy(drag.syncCallback)
		}
		wlDataSourceDestroyReq(src)
		return err
	}

	// Consume the implicit grab serial and clear pressed-button bookkeeping now
	// that the compositor owns the drag grab.
	w.wlCancelMousePress()
	return nil
}

func wlHandleDataSourceEvent(proxy uintptr, opcode uint32, args []wlArg) {
	data := &_glfw.platformWindow.wl.seat.data
	if data.activeDrag != nil && data.activeDrag.source == proxy {
		switch opcode {
		case wlDataSourceEventSend:
			if len(args) < 2 {
				return
			}
			mime := args[0].String()
			fd := int(args[1].FD())
			if fd < 0 {
				return
			}
			payload, ok := data.activeDrag.offers[mime]
			if !ok {
				_ = unix.Close(fd)
				return
			}
			// Write asynchronously so the main Wayland event loop never blocks
			// (and intra-process drops never deadlock).
			go wlWriteAllAndClose(fd, payload)

		case wlDataSourceEventDndDropPerformed:
			data.activeDrag.dropPerformed = true

		case wlDataSourceEventDndFinished:
			wlFinishActiveDrag(true)

		case wlDataSourceEventCancelled:
			wlFinishActiveDrag(false)

		case wlDataSourceEventAction:
			if len(args) >= 1 {
				data.activeDrag.action = args[0].Uint32()
			}
		}
		return
	}

	switch opcode {
	case wlDataSourceEventSend:
		if len(args) < 2 {
			return
		}
		fd := int(args[1].FD())
		if fd < 0 {
			return
		}
		payload, ok := data.sourcePayloads[proxy]
		if !ok {
			if proxy != data.selectionSource {
				_ = unix.Close(fd)
				return
			}
			payload = []byte(data.clipboardText)
		}
		// Write asynchronously so the main Wayland event loop never blocks.
		go wlWriteAllAndClose(fd, payload)

	case wlDataSourceEventCancelled:
		delete(data.sourcePayloads, proxy)
		if data.selectionSource == proxy {
			data.selectionSource = 0
		}
		wlDataSourceDestroyReq(proxy)
	}
}

func wlWriteAllAndClose(fd int, payload []byte) {
	defer unix.Close(fd)
	if len(payload) == 0 {
		return
	}
	_ = unix.SetNonblock(fd, true)
	deadline := time.Now().Add(wlClipboardWriteTimeout)
	pollFDs := [1]unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}

	for len(payload) > 0 {
		n, err := unix.Write(fd, payload)
		if n > 0 {
			payload = payload[n:]
			continue
		}
		if err == unix.EINTR {
			continue
		}
		if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
			rem := time.Until(deadline)
			if rem <= 0 {
				return
			}
			ms := int((rem + time.Millisecond - 1) / time.Millisecond)
			if ms < 1 {
				ms = 1
			}
			pollFDs[0].Revents = 0
			pn, perr := wlPollWithEINTR(pollFDs[:], ms)
			if perr != nil || pn <= 0 || pollFDs[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
				return
			}
			continue
		}
		// EPIPE or other peer closure: abort cleanly.
		return
	}
}

func wlFlushDisplayUntil(deadline time.Time) error {
	wl := &_glfw.platformWindow.wl
	for {
		err := wlFlushDisplay()
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EAGAIN) {
			return err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return fmt.Errorf("glfw: wayland: display flush timed out: %w", PlatformError)
		}
		ms := int((rem + time.Millisecond - 1) / time.Millisecond)
		if ms < 1 {
			ms = 1
		}
		wlFd := wl.displayFD
		if wlFd < 0 && wl.display != 0 {
			wlFd = int(wlDisplayGetFD(wl.display))
			wl.displayFD = wlFd
		}
		if wlFd < 0 {
			return fmt.Errorf("glfw: wayland: invalid display file descriptor: %w", PlatformError)
		}
		fds := []unix.PollFd{{Fd: int32(wlFd), Events: unix.POLLOUT}}
		n, perr := wlPollWithEINTR(fds, ms)
		if perr != nil {
			return fmt.Errorf("glfw: wayland: display flush poll failed: %w", PlatformError)
		}
		if n == 0 {
			return fmt.Errorf("glfw: wayland: display flush timed out: %w", PlatformError)
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			return wlDisplayError("display flush", 0)
		}
	}
}

func wlReadDataOffer(offer uintptr, mime string, timeout time.Duration) (string, error) {
	wl := &_glfw.platformWindow.wl
	if offer == 0 || wl.display == 0 {
		return "", nil
	}

	var fds [2]int
	if err := unix.Pipe2(fds[:], unix.O_CLOEXEC); err != nil {
		return "", fmt.Errorf("glfw: wayland: clipboard pipe failed: %w", PlatformError)
	}
	readFD, writeFD := fds[0], fds[1]
	defer unix.Close(readFD)

	deadline := time.Now().Add(timeout)

	wlDataOfferReceiveReq(offer, mime, int32(writeFD))
	// Immediately close the write end in our process so EOF is delivered once the sender finishes.
	_ = unix.Close(writeFD)
	if err := wlFlushDisplayUntil(deadline); err != nil {
		return "", err
	}

	return wlReadPipeUntil(readFD, deadline)
}

func wlReadPipeUntil(readFD int, deadline time.Time) (string, error) {
	if err := unix.SetNonblock(readFD, true); err != nil {
		return "", fmt.Errorf("glfw: wayland: clipboard nonblock failed: %w", PlatformError)
	}

	var out []byte
	var chunk [4096]byte
	pollFDs := [1]unix.PollFd{{Fd: int32(readFD), Events: unix.POLLIN}}

	for len(out) < wlClipboardMaxBytes {
		rem := time.Until(deadline)
		if rem <= 0 {
			if len(out) > 0 {
				return string(out), nil
			}
			return "", fmt.Errorf("glfw: wayland: clipboard receive timed out: %w", PlatformError)
		}
		ms := int(rem / time.Millisecond)
		if ms < 1 {
			ms = 1
		}

		pollFDs[0].Revents = 0
		n, err := unix.Poll(pollFDs[:], ms)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("glfw: wayland: clipboard poll failed: %w", PlatformError)
		}
		if n == 0 {
			if len(out) > 0 {
				return string(out), nil
			}
			return "", fmt.Errorf("glfw: wayland: clipboard receive timed out: %w", PlatformError)
		}

		for len(out) < wlClipboardMaxBytes {
			maxRead := min(len(chunk), wlClipboardMaxBytes-len(out))
			nr, rerr := unix.Read(readFD, chunk[:maxRead])
			if nr > 0 {
				out = append(out, chunk[:nr]...)
				continue
			}
			if nr == 0 {
				return string(out), nil
			}
			if rerr == unix.EINTR {
				continue
			}
			if rerr == unix.EAGAIN || rerr == unix.EWOULDBLOCK {
				break
			}
			return string(out), nil
		}

		if pollFDs[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
			return string(out), nil
		}
	}

	return string(out), nil
}

// --- Public GLFW clipboard hooks ---

func wlSetClipboardString(str string) error {
	wl := &_glfw.platformWindow.wl
	data := &wl.seat.data
	data.clipboardText = str

	if wl.dataDeviceManager == 0 || data.device == 0 {
		return nil
	}

	src := wlDataDeviceManagerCreateSourceReq(wl.dataDeviceManager)
	if src == 0 {
		return fmt.Errorf("glfw: wayland: failed to create wl_data_source: %w", PlatformError)
	}
	if err := wlAddDispatcher(src, wlHandleDataSourceEvent); err != nil {
		wlDataSourceDestroyReq(src)
		return err
	}

	for _, mime := range wlClipboardMIMEPriority {
		wlDataSourceOfferReq(src, mime)
	}

	if data.sourcePayloads == nil {
		data.sourcePayloads = map[uintptr][]byte{}
	}
	data.sourcePayloads[src] = []byte(str)

	serial := wl.seat.serials.lastInputSerial
	wlDataDeviceSetSelectionReq(data.device, src, serial)

	if old := data.selectionSource; old != 0 {
		delete(data.sourcePayloads, old)
		wlDataSourceDestroyReq(old)
	}
	data.selectionSource = src

	if wl.display != 0 {
		wlDisplayFlush(wl.display)
	}
	return nil
}

func wlGetClipboardString() (string, error) {
	data := &_glfw.platformWindow.wl.seat.data

	// Self-deadlock prevention: return cached string directly when we own the selection.
	if data.selectionSource != 0 {
		return data.clipboardText, nil
	}

	if data.selectionOffer == 0 {
		return "", nil
	}

	mime, ok := wlSelectClipboardMIME(data.selectionOfferMIME)
	if !ok {
		return "", nil
	}

	return wlReadDataOffer(data.selectionOffer, mime, wlClipboardReadTimeout)
}
