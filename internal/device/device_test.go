package device

import (
	"testing"
	"time"

	"github.com/local/samsung-csc-manager/internal/atproto"
	"github.com/local/samsung-csc-manager/internal/transport"
)

func newChanger(m *transport.MockModem) *Changer {
	return NewChanger(atproto.New("MOCK", m, 500*time.Millisecond, nil))
}

func TestParseDevconinfo(t *testing.T) {
	m := transport.NewHealthyS23()
	ch := newChanger(m)
	info, _, err := ch.ReadInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Model != "SM-S918B" {
		t.Errorf("model = %q", info.Model)
	}
	if info.ActiveCSC != "ACR" {
		t.Errorf("csc = %q", info.ActiveCSC)
	}
	if info.SWVer != "S918BXXS8EYJ3" {
		t.Errorf("ver = %q", info.SWVer)
	}
	if got := info.MaskedIMEI(); got == info.IMEI || len(got) != len(info.IMEI) {
		t.Errorf("IMEI not masked: %q", got)
	}
}

func TestModelMatch(t *testing.T) {
	if !ModelMatchesTarget("SM-S918B") {
		t.Error("S918B should match")
	}
	if ModelMatchesTarget("SM-S911B") {
		t.Error("S911B should not match S918 family")
	}
}

func TestChangeHappyPathThenVerify(t *testing.T) {
	m := transport.NewHealthyS23()
	ch := newChanger(m)
	res, err := ch.Change("XXV", true)
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	if !res.WriteAcknowledged || res.VerbUsed != "PRECONFG" {
		t.Fatalf("unexpected result %+v", res)
	}
	// Before reboot, active CSC must NOT have changed yet (write acked only).
	if ok, info, _ := ch.Verify("XXV"); ok {
		t.Fatalf("must not verify before reboot; active=%s", info.ActiveCSC)
	}
	m.Reboot()
	ok, info, err := ch.Verify("XXV")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || info.ActiveCSC != "XXV" {
		t.Fatalf("verify failed: ok=%v active=%s", ok, info.ActiveCSC)
	}
}

func TestChangeRevertsAfterRebootIsNotConfirmed(t *testing.T) {
	m := transport.NewHealthyS23()
	m.PersistChange = false // firmware blocks in-place change
	ch := newChanger(m)
	if _, err := ch.Change("XXV", true); err != nil {
		t.Fatalf("change acked but errored: %v", err)
	}
	m.Reboot() // no-op because PersistChange=false
	ok, info, _ := ch.Verify("XXV")
	if ok {
		t.Fatal("must NOT confirm when the change did not persist")
	}
	if info.ActiveCSC != "ACR" {
		t.Fatalf("active CSC should remain ACR, got %s", info.ActiveCSC)
	}
}

func TestChangeWriteRejectedWhenVerbUnsupported(t *testing.T) {
	m := transport.NewHealthyS23()
	m.PreconfgSupported = false
	m.PreconfSupported = false
	ch := newChanger(m)
	_, err := ch.Change("XXV", false)
	if err == nil {
		t.Fatal("expected write rejection when neither verb is supported")
	}
}

func TestChangeFallsBackToPreconf(t *testing.T) {
	m := transport.NewHealthyS23()
	m.PreconfgSupported = false
	m.PreconfSupported = true
	ch := newChanger(m)
	res, err := ch.Change("XXV", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.VerbUsed != "PRECONF" {
		t.Fatalf("expected PRECONF fallback, got %q", res.VerbUsed)
	}
}

func TestChangeStopsOnDisconnectDuringUnlock(t *testing.T) {
	m := transport.NewHealthyS23()
	m.FailAfter = 2 // fail during the unlock handshake
	m.FailMode = transport.FailDisconnect
	ch := newChanger(m)
	_, err := ch.Change("XXV", false)
	if err == nil {
		t.Fatal("expected error on mid-unlock disconnect")
	}
}

func TestInvalidCSCRejected(t *testing.T) {
	m := transport.NewHealthyS23()
	ch := newChanger(m)
	if _, err := ch.Change("xx", false); err == nil {
		t.Fatal("lowercase/short CSC must be rejected")
	}
}

func TestUnlockStepErrorDoesNotAbortWrite(t *testing.T) {
	// Reproduces the field case: AT+KSTRINGB returns ERROR, but PRECONFG still
	// writes. The best-effort unlock must not abort.
	m := transport.NewHealthyS23()
	m.KstringbError = true
	ch := newChanger(m)
	res, err := ch.Change("INS", true)
	if err != nil {
		t.Fatalf("KSTRINGB ERROR must not abort the change: %v", err)
	}
	if !res.WriteAcknowledged {
		t.Fatal("write should still be acknowledged")
	}
	m.Reboot()
	if ok, info, _ := ch.Verify("INS"); !ok || info.ActiveCSC != "INS" {
		t.Fatalf("verify after reboot failed: ok=%v csc=%s", ok, info.ActiveCSC)
	}
}

func TestToleratedUnlockErrorsDoNotFail(t *testing.T) {
	// The healthy mock answers DUMPCTRL/ACTIVATE with protected-token CME
	// errors + OK; the change must proceed regardless.
	m := transport.NewHealthyS23()
	ch := newChanger(m)
	if _, err := ch.Change("INS", false); err != nil {
		t.Fatalf("tolerated unlock errors should not abort: %v", err)
	}
}
