// Copyright 2026 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build (freebsd || (linux && !android) || netbsd) && !nintendosdk && !playstation5

package colormode

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	portalColorSchemeTimeout    = 500 * time.Millisecond
	fallbackColorModePollPeriod = 10 * time.Second
)

var (
	colorModeToolsOnce sync.Once
	gdbusBinPath       string
	dbusSendBinPath    string
	gsettingsBinPath   string
)

func lookupColorModeTools() {
	colorModeToolsOnce.Do(func() {
		if p, err := exec.LookPath("gdbus"); err == nil {
			gdbusBinPath = p
		}
		if p, err := exec.LookPath("dbus-send"); err == nil {
			dbusSendBinPath = p
		}
		if p, err := exec.LookPath("gsettings"); err == nil {
			gsettingsBinPath = p
		}
	})
}

func systemColorMode() ColorMode {
	if mode := checkPortalColorScheme(); mode != Unknown {
		return mode
	}

	if mode := checkGSettings(); mode != Unknown {
		return mode
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		return Unknown
	}
	if mode := checkGTKSettingsFile(filepath.Join(configDir, "gtk-4.0", "settings.ini")); mode != Unknown {
		return mode
	}

	if mode := checkGTKSettingsFile(filepath.Join(configDir, "gtk-3.0", "settings.ini")); mode != Unknown {
		return mode
	}

	return Unknown
}

// checkPortalColorScheme queries the XDG Desktop Portal Settings interface
// (org.freedesktop.appearance / color-scheme) using gdbus or dbus-send.
// This supports non-GNOME desktops and Wayland compositors (KDE, Sway, etc.).
func checkPortalColorScheme() ColorMode {
	lookupColorModeTools()

	if gdbusBinPath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), portalColorSchemeTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, gdbusBinPath,
			"call", "--session",
			"--dest", "org.freedesktop.portal.Desktop",
			"--object-path", "/org/freedesktop/portal/desktop",
			"--method", "org.freedesktop.portal.Settings.Read",
			"org.freedesktop.appearance", "color-scheme",
		).Output()
		if err == nil {
			return ParsePortalColorScheme(string(out))
		}
	}

	if dbusSendBinPath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), portalColorSchemeTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, dbusSendBinPath,
			"--session",
			"--print-reply=literal",
			"--dest=org.freedesktop.portal.Desktop",
			"/org/freedesktop/portal/desktop",
			"org.freedesktop.portal.Settings.Read",
			"string:org.freedesktop.appearance",
			"string:color-scheme",
		).Output()
		if err == nil {
			return ParsePortalColorScheme(string(out))
		}
	}

	return Unknown
}

// ParsePortalSettingChanged parses a line emitted by `gdbus monitor` for
// org.freedesktop.portal.Settings.SettingChanged on org.freedesktop.appearance /
// color-scheme. It returns (mode, true) when the line matches that setting, or
// (Unknown, false) for unrelated signals.
func ParsePortalSettingChanged(line string) (ColorMode, bool) {
	if !strings.Contains(line, "SettingChanged") ||
		!strings.Contains(line, "org.freedesktop.appearance") ||
		!strings.Contains(line, "color-scheme") {
		return Unknown, false
	}
	_, after, ok := strings.Cut(line, "color-scheme")
	if !ok {
		return Unknown, false
	}
	_, valPart, ok := strings.Cut(after, ",")
	if !ok {
		return Unknown, false
	}
	return ParsePortalColorScheme(valPart), true
}

// watchSystemColorMode listens for XDG Desktop Portal SettingChanged signals
// via a single long-lived `gdbus monitor` process instead of spawning a new
// subprocess every second. If `gdbus` or the portal is unavailable, it falls
// back to a low-frequency poll.
func watchSystemColorMode(ctx context.Context, last ColorMode, onChange func(ColorMode)) {
	lookupColorModeTools()
	if gdbusBinPath != "" {
		if watchPortalSignals(ctx, gdbusBinPath, &last, onChange) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	watchPoll(ctx, fallbackColorModePollPeriod, last, onChange)
}

func watchPortalSignals(ctx context.Context, gdbusPath string, last *ColorMode, onChange func(ColorMode)) bool {
	cmd := exec.CommandContext(ctx, gdbusPath,
		"monitor", "--session",
		"--dest", "org.freedesktop.portal.Desktop",
		"--object-path", "/org/freedesktop/portal/desktop",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		mode, matched := ParsePortalSettingChanged(scanner.Text())
		if !matched {
			continue
		}
		if mode == Unknown {
			mode = SystemColorMode()
		}
		if mode == *last {
			continue
		}
		*last = mode
		onChange(mode)
	}
	_ = cmd.Wait()
	return ctx.Err() != nil
}

// ParsePortalColorScheme parses the output of gdbus or dbus-send for
// org.freedesktop.portal.Settings.Read("org.freedesktop.appearance", "color-scheme").
// Per the XDG portal specification: 1 = Prefer dark, 2 = Prefer light, 0 = No preference.
func ParsePortalColorScheme(out string) ColorMode {
	s := strings.TrimSpace(out)
	if s == "" {
		return Unknown
	}

	var token string
	if _, after, ok := strings.Cut(s, "uint32"); ok {
		after = strings.TrimLeft(after, " \t")
		end := 0
		for end < len(after) && after[end] >= '0' && after[end] <= '9' {
			end++
		}
		token = after[:end]
	} else {
		// Fallback for untyped GVariant tuples such as "(<1>,)" or "(<<2>>,)".
		trimmed := strings.TrimSpace(strings.Trim(s, "(),<> \t\r\n"))
		token = trimmed
	}

	switch token {
	case "1":
		return Dark
	case "2":
		return Light
	default:
		return Unknown
	}
}

func checkGSettings() ColorMode {
	lookupColorModeTools()
	if gsettingsBinPath == "" {
		return Unknown
	}
	out, err := exec.Command(gsettingsBinPath, "get", "org.gnome.desktop.interface", "color-scheme").Output()
	if err != nil {
		return Unknown
	}

	value := strings.TrimSpace(string(out))
	value = strings.Trim(value, "'")

	switch value {
	case "prefer-dark":
		return Dark
	case "default", "prefer-light":
		return Light
	default:
		return Unknown
	}
}

// checkGTKSettingsFile returns the color mode the GTK settings file at path specifies.
// checkGTKSettingsFile returns Unknown if the file is unavailable or specifies nothing.
func checkGTKSettingsFile(path string) ColorMode {
	data, err := os.ReadFile(path)
	if err != nil {
		return Unknown
	}

	// The file is a GLib key file: a comment starts with '#', a key belongs to the group
	// opened by the last '[...]' line, spaces around '=' are insignificant, and a later
	// key overrides an earlier one.
	mode := Unknown
	var group string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			group = line[1 : len(line)-1]
			continue
		}
		if group != "Settings" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) != "gtk-application-prefer-dark-theme" {
			continue
		}
		switch strings.TrimSpace(value) {
		case "true", "1":
			mode = Dark
		case "false", "0":
			mode = Light
		}
	}
	return mode
}
