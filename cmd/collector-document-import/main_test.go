// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunCLIVersionFlags(t *testing.T) {
	t.Parallel()

	for _, flag := range []string{"--version", "-v", "-version", "version"} {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if err := runCLI(context.Background(), []string{flag}, &stdout, &stderr); err != nil {
				t.Fatalf("runCLI(%q): %v", flag, err)
			}
			if !strings.HasPrefix(stdout.String(), applicationName+" ") {
				t.Fatalf("stdout = %q, want prefix %q", stdout.String(), applicationName+" ")
			}
		})
	}
}

func TestRunCLIRejectsUnsupportedModes(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"no args":      nil,
		"unknown flag": {"--unknown"},
		"unknown cmd":  {"drain"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := runCLI(context.Background(), args, &stdout, &stderr)
			if err == nil {
				t.Fatalf("runCLI(%q) = nil, want usage error", args)
			}
			msg := err.Error()
			for _, mode := range []string{"seed", "--sdk-stdio", "--version"} {
				if !strings.Contains(msg, mode) {
					t.Errorf("usage error %q missing mode %q", msg, mode)
				}
			}
		})
	}
}

func TestWriteCLIErrorSuppressesPlainStderrInSDKStdioMode(t *testing.T) {
	t.Parallel()

	sampleErr := errors.New("boom: plain cli error")
	for name, tc := range map[string]struct {
		args      []string
		err       error
		wantEmpty bool
	}{
		"sdk-stdio flag suppresses plain stderr": {
			args:      []string{"--sdk-stdio"},
			err:       sampleErr,
			wantEmpty: true,
		},
		"sdk-stdio with extra args suppresses plain stderr": {
			args:      []string{"--sdk-stdio", "--extra"},
			err:       sampleErr,
			wantEmpty: true,
		},
		"single dash flag prints error": {
			args:      []string{"-sdk-stdio"},
			err:       sampleErr,
			wantEmpty: false,
		},
		"nil error writes nothing": {
			args:      []string{"seed"},
			err:       nil,
			wantEmpty: true,
		},
		"non-stdio mode prints error": {
			args:      []string{"seed"},
			err:       sampleErr,
			wantEmpty: false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			writeCLIError(tc.args, tc.err, &stderr)
			if tc.wantEmpty {
				if stderr.Len() != 0 {
					t.Fatalf("stderr = %q, want empty", stderr.String())
				}
				return
			}
			if got := strings.TrimSpace(stderr.String()); got != sampleErr.Error() {
				t.Fatalf("stderr = %q, want %q", got, sampleErr.Error())
			}
		})
	}
}
