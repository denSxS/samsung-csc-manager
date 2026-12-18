package atproto

import (
	"errors"
	"testing"
	"time"

	"github.com/local/samsung-csc-manager/internal/transport"
)

func client(t *testing.T, m *transport.MockModem) *Client {
	t.Helper()
	return New("MOCK", m, 500*time.Millisecond, nil)
}

func TestSendOK(t *testing.T) {
	m := transport.NewHealthyS23()
	c := client(t, m)
	r, err := c.Send("AT")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !r.OK || !r.Terminated {
		t.Fatalf("expected OK terminator, got %+v", r)
	}
}

func TestDevconinfoParsedTokens(t *testing.T) {
	m := transport.NewHealthyS23()
	c := client(t, m)
	r, err := c.Send("AT+DEVCONINFO")
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Fatalf("want OK, got %v", r.Text())
	}
	if want := "SM-S918B"; !contains(r.Raw, want) {
		t.Fatalf("raw missing %q: %q", want, r.Raw)
	}
}

func TestHardErrorTerminates(t *testing.T) {
	m := transport.NewHealthyS23()
	m.FailAfter = 1
	m.FailMode = transport.FailHardError
	c := client(t, m)
	r, err := c.Send("AT+PRECONFG=2,XXV")
	if err != nil {
		t.Fatalf("hard ERROR should terminate without transport error, got %v", err)
	}
	if r.OK {
		t.Fatal("ERROR must not be OK")
	}
	if r.ErrorToken() == "" {
		t.Fatal("expected an error token")
	}
}

func TestTimeoutNoResponse(t *testing.T) {
	m := transport.NewHealthyS23()
	m.FailAfter = 1
	m.FailMode = transport.FailTimeout
	c := client(t, m)
	_, err := c.Send("AT+DEVCONINFO")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout, got %v", err)
	}
}

func TestDisconnectMidExchange(t *testing.T) {
	m := transport.NewHealthyS23()
	m.FailAfter = 1
	m.FailMode = transport.FailDisconnect
	c := client(t, m)
	_, err := c.Send("AT")
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed, got %v", err)
	}
}

func TestPartialThenTimeout(t *testing.T) {
	m := transport.NewHealthyS23()
	m.FailAfter = 1
	m.FailMode = transport.FailPartialThenTimeout
	c := client(t, m)
	r, err := c.Send("AT+DEVCONINFO")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout on partial, got %v", err)
	}
	if r.Terminated {
		t.Fatal("partial response must not be marked terminated")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
