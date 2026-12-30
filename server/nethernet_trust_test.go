package server

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/sandertv/gophertunnel/minecraft"
)

// slowReader is signaling of a player who reads the trust prompt for a while: the answer of the server is only used
// once they accept it.
type slowReader struct {
	*endpoint.Client
	reads time.Duration
}

func (s slowReader) Notify(n nethernet.Notifier) func() {
	return s.Client.Notify(slowNotifier{Notifier: n, reads: s.reads})
}

type slowNotifier struct {
	nethernet.Notifier
	reads time.Duration
}

func (s slowNotifier) NotifySignal(signal *nethernet.Signal) bool {
	time.AfterFunc(s.reads, func() { s.Notifier.NotifySignal(signal) })
	return true
}

// joinReading joins the server at address as a player who reads the trust prompt for as long as reads.
func joinReading(ctx context.Context, address string, reads time.Duration) error {
	conn, err := nethernet.Dialer{}.DialContext(ctx, "http://"+address, slowReader{Client: endpoint.NewClient(), reads: reads})
	if err != nil {
		return err
	}
	return conn.Close()
}

// A player who reads the trust prompt for a while before accepting it still gets in, and others get in at once
// meanwhile.
func TestJoinAfterReadingTrustPrompt(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(udp.LocalAddr().(*net.UDPAddr).Port)
	_ = udp.Close()
	l, err := NetherNetConfig{Address: address, UDPPorts: PortRange{Min: port, Max: port}}.Listener(Config{
		Log: slog.Default(), Allower: allower{}, StatusProvider: minecraft.NewStatusProvider("test", "test"), AuthDisabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := joinReading(ctx, address, 0); err != nil {
		t.Skip("no routable interface:", err)
	}
	type result struct {
		reads time.Duration
		err   error
	}
	slow := []time.Duration{9 * time.Second, 20 * time.Second}
	results := make(chan result)
	for _, reads := range slow {
		go func() { results <- result{reads, joinReading(ctx, address, reads)} }()
	}
	const late = 40
	for range late { // they never answer the prompt
		go func() { _ = joinReading(ctx, address, 2*time.Minute) }()
	}
	time.Sleep(2 * time.Second)
	began := time.Now()
	if err := joinReading(ctx, address, 0); err != nil {
		t.Errorf("join while %d others read the prompt: %v", late, err)
	}
	if d := time.Since(began); d > 3*time.Second {
		t.Errorf("join while %d others read the prompt took %v", late, d)
	}
	for range slow {
		if r := <-results; r.err != nil {
			t.Errorf("join after reading the prompt for %v: %v", r.reads, r.err)
		}
	}
}
