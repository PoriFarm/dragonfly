package session

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
)

// Why a session ends is one INFO line that holds the first cause and no address.
func TestSessionEndIsLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	e := &sessionEnd{log: slog.New(slog.NewTextHandler(&out, nil)), name: "a"}
	at := &net.TCPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 19132}
	e.because("connection", fmt.Errorf("read: %w", &net.OpError{Op: "read", Net: "minecraft", Source: at, Addr: at,
		Err: errors.New("lost 203.0.113.7:19132 and 2001:db8::7")}))
	e.because("server", errors.New("Connection closed."))
	s := out.String()
	if strings.Count(s, "\n") != 1 || !strings.Contains(s, "level=INFO") || !strings.Contains(s, "by=connection") || !strings.Contains(s, "lost") {
		t.Errorf("logged %q", s)
	}
	if strings.Contains(s, "203.0") || strings.Contains(s, "2001") {
		t.Errorf("an address was logged: %q", s)
	}
	new(sessionEnd).because("server", nil) // no logger, as for Nop
	if n := len([]rune(endCause(errors.New(strings.Repeat("가", 1000))))); n != 301 {
		t.Errorf("%d letters", n)
	}
}
