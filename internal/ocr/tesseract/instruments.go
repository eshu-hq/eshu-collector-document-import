// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package tesseract

import (
	"fmt"

	"go.opentelemetry.io/otel/metric"
)

// ocrDurationBuckets cover a sub-second screenshot through the 30 s
// per-artifact wall-time cap with headroom.
var ocrDurationBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20, 30, 60}

// ocrPeakRSSBuckets span a small fixture (~30 MiB) through a 2 GiB sandbox
// memory ceiling in bytes.
var ocrPeakRSSBuckets = []float64{
	16 << 20, 32 << 20, 64 << 20, 128 << 20, 256 << 20, 512 << 20, 1 << 30, 2 << 30,
}

// Instruments holds the OpenTelemetry metric instruments emitted by the
// pinned tesseract OCR engine. Metric names, descriptions, units, and bucket
// boundaries match Eshu core's eshu_dp_ocr_* telemetry contract.
type Instruments struct {
	OCRRecognitions        metric.Int64Counter
	OCRRecognitionDuration metric.Float64Histogram
	OCRPeakRSS             metric.Int64Histogram
	OCRExtractions         metric.Int64Counter
	OCRRedactedRegions     metric.Int64Counter
}

// NewInstruments registers the eshu_dp_ocr_* metrics on meter.
func NewInstruments(meter metric.Meter) (*Instruments, error) {
	if meter == nil {
		return nil, fmt.Errorf("register OCR instruments: meter is nil")
	}
	inst := &Instruments{}
	var err error
	if inst.OCRRecognitions, err = meter.Int64Counter(
		"eshu_dp_ocr_recognitions_total",
		metric.WithDescription("OCR subprocess recognitions by outcome (success, no_text, input_rejected, timeout, canceled, output_oversize, exec_failed, signaled, parse_failed, region_cap_exceeded, digest_mismatch, internal)"),
	); err != nil {
		return nil, fmt.Errorf("register OCRRecognitions counter: %w", err)
	}
	if inst.OCRRecognitionDuration, err = meter.Float64Histogram(
		"eshu_dp_ocr_recognition_duration_seconds",
		metric.WithDescription("Wall time of one OCR recognition including the sandboxed subprocess, by outcome"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(ocrDurationBuckets...),
	); err != nil {
		return nil, fmt.Errorf("register OCRRecognitionDuration histogram: %w", err)
	}
	if inst.OCRPeakRSS, err = meter.Int64Histogram(
		"eshu_dp_ocr_engine_peak_rss_bytes",
		metric.WithDescription("Sampled peak resident set size (/proc VmHWM) of the OCR subprocess itself, for runs that started; rusage maxrss is not used because it inherits the spawning parent's RSS on Linux"),
		metric.WithUnit("By"),
		metric.WithExplicitBucketBoundaries(ocrPeakRSSBuckets...),
	); err != nil {
		return nil, fmt.Errorf("register OCRPeakRSS histogram: %w", err)
	}
	if inst.OCRExtractions, err = meter.Int64Counter(
		"eshu_dp_ocr_extractions_total",
		metric.WithDescription("OCR image extractions by status (completed, no_text, skipped, failed)"),
	); err != nil {
		return nil, fmt.Errorf("register OCRExtractions counter: %w", err)
	}
	if inst.OCRRedactedRegions, err = meter.Int64Counter(
		"eshu_dp_ocr_redacted_regions_total",
		metric.WithDescription("OCR regions whose text was redacted before documentation facts were built"),
	); err != nil {
		return nil, fmt.Errorf("register OCRRedactedRegions counter: %w", err)
	}
	return inst, nil
}
