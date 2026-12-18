package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/local/samsung-csc-manager/internal/cscdb"
	"github.com/local/samsung-csc-manager/internal/transport"
)

// harness wires a Controller to one shared mock modem, a fake port list, and a
// fake adb runner.
type harness struct {
	modem       *transport.MockModem
	ctrl        *Controller
	ports       []transport.PortInfo
	adbList     []string
	adbErr      error
	adbIdentity map[string]string // getprop key -> value
}

func newHarness(adbList []string, adbErr error) *harness {
	h := &harness{
		modem:   transport.NewHealthyS23(),
		ports:   []transport.PortInfo{{Name: "COM7", IsUSB: true, VID: transport.SamsungVID, IsSamsung: true, Product: "Samsung Mobile Modem"}},
		adbList: adbList,
		adbErr:  adbErr,
	}
	deps := Deps{
		List: func() ([]transport.PortInfo, error) { return h.ports, nil },
		Open: func(name string) (transport.Port, error) { return h.modem, nil },
		RunADB: func(ctx context.Context, args ...string) (string, error) {
			if h.adbErr != nil {
				return "", h.adbErr
			}
			if len(args) == 1 && args[0] == "get-state" {
				return "device\n", nil
			}
			if len(args) >= 2 && args[0] == "shell" && args[1] == "getprop" {
				if v, ok := h.adbIdentity[args[2]]; ok {
					return v + "\n", nil
				}
				return "", nil
			}
			if args[len(args)-1] == "/prism/etc/sales_code_list.dat" {
				return strings.Join(prefixed(h.adbList), "\n"), nil
			}
			return "", errors.New("no file")
		},
	}
	h.ctrl = New(deps, nil)
	return h
}

func prefixed(codes []string) []string {
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = "multi/" + c
	}
	return out
}

func TestDiagnoseWithAdb(t *testing.T) {
	h := newHarness([]string{"ACR", "INS", "XXV", "THL"}, nil)
	d, err := h.ctrl.Diagnose(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !d.InterfaceOK {
		t.Error("interface should be OK")
	}
	if d.Info.Model != "SM-S918B" || !d.ModelMatches {
		t.Errorf("model detection wrong: %+v", d.Info)
	}
	if len(d.DeviceCSCList) == 0 {
		t.Fatal("device CSC list should be present")
	}
	// INS and XXV are verified; ensure at least one candidate is DeviceVerified.
	var verified int
	for _, c := range d.Candidates {
		if c.Confidence == cscdb.DeviceVerified {
			verified++
		}
	}
	if verified == 0 {
		t.Fatal("expected some device-verified candidates")
	}
}

func TestPreflightAllowsVerified(t *testing.T) {
	h := newHarness([]string{"ACR", "INS", "XXV"}, nil)
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	if err := Preflight(d, "XXV"); err != nil {
		t.Fatalf("XXV is verified and should pass: %v", err)
	}
}

func TestPreflightBlocksUnverifiedCSC(t *testing.T) {
	// THL is a known call-rec code but NOT in this device's bundle.
	h := newHarness([]string{"ACR", "INS", "XXV"}, nil)
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	err := Preflight(d, "THL")
	if err == nil {
		t.Fatal("THL not in device list must be blocked")
	}
}

func TestPreflightBlocksWhenNoAdb(t *testing.T) {
	h := newHarness(nil, errors.New("adb not found"))
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	if err := Preflight(d, "XXV"); err == nil {
		t.Fatal("without a device-verified list, every change must be blocked")
	}
}

func TestPreflightBlocksSameAsActive(t *testing.T) {
	h := newHarness([]string{"ACR", "INS"}, nil)
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	if err := Preflight(d, "ACR"); err == nil {
		t.Fatal("changing to the active CSC must be refused")
	}
}

func TestPreflightRejectsBadFormat(t *testing.T) {
	h := newHarness([]string{"ACR", "INS"}, nil)
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	if err := Preflight(d, "xx"); err == nil {
		t.Fatal("invalid format must be refused")
	}
}

func TestChangeRequiresConfirmation(t *testing.T) {
	h := newHarness([]string{"ACR", "INS", "XXV"}, nil)
	d, _ := h.ctrl.Diagnose(context.Background(), "")
	if _, err := h.ctrl.Change(context.Background(), d, "XXV", true, false); err == nil {
		t.Fatal("change without confirmation must be refused")
	}
}

func TestChangeFullFlowConfirmedThenVerify(t *testing.T) {
	h := newHarness([]string{"ACR", "INS", "XXV"}, nil)
	ctx := context.Background()
	d, _ := h.ctrl.Diagnose(ctx, "")
	out, err := h.ctrl.Change(ctx, d, "XXV", true, true)
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	if !out.WriteAck || !out.NeedsReboot {
		t.Fatalf("unexpected outcome %+v", out)
	}
	// Not verified before reboot.
	if ok, _, _ := h.ctrl.Verify(ctx, "COM7", "XXV"); ok {
		t.Fatal("should not verify before reboot")
	}
	h.modem.Reboot()
	ok, info, err := h.ctrl.Verify(ctx, "COM7", "XXV")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || info.ActiveCSC != "XXV" {
		t.Fatalf("verify failed: ok=%v csc=%s", ok, info.ActiveCSC)
	}
}

func TestChangeBlockedCSCNeverSends(t *testing.T) {
	h := newHarness([]string{"ACR", "INS"}, nil) // XXV not bundled
	ctx := context.Background()
	d, _ := h.ctrl.Diagnose(ctx, "")
	_, err := h.ctrl.Change(ctx, d, "XXV", true, true)
	if err == nil {
		t.Fatal("blocked CSC must not be changed even if confirmed")
	}
	// The active CSC must be untouched.
	if h.modem.ActiveCSC != "ACR" {
		t.Fatalf("device CSC changed despite block: %s", h.modem.ActiveCSC)
	}
}

func TestNoComPortFallsBackToADB(t *testing.T) {
	// No serial port, but adb works: Diagnose should still return device facts
	// read over adb, mark the interface unavailable, and keep change blocked.
	h := newHarness([]string{"ACR", "INS", "XXV"}, nil)
	h.ports = nil
	h.adbIdentity = map[string]string{
		"ro.product.manufacturer":  "samsung",
		"ro.product.model":         "SM-S918B",
		"ro.build.version.release": "16",
		"ro.build.PDA":             "S918BXXS8EYJ3",
		"ro.csc.sales_code":        "ACR",
	}
	d, err := h.ctrl.Diagnose(context.Background(), "")
	if err != nil {
		t.Fatalf("adb fallback should not error: %v", err)
	}
	if d.InterfaceOK {
		t.Fatal("interface must be reported unavailable without a serial port")
	}
	if d.Info.Model != "SM-S918B" || d.Info.ActiveCSC != "ACR" {
		t.Fatalf("adb identity not populated: %+v", d.Info)
	}
	// Even a verified target must be blocked when there is no AT interface.
	if err := Preflight(d, "XXV"); err == nil {
		t.Fatal("change must be blocked when the AT interface is unavailable")
	}
}

func TestNoComPortAndNoADB(t *testing.T) {
	h := newHarness(nil, errors.New("adb not found"))
	h.ports = nil
	if _, err := h.ctrl.Diagnose(context.Background(), ""); err == nil {
		t.Fatal("expected error when neither serial nor adb is available")
	}
}

func TestWrongModelWarns(t *testing.T) {
	h := newHarness([]string{"ACR", "INS"}, nil)
	h.modem.Model = "SM-S911B" // S23 base, not S918 family
	d, err := h.ctrl.Diagnose(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if d.ModelMatches {
		t.Fatal("S911B must not match the S918 target family")
	}
	if len(d.Warnings) == 0 {
		t.Fatal("a model mismatch should produce a warning")
	}
}

func TestDryRunNoIO(t *testing.T) {
	cmds := DryRun("XXV", true)
	if len(cmds) == 0 {
		t.Fatal("dry run should list commands")
	}
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "PRECONFG=2,XXV") {
		t.Fatalf("dry run missing write command: %v", cmds)
	}
	// The device must be untouched: dry run performs no I/O, so a fresh modem
	// stays on its original CSC (sanity: nothing to assert on the modem, but
	// ensure the function is pure by calling twice with identical output).
	if strings.Join(DryRun("XXV", true), "\n") != joined {
		t.Fatal("dry run should be deterministic")
	}
}
