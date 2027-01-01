//go:build linux

package mpris

import (
	"testing"

	"github.com/godbus/dbus/v5/prop"
	"github.com/kumneger0/yt-tracks/internal/types"
)

func TestGetPlayer_PositionPropertySilent(t *testing.T) {
	t.Parallel()

	props := getPlayer(nil)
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

func TestGetPlayer_ShuffleProperty(t *testing.T) {
	t.Parallel()

	msgChan := make(chan types.DBusMessage, 4)
	props := getPlayer(msgChan)
	shuffleProp, ok := props["Shuffle"]
	if !ok {
		t.Fatal("expected Shuffle property in getPlayer map")
	}
	if !shuffleProp.Writable {
		t.Fatal("expected Shuffle property to be Writable")
	}
	if shuffleProp.Emit != prop.EmitTrue {
		t.Fatalf("Shuffle Emit = %v, want %v", shuffleProp.Emit, prop.EmitTrue)
	}
	if shuffleProp.Callback == nil {
		t.Fatal("expected Shuffle Callback to be non-nil")
	}

	if err := shuffleProp.Callback(&prop.Change{Value: "invalid"}); err == nil {
		t.Fatal("expected error for non-bool Shuffle value")
	}

	if err := shuffleProp.Callback(&prop.Change{Value: true}); err != nil {
		t.Fatalf("unexpected error for bool Shuffle value: %v", err)
	}
	msg := <-msgChan
	if msg.MessageType != types.SetShuffle || !msg.Shuffle {
		t.Fatalf("got msg %+v, want SetShuffle(true)", msg)
	}
}

func TestGetPlayer_LoopStatusProperty(t *testing.T) {
	t.Parallel()

	msgChan := make(chan types.DBusMessage, 4)
	props := getPlayer(msgChan)
	loopProp, ok := props["LoopStatus"]
	if !ok {
		t.Fatal("expected LoopStatus property in getPlayer map")
	}
	if !loopProp.Writable {
		t.Fatal("expected LoopStatus property to be Writable")
	}
	if loopProp.Emit != prop.EmitTrue {
		t.Fatalf("LoopStatus Emit = %v, want %v", loopProp.Emit, prop.EmitTrue)
	}
	if loopProp.Callback == nil {
		t.Fatal("expected LoopStatus Callback to be non-nil")
	}

	if err := loopProp.Callback(&prop.Change{Value: "Invalid"}); err == nil {
		t.Fatal("expected error for invalid LoopStatus value")
	}
	if err := loopProp.Callback(&prop.Change{Value: 123}); err == nil {
		t.Fatal("expected error for non-string LoopStatus value")
	}

	for _, status := range []string{"None", "Track", "Playlist"} {
		if err := loopProp.Callback(&prop.Change{Value: status}); err != nil {
			t.Fatalf("unexpected error for LoopStatus %q: %v", status, err)
		}
		msg := <-msgChan
		if msg.MessageType != types.SetLoopStatus || msg.LoopStatus != status {
			t.Fatalf("got msg %+v, want SetLoopStatus(%q)", msg, status)
		}
	}
}

func TestGetPlayer_CallbacksNonBlockingWhenChannelFull(t *testing.T) {
	t.Parallel()

	msgChan := make(chan types.DBusMessage, 1)
	msgChan <- types.DBusMessage{MessageType: types.PlayPause}

	props := getPlayer(msgChan)

	if err := props["Shuffle"].Callback(&prop.Change{Value: true}); err == nil {
		t.Fatal("expected D-Bus error when Shuffle callback sends to full channel")
	}
	if err := props["LoopStatus"].Callback(&prop.Change{Value: "Playlist"}); err == nil {
		t.Fatal("expected D-Bus error when LoopStatus callback sends to full channel")
	}
}
