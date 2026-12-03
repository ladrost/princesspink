// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// RecordSpanError records err on span and sets its OpenTelemetry status to
// [codes.Error] when both span and err are non-nil. Calling RecordSpanError
// with a nil span or nil err is a safe no-op.
func RecordSpanError(span trace.Span, err error) {
	if span == nil || err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}
