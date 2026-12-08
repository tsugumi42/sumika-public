// Package traywin provides a pure-Go Windows system tray icon, native popup menu,
// single-instance mutex, and power keep-running helper with zero CGo or GUI framework dependencies.
package traywin

// MenuItem describes one entry in the dynamic tray context menu.
type MenuItem struct {
	Label     string
	Checked   bool
	Disabled  bool
	Separator bool
	OnClick   func()
}

// Options configures a Tray instance.
type Options struct {
	Tooltip     string
	IconPNG     []byte
	OnLeftClick func()
	BuildMenu   func() []MenuItem
	OnReady     func()
}
