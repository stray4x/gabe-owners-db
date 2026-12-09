package main

import (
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
		{name: "init", args: []string{"init", "data"}, wantCode: 1, wantStderr: "gabedb init: not implemented yet"},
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
