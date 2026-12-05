// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	wlPipeMu  sync.RWMutex
	wlPipeFDs = [2]int{-1, -1}
)

func wlCreateEmptyEventPipe() error {
	var fds [2]int
	if err := unix.Pipe2(fds[:], unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		return fmt.Errorf("glfw: wayland: failed to create empty event pipe: %v: %w", err, PlatformError)
	}

	wlPipeMu.Lock()
	if wlPipeFDs[0] >= 0 {
		_ = unix.Close(wlPipeFDs[0])
	}
	if wlPipeFDs[1] >= 0 {
		_ = unix.Close(wlPipeFDs[1])
	}
	wlPipeFDs = fds
	_glfw.platformWindow.wl.emptyEventPipe = fds
	wlPipeMu.Unlock()
	return nil
}

func wlCloseEmptyEventPipe() {
	wlPipeMu.Lock()
	if wlPipeFDs[0] >= 0 {
		_ = unix.Close(wlPipeFDs[0])
		wlPipeFDs[0] = -1
	}
	if wlPipeFDs[1] >= 0 {
		_ = unix.Close(wlPipeFDs[1])
		wlPipeFDs[1] = -1
	}
	_glfw.platformWindow.wl.emptyEventPipe = [2]int{-1, -1}
	wlPipeMu.Unlock()
}

func wlEmptyEventReadFD() int {
	wlPipeMu.RLock()
	fd := wlPipeFDs[0]
	wlPipeMu.RUnlock()
	return fd
}

func wlDrainEmptyEvents() {
	wlPipeMu.RLock()
	defer wlPipeMu.RUnlock()

	fd := wlPipeFDs[0]
	if fd < 0 {
		return
	}
	var buf [64]byte
	for {
		n, err := unix.Read(fd, buf[:])
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 {
			break
		}
	}
}

// wlDisplayError formats a diagnostic Wayland error using wl_display_get_error
// and wl_display_get_protocol_error when available.
func wlDisplayError(op string, fallbackErrno unix.Errno) error {
	dpy := _glfw.platformWindow.wl.display
	if dpy != 0 && wlDisplayGetError != nil {
		dispErr := wlDisplayGetError(dpy)
		if dispErr == int32(unix.EPROTO) && wlDisplayGetProtocolError != nil {
			var ifacePtr uintptr
			var objID uint32
			code := wlDisplayGetProtocolError(dpy, &ifacePtr, &objID)
			ifaceName := "<unknown>"
			if ifacePtr != 0 {
				if name := goString((*wlInterface)(unsafe.Pointer(ifacePtr)).name); name != "" {
					ifaceName = name
				}
			}
			return fmt.Errorf("glfw: wayland: %s failed: protocol error on %s#%d (code %d): %w",
				op, ifaceName, objID, code, PlatformError)
		}
		if dispErr != 0 {
			return fmt.Errorf("glfw: wayland: %s failed: %v: %w", op, unix.Errno(dispErr), PlatformError)
		}
	}
	if fallbackErrno != 0 {
		return fmt.Errorf("glfw: wayland: %s failed: %v: %w", op, fallbackErrno, PlatformError)
	}
	return fmt.Errorf("glfw: wayland: %s failed: compositor disconnected: %w", op, PlatformError)
}

// wlFlushDisplay flushes queued outgoing requests to the Wayland compositor.
// It returns unix.EAGAIN when the socket send buffer is full and the caller
// should monitor POLLOUT; any other failure returns a fatal PlatformError.
func wlFlushDisplay() error {
	dpy := _glfw.platformWindow.wl.display
	if dpy == 0 {
		return fmt.Errorf("glfw: wayland: display is not connected: %w", PlatformError)
	}
	for {
		if wlDisplayFlush(dpy) >= 0 {
			return nil
		}
		eno := wlErrno()
		if eno == unix.EINTR {
			continue
		}
		if eno == unix.EAGAIN || eno == unix.EWOULDBLOCK {
			return unix.EAGAIN
		}
		return wlDisplayError("display flush", eno)
	}
}

// wlTimeoutSecondsToMs converts a GLFW timeout in seconds to poll(2)
// milliseconds (-1 for +Inf, 0 for <= 0 or NaN, positive rounded up to >= 1ms).
func wlTimeoutSecondsToMs(timeout float64) int {
	if math.IsNaN(timeout) || timeout <= 0 {
		return 0
	}
	if math.IsInf(timeout, 1) {
		return -1
	}
	ms := timeout * 1000.0
	if ms >= float64(math.MaxInt32) {
		return math.MaxInt32
	}
	return int(math.Ceil(ms))
}

// wlComputePollTimeout combines a caller poll timeout (0=non-blocking,
// <0=infinite, >0=ms) with the next key-repeat deadline (<0=inactive, >=0=ms).
func wlComputePollTimeout(timeoutMs, repeatMs int) int {
	if timeoutMs == 0 {
		return 0
	}
	if repeatMs < 0 {
		return timeoutMs
	}
	if repeatMs == 0 {
		return 0
	}
	if timeoutMs < 0 {
		return repeatMs
	}
	if repeatMs < timeoutMs {
		return repeatMs
	}
	return timeoutMs
}

func wlPollWithEINTR(fds []unix.PollFd, timeoutMs int) (int, error) {
	if timeoutMs <= 0 {
		for {
			n, err := unix.Poll(fds, timeoutMs)
			if err == unix.EINTR {
				continue
			}
			return n, err
		}
	}

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	rem := timeoutMs
	for {
		n, err := unix.Poll(fds, rem)
		if err != unix.EINTR {
			return n, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return 0, nil
		}
		rem = int((left + time.Millisecond - 1) / time.Millisecond)
		if rem <= 0 {
			rem = 1
		}
	}
}

// wlPumpEvents runs one iteration of the standard non-deadlocking
// libwayland-client event loop (dispatch_pending -> prepare_read -> flush ->
// poll -> read_events/cancel_read -> dispatch_pending -> key repeat).
func wlPumpEvents(timeoutMs int) error {
	dpy := _glfw.platformWindow.wl.display
	if dpy == 0 {
		return fmt.Errorf("glfw: wayland: display is not connected: %w", PlatformError)
	}

	// 1. Dispatch any events already queued in libwayland's default queue.
	dispatched := wlDisplayDispatchPending(dpy)
	if dispatched < 0 {
		return wlDisplayError("dispatch pending", wlErrno())
	}
	if err := wlTakeDispatchErr(); err != nil {
		return err
	}
	if dispatched > 0 {
		// Events were already delivered; avoid blocking in WaitEvents.
		timeoutMs = 0
	}

	// 2. Acquire the read lock; retry dispatching until the queue is empty.
	for wlDisplayPrepareRead(dpy) != 0 {
		n := wlDisplayDispatchPending(dpy)
		if n < 0 {
			return wlDisplayError("dispatch pending", wlErrno())
		}
		if err := wlTakeDispatchErr(); err != nil {
			return err
		}
		if n > 0 {
			timeoutMs = 0
		}
	}

	// 3. Guarantee read_events or cancel_read executes exactly once on every exit path.
	prepared := true
	defer func() {
		if prepared {
			wlDisplayCancelRead(dpy)
		}
	}()

	// 4. Flush outgoing requests; if the socket buffer is full, also poll POLLOUT.
	wantWrite := false
	if err := wlFlushDisplay(); err != nil {
		if errors.Is(err, unix.EAGAIN) {
			wantWrite = true
		} else {
			return err
		}
	}

	// 5. Poll the Wayland socket and the empty-event wakeup pipe.
	wlFd := _glfw.platformWindow.wl.displayFD
	if wlFd < 0 {
		wlFd = int(wlDisplayGetFD(dpy))
		_glfw.platformWindow.wl.displayFD = wlFd
	}
	if wlFd < 0 {
		return fmt.Errorf("glfw: wayland: invalid display file descriptor: %w", PlatformError)
	}

	wlEvents := int16(unix.POLLIN)
	if wantWrite {
		wlEvents |= unix.POLLOUT
	}

	var fdsBuf [2]unix.PollFd
	fds := fdsBuf[:1]
	fds[0] = unix.PollFd{Fd: int32(wlFd), Events: wlEvents}
	if pipeReadFD := wlEmptyEventReadFD(); pipeReadFD >= 0 {
		fds = fdsBuf[:2]
		fds[1] = unix.PollFd{Fd: int32(pipeReadFD), Events: unix.POLLIN}
	}

	effTimeout := wlComputePollTimeout(timeoutMs, wlNextKeyRepeatTimeout())
	if _, err := wlPollWithEINTR(fds, effTimeout); err != nil {
		return fmt.Errorf("glfw: wayland: poll failed: %v: %w", err, PlatformError)
	}

	// 6. Detect compositor disconnect / socket error immediately (never busy-loop).
	if fds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
		if fds[0].Revents&unix.POLLIN != 0 && fds[0].Revents&unix.POLLNVAL == 0 {
			// Drain any final wl_display.error protocol message before reporting disconnect.
			rc := wlDisplayReadEvents(dpy)
			prepared = false
			if rc == 0 {
				_ = wlDisplayDispatchPending(dpy)
			}
		} else {
			wlDisplayCancelRead(dpy)
			prepared = false
		}
		return wlDisplayError("compositor connection lost", 0)
	}

	// 7. Complete read_events + dispatch_pending if readable, else cancel_read.
	if fds[0].Revents&unix.POLLIN != 0 {
		rc := wlDisplayReadEvents(dpy)
		prepared = false
		if rc < 0 {
			return wlDisplayError("read events", wlErrno())
		}
		if wlDisplayDispatchPending(dpy) < 0 {
			return wlDisplayError("dispatch pending", wlErrno())
		}
		if err := wlTakeDispatchErr(); err != nil {
			return err
		}
	} else {
		wlDisplayCancelRead(dpy)
		prepared = false
	}

	if fds[0].Revents&unix.POLLOUT != 0 {
		if err := wlFlushDisplay(); err != nil && !errors.Is(err, unix.EAGAIN) {
			return err
		}
	}

	// 8. Drain wakeup pipe if signaled.
	if len(fds) > 1 && fds[1].Revents&unix.POLLIN != 0 {
		wlDrainEmptyEvents()
	}

	// 9. Run synthetic key repeat, async DnD drop completions, and check callback errors.
	wlDispatchKeyRepeat()
	wlDispatchCompletedDrops()
	if err := wlTakeDispatchErr(); err != nil {
		return err
	}

	// 10. Flush any requests emitted during event callbacks (e.g. xdg_wm_base.pong).
	if err := wlFlushDisplay(); err != nil && !errors.Is(err, unix.EAGAIN) {
		return err
	}

	return nil
}

func wlPollEvents() error {
	wlDrainEmptyEvents()
	return wlPumpEvents(0)
}

func wlWaitEvents() error {
	return wlPumpEvents(-1)
}

func wlWaitEventsTimeout(timeout float64) error {
	return wlPumpEvents(wlTimeoutSecondsToMs(timeout))
}

func wlPostEmptyEvent() error {
	wlPipeMu.RLock()
	defer wlPipeMu.RUnlock()

	fd := wlPipeFDs[1]
	if fd < 0 {
		return nil
	}
	b := [1]byte{0}
	for {
		n, err := unix.Write(fd, b[:])
		if n == 1 || err == unix.EAGAIN || err == unix.EWOULDBLOCK {
			break
		}
		if err != unix.EINTR {
			break
		}
	}
	return nil
}
