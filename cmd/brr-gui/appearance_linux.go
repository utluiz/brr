//go:build linux

package main

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"brr/gui"
)

// On Linux GTK draws the title bar, the menus and the dialogs, and tells
// the web view whether the system is dark. GTK is told the theme here.
// Before version 4.20 it takes no notice of the desktop's own preference,
// so for the system's theme it is told that too, again whenever the
// desktop changes it.

func init() {
	followSystem = func(s *shell) {
		show := func(*application.ApplicationEvent) { go setAppearance(s.session.Theme()) }
		s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, show)
		s.app.Event.OnApplicationEvent(events.Common.ThemeChanged, show)
	}
}

// preferDark is the setting of GTK that asks for the dark variant of its
// theme. The web view reads it too.
const preferDark = "gtk-application-prefer-dark-theme"

// The values of GTK's setting gtk-interface-color-scheme, of GTK 4.20 and
// later: what the desktop prefers, as GTK then draws.
const (
	schemeDefault = 1
	schemeDark    = 2
	schemeLight   = 3
)

// gBoolean is GLib's number for the type of a yes or no.
const gBoolean = 5 << 2

// gValue is GLib's box for a value of any type: its type, then its data.
// Only GLib reads and writes them; here they give the box its size.
type gValue struct {
	_ uintptr
	_ [2]uint64
}

// gtkSettings are the functions of GLib and GTK that read and write a
// setting of GTK. schemeType is nil before GTK 4.20.
type gtkSettings struct {
	settings    func() unsafe.Pointer
	valueInit   func(value *gValue, kind uintptr) unsafe.Pointer
	valueUnset  func(value *gValue)
	setBoolean  func(value *gValue, yes int32)
	getBoolean  func(value *gValue) int32
	setEnum     func(value *gValue, n int32)
	setProperty func(object unsafe.Pointer, name string, value *gValue)
	getProperty func(object unsafe.Pointer, name string, value *gValue)
	schemeType  func() uintptr
}

var gtkOnce = sync.OnceValue(func() *gtkSettings {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	g := &gtkSettings{}
	for name, fn := range map[string]any{
		"gtk_settings_get_default": &g.settings,
		"g_value_init":             &g.valueInit,
		"g_value_unset":            &g.valueUnset,
		"g_value_set_boolean":      &g.setBoolean,
		"g_value_get_boolean":      &g.getBoolean,
		"g_value_set_enum":         &g.setEnum,
		"g_object_set_property":    &g.setProperty,
		"g_object_get_property":    &g.getProperty,
	} {
		symbol, err := purego.Dlsym(lib, name)
		if err != nil {
			return nil
		}
		purego.RegisterFunc(fn, symbol)
	}
	if symbol, err := purego.Dlsym(lib, "gtk_interface_color_scheme_get_type"); err == nil {
		purego.RegisterFunc(&g.schemeType, symbol)
	}
	return g
})

// setAppearance tells GTK the theme: light, dark, or for the system's
// theme what the desktop prefers.
func setAppearance(theme string) {
	dark, scheme := theme == gui.ThemeDark, int32(schemeLight)
	switch theme {
	case gui.ThemeSystem:
		dark, scheme = application.Get().Env.IsDarkMode(), schemeDefault
	case gui.ThemeDark:
		scheme = schemeDark
	}
	application.InvokeSync(func() {
		g := gtkOnce()
		if g == nil {
			return
		}
		settings := g.settings()
		if settings == nil {
			return
		}
		var value gValue
		g.valueInit(&value, gBoolean)
		g.setBoolean(&value, map[bool]int32{true: 1}[dark])
		g.setProperty(settings, preferDark, &value)
		g.valueUnset(&value)
		if g.schemeType != nil {
			value = gValue{}
			g.valueInit(&value, g.schemeType())
			g.setEnum(&value, scheme)
			g.setProperty(settings, "gtk-interface-color-scheme", &value)
			g.valueUnset(&value)
		}
	})
}

// appearanceIsDark reports whether GTK was asked for its dark variant. The
// check asks.
func appearanceIsDark() (dark bool) {
	application.InvokeSync(func() {
		g := gtkOnce()
		if g == nil {
			return
		}
		settings := g.settings()
		if settings == nil {
			return
		}
		var value gValue
		g.valueInit(&value, gBoolean)
		g.getProperty(settings, preferDark, &value)
		dark = g.getBoolean(&value) != 0
		g.valueUnset(&value)
	})
	return dark
}
