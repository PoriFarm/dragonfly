package session

import (
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

type dismountStub bool

func (d dismountStub) ServerDismount() bool { return bool(d) }

// The client leaves a vehicle by itself when jump is pressed unless the vehicle carries the flag.
func TestServerDismountFlag(t *testing.T) {
	for _, on := range []bool{true, false} {
		m := protocol.NewEntityMetadata()
		(&Session{}).addSpecificMetadata(dismountStub(on), m)
		if got := m.Flag(protocol.EntityDataKeyFlagsTwo, protocol.EntityDataFlagDoesServerAuthOnlyDismount&63); got != on {
			t.Errorf("ServerDismount %v: flag %v", on, got)
		}
	}
}
