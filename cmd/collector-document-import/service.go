// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/trace"

	"github.com/eshu-hq/eshu-collector-document-import/internal/ocr/tesseract"
)

// buildEngine verifies the pinned tesseract installation and returns the
// backend. Provider signals are attached before verification so the Extract
// wrapper emits extraction telemetry on this path. Any mismatch is a startup
// error, never a fallback to another engine: there is no default engine and
// no fixture fallback on this path.
func buildEngine(
	cfg tesseract.Config,
	tracer trace.Tracer,
	instruments *tesseract.Instruments,
	logger *slog.Logger,
) (*tesseract.Engine, error) {
	cfg.Tracer = tracer
	cfg.Instruments = instruments
	cfg.Logger = logger
	engine, err := tesseract.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("verify pinned tesseract backend: %w", err)
	}
	if logger != nil {
		logger.Info("document import engine verified",
			"engine_version", engine.EngineVersion(),
		)
	}
	return engine, nil
}
