package cscdb

import (
	"context"
	"errors"
	"testing"
)

func TestValidCode(t *testing.T) {
	for _, ok := range []string{"XXV", "INS", "ACR"} {
		if !ValidCode(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"xx", "XX", "XXVV", "X1V", "", "xxv"} {
		if ValidCode(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestParseSalesCodeList(t *testing.T) {
	raw := "single/INS\nmulti/XXV\nACR\n\njunk\nTHL\nINS\n"
	got := ParseSalesCodeList(raw)
	want := []string{"ACR", "INS", "THL", "XXV"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestEnablesCallRecording(t *testing.T) {
	if !EnablesCallRecording("XXV") {
		t.Error("XXV should enable call recording")
	}
	if EnablesCallRecording("ACR") {
		t.Error("ACR (Ghana) is not in the call-rec reference")
	}
}

func TestDeviceCSCsHappy(t *testing.T) {
	run := func(ctx context.Context, args ...string) (string, error) {
		if len(args) == 1 && args[0] == "get-state" {
			return "device\n", nil
		}
		if args[len(args)-1] == "/prism/etc/sales_code_list.dat" {
			return "single/INS\nmulti/XXV\nACR\nTHL\n", nil
		}
		return "", errors.New("no such file")
	}
	codes, err := DeviceCSCs(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 4 {
		t.Fatalf("expected 4 codes, got %v", codes)
	}
}

func TestDeviceCSCsNoDevice(t *testing.T) {
	run := func(ctx context.Context, args ...string) (string, error) {
		return "unauthorized\n", nil
	}
	if _, err := DeviceCSCs(context.Background(), run); err == nil {
		t.Fatal("expected error when device not authorised")
	}
}
