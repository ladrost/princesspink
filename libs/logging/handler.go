// SPDX-License-Identifier: BSD-3-Clause

package logging

import (
	"context"
	"log/slog"
	"slices"

	"go.opentelemetry.io/otel/trace"
)

type handlerOp struct {
	group string
	attrs []slog.Attr
}

// ContextHandler wraps a [slog.Handler] to automatically enrich every
// context-aware log record with OpenTelemetry trace/span identifiers (from
// [trace.SpanFromContext]) and PrincessPink domain identifiers stored via
// [WithCorrelationID], [WithUserID], [WithGroupID], [WithCharacterID], and
// [WithWorldServerID] (ADR-0003).
//
// Enriched correlation fields are always attached at the root record level even
// when callers derive grouped child loggers with [slog.Logger.WithGroup].
// ContextHandler is immutable after construction and safe for concurrent use.
type ContextHandler struct {
	root slog.Handler
	next slog.Handler
	ops  []handlerOp
}

// Compile-time verification that ContextHandler satisfies slog.Handler.
var _ slog.Handler = (*ContextHandler)(nil)

// NewContextHandler constructs a [ContextHandler] delegating to next. It
// returns [ErrNilHandler] if next is nil.
func NewContextHandler(next slog.Handler) (*ContextHandler, error) {
	if next == nil {
		return nil, ErrNilHandler
	}
	return &ContextHandler{
		root: next,
		next: next,
	}, nil
}

// Enabled reports whether the underlying handler emits records at level.
func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h == nil || h.next == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return h.next.Enabled(ctx, level)
}

// Handle extracts active OpenTelemetry trace/span IDs and PrincessPink domain
// IDs from ctx and forwards a cloned record carrying those fields to the
// underlying handler without mutating r.
func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if h == nil || h.next == nil {
		return ErrNilHandler
	}
	if ctx == nil {
		ctx = context.Background()
	}

	ctxAttrs := extractContextAttrs(ctx)
	if len(ctxAttrs) == 0 {
		return h.next.Handle(ctx, r)
	}

	// Fast path: no open slog groups, so append non-colliding correlation
	// attributes directly to a cloned record with minimal allocation.
	if len(h.ops) == 0 {
		filtered := filterRecordCollisions(r, ctxAttrs)
		if len(filtered) == 0 {
			return h.next.Handle(ctx, r)
		}
		cloned := r.Clone()
		cloned.AddAttrs(filtered...)
		return h.next.Handle(ctx, cloned)
	}

	// Grouped path: attach context fields at root before replaying open groups
	// so trace_id, span_id, and domain IDs remain top-level JSON schema fields.
	target := h.root.WithAttrs(ctxAttrs)
	for _, op := range h.ops {
		if op.group != "" {
			target = target.WithGroup(op.group)
		} else if len(op.attrs) > 0 {
			target = target.WithAttrs(op.attrs)
		}
	}
	return target.Handle(ctx, r)
}

// WithAttrs returns a new [ContextHandler] whose underlying handler includes
// attrs. Per the [slog.Handler] contract, an empty slice is a no-op.
func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if h == nil || h.next == nil || len(attrs) == 0 {
		return h
	}
	copied := slices.Clone(attrs)
	if len(h.ops) == 0 {
		updated := h.next.WithAttrs(copied)
		return &ContextHandler{
			root: updated,
			next: updated,
		}
	}
	newOps := make([]handlerOp, len(h.ops)+1)
	copy(newOps, h.ops)
	newOps[len(h.ops)] = handlerOp{attrs: copied}
	return &ContextHandler{
		root: h.root,
		next: h.next.WithAttrs(copied),
		ops:  newOps,
	}
}

// WithGroup returns a new [ContextHandler] opening a named attribute group on
// the underlying handler while preserving top-level emission of context
// correlation fields. Per the [slog.Handler] contract, an empty name is a no-op.
func (h *ContextHandler) WithGroup(name string) slog.Handler {
	if h == nil || h.next == nil || name == "" {
		return h
	}
	newOps := make([]handlerOp, len(h.ops)+1)
	copy(newOps, h.ops)
	newOps[len(h.ops)] = handlerOp{group: name}
	return &ContextHandler{
		root: h.root,
		next: h.next.WithGroup(name),
		ops:  newOps,
	}
}

func extractContextAttrs(ctx context.Context) []slog.Attr {
	var attrs []slog.Attr

	// Use trace.SpanFromContext directly from go.opentelemetry.io/otel/trace so
	// libs/logging never imports libs/telemetry and stays cycle-free.
	if sc := trace.SpanFromContext(ctx).SpanContext(); sc.IsValid() || sc.HasTraceID() || sc.HasSpanID() {
		if sc.HasTraceID() {
			attrs = append(attrs, slog.String(FieldTraceID, sc.TraceID().String()))
		}
		if sc.HasSpanID() {
			attrs = append(attrs, slog.String(FieldSpanID, sc.SpanID().String()))
		}
	}

	if id, ok := CorrelationIDFromContext(ctx); ok {
		attrs = append(attrs, slog.Any(FieldCorrelationID, id))
	}
	if id, ok := UserIDFromContext(ctx); ok {
		attrs = append(attrs, slog.Any(FieldUserUUID, id))
	}
	if id, ok := GroupIDFromContext(ctx); ok {
		attrs = append(attrs, slog.Any(FieldGroupID, id))
	}
	if id, ok := CharacterIDFromContext(ctx); ok {
		attrs = append(attrs, slog.Any(FieldCharacterUUID, id))
	}
	if id, ok := WorldServerIDFromContext(ctx); ok {
		attrs = append(attrs, slog.Any(FieldWorldServerID, id))
	}

	return attrs
}

// filterRecordCollisions omits any context attribute whose key was explicitly
// provided at the top level of r so JSON output never contains duplicate keys.
func filterRecordCollisions(r slog.Record, ctxAttrs []slog.Attr) []slog.Attr {
	if r.NumAttrs() == 0 {
		return ctxAttrs
	}

	existing := make(map[string]struct{}, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		if a.Key != "" {
			existing[a.Key] = struct{}{}
		}
		return true
	})

	filtered := make([]slog.Attr, 0, len(ctxAttrs))
	for _, a := range ctxAttrs {
		if _, exists := existing[a.Key]; !exists {
			filtered = append(filtered, a)
		}
	}
	return filtered
}
