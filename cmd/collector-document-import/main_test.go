// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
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
