// Copyright 2026 The ggwd Authors
// SPDX-License-Identifier: Apache-2.0

//go:build freebsd || linux || netbsd

package glfw

import (
	"math"
	"strings"
)

// wlOutputIsRotated reports whether a wl_output_transform value swaps width
// and height (90, 270, flipped_90, flipped_270).
func wlOutputIsRotated(transform int32) bool {
	return transform == 1 || transform == 3 || transform == 5 || transform == 7
}

// wlApplyOutputTransform returns the effective (width, height) after applying
// a wl_output_transform rotation.
func wlApplyOutputTransform(width, height int, transform int32) (int, int) {
	if wlOutputIsRotated(transform) {
		return height, width
	}
	return width, height
}

// wlRefreshMHzToHz converts Wayland's millihertz refresh rate to rounded Hz.
func wlRefreshMHzToHz(refreshMHz int32) int {
	if refreshMHz <= 0 {
		return 0
	}
	return int(math.Round(float64(refreshMHz) / 1000.0))
}

// wlEstimateMonitorScale estimates the initial monitor scale factor. When
// zxdg_output_v1 logical size is available alongside the transformed mode size,
// it computes float32(effModeW)/float32(logicalW) to capture fractional scale;
// otherwise it falls back to the integer wl_output.scale (minimum 1.0).
func wlEstimateMonitorScale(effModeW, effModeH, logicalW, logicalH int, intScale int32) float32 {
	if logicalW > 0 && effModeW > 0 {
		s := float32(effModeW) / float32(logicalW)
		if s > 0 && !math.IsNaN(float64(s)) && !math.IsInf(float64(s), 0) {
			return s
		}
	}
	if logicalH > 0 && effModeH > 0 {
		s := float32(effModeH) / float32(logicalH)
		if s > 0 && !math.IsNaN(float64(s)) && !math.IsInf(float64(s), 0) {
			return s
		}
	}
	if intScale > 0 {
		return float32(intScale)
	}
	return 1
}

// wlComputeMonitorScale applies transform to raw hardware mode dimensions and
// computes the monitor scale factor.
func wlComputeMonitorScale(rawModeW, rawModeH int, transform int32, logicalW, logicalH int, intScale int32) float32 {
	effW, effH := wlApplyOutputTransform(rawModeW, rawModeH, transform)
	return wlEstimateMonitorScale(effW, effH, logicalW, logicalH, intScale)
}

// wlFormatMonitorName resolves the human-readable monitor name (output name
// preferred, else "make model").
func wlFormatMonitorName(outputName, makeName, modelName string) string {
	if s := strings.TrimSpace(outputName); s != "" {
		return s
	}
	mk := strings.TrimSpace(makeName)
	md := strings.TrimSpace(modelName)
	switch {
	case mk != "" && md != "":
		return mk + " " + md
	case md != "":
		return md
	case mk != "":
		return mk
	default:
		return "Wayland Output"
	}
}

// wlFormatMonitorID resolves a stable monitor identifier (output name
// preferred, else "make:model", else fallbackName).
func wlFormatMonitorID(outputName, makeName, modelName, fallbackName string) string {
	if s := strings.TrimSpace(outputName); s != "" {
		return s
	}
	mk := strings.TrimSpace(makeName)
	md := strings.TrimSpace(modelName)
	if mk != "" || md != "" {
		return mk + ":" + md
	}
	return fallbackName
}

func wlAddOutput(name, version uint32) {
	wl := &_glfw.platformWindow.wl
	if wl.registry == 0 {
		return
	}
	if _, exists := wl.monitorsByName[name]; exists {
		return
	}

	output, boundVer := wlBindGlobal(name, version, wlOutputInterface, wlSupportedOutputVersion)
	if output == 0 {
		return
	}

	m := &Monitor{}
	m.platform.wl.output = output
	m.platform.wl.name = name
	m.platform.wl.version = boundVer
	m.platform.wl.scale = 1

	if wl.monitorsByOutput == nil {
		wl.monitorsByOutput = map[uintptr]*Monitor{}
	}
	if wl.monitorsByName == nil {
		wl.monitorsByName = map[uint32]*Monitor{}
	}
	wl.monitorsByOutput[output] = m
	wl.monitorsByName[name] = m

	if err := wlAddDispatcher(output, wlHandleOutputEvent); err != nil {
		delete(wl.monitorsByOutput, output)
		delete(wl.monitorsByName, name)
		wlOutputReleaseReq(output)
		if wl.dispatchErr == nil {
			wl.dispatchErr = err
		}
		return
	}

	if wl.xdgOutputMgr != 0 {
		wlAttachXdgOutput(m)
	}
}

func wlAttachXdgOutput(m *Monitor) {
	wl := &_glfw.platformWindow.wl
	if m == nil || m.platform.wl.output == 0 || m.platform.wl.xdgOutput != 0 || wl.xdgOutputMgr == 0 {
		return
	}
	xdgOut := zxdgOutputMgrGetReq(wl.xdgOutputMgr, m.platform.wl.output)
	if xdgOut == 0 {
		return
	}
	m.platform.wl.xdgOutput = xdgOut
	if wl.monitorsByXdgOutput == nil {
		wl.monitorsByXdgOutput = map[uintptr]*Monitor{}
	}
	wl.monitorsByXdgOutput[xdgOut] = m
	if err := wlAddDispatcher(xdgOut, wlHandleXdgOutputEvent); err != nil {
		delete(wl.monitorsByXdgOutput, xdgOut)
		m.platform.wl.xdgOutput = 0
		zxdgOutputDestroyReq(xdgOut)
		if wl.dispatchErr == nil {
			wl.dispatchErr = err
		}
	}
}

func wlAttachXdgOutputsToAll() {
	wl := &_glfw.platformWindow.wl
	if wl.xdgOutputMgr == 0 {
		return
	}
	for _, m := range wl.monitorsByOutput {
		if m != nil && m.platform.wl.xdgOutput == 0 {
			wlAttachXdgOutput(m)
		}
	}
}

func wlRemoveOutputByName(name uint32) {
	wl := &_glfw.platformWindow.wl
	m := wl.monitorsByName[name]
	if m == nil {
		return
	}

	registered := m.platform.wl.registered
	delete(wl.monitorsByName, name)
	if m.platform.wl.output != 0 {
		delete(wl.monitorsByOutput, m.platform.wl.output)
	}
	if m.platform.wl.xdgOutput != 0 {
		delete(wl.monitorsByXdgOutput, m.platform.wl.xdgOutput)
		zxdgOutputDestroyReq(m.platform.wl.xdgOutput)
		m.platform.wl.xdgOutput = 0
	}
	if m.platform.wl.output != 0 {
		wlOutputReleaseReq(m.platform.wl.output)
		m.platform.wl.output = 0
	}

	wlOnOutputRemoved(m)

	if registered {
		if err := inputMonitor(m, Disconnected, 0); err != nil && wl.dispatchErr == nil {
			wl.dispatchErr = err
		}
		if _glfw.initialized {
			inputMonitorConfiguration()
		}
	}
}

func wlDestroyAllOutputs() {
	wl := &_glfw.platformWindow.wl
	seen := map[*Monitor]struct{}{}
	for _, m := range wl.monitorsByOutput {
		if m != nil {
			seen[m] = struct{}{}
		}
	}
	for _, m := range wl.monitorsByName {
		if m != nil {
			seen[m] = struct{}{}
		}
	}
	for m := range seen {
		if m.platform.wl.xdgOutput != 0 {
			delete(wl.monitorsByXdgOutput, m.platform.wl.xdgOutput)
			zxdgOutputDestroyReq(m.platform.wl.xdgOutput)
			m.platform.wl.xdgOutput = 0
		}
		if m.platform.wl.output != 0 {
			wlOutputReleaseReq(m.platform.wl.output)
			m.platform.wl.output = 0
		}
	}
	clear(wl.monitorsByOutput)
	clear(wl.monitorsByName)
	clear(wl.monitorsByXdgOutput)
}

func wlFinalizeMonitor(m *Monitor) {
	if m == nil {
		return
	}
	st := &m.platform.wl

	m.name = wlFormatMonitorName(st.outputName, st.makeName, st.modelName)

	if st.hasCurrentRaw {
		effW, effH := wlApplyOutputTransform(st.currentRawW, st.currentRawH, st.transform)
		st.width = effW
		st.height = effH
		st.refresh = st.currentRefresh
		st.currentMode = VidMode{
			Width:       effW,
			Height:      effH,
			RedBits:     8,
			GreenBits:   8,
			BlueBits:    8,
			RefreshRate: st.currentRefresh,
		}
	}

	if len(st.rawModes) > 0 {
		dedup := make([]*VidMode, 0, len(st.rawModes))
		for _, rm := range st.rawModes {
			effW, effH := wlApplyOutputTransform(rm.width, rm.height, st.transform)
			vm := &VidMode{
				Width:       effW,
				Height:      effH,
				RedBits:     8,
				GreenBits:   8,
				BlueBits:    8,
				RefreshRate: rm.refresh,
			}
			dup := false
			for _, existing := range dedup {
				if existing.equals(vm) {
					dup = true
					break
				}
			}
			if !dup {
				dedup = append(dedup, vm)
			}
		}
		st.modes = dedup
		// Invalidate cached sorted modes in core Monitor so GetVideoModes refreshes.
		m.modes = nil
	}

	st.done = true

	if !st.registered {
		st.registered = true
		if err := inputMonitor(m, Connected, _GLFW_INSERT_LAST); err != nil && _glfw.platformWindow.wl.dispatchErr == nil {
			_glfw.platformWindow.wl.dispatchErr = err
		}
		if _glfw.initialized {
			inputMonitorConfiguration()
		}
		return
	}

	if _glfw.initialized {
		inputMonitorConfiguration()
	}
}

func wlFinalizePendingOutputs() {
	wl := &_glfw.platformWindow.wl
	for _, m := range wl.monitorsByOutput {
		if m == nil {
			continue
		}
		if !m.platform.wl.registered && m.platform.wl.hasCurrentRaw {
			wlFinalizeMonitor(m)
		}
	}
}

func wlHandleOutputEvent(proxy uintptr, opcode uint32, args []wlArg) {
	m := _glfw.platformWindow.wl.monitorsByOutput[proxy]
	if m == nil {
		return
	}
	st := &m.platform.wl

	switch opcode {
	case wlOutputEventGeometry:
		if len(args) < 8 {
			return
		}
		if !st.hasXdgPos {
			st.x = int(args[0].Int32())
			st.y = int(args[1].Int32())
		}
		st.physWidthMM = int(args[2].Int32())
		st.physHeightMM = int(args[3].Int32())
		st.makeName = args[5].String()
		st.modelName = args[6].String()
		st.transform = args[7].Int32()

	case wlOutputEventMode:
		if len(args) < 4 {
			return
		}
		flags := args[0].Uint32()
		w := int(args[1].Int32())
		h := int(args[2].Int32())
		refreshHz := wlRefreshMHzToHz(args[3].Int32())

		st.rawModes = append(st.rawModes, wlRawOutputMode{
			width:   w,
			height:  h,
			refresh: refreshHz,
		})
		if flags&wlOutputModeCurrent != 0 || !st.hasCurrentRaw {
			st.currentRawW = w
			st.currentRawH = h
			st.currentRefresh = refreshHz
			st.hasCurrentRaw = true

			effW, effH := wlApplyOutputTransform(w, h, st.transform)
			st.width = effW
			st.height = effH
			st.refresh = refreshHz
			st.currentMode = VidMode{
				Width:       effW,
				Height:      effH,
				RedBits:     8,
				GreenBits:   8,
				BlueBits:    8,
				RefreshRate: refreshHz,
			}
		}

	case wlOutputEventDone:
		wlFinalizeMonitor(m)

	case wlOutputEventScale:
		if len(args) < 1 {
			return
		}
		s := args[0].Int32()
		if s <= 0 {
			s = 1
		}
		st.scale = s

	case wlOutputEventName:
		if len(args) < 1 {
			return
		}
		if name := args[0].String(); name != "" {
			st.outputName = name
		}

	case wlOutputEventDescription:
		if len(args) < 1 {
			return
		}
		st.description = args[0].String()
	}
}

func wlHandleXdgOutputEvent(proxy uintptr, opcode uint32, args []wlArg) {
	m := _glfw.platformWindow.wl.monitorsByXdgOutput[proxy]
	if m == nil {
		return
	}
	st := &m.platform.wl

	switch opcode {
	case zxdgOutputEventLogicalPos:
		if len(args) < 2 {
			return
		}
		st.x = int(args[0].Int32())
		st.y = int(args[1].Int32())
		st.hasXdgPos = true

	case zxdgOutputEventLogicalSize:
		if len(args) < 2 {
			return
		}
		lw := int(args[0].Int32())
		lh := int(args[1].Int32())
		st.logicalW = lw
		st.logicalH = lh
		st.hasLogical = lw > 0 && lh > 0

	case zxdgOutputEventDone:
		// Deprecated in v3 (folded into wl_output.done), still emitted in v1/v2.
		m.name = wlFormatMonitorName(st.outputName, st.makeName, st.modelName)
		if st.registered {
			if _glfw.initialized {
				inputMonitorConfiguration()
			}
		} else if st.version < 2 && st.hasCurrentRaw {
			wlFinalizeMonitor(m)
		}

	case zxdgOutputEventName:
		if len(args) < 1 {
			return
		}
		if name := args[0].String(); name != "" && st.outputName == "" {
			st.outputName = name
		}

	case zxdgOutputEventDescription:
		if len(args) < 1 {
			return
		}
		if desc := args[0].String(); desc != "" && st.description == "" {
			st.description = desc
		}
	}
}

func (m *Monitor) wlGetMonitorID() string {
	return wlFormatMonitorID(m.platform.wl.outputName, m.platform.wl.makeName, m.platform.wl.modelName, m.name)
}

func (m *Monitor) wlMonitorScaleFloat64() float64 {
	sx, _, _ := m.wlGetMonitorContentScale()
	if sx <= 0 || math.IsNaN(float64(sx)) || math.IsInf(float64(sx), 0) {
		return 1
	}
	return float64(sx)
}

func (m *Monitor) wlGetMonitorPos() (xpos, ypos int, ok bool) {
	scale := m.wlMonitorScaleFloat64()
	return int(math.Round(float64(m.platform.wl.x) * scale)),
		int(math.Round(float64(m.platform.wl.y) * scale)),
		true
}

func (m *Monitor) wlGetMonitorContentScale() (xscale, yscale float32, err error) {
	st := &m.platform.wl
	modeW, modeH := st.currentMode.Width, st.currentMode.Height
	if modeW <= 0 || modeH <= 0 {
		modeW, modeH = st.width, st.height
	}
	logicalW, logicalH := 0, 0
	if st.hasLogical || st.logicalW > 0 || st.logicalH > 0 {
		logicalW, logicalH = st.logicalW, st.logicalH
	}
	s := wlEstimateMonitorScale(modeW, modeH, logicalW, logicalH, st.scale)
	return s, s, nil
}

func (m *Monitor) wlGetMonitorWorkarea() (xpos, ypos, width, height int) {
	st := &m.platform.wl
	w, h := st.currentMode.Width, st.currentMode.Height
	if w <= 0 || h <= 0 {
		w, h = st.width, st.height
	}
	scale := m.wlMonitorScaleFloat64()
	if (w <= 0 || h <= 0) && st.logicalW > 0 && st.logicalH > 0 {
		w = int(math.Round(float64(st.logicalW) * scale))
		h = int(math.Round(float64(st.logicalH) * scale))
	}
	x, y, _ := m.wlGetMonitorPos()
	return x, y, w, h
}

func (m *Monitor) wlAppendVideoModes(modes []*VidMode) ([]*VidMode, error) {
	if len(m.platform.wl.modes) > 0 {
		for _, vm := range m.platform.wl.modes {
			cp := *vm
			dup := false
			for _, existing := range modes {
				if existing.equals(&cp) {
					dup = true
					break
				}
			}
			if !dup {
				modes = append(modes, &cp)
			}
		}
		return modes, nil
	}
	return append(modes, m.wlGetVideoMode()), nil
}

func (m *Monitor) wlGetVideoMode() *VidMode {
	st := &m.platform.wl
	mode := st.currentMode
	if mode.Width == 0 && mode.Height == 0 && st.width > 0 && st.height > 0 {
		mode = VidMode{
			Width:       st.width,
			Height:      st.height,
			RedBits:     8,
			GreenBits:   8,
			BlueBits:    8,
			RefreshRate: st.refresh,
		}
	}
	return &mode
}
