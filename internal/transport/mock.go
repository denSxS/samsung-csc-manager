package transport

import (
	"strings"
	"sync"
	"time"
)

// MockModem is an in-memory simulator of a Samsung diagnostic modem. It
// implements Port and lets tests reproduce the protocol scenarios required by
// the spec: healthy device, protected-token errors, hard errors, timeouts,
// partial responses, mid-operation disconnects, and CSC changes that do or do
// not actually take effect.
//
// It is intentionally small and explicit: a command handler returns the bytes
// the modem would send back (already CR/LF framed), plus flags for timeout and
// disconnect behaviour.
type MockModem struct {
	mu sync.Mutex

	// ActiveCSC is the "PRD" value reported by AT+DEVCONINFO.
	ActiveCSC string
	// Model reported by DEVCONINFO ("MN").
	Model string
	// SWVer reported by DEVCONINFO ("VER").
	SWVer string
	// IMEI reported by DEVCONINFO.
	IMEI string

	// PreconfgSupported: if false, AT+PRECONFG returns ERROR (older/newer
	// firmware without that verb). PreconfSupported is the fallback verb.
	PreconfgSupported bool
	PreconfSupported  bool

	// KstringbError makes AT+KSTRINGB answer a bare ERROR, reproducing firmware
	// (e.g. the user's S918BXXS8EYJ3) that rejects that prep command. The write
	// must still succeed because the unlock handshake is best-effort.
	KstringbError bool

	// PersistChange: if false, the write is ACKed but ActiveCSC is NOT updated
	// on the simulated reboot — reproducing firmware that "reverts after
	// reboot". If true, a reboot adopts PendingCSC.
	PersistChange bool
	PendingCSC    string

	// FailAfter, if >0, makes the Nth command (1-based) behave per FailMode.
	FailAfter int
	FailMode  FailKind

	// cmdCount counts commands seen.
	cmdCount int

	// read buffer holds the response queued by the last Write.
	rbuf   []byte
	closed bool
}

// FailKind selects an injected failure.
type FailKind int

const (
	FailNone        FailKind = iota
	FailTimeout              // produce no response (read returns nothing until timeout)
	FailDisconnect           // Write/Read returns an error (cable pulled)
	FailHardError            // respond "ERROR"
	FailPartialThenTimeout   // respond with a partial line and no terminator
)

// NewHealthyS23 returns a mock configured as an SM-S918B on OXM/ACR with a
// working PRECONFG verb that persists across reboot.
func NewHealthyS23() *MockModem {
	return &MockModem{
		ActiveCSC:         "ACR",
		Model:             "SM-S918B",
		SWVer:             "S918BXXS8EYJ3",
		IMEI:              "356000000000000",
		PreconfgSupported: true,
		PreconfSupported:  true,
		PersistChange:     true,
	}
}

// Reboot simulates the device restarting: a persisted pending change becomes
// active. Tests call this between the change and the verification read.
func (m *MockModem) Reboot() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.PersistChange && m.PendingCSC != "" {
		m.ActiveCSC = m.PendingCSC
	}
	m.PendingCSC = ""
}

func (m *MockModem) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, errClosed{}
	}
	m.cmdCount++
	cmd := strings.TrimRight(string(p), "\r\n")

	if m.FailAfter > 0 && m.cmdCount == m.FailAfter {
		switch m.FailMode {
		case FailDisconnect:
			m.closed = true
			return 0, errClosed{}
		case FailTimeout:
			m.rbuf = nil // no response -> caller times out
			return len(p), nil
		case FailPartialThenTimeout:
			m.rbuf = []byte("\r\n+DEVCONINFO: MN(SM-S9") // truncated, no OK
			return len(p), nil
		case FailHardError:
			m.rbuf = []byte("\r\nERROR\r\n")
			return len(p), nil
		}
	}

	m.rbuf = m.respond(cmd)
	return len(p), nil
}

// respond produces the modem's reply bytes for a command.
func (m *MockModem) respond(cmd string) []byte {
	up := strings.ToUpper(cmd)
	ok := []byte("\r\nOK\r\n")

	switch {
	case up == "AT":
		return ok
	case up == "ATI":
		return []byte("\r\nManufacturer: SAMSUNG\r\nModel: " + m.Model + "\r\nRevision: " + m.SWVer + "\r\nOK\r\n")
	case up == "AT+DEVCONINFO":
		body := "+DEVCONINFO: MN(" + m.Model + ");VER(" + m.SWVer + ");PRD(" + m.ActiveCSC + ");IMEI(" + m.IMEI + ");"
		return []byte("\r\n" + body + "\r\nOK\r\n")
	// Unlock sequence: the real device sometimes answers protected-token
	// errors here, but still ends OK; reproduce that for DUMPCTRL/ACTIVATE.
	case up == "AT+DUMPCTRL=1,0":
		return []byte("\r\n+CME ERROR:PACM(AP),PROTECTED_NO_TOK\r\nOK\r\n")
	case up == "AT+ACTIVATE=0,0,0":
		return []byte("\r\n+CME ERROR:PACM(AP),UNREGISTED\r\nOK\r\n")
	case strings.HasPrefix(up, "AT+KSTRINGB"):
		if m.KstringbError {
			return []byte("\r\nERROR\r\n")
		}
		return ok
	case strings.HasPrefix(up, "AT+DEBUGLVC"), strings.HasPrefix(up, "AT+SWATD"):
		return ok
	case strings.HasPrefix(up, "AT+PRECONFG=2,"):
		if !m.PreconfgSupported {
			return []byte("\r\nERROR\r\n")
		}
		m.PendingCSC = strings.TrimPrefix(cmd[len("AT+PRECONFG=2,"):], "")
		return []byte("\r\n+PRECONFG:2,OK\r\nOK\r\n")
	case strings.HasPrefix(up, "AT+PRECONF=2,"):
		if !m.PreconfSupported {
			return []byte("\r\nERROR\r\n")
		}
		m.PendingCSC = cmd[len("AT+PRECONF=2,"):]
		return []byte("\r\nOK\r\n")
	case strings.HasPrefix(up, "AT+CFUN"):
		// CFUN may not actually reboot; ack it. Tests drive Reboot() manually.
		return []byte("\r\nOK\r\n")
	default:
		return ok
	}
}

func (m *MockModem) Read(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, errClosed{}
	}
	if len(m.rbuf) == 0 {
		return 0, nil // nothing queued -> caller keeps polling until timeout
	}
	n := copy(p, m.rbuf)
	m.rbuf = m.rbuf[n:]
	return n, nil
}

func (m *MockModem) SetReadTimeout(time.Duration) error { return nil }

// Close is a no-op for the simulator so a single modem can back several
// open/close sessions (the real driver reopens a fresh handle each time). A
// simulated cable-pull is modelled by FailMode=FailDisconnect, not by Close.
func (m *MockModem) Close() error { return nil }

type errClosed struct{}

func (errClosed) Error() string { return "mock: port closed / device disconnected" }
