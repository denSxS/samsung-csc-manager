package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/local/samsung-csc-manager/internal/app"
	"github.com/local/samsung-csc-manager/internal/cscdb"
)

type cliArgs struct {
	command string
	port    string
	target  string
	reboot  bool
	confirm bool
}

func runCLI(a cliArgs) int {
	logf := func(dir, text string) { fmt.Printf("  %s %s\n", dir, text) }
	ctrl := app.New(app.Deps{}, logf)
	ctx := context.Background()

	switch strings.ToLower(a.command) {
	case "diagnose":
		return cliDiagnose(ctx, ctrl, a.port)
	case "dryrun":
		if a.target == "" {
			fmt.Println("dryrun requires -target")
			return 2
		}
		fmt.Printf("Dry-run plan for CSC %s (reboot=%v):\n", strings.ToUpper(a.target), a.reboot)
		for i, c := range app.DryRun(a.target, a.reboot) {
			fmt.Printf("  %2d. %s\n", i+1, c)
		}
		fmt.Println("(no commands were sent)")
		return 0
	case "change":
		return cliChange(ctx, ctrl, a)
	case "verify":
		if a.target == "" {
			fmt.Println("verify requires -target")
			return 2
		}
		ok, info, err := ctrl.Verify(ctx, a.port, a.target)
		if err != nil {
			fmt.Println("verify error:", err)
			return 1
		}
		fmt.Printf("Active CSC now: %s (target %s) -> %s\n", info.ActiveCSC, strings.ToUpper(a.target),
			map[bool]string{true: "CONFIRMED", false: "NOT confirmed"}[ok])
		if ok {
			return 0
		}
		return 1
	default:
		fmt.Println("unknown -cmd:", a.command)
		return 2
	}
}

func cliDiagnose(ctx context.Context, ctrl *app.Controller, port string) int {
	d, err := ctrl.Diagnose(ctx, port)
	if err != nil {
		fmt.Println("diagnose error:", err)
		return 1
	}
	fmt.Println("Port:        ", d.Port)
	fmt.Println("Interface OK:", d.InterfaceOK)
	fmt.Println("Model:       ", d.Info.Model, map[bool]string{true: "(target family)", false: "(NOT target family)"}[d.ModelMatches])
	fmt.Println("Active CSC:  ", d.Info.ActiveCSC)
	fmt.Println("Firmware:    ", d.Info.SWVer)
	fmt.Println("IMEI:        ", d.Info.MaskedIMEI())
	if len(d.DeviceCSCList) > 0 {
		fmt.Println("Device CSC list (verified):", strings.Join(d.DeviceCSCList, " "))
	} else {
		fmt.Println("Device CSC list: UNavailable -", d.DeviceCSCError)
	}
	fmt.Println("Candidates (call recording):")
	for _, c := range d.Candidates {
		star := " "
		if c.Confidence == cscdb.DeviceVerified {
			star = "*"
		}
		fmt.Printf("  %s %-3s  %-12s cr=%v  [%s] %s\n", star, c.Code, c.Country, c.CallRecording, c.Confidence, c.Note)
	}
	for _, w := range d.Warnings {
		fmt.Println("WARN:", w)
	}
	return 0
}

func cliChange(ctx context.Context, ctrl *app.Controller, a cliArgs) int {
	if a.target == "" {
		fmt.Println("change requires -target")
		return 2
	}
	d, err := ctrl.Diagnose(ctx, a.port)
	if err != nil {
		fmt.Println("diagnose error:", err)
		return 1
	}
	if err := app.Preflight(d, a.target); err != nil {
		fmt.Println("BLOCKED:", err)
		return 1
	}
	if !a.confirm {
		fmt.Println("Refusing to change without -yes (explicit confirmation).")
		fmt.Printf("Would change %s -> %s. Re-run with -yes to proceed.\n", d.Info.ActiveCSC, strings.ToUpper(a.target))
		return 3
	}
	out, err := ctrl.Change(ctx, d, a.target, a.reboot, true)
	fmt.Println(out.Message)
	if err != nil {
		return 1
	}
	if out.NeedsReboot {
		fmt.Println("Waiting for device to reboot, then verifying...")
		time.Sleep(2 * time.Second) // real reboots take longer; the user reconnects
		ok, info, verr := ctrl.Verify(ctx, a.port, a.target)
		if verr != nil {
			fmt.Println("Could not verify yet:", verr)
			fmt.Println("Reconnect the phone after it finishes booting and run -cmd verify.")
			return 1
		}
		fmt.Printf("Verification: active CSC=%s -> %s\n", info.ActiveCSC,
			map[bool]string{true: "CONFIRMED", false: "NOT confirmed (firmware may have blocked the in-place change)"}[ok])
		if ok {
			return 0
		}
		return 1
	}
	return 0
}
