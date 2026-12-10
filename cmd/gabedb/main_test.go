package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no arguments", args: nil, wantCode: 2, wantStderr: "Usage: gabedb"},
		{name: "help", args: []string{"help"}, wantCode: 0, wantStdout: "Usage: gabedb"},
		{name: "init without a directory", args: []string{"init"}, wantCode: 2, wantStderr: "expected one argument"},
		{name: "repl", args: []string{"repl", "data"}, wantCode: 1, wantStderr: "gabedb repl: not implemented yet"},
		{name: "serve", args: []string{"serve", "data"}, wantCode: 1, wantStderr: "gabedb serve: not implemented yet"},
		{name: "unknown command", args: []string{"drop"}, wantCode: 2, wantStderr: `unknown command "drop"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			code := run(tt.args, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
			if tt.wantStdout == "" && stdout.Len() != 0 {
				t.Errorf("stdout = %q, want it empty", stdout.String())
			}
		})
	}
}

func TestInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var stdout, stderr strings.Builder
	if code := run([]string{"init", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init: exit code %d, stderr %q", code, stderr.String())
	}
	for _, name := range []string{"control", "base/1", "base/2"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("after init: %v", err)
		}
	}

	stderr.Reset()
	if code := run([]string{"init", dir}, &stdout, &stderr); code != 1 {
		t.Errorf("second init: exit code %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "not empty") {
		t.Errorf("second init: stderr %q, want it to say the directory is not empty", stderr.String())
	}
}

func TestInitIntoEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	if code := run([]string{"init", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init into an existing empty directory: exit code %d, stderr %q", code, stderr.String())
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("data directory mode = %o, want 700", mode)
	}
}
