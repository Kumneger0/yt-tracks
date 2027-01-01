//go:build linux

package mpris

import (
	"errors"
	"log/slog"
	"runtime"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/kumneger0/yt-tracks/internal/ui"
)

func newProp(value any) *prop.Prop {
	return &prop.Prop{
		Value:    value,
		Writable: true,
		Emit:     prop.EmitTrue,
		Callback: nil,
	}
}

func sendDBusMessage(messageChan chan<- types.DBusMessage, msg types.DBusMessage) *dbus.Error {
	if messageChan == nil {
		return nil
	}
	select {
	case messageChan <- msg:
		return nil
	default:
		return dbus.MakeFailedError(errors.New("mpris message queue full"))
	}
}

func getPlayer(messageChan chan<- types.DBusMessage) map[string]*prop.Prop {
	return map[string]*prop.Prop{
		"PlaybackStatus": newProp("Paused"),
		"LoopStatus": {
			Value:    "None",
			Writable: true,
			Emit:     prop.EmitTrue,
			Callback: func(c *prop.Change) *dbus.Error {
				status, ok := c.Value.(string)
				if !ok {
					return prop.ErrInvalidArg
				}
				switch status {
				case "None", "Track", "Playlist":
				default:
					return prop.ErrInvalidArg
				}
				return sendDBusMessage(messageChan, types.DBusMessage{
					MessageType: types.SetLoopStatus,
					LoopStatus:  status,
				})
			},
		},
		"Rate": newProp(1.0),
		"Shuffle": {
			Value:    false,
			Writable: true,
			Emit:     prop.EmitTrue,
			Callback: func(c *prop.Change) *dbus.Error {
				enabled, ok := c.Value.(bool)
				if !ok {
					return prop.ErrInvalidArg
				}
				return sendDBusMessage(messageChan, types.DBusMessage{
					MessageType: types.SetShuffle,
					Shuffle:     enabled,
				})
			},
		},
		"Metadata": newProp(map[string]any{}),
		"Volume":   newProp(float64(100)),
		"Position": {
			Value:    int64(0),
			Writable: true,
			Emit:     prop.EmitFalse,
			Callback: nil,
		},
		"MinimumRate":   newProp(1.0),
		"MaximumRate":   newProp(1.0),
		"CanGoNext":     newProp(true),
		"CanGoPrevious": newProp(true),
		"CanPlay":       newProp(true),
		"CanPause":      newProp(true),
		"CanSeek":       newProp(false),
		"CanControl":    newProp(true),
	}
}

var mediaPlayer2 = map[string]*prop.Prop{
	"CanQuit":      newProp(false),
	"CanRaise":     newProp(false),
	"HasTrackList": newProp(false),
	"Identity":     newProp("yt-tracks"),
	"DesktopEntry": {
		Value:    "yt-tracks",
		Writable: false,
		Emit:     prop.EmitTrue,
		Callback: nil,
	},
	"SupportedUriSchemes": newProp([]string{}),
	"SupportedMimeTypes":  newProp([]string{}),
}

type MediaPlayer2 struct {
	Props       *prop.Properties
	messageChan *chan types.DBusMessage
}

func (m *MediaPlayer2) send(msg types.DBusMessage) *dbus.Error {
	if m.messageChan == nil {
		return nil
	}
	return sendDBusMessage(*m.messageChan, msg)
}

func (m *MediaPlayer2) Pause() *dbus.Error {
	return m.send(types.DBusMessage{
		MessageType: types.Pause,
	})
}
func (m *MediaPlayer2) Next() *dbus.Error {
	return m.send(types.DBusMessage{
		MessageType: types.NextTrack,
	})
}

func (m *MediaPlayer2) Previous() *dbus.Error {
	return m.send(types.DBusMessage{
		MessageType: types.PreviousTrack,
	})
}

func (m *MediaPlayer2) Play() *dbus.Error {
	return m.send(types.DBusMessage{
		MessageType: types.Play,
	})
}

func (m *MediaPlayer2) PlayPause() *dbus.Error {
	return m.send(types.DBusMessage{
		MessageType: types.PlayPause,
	})
}

func GetDbusInstance() (*ui.Instance, *chan types.DBusMessage, error) {
	if runtime.GOOS != "linux" {
		return nil, nil, nil
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		slog.Error(err.Error())
		return nil, nil, err
	}

	reply, err := conn.RequestName("org.mpris.MediaPlayer2.yt-tracks", dbus.NameFlagReplaceExisting)
	if err != nil {
		slog.Error(err.Error())
		return nil, nil, err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return nil, nil, errors.New("Name already taken")
	}

	ins := &ui.Instance{
		Conn: conn,
	}

	messageChan := make(chan types.DBusMessage, 10)

	ins.Props, err = prop.Export(
		conn,
		"/org/mpris/MediaPlayer2",
		map[string]map[string]*prop.Prop{
			"org.mpris.MediaPlayer2":        mediaPlayer2,
			"org.mpris.MediaPlayer2.Player": getPlayer(messageChan),
		},
	)
	if err != nil {
		slog.Error(err.Error())
		return nil, nil, err
	}

	mp2 := &MediaPlayer2{
		Props:       ins.Props,
		messageChan: &messageChan,
	}

	if err := conn.Export(mp2, "/org/mpris/MediaPlayer2", "org.mpris.MediaPlayer2.Player"); err != nil {
		slog.Error(err.Error())
		return nil, nil, err
	}

	return ins, &messageChan, nil
}
