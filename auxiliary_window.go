package main

import (
	"runtime"

	"github.com/egoist/mygo"
)

var darwinAuxiliaryWindow = runtime.GOOS == "darwin"

// auxiliaryWindowOptions configures an independent floating child window
// (such as Settings or Markdown preview). On macOS, omitting Parent avoids
// AppKit's addChildWindow:ordered: attachment over a full-screen main window,
// which degrades window server drag performance; configureAuxiliaryWindow
// instead marks the NSWindow as a full-screen auxiliary space window before
// it is shown.
func auxiliaryWindowOptions(parent *mygo.Window, opts mygo.WindowOptions) mygo.WindowOptions {
	opts.DisableFullScreen = true
	if darwinAuxiliaryWindow {
		opts.Parent = nil
		// Keep the window hidden during NewWindow so reading NativeHandle
		// inside configureAuxiliaryWindow does not trigger settleShow early.
		opts.Hidden = true
	} else {
		opts.Parent = parent
	}
	return framed(opts)
}

func newAuxiliaryWindow(parent *mygo.Window, opts mygo.WindowOptions) *mygo.Window {
	wantHidden := opts.Hidden
	w := mygo.NewWindow(auxiliaryWindowOptions(parent, opts))
	configureAuxiliaryWindow(w, wantHidden)
	return w
}
