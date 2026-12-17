//go:build linux

package mpris

import (
	"testing"

	"github.com/godbus/dbus/v5/prop"
)

func TestGetPlayer_PositionPropertySilent(t *testing.T) {
	t.Parallel()

	props := getPlayer()
	posProp, ok := props["Position"]
	if !ok {
		t.Fatal("expected Position property in getPlayer map")
	}
	if !posProp.Writable {
		t.Fatal("expected Position property to remain Writable so internal updates succeed")
	}
	if posProp.Emit != prop.EmitFalse {
		t.Fatalf("Position Emit = %v, want %v", posProp.Emit, prop.EmitFalse)
	}
}
