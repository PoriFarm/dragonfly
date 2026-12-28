package server

import (
	"bytes"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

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
