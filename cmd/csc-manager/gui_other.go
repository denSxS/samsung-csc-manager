//go:build !windows

package main

import "errors"

// runGUI is unavailable off Windows; the CLI covers all platforms.
func runGUI() error {
	return errors.New("the GUI is Windows-only; use -cli on this platform")
}
