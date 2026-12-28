// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

//go:build race

package ocr

// raceEnabled reports that the test binary runs under the Go race detector,
// where atomic coverage and shadow-memory instrumentation slow tight loops on
// 2-vCPU CI runners by an order of magnitude.
const raceEnabled = true
