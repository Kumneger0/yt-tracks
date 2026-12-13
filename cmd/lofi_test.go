package cmd

import (
	"context"
	"errors"
	"testing"
)

func TestSanitizeTerminalText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "strips ANSI CSI and OSC sequences",
			in:   "\x1b[31mRed\x1b[0m \x1b]0;spoof\x07Radio",
			want: "Red Radio",
		},
		{
			name: "strips control characters and normalizes newlines",
			in:   "lofi\x07\x08\nchill\tbeats\r",
			want: "lofi chill beats ",
		},
		{
			name: "preserves normal unicode text",
			in:   "Chill 日本語 ★ 🎵",
			want: "Chill 日本語 ★ 🎵",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := sanitizeTerminalText(testCase.in)
			if got != testCase.want {
				t.Fatalf("sanitizeTerminalText(%q) = %q, want %q", testCase.in, got, testCase.want)
			}
		})
	}
}

func TestFormatLofiDirectoryError(t *testing.T) {
	t.Parallel()

	if got := formatLofiDirectoryError(context.DeadlineExceeded); got != "request timed out" {
		t.Fatalf("formatLofiDirectoryError(context.DeadlineExceeded) = %q, want %q", got, "request timed out")
	}

	genericErr := errors.New("connection refused")
	if got := formatLofiDirectoryError(genericErr); got != "connection refused" {
		t.Fatalf("formatLofiDirectoryError(genericErr) = %q, want %q", got, "connection refused")
	}
}
