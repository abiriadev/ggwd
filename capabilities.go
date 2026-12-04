// Copyright 2026 The ggwd Authors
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

package ggwd

import "github.com/ironpark/ggwd/internal/ui"

// PlatformCapabilities describes window-management features supported by the
// active display backend.
type PlatformCapabilities struct {
	// WindowPosition reports whether windows can query and set their screen position.
	WindowPosition bool
	// WindowIcon reports whether per-window runtime icons are supported.
	WindowIcon bool
	// GlobalFocus reports whether the app can programmatically steal focus across apps.
	GlobalFocus bool
	// CursorWarp reports whether the pointer position can be warped programmatically.
	CursorWarp bool
	// AlwaysOnTop reports whether floating / always-on-top windows are supported.
	AlwaysOnTop bool
	// ServerDecorations reports whether the compositor or window manager draws window decorations.
	ServerDecorations bool
}

// Capabilities returns the feature set supported by the active platform.
func Capabilities() PlatformCapabilities {
	c := ui.Get().Capabilities()
	return PlatformCapabilities{
		WindowPosition:    c.WindowPosition,
		WindowIcon:        c.WindowIcon,
		GlobalFocus:       c.GlobalFocus,
		CursorWarp:        c.CursorWarp,
		AlwaysOnTop:       c.AlwaysOnTop,
		ServerDecorations: c.ServerDecorations,
	}
}
