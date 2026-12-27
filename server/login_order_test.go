package server

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/session"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// slowConn is a client whose start of the game takes until release.
type slowConn struct {
	session.Conn
	id               uuid.UUID
	started, release chan struct{}
}

func (c slowConn) IdentityData() login.IdentityData {
	return login.IdentityData{Identity: c.id.String()}
}
func (c slowConn) RemoteAddr() net.Addr { return &net.UDPAddr{} }
func (c slowConn) StartGameContext(context.Context, minecraft.GameData) error {
	close(c.started)
	<-c.release
	return nil
}

type refusals struct {
	Listener
	why chan string
}

func (r refusals) Disconnect(_ session.Conn, why string) error { r.why <- why; return nil }

// TestSlowLoginAfterAnotherVisit: a login that loaded its data before another one of the same account began
// must not get in with it, as the other may have played and saved since.
func TestSlowLoginAfterAnotherVisit(t *testing.T) {
	srv := Config{Log: slog.New(slog.DiscardHandler), DisableResourceBuilding: true}.New()
	defer srv.world.Close()
	defer srv.nether.Close()
	defer srv.end.Close()
	c := slowConn{id: uuid.New(), started: make(chan struct{}), release: make(chan struct{})}
	l := refusals{why: make(chan string, 1)}
	go srv.finaliseConn(context.Background(), c, l)
	<-c.started

	other := srv.beginLogin(c.id)
	if !srv.lastLogin(c.id, other) {
		t.Fatal("the last login is not the last")
	}
	srv.endLogin(c.id, other) // it played, left and is forgotten
	close(c.release)
	select {
	case <-l.why:
	case <-srv.incoming:
		t.Fatal("got in with data from before the other visit")
	case <-time.After(10 * time.Second):
		t.Fatal("neither let in nor refused")
	}
	if len(srv.loading) != 0 {
		t.Fatal("logins are kept", srv.loading)
	}
}
