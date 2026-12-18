// Package atproto implements a small, strict AT-command client for talking to
// a Samsung diagnostic modem over a serial port.
//
// The client is deliberately transport-agnostic: it talks to anything that
// satisfies Port (see package transport), which lets tests drive it with a
// simulator and keeps the real serial dependency out of the protocol logic.
//
// Design notes:
//   - Every command is CR-terminated ("\r"), matching Samsung's modem parser.
//   - A response is considered complete once a terminator line is seen:
//     "OK" / "ERROR" / "+CME ERROR..." / "+CMS ERROR...". Reads past the
//     per-command timeout return whatever arrived plus a timeout error.
//   - The client never interprets the *meaning* of a response; it only
//     captures the raw text, the parsed lines, and whether the terminator was
//     a success ("OK") or a failure. Higher layers decide what a result means.
package atproto

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/local/samsung-csc-manager/internal/transport"
)

// Logger receives a copy of every line sent and received. It is used for the
// verbose event log in the UI. It must never be handed secrets; this layer
// only passes AT traffic, which contains no credentials.
type Logger func(direction, text string)

// Response is the outcome of a single command exchange.
type Response struct {
	Command    string        // the command that was sent (without CR)
	Lines      []string      // non-empty response lines, in order
	Raw        string        // raw bytes decoded as string
	Terminated bool          // true if a terminator line (OK/ERROR/+C*E ERROR) was seen
	OK         bool          // true only if the terminator was exactly "OK"
	Elapsed    time.Duration // time spent waiting for the response
}

// Text joins the response lines for display.
func (r Response) Text() string { return strings.Join(r.Lines, " | ") }

// HasOKToken reports whether any response line is an "OK" terminator, the
// Samsung "#OK#" wrapper, or ends in ":OK" (replies such as "+PRECONFG:2,OK").
// Callers use it to accept either a bare OK or a command-specific acknowledgement.
func (r Response) HasOKToken() bool {
	for _, l := range r.Lines {
		if l == "OK" || l == "#OK#" || strings.HasSuffix(l, ":OK") {
			return true
		}
	}
	return false
}

// ErrorToken returns the first error-ish line (ERROR / +CME ERROR / +CMS
// ERROR), or "" if none is present.
func (r Response) ErrorToken() string {
	for _, l := range r.Lines {
		u := strings.ToUpper(l)
		if u == "ERROR" || strings.HasPrefix(u, "+CME ERROR") || strings.HasPrefix(u, "+CMS ERROR") {
			return l
		}
	}
	return ""
}

// Client is an AT session bound to one open port.
type Client struct {
	port    transport.Port
	timeout time.Duration
	log     Logger
	name    string
}

// New wraps an already-open port. timeout is the per-command response budget.
func New(name string, port transport.Port, timeout time.Duration, log Logger) *Client {
	if log == nil {
		log = func(string, string) {}
	}
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	return &Client{port: port, timeout: timeout, log: log, name: name}
}

// Name returns the port name this client is bound to.
func (c *Client) Name() string { return c.name }

// Close closes the underlying port.
func (c *Client) Close() error {
	if c.port == nil {
		return nil
	}
	return c.port.Close()
}

// ErrTimeout is returned (wrapped) when no terminator arrived in time.
var ErrTimeout = errors.New("timeout waiting for AT response")

// ErrClosed is returned (wrapped) when the port disappears mid-exchange, e.g.
// the USB cable was pulled.
var ErrClosed = errors.New("serial port read/write failed (device disconnected?)")

// Send writes one command and collects the response until a terminator line or
// the timeout. It returns the (best-effort) Response even on error, so callers
// can inspect partial output.
func (c *Client) Send(command string) (Response, error) {
	start := time.Now()
	c.log("TX", command)

	if _, err := c.port.Write([]byte(command + "\r")); err != nil {
		return Response{Command: command, Elapsed: time.Since(start)},
			fmt.Errorf("%w: write %q: %v", ErrClosed, command, err)
	}

	var raw strings.Builder
	buf := make([]byte, 1024)
	deadline := time.Now().Add(c.timeout)

	for time.Now().Before(deadline) {
		n, err := c.port.Read(buf)
		if n > 0 {
			raw.Write(buf[:n])
			if done, ok := terminated(raw.String()); done {
				return c.finish(command, raw.String(), true, ok, start), nil
			}
		}
		if err != nil {
			// A read error after some data may just be an idle timeout from the
			// serial driver; distinguish a real failure (no data at all and a
			// hard error) is left to the caller via ErrClosed below.
			return c.finish(command, raw.String(), false, false, start),
				fmt.Errorf("%w: read after %q: %v", ErrClosed, command, err)
		}
		if n == 0 {
			// No bytes this cycle; yield briefly so we don't busy-spin on a
			// non-blocking port.
			time.Sleep(10 * time.Millisecond)
		}
	}
	return c.finish(command, raw.String(), false, false, start),
		fmt.Errorf("%w: %q", ErrTimeout, command)
}

func (c *Client) finish(command, raw string, term, ok bool, start time.Time) Response {
	lines := splitLines(raw)
	for _, l := range lines {
		c.log("RX", l)
	}
	return Response{
		Command:    command,
		Lines:      lines,
		Raw:        raw,
		Terminated: term,
		OK:         ok,
		Elapsed:    time.Since(start),
	}
}

// terminated reports whether the accumulated text contains a terminator line,
// and whether that terminator means success (bare "OK").
func terminated(s string) (done, ok bool) {
	for _, line := range splitLines(s) {
		u := strings.ToUpper(line)
		switch {
		case u == "OK", u == "#OK#":
			return true, true
		case u == "ERROR":
			return true, false
		case strings.HasPrefix(u, "+CME ERROR"), strings.HasPrefix(u, "+CMS ERROR"):
			return true, false
		}
	}
	return false, false
}

func splitLines(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' })
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
