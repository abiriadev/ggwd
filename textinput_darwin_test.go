// Copyright 2026 The ggfx Authors
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

package ggwd_test

import (
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/ironpark/ggwd"
	"github.com/ironpark/ggwd/internal/cocoa"
	"github.com/ironpark/ggwd/native"
)

type nsRange struct {
	Location uintptr
	Length   uintptr
}

func TestMacOSTextInputIndicator(t *testing.T) {
	w, err := ggwd.NewWindow(&ggwd.WindowOptions{
		Title:  "ggwd text input indicator test",
		Width:  320,
		Height: 200,
		Hidden: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	nsWindow := objc.ID(native.Handle(w))
	if nsWindow == 0 {
		t.Fatal("native handle is nil")
	}
	view := nsWindow.Send(objc.RegisterName("contentView"))
	if view == 0 {
		t.Fatal("contentView is nil")
	}

	selInputContext := objc.RegisterName("inputContext")
	selPlacement := objc.RegisterName("preferredTextAccessoryPlacement")
	selFirstRect := objc.RegisterName("firstRectForCharacterRange:actualRange:")
	selUnionRect := objc.RegisterName("unionRectInVisibleSelectedRange")

	const (
		placementUnspecified = 0
		placementInvisible   = 3
	)

	queryFirstRect := func() cocoa.NSRect {
		return cocoa.Send[cocoa.NSRect](view, selFirstRect, nsRange{}, uintptr(0))
	}
	queryUnionRect := func() cocoa.NSRect {
		return cocoa.SendRect(view, selUnionRect)
	}
	queryPlacement := func() int {
		return cocoa.Send[int](view, selPlacement)
	}

	// 1. Disabled text input: inputContext must be nil, placement invisible, rects zero.
	w.SetTextInputEnabled(false)
	if ctx := view.Send(selInputContext); ctx != 0 {
		t.Errorf("inputContext when disabled = %#x, want nil", ctx)
	}
	if got := queryPlacement(); got != placementInvisible {
		t.Errorf("preferredTextAccessoryPlacement when disabled = %d, want %d", got, placementInvisible)
	}
	if got := queryFirstRect(); got != (cocoa.NSRect{}) {
		t.Errorf("firstRectForCharacterRange when disabled = %+v, want zero", got)
	}
	if got := queryUnionRect(); got != (cocoa.NSRect{}) {
		t.Errorf("unionRectInVisibleSelectedRange when disabled = %+v, want zero", got)
	}

	// 2. Enabled with a visible caret inside the view bounds.
	w.SetTextInputRect(20, 30, 1, 18)
	w.SetTextInputEnabled(true)
	if ctx := view.Send(selInputContext); ctx == 0 {
		t.Error("inputContext when enabled = nil, want non-nil")
	}
	if got := queryPlacement(); got != placementUnspecified {
		t.Errorf("preferredTextAccessoryPlacement with visible caret = %d, want %d", got, placementUnspecified)
	}
	if got := queryFirstRect(); got.Size.Height != 18 || got.Size.Width != 1 {
		t.Errorf("firstRectForCharacterRange with visible caret = %+v, want 1x18", got)
	}
	if got := queryUnionRect(); got.Size.Height != 18 || got.Size.Width != 1 {
		t.Errorf("unionRectInVisibleSelectedRange with visible caret = %+v, want 1x18", got)
	}

	// 3. Enabled, but caret occluded/clipped away (empty rect): keep inputContext, hide indicator.
	w.SetTextInputRect(0, 0, 0, 0)
	if ctx := view.Send(selInputContext); ctx == 0 {
		t.Error("inputContext when occluded = nil, want non-nil so typing still reaches IME")
	}
	if got := queryPlacement(); got != placementInvisible {
		t.Errorf("preferredTextAccessoryPlacement when occluded = %d, want %d", got, placementInvisible)
	}
	if got := queryFirstRect(); got != (cocoa.NSRect{}) {
		t.Errorf("firstRectForCharacterRange when occluded = %+v, want zero", got)
	}
	if got := queryUnionRect(); got != (cocoa.NSRect{}) {
		t.Errorf("unionRectInVisibleSelectedRange when occluded = %+v, want zero", got)
	}

	// 4. Enabled, but caret outside the view bounds: hide indicator.
	w.SetTextInputRect(-50, 30, 1, 18)
	if got := queryPlacement(); got != placementInvisible {
		t.Errorf("preferredTextAccessoryPlacement when offscreen = %d, want %d", got, placementInvisible)
	}
	if got := queryFirstRect(); got != (cocoa.NSRect{}) {
		t.Errorf("firstRectForCharacterRange when offscreen = %+v, want zero", got)
	}

	// 5. Disable again after being enabled: inputContext returns to nil.
	w.SetTextInputRect(20, 30, 1, 18)
	w.SetTextInputEnabled(false)
	if ctx := view.Send(selInputContext); ctx != 0 {
		t.Errorf("inputContext after re-disabling = %#x, want nil", ctx)
	}
	if got := queryPlacement(); got != placementInvisible {
		t.Errorf("preferredTextAccessoryPlacement after re-disabling = %d, want %d", got, placementInvisible)
	}
}
