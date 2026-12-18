package cscdb

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// salesCodeListPaths are the on-device locations where the firmware's bundled
// CSC list is stored, newest layouts first.
var salesCodeListPaths = []string{
	"/prism/etc/sales_code_list.dat",
	"/product/omc/sales_code_list.dat",
	"/optics/configs/carriers/sales_code_list.dat",
	"/system/omc/sales_code_list.dat",
}

// ADBRunner runs an adb command and returns stdout. Swappable for tests.
type ADBRunner func(ctx context.Context, args ...string) (string, error)

// execADB is the default runner; it shells out to the adb binary on PATH.
func execADB(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("adb")
	if err != nil {
		return "", fmt.Errorf("adb not found in PATH (install Android platform-tools to read the device CSC list)")
	}
	out, err := exec.CommandContext(ctx, path, args...).Output()
	return string(out), err
}

// DeviceCSCs reads the firmware's bundled CSC list from the device via adb.
// Returns the parsed codes (DeviceVerified confidence) or an error explaining
// why the list could not be obtained. A nil runner uses the real adb binary.
func DeviceCSCs(ctx context.Context, run ADBRunner) ([]string, error) {
	if run == nil {
		run = execADB
	}
	// Confirm exactly one device is attached and authorised first, so we give a
	// clear message instead of a confusing cat error.
	if out, err := run(ctx, "get-state"); err != nil {
		return nil, fmt.Errorf("adb cannot reach the device (enable USB debugging and authorise this computer): %v", err)
	} else if st := strings.TrimSpace(out); st != "device" {
		return nil, fmt.Errorf("adb device state is %q, expected \"device\" (unlock the phone and authorise the USB debugging prompt)", st)
	}

	var lastErr error
	for _, p := range salesCodeListPaths {
		out, err := run(ctx, "shell", "cat", p)
		if err != nil {
			lastErr = err
			continue
		}
		if codes := ParseSalesCodeList(out); len(codes) > 0 {
			return codes, nil
		}
	}
	if lastErr != nil {
		return nil, fmt.Errorf("could not read a sales_code_list.dat on the device: %v", lastErr)
	}
	return nil, fmt.Errorf("no sales_code_list.dat found on the device at the known paths")
}

// DefaultADBTimeout bounds an adb list operation.
const DefaultADBTimeout = 20 * time.Second

// Identity is the read-only device identity obtainable over adb, used as a
// fallback when the serial AT interface is not available.
type Identity struct {
	Manufacturer   string
	Model          string
	AndroidRelease string
	PDA            string
	SalesCode      string // active CSC per ro.csc.sales_code
}

// getpropKeys maps Identity fields to the device properties read via adb.
var getpropKeys = []struct {
	key string
	set func(*Identity, string)
}{
	{"ro.product.manufacturer", func(i *Identity, v string) { i.Manufacturer = v }},
	{"ro.product.model", func(i *Identity, v string) { i.Model = v }},
	{"ro.build.version.release", func(i *Identity, v string) { i.AndroidRelease = v }},
	{"ro.build.PDA", func(i *Identity, v string) { i.PDA = v }},
	{"ro.csc.sales_code", func(i *Identity, v string) { i.SalesCode = v }},
}

// DeviceIdentity reads non-sensitive identity properties over adb. A nil runner
// uses the real adb binary. It performs read-only getprop calls only.
func DeviceIdentity(ctx context.Context, run ADBRunner) (Identity, error) {
	if run == nil {
		run = execADB
	}
	var id Identity
	if out, err := run(ctx, "get-state"); err != nil {
		return id, fmt.Errorf("adb cannot reach the device (enable USB debugging and authorise this computer): %v", err)
	} else if st := strings.TrimSpace(out); st != "device" {
		return id, fmt.Errorf("adb device state is %q, expected \"device\"", st)
	}
	for _, p := range getpropKeys {
		out, err := run(ctx, "shell", "getprop", p.key)
		if err != nil {
			continue
		}
		p.set(&id, strings.TrimSpace(out))
	}
	if id.Model == "" && id.SalesCode == "" {
		return id, fmt.Errorf("adb returned no identity properties")
	}
	return id, nil
}
