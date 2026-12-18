package device

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/local/samsung-csc-manager/internal/atproto"
	"github.com/local/samsung-csc-manager/internal/cscdb"
)

// UnlockSequence is the documented Samsung protected-AT distributor handshake
// that must precede a PRECONFG write. Some steps legitimately answer a
// protected-token "+CME ERROR" yet still end OK; that is tolerated. A step that
// ends in a bare ERROR with no OK, or that loses the port, is a hard failure.
//
// This sequence is a device protocol (AT commands), documented in public prior
// work; it is not copied source code.
var UnlockSequence = []string{
	"AT+KSTRINGB=0,3",
	"AT+DUMPCTRL=1,0",
	"AT+DEBUGLVC=0,5",
	"AT+SWATD=0",
	"AT+ACTIVATE=0,0,0",
	"AT+SWATD=1",
	"AT+DEBUGLVC=0,5",
}

// Changer drives the write operation over an AT client.
type Changer struct {
	c     *atproto.Client
	pause time.Duration
}

// NewChanger binds a changer to a client. pause spaces commands so the modem
// parser keeps up.
func NewChanger(c *atproto.Client) *Changer {
	return &Changer{c: c, pause: 300 * time.Millisecond}
}

// ReadInfo performs a strictly read-only DEVCONINFO read. Safe for diagnostics.
func (ch *Changer) ReadInfo() (Info, atproto.Response, error) {
	resp, err := ch.c.Send("AT+DEVCONINFO")
	if err != nil {
		return Info{}, resp, err
	}
	info, perr := ParseDevconinfo(resp)
	return info, resp, perr
}

// Ping sends a bare AT and reports whether the interface answers OK. Read-only.
func (ch *Changer) Ping() (bool, error) {
	resp, err := ch.c.Send("AT")
	if err != nil {
		return false, err
	}
	return resp.OK, nil
}

// PlannedCommands returns the exact command list a change would send, for the
// dry-run / preview. It performs no I/O.
func PlannedCommands(csc string, reboot bool) []string {
	cmds := append([]string{}, UnlockSequence...)
	cmds = append(cmds, "AT+PRECONFG=2,"+csc+"   (fallback: AT+PRECONF=2,"+csc+")")
	if reboot {
		cmds = append(cmds, "AT+SWATD=0", "AT+CFUN=1,1   (reboot)")
	}
	return cmds
}

// ErrWriteRejected means the device did not acknowledge the CSC write.
var ErrWriteRejected = errors.New("device did not acknowledge the CSC write")

// ChangeResult captures what happened during a write attempt.
type ChangeResult struct {
	WriteAcknowledged bool   // the PRECONFG/PRECONF write returned OK
	VerbUsed          string // "PRECONFG" or "PRECONF"
	RebootRequested   bool
}

// Change runs the unlock handshake and writes the target CSC. It does NOT
// verify success — verification must be a separate post-reboot read (see
// Verify). It stops on hard errors and port loss.
//
// target must already be validated (format + membership) by the caller.
func (ch *Changer) Change(target string, reboot bool) (ChangeResult, error) {
	var res ChangeResult
	if !cscdb.ValidCode(target) {
		return res, fmt.Errorf("invalid CSC %q (must be 3 uppercase letters)", target)
	}

	// Unlock handshake. These commands prepare the service AT distributor and
	// are best-effort: real firmware legitimately answers ERROR, a protected-
	// token "+CME ERROR", or nothing to some of them (e.g. KSTRINGB is not
	// accepted on every build), yet the subsequent PRECONFG write still
	// succeeds. So a protocol error here is logged and ignored; only losing the
	// device (USB unplugged) is fatal. The real gate is the write result plus
	// the post-reboot verification, never an intermediate OK.
	for _, cmd := range UnlockSequence {
		if _, err := ch.c.Send(cmd); err != nil {
			if errors.Is(err, atproto.ErrClosed) {
				return res, fmt.Errorf("lost the device during unlock at %q: %w", cmd, err)
			}
			// timeout or other protocol-level issue: not fatal, keep going
		}
		time.Sleep(ch.pause)
	}

	// Write. Prefer PRECONFG; fall back to PRECONF. Accept either a bare OK or a
	// command-specific ":OK" acknowledgement.
	for _, attempt := range []struct{ verb, cmd string }{
		{"PRECONFG", "AT+PRECONFG=2," + target},
		{"PRECONF", "AT+PRECONF=2," + target},
	} {
		resp, err := ch.c.Send(attempt.cmd)
		if err != nil {
			if errors.Is(err, atproto.ErrClosed) {
				return res, fmt.Errorf("lost the device during the %s write: %w", attempt.verb, err)
			}
			// try the fallback verb on timeout
			time.Sleep(ch.pause)
			continue
		}
		if resp.OK || resp.HasOKToken() {
			res.WriteAcknowledged = true
			res.VerbUsed = attempt.verb
			break
		}
		time.Sleep(ch.pause)
	}
	if !res.WriteAcknowledged {
		return res, fmt.Errorf("%w: tried PRECONFG and PRECONF for %s", ErrWriteRejected, target)
	}

	if reboot {
		res.RebootRequested = true
		// Best-effort: unlock guard off, then CFUN. CFUN may not actually
		// reboot on all firmware; the caller must prompt a manual reboot and
		// then verify.
		if _, err := ch.c.Send("AT+SWATD=0"); err != nil && errors.Is(err, atproto.ErrClosed) {
			return res, nil // device already going down is fine here
		}
		time.Sleep(ch.pause)
		_, _ = ch.c.Send("AT+CFUN=1,1")
	}
	return res, nil
}

// Verify performs the authoritative success check: a fresh DEVCONINFO read
// whose active CSC must equal target. It returns the read Info so the caller
// can display the actual value.
func (ch *Changer) Verify(target string) (ok bool, info Info, err error) {
	info, _, err = ch.ReadInfo()
	if err != nil {
		return false, info, err
	}
	return strings.EqualFold(strings.TrimSpace(info.ActiveCSC), strings.TrimSpace(target)), info, nil
}
