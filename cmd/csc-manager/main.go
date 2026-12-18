// Command csc-manager is a Windows GUI (and cross-platform CLI) utility to
// read and, where provably safe, change the active Samsung CSC (region sales
// code) on a connected Galaxy device over its USB diagnostic modem interface,
// without root.
//
// On Windows with no flags it launches the GUI. The CLI (-cli) runs everywhere
// and is used for headless diagnostics and automated testing.
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is set via -ldflags "-X main.version=...". It appears in the UI and
// logs for reproducibility.
var version = "dev"

func main() {
	var (
		cli      = flag.Bool("cli", false, "run the command-line interface instead of the GUI")
		cmd      = flag.String("cmd", "diagnose", "cli command: diagnose | dryrun | change | verify")
		port     = flag.String("port", "", "serial port (default: autodetect Samsung VID 04E8)")
		target   = flag.String("target", "", "target CSC for dryrun/change/verify (e.g. XXV)")
		reboot   = flag.Bool("reboot", true, "reboot the device after a successful change")
		yes      = flag.Bool("yes", false, "confirm the change (required by 'change'); without it, change refuses")
		showVer  = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("csc-manager %s\n", version)
		return
	}

	if *cli {
		os.Exit(runCLI(cliArgs{
			command: *cmd, port: *port, target: *target, reboot: *reboot, confirm: *yes,
		}))
	}

	if err := runGUI(); err != nil {
		fmt.Fprintln(os.Stderr, "GUI error:", err)
		fmt.Fprintln(os.Stderr, "Tip: run with -cli for the command-line interface.")
		os.Exit(1)
	}
}
