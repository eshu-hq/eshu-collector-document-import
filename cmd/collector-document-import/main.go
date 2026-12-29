// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo"
)

const applicationName = "eshu-collector-document-import"

func main() {
	if err := runCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		writeCLIError(os.Args[1:], err, os.Stderr)
		os.Exit(1)
	}
}

func writeCLIError(args []string, err error, stderr io.Writer) {
	if err == nil || hasSDKStdioFlag(args) {
		return
	}
	_, _ = fmt.Fprintln(stderr, err)
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if handled, err := handleVersionFlag(args, stdout); handled {
		return err
	}
	if len(args) > 0 && args[0] == "seed" {
		return runSeedCommand(args[1:])
	}
	if hasSDKStdioFlag(args) {
		return runSDKStdioCommand(ctx, args, os.Stdin, stdout, stderr)
	}
	return fmt.Errorf(
		"usage: %s <mode>\nsupported modes:\n  seed --dest <dir> --image-ref <repo@sha256:64hex>\n  --sdk-stdio\n  --version | -version | version",
		applicationName,
	)
}

func handleVersionFlag(args []string, stdout io.Writer) (bool, error) {
	if handled, err := buildinfo.PrintVersionFlag(args, stdout, applicationName); handled {
		return true, err
	}
	if len(args) == 1 && (args[0] == "-version" || args[0] == "version") {
		return buildinfo.PrintVersionFlag([]string{"--version"}, stdout, applicationName)
	}
	return false, nil
}
