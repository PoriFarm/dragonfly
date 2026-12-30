package server

import (
	"net"
	"testing"

	"github.com/pion/ice/v4"
)

// The addresses that are set take UDP, and no others. What is no address of an interface is refused.
func TestUDPAddresses(t *testing.T) {
	keep, loopback, err := udpAddresses([]string{"192.0.2.1", "2001:db8::1"})
	if err != nil || loopback {
		t.Fatalf("loopback %v, %v", loopback, err)
	}
	for ip, want := range map[string]bool{"192.0.2.1": true, "2001:db8::1": true, "192.0.2.2": false, "127.0.0.1": false, "fe80::1": false} {
		if keep(net.ParseIP(ip)) != want {
			t.Errorf("%s is taken: %v", ip, !want)
		}
	}
	if _, loopback, _ = udpAddresses([]string{"192.0.2.1", "::1"}); !loopback {
		t.Error("::1 is not seen as a loopback address")
	}
	for _, address := range []string{"", "0.0.0.0", "::", "localhost", "192.0.2.1:19132"} {
		if _, _, err := udpAddresses([]string{address}); err == nil {
			t.Errorf("%q is taken as an address", address)
		}
	}
}

// The socket of a server on 127.0.0.1 is there, and is the only one.
func TestUDPOnLoopbackOnly(t *testing.T) {
	keep, _, err := udpAddresses([]string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	mux, err := ice.NewMultiUDPMuxFromPort(0, ice.UDPMuxFromPortWithIPFilter(keep), ice.UDPMuxFromPortWithLoopback())
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	addrs := mux.GetListenAddresses()
	if len(addrs) != 1 || !addrs[0].(*net.UDPAddr).IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Errorf("listens on %v", addrs)
	}
}
