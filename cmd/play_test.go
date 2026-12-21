package cmd

import (
	"testing"
)

func TestPlayCmd_RegisteredAndRejectsEmptyInput(t *testing.T) {
	t.Parallel()

	root := newRootCmd("test", false)
	playCmd, _, err := root.Find([]string{"play"})
	if err != nil {
		t.Fatalf("expected play subcommand to be registered: %v", err)
	}
	if playCmd.Name() != "play" {
		t.Fatalf("expected subcommand name 'play', got %q", playCmd.Name())
	}

	if err := newPlayCmd().Args(newPlayCmd(), []string{}); err == nil {
		t.Fatal("expected error when no arguments are passed to play")
	}

	cmd := newPlayCmd()
	cmd.SetArgs([]string{"   "})
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for whitespace-only play target")
	}
}
