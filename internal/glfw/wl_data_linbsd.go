// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sys/unix"
)

const (
	wlClipboardReadTimeout = 500 * time.Millisecond
	wlClipboardMaxBytes    = 16 << 20 // 16 MiB
)

var wlClipboardMIMEPriority = []string{
	"text/plain;charset=utf-8",
	"UTF8_STRING",
	"text/plain",
}

// wlDataSourcePayloads holds immutable payload snapshots per active wl_data_source
// so send goroutines never race with subsequent wlSetClipboardString calls.
var (
	wlDataSourcePayloads map[uintptr][]byte
	wlOfferActions       map[uintptr]uint32
)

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

	for offer := range data.offerMIMEs {
		if offer != 0 {
			wlDataOfferDestroyReq(offer)
		}
	}
	data.offerMIMEs = nil
	wlOfferActions = nil

	if data.selectionSource != 0 {
		delete(wlDataSourcePayloads, data.selectionSource)
		wlDataSourceDestroyReq(data.selectionSource)
		data.selectionSource = 0
	}
	for src := range wlDataSourcePayloads {
		if src != 0 {
			wlDataSourceDestroyReq(src)
		}
	}
	wlDataSourcePayloads = nil

	if data.device != 0 {
		wlDataDeviceReleaseReq(data.device)
		data.device = 0
	}
}

func wlClearWindowDragRef(w *Window) {
	data := &_glfw.platformWindow.wl.seat.data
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
			if wlOfferActions == nil {
				wlOfferActions = map[uintptr]uint32{}
			}
			wlOfferActions[proxy] = action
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
			delete(wlOfferActions, data.selectionOffer)
		}
		data.selectionOffer = offer
		if offer != 0 {
			data.selectionOfferMIME = data.offerMIMEs[offer]
			delete(data.offerMIMEs, offer)
			delete(wlOfferActions, offer)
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
			action = wlOfferActions[offer]
			delete(wlOfferActions, offer)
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
		defer wlDataOfferDestroyReq(offer)

		if w == nil || !entered {
			return
		}

		raw, err := wlReadDataOffer(offer, "text/uri-list", wlClipboardReadTimeout)
		if action != wlDataDeviceManagerDndActionNone {
			wlDataOfferFinishReq(offer)
		}

		var paths []string
		if err == nil && raw != "" {
			paths = parseUriList(raw)
		}
		if len(paths) > 0 {
			w.inputCursorPos(px, py, wl.seat.xkbMods)
			w.inputDrop(paths)
		}
		if f := w.native.drag; f != nil {
			f(DragEnded, px, py, paths)
		}
	}
}

func wlHandleDataSourceEvent(proxy uintptr, opcode uint32, args []wlArg) {
	data := &_glfw.platformWindow.wl.seat.data
	switch opcode {
	case wlDataSourceEventSend:
		if len(args) < 2 {
			return
		}
		fd := int(args[1].FD())
		if fd < 0 {
			return
		}
		payload, ok := wlDataSourcePayloads[proxy]
		if !ok {
			payload = []byte(data.clipboardText)
		}
		// Write asynchronously so the main Wayland event loop never blocks.
		go wlWriteAllAndClose(fd, payload)

	case wlDataSourceEventCancelled:
		delete(wlDataSourcePayloads, proxy)
		if data.selectionSource == proxy {
			data.selectionSource = 0
		}
		wlDataSourceDestroyReq(proxy)
	}
}

func wlWriteAllAndClose(fd int, payload []byte) {
	defer unix.Close(fd)
	for len(payload) > 0 {
		n, err := unix.Write(fd, payload)
		if n > 0 {
			payload = payload[n:]
			continue
		}
		if err == unix.EINTR {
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

	if err := unix.SetNonblock(readFD, true); err != nil {
		return "", fmt.Errorf("glfw: wayland: clipboard nonblock failed: %w", PlatformError)
	}

	var out []byte
	var chunk [4096]byte
	pollFDs := []unix.PollFd{{Fd: int32(readFD), Events: unix.POLLIN}}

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

		n, err := unix.Poll(pollFDs, ms)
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

	if wlDataSourcePayloads == nil {
		wlDataSourcePayloads = map[uintptr][]byte{}
	}
	wlDataSourcePayloads[src] = []byte(str)

	serial := wl.seat.serials.lastInputSerial
	wlDataDeviceSetSelectionReq(data.device, src, serial)

	if old := data.selectionSource; old != 0 {
		delete(wlDataSourcePayloads, old)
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
