package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/pion/webrtc/v4"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

type closedDoor struct{}

func (closedDoor) Allow(net.Addr, login.IdentityData, login.ClientData) (string, bool) {
	return "closed for now", false
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A join that fails before the server gets the player is in the log without debug logging, with the reason.
func TestFailedJoinIsLogged(t *testing.T) {
	log := new(lockedBuffer)
	l, err := listenerConfig(Config{
		Log: slog.New(slog.NewTextHandler(log, nil)), Allower: closedDoor{},
		StatusProvider: minecraft.NewStatusProvider("test", "test"), AuthDisabled: true,
	}).Listen("raknet", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if c, err := (minecraft.Dialer{IdentityData: login.IdentityData{DisplayName: "Visitor"}}).DialTimeout("raknet", l.Addr().String(), 10*time.Second); err == nil {
		_ = c.Close()
		t.Fatal("the refused player got in")
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if s := log.String(); strings.Contains(s, "join failed") && strings.Contains(s, "Visitor") && strings.Contains(s, "closed for now") {
			return
		}
	}
	t.Fatalf("not logged: %q", log.String())
}

// One address gets a line a minute, which counts the joins that failed in between, and what is remembered of
// addresses does not grow without end.
func TestFailedJoinsOfOneAddress(t *testing.T) {
	j, now := &joinFailures{}, time.Now()
	at := func(ip byte, port int) net.Addr { return &net.UDPAddr{IP: net.IPv4(203, 0, 113, ip), Port: port} }
	if n, ok := j.count(at(1, 1), now); n != 0 || !ok {
		t.Errorf("the first: %d, %v", n, ok)
	}
	for i := range 5 {
		if _, ok := j.count(at(1, 2+i), now.Add(time.Duration(i)*time.Second)); ok {
			t.Errorf("try %d has its own line", i)
		}
	}
	if _, ok := j.count(at(2, 1), now); !ok {
		t.Error("another address has no line")
	}
	if n, ok := j.count(at(1, 9), now.Add(joinFailureEvery)); n != 5 || !ok {
		t.Errorf("a minute later: %d, %v", n, ok)
	}
	if _, ok := j.count(nil, now); !ok {
		t.Error("no address")
	}
	for i := range 3 * joinFailureAddrs {
		j.count(&net.UDPAddr{IP: net.IPv4(10, 0, byte(i>>8), byte(i))}, now)
	}
	if len(j.seen) > joinFailureAddrs {
		t.Errorf("%d addresses are kept", len(j.seen))
	}
}

// What an unverified client says of itself stays on one short line.
func TestFailedJoinLogIsSafe(t *testing.T) {
	log := new(lockedBuffer)
	j := &joinFailures{log: slog.New(slog.NewTextHandler(log, nil))}
	j.report(nil, "a\nlevel=ERROR\x1b[31m\u202e", errors.New(strings.Repeat("가\n", 5000)))
	s := log.String()
	if strings.Count(s, "\n") != 1 || strings.ContainsAny(s, "\x1b\u202e") || strings.Contains(s, "level=ERROR") || len(s) > 1200 || !strings.Contains(s, "level=INFO") {
		t.Errorf("logged %d bytes: %.300q", len(s), s)
	}
	j.report(&net.UDPAddr{}, "", nil)
}

// A client that tries again over NetherNet has other numbers, and is still the same one.
func TestFailedJoinHost(t *testing.T) {
	at := func(id uint64, ip string) net.Addr {
		return &nethernet.Addr{NetworkID: "a", ConnectionID: id, SelectedCandidate: &webrtc.ICECandidate{Address: ip, Port: uint16(id)}}
	}
	if a, b := addrHost(at(1, "203.0.113.7")), addrHost(at(2, "203.0.113.7")); a != "203.0.113.7" || a != b {
		t.Errorf("%q and %q", a, b)
	}
	if h := addrHost(&nethernet.Addr{NetworkID: "a", ConnectionID: 3}); h != "" {
		t.Errorf("not connected yet: %q", h)
	}
	if h := addrHost(&net.UDPAddr{IP: net.IPv4(203, 0, 113, 8), Port: 9}); h != "203.0.113.8" {
		t.Errorf("RakNet: %q", h)
	}
}
