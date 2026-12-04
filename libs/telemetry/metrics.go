// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	// MetricPrefix is the mandatory PrincessPink Prometheus metric prefix
	// (princesspink_<domain>_<metric>_<unit>, ADR-0004).
	MetricPrefix = "princesspink"

	maxLowCardinalityTokenLen = 64
)

const (
	// LabelRole is the bounded metric label key for the authenticated platform role.
	LabelRole = "role"

	// LabelTier is the bounded metric label key for the Eco Modus service tier.
	LabelTier = "tier"

	// LabelWakePath is the bounded metric label key for the Eco Modus wake path.
	LabelWakePath = "wake_path"

	// LabelDirection is the bounded metric label key for scale or traffic direction.
	LabelDirection = "direction"

	// LabelTrigger is the bounded metric label key for the event that triggered a transition.
	LabelTrigger = "trigger"

	// LabelWSClass is the bounded metric label key for the ADR-0022 WebSocket classification.
	LabelWSClass = "ws_class"

	// LabelReason is the bounded metric label key for a bounded rejection or transition reason.
	LabelReason = "reason"

	// LabelCode is the bounded metric label key for a protocol or WebSocket close code.
	LabelCode = "code"

	// LabelTargetService is the bounded metric label key for a downstream microservice name.
	LabelTargetService = "target_service"

	// LabelGRPCCode is the bounded metric label key for the gRPC status code.
	LabelGRPCCode = "grpc_code"

	// LabelDegraded is the bounded metric label key indicating degraded fan-out behavior.
	LabelDegraded = "degraded"
)

// forbiddenLabelSet lists canonical normalized label keys prohibited on
// Prometheus metrics because they have unbounded cardinality or carry PII
// (ADR-0004, ADR-0018, ADR-0022). Such identifiers belong strictly on trace
// spans and structured slog records.
var forbiddenLabelSet = map[string]struct{}{
	"user_uuid":           {},
	"user_id":             {},
	"actor_user_id":       {},
	"target_user_id":      {},
	"sender_user_id":      {},
	"recipient_user_id":   {},
	"character_uuid":      {},
	"character_id":        {},
	"male_character_id":   {},
	"female_character_id": {},
	"group_id":            {},
	"group_uuid":          {},
	"ejaculation_id":      {},
	"ejaculation_uuid":    {},
	"simulation_run_id":   {},
	"pregnancy_id":        {},
	"connection_id":       {},
	"session_id":          {},
	"correlation_id":      {},
	"request_id":          {},
	"trace_id":            {},
	"span_id":             {},
	"world_server_id":     {},
	"email":               {},
	"client_ip":           {},
	"ip":                  {},
	"raw_url":             {},
	"url":                 {},
	"query":               {},
}

// ForbiddenLabelKeys returns a sorted copy of the canonical high-cardinality
// and PII label keys rejected by [ValidateAttributes] and [MetricBuilder]
// instruments (ADR-0004, ADR-0018, ADR-0022).
func ForbiddenLabelKeys() []string {
	keys := make([]string, 0, len(forbiddenLabelSet))
	for k := range forbiddenLabelSet {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// IsForbiddenLabelKey reports whether key matches a prohibited
// high-cardinality or PII metric label key (such as user_uuid, character_uuid,
// group_id, ejaculation_id, or connection_id), normalizing casing, camelCase
// boundaries, dots, and hyphens.
func IsForbiddenLabelKey(key string) bool {
	norm := normalizeLabelKey(key)
	if norm == "" {
		return false
	}
	_, forbidden := forbiddenLabelSet[norm]
	return forbidden
}

// ValidateAttributes verifies that every attribute in attrs has a valid,
// non-empty, low-cardinality key, rejecting prohibited unbounded identifier
// keys (such as user_uuid, character_uuid, group_id, ejaculation_id, or
// connection_id) with [ErrHighCardinalityLabel].
func ValidateAttributes(attrs ...attribute.KeyValue) error {
	for _, attr := range attrs {
		key := strings.TrimSpace(string(attr.Key))
		if key == "" {
			return fmt.Errorf("%w: metric label key must not be empty", ErrInvalidLabelValue)
		}
		if IsForbiddenLabelKey(key) {
			return fmt.Errorf("%w: label %q belongs on traces/logs, never Prometheus metrics", ErrHighCardinalityLabel, key)
		}
	}
	return nil
}

// BuildMetricName constructs and validates a PrincessPink Prometheus metric
// name matching princesspink_<domain>_<metric> (when unit is empty) or
// princesspink_<domain>_<metric>_<unit> (ADR-0004).
//
// All non-empty segments must be lowercase ASCII snake_case starting with a
// letter and containing no leading, trailing, or consecutive underscores.
func BuildMetricName(domain, metricName, unit string) (string, error) {
	d := strings.TrimSpace(domain)
	m := strings.TrimSpace(metricName)
	u := strings.TrimSpace(unit)

	if err := validateSnakeSegment("domain", d); err != nil {
		return "", err
	}
	if d == MetricPrefix || strings.HasPrefix(d, MetricPrefix+"_") {
		return "", fmt.Errorf("%w: domain %q must not include the %q prefix", ErrInvalidMetricName, d, MetricPrefix)
	}
	if err := validateSnakeSegment("metric", m); err != nil {
		return "", err
	}

	full := MetricPrefix + "_" + d + "_" + m
	if u != "" {
		if err := validateSnakeSegment("unit", u); err != nil {
			return "", err
		}
		if !strings.HasSuffix(m, "_"+u) && m != u {
			full += "_" + u
		}
	}

	if err := ValidateMetricName(full); err != nil {
		return "", err
	}
	return full, nil
}

// ValidateMetricName validates that name conforms to PrincessPink's
// princesspink_<domain>_<metric>[_<unit>] lowercase snake_case Prometheus
// naming standard (ADR-0004).
func ValidateMetricName(name string) error {
	trimmed := strings.TrimSpace(name)
	if !strings.HasPrefix(trimmed, MetricPrefix+"_") {
		return fmt.Errorf("%w: metric name %q must start with %q", ErrInvalidMetricName, name, MetricPrefix+"_")
	}
	if err := validateSnakeSegment("metric name", trimmed); err != nil {
		return err
	}
	rest := strings.TrimPrefix(trimmed, MetricPrefix+"_")
	parts := strings.Split(rest, "_")
	if len(parts) < 2 {
		return fmt.Errorf("%w: metric name %q must include at least <domain>_<metric>", ErrInvalidMetricName, name)
	}
	return nil
}

func validateSnakeSegment(field, s string) error {
	if s == "" {
		return fmt.Errorf("%w: %s must not be empty", ErrInvalidMetricName, field)
	}
	if s[0] < 'a' || s[0] > 'z' {
		return fmt.Errorf("%w: %s %q must start with a lowercase ASCII letter", ErrInvalidMetricName, field, s)
	}
	if s[len(s)-1] == '_' {
		return fmt.Errorf("%w: %s %q must not end with an underscore", ErrInvalidMetricName, field, s)
	}
	prevUnderscore := false
	for i := range len(s) {
		ch := s[i]
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		isUnderscore := ch == '_'
		if !isLower && !isDigit && !isUnderscore {
			return fmt.Errorf("%w: %s %q must contain only lowercase letters, digits, and underscores", ErrInvalidMetricName, field, s)
		}
		if isUnderscore && prevUnderscore {
			return fmt.Errorf("%w: %s %q must not contain consecutive underscores", ErrInvalidMetricName, field, s)
		}
		prevUnderscore = isUnderscore
	}
	return nil
}

func normalizeLabelKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed) + 4)
	runes := []rune(trimmed)
	prevSep := true
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' || unicode.IsSpace(r) {
			if !prevSep {
				b.WriteByte('_')
				prevSep = true
			}
			continue
		}
		if unicode.IsUpper(r) {
			if i > 0 && !prevSep {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
			prevSep = false
			continue
		}
		b.WriteRune(unicode.ToLower(r))
		prevSep = false
	}
	return strings.Trim(b.String(), "_")
}

func validateBoundedToken(label, val string) (string, error) {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return "", fmt.Errorf("%w: label %q must not be empty", ErrInvalidLabelValue, label)
	}
	if len(trimmed) > maxLowCardinalityTokenLen {
		return "", fmt.Errorf("%w: label %q exceeds maximum bounded length %d", ErrInvalidLabelValue, label, maxLowCardinalityTokenLen)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%w: label %q value %q must not contain whitespace or control characters", ErrInvalidLabelValue, label, val)
		}
	}
	return trimmed, nil
}

// MetricBuilder constructs PrincessPink low-cardinality OpenTelemetry metric
// instruments under a validated domain prefix (princesspink_<domain>_*) that
// enforce [ValidateAttributes] on every measurement (ADR-0004).
type MetricBuilder struct {
	meter  metric.Meter
	domain string
}

// NewMetricBuilder creates a [MetricBuilder] scoped to domain (for example,
// "useradmin", "eco", "sim", "sheet", "chat", "website", or "stats").
func NewMetricBuilder(meter metric.Meter, domain string) (*MetricBuilder, error) {
	if meter == nil {
		return nil, fmt.Errorf("%w: meter must not be nil", ErrInvalidConfig)
	}
	d := strings.TrimSpace(domain)
	if err := validateSnakeSegment("domain", d); err != nil {
		return nil, err
	}
	if d == MetricPrefix || strings.HasPrefix(d, MetricPrefix+"_") {
		return nil, fmt.Errorf("%w: domain %q must not include the %q prefix", ErrInvalidMetricName, d, MetricPrefix)
	}
	return &MetricBuilder{
		meter:  meter,
		domain: d,
	}, nil
}

// Domain returns the validated domain segment for b.
func (b *MetricBuilder) Domain() string {
	return b.domain
}

// SafeInt64Counter wraps an OpenTelemetry [metric.Int64Counter] and enforces
// [ValidateAttributes] before recording measurements.
type SafeInt64Counter struct {
	name    string
	counter metric.Int64Counter
}

// Name returns the canonical Prometheus-compatible metric name.
func (c *SafeInt64Counter) Name() string {
	return c.name
}

// Add increments the counter by delta after rejecting negative deltas or
// prohibited high-cardinality labels.
func (c *SafeInt64Counter) Add(ctx context.Context, delta int64, attrs ...attribute.KeyValue) error {
	if delta < 0 {
		return fmt.Errorf("%w: counter %q delta must be >= 0 (got %d)", ErrInvalidLabelValue, c.name, delta)
	}
	if err := ValidateAttributes(attrs...); err != nil {
		return err
	}
	c.counter.Add(ctx, delta, metric.WithAttributes(attrs...))
	return nil
}

// SafeFloat64Counter wraps an OpenTelemetry [metric.Float64Counter] and
// enforces [ValidateAttributes] before recording measurements.
type SafeFloat64Counter struct {
	name    string
	counter metric.Float64Counter
}

// Name returns the canonical Prometheus-compatible metric name.
func (c *SafeFloat64Counter) Name() string {
	return c.name
}

// Add increments the counter by delta after rejecting NaN, Inf, negative
// values, or prohibited high-cardinality labels.
func (c *SafeFloat64Counter) Add(ctx context.Context, delta float64, attrs ...attribute.KeyValue) error {
	if math.IsNaN(delta) || math.IsInf(delta, 0) || delta < 0 {
		return fmt.Errorf("%w: counter %q delta must be finite and >= 0 (got %v)", ErrInvalidLabelValue, c.name, delta)
	}
	if err := ValidateAttributes(attrs...); err != nil {
		return err
	}
	c.counter.Add(ctx, delta, metric.WithAttributes(attrs...))
	return nil
}

// SafeInt64UpDownCounter wraps an OpenTelemetry [metric.Int64UpDownCounter]
// (exported as a Prometheus gauge) and enforces [ValidateAttributes] on every
// update.
type SafeInt64UpDownCounter struct {
	name    string
	counter metric.Int64UpDownCounter
}

// Name returns the canonical Prometheus-compatible metric name.
func (c *SafeInt64UpDownCounter) Name() string {
	return c.name
}

// Add adjusts the up-down counter by delta after validating all labels.
func (c *SafeInt64UpDownCounter) Add(ctx context.Context, delta int64, attrs ...attribute.KeyValue) error {
	if err := ValidateAttributes(attrs...); err != nil {
		return err
	}
	c.counter.Add(ctx, delta, metric.WithAttributes(attrs...))
	return nil
}

// SafeInt64Gauge wraps an OpenTelemetry [metric.Int64Gauge] and enforces
// [ValidateAttributes] before recording point-in-time gauge values.
type SafeInt64Gauge struct {
	name  string
	gauge metric.Int64Gauge
}

// Name returns the canonical Prometheus-compatible metric name.
func (g *SafeInt64Gauge) Name() string {
	return g.name
}

// Record sets the gauge to value after validating all labels.
func (g *SafeInt64Gauge) Record(ctx context.Context, value int64, attrs ...attribute.KeyValue) error {
	if err := ValidateAttributes(attrs...); err != nil {
		return err
	}
	g.gauge.Record(ctx, value, metric.WithAttributes(attrs...))
	return nil
}

// SafeFloat64Histogram wraps an OpenTelemetry [metric.Float64Histogram] and
// enforces [ValidateAttributes] before recording observations.
type SafeFloat64Histogram struct {
	name      string
	histogram metric.Float64Histogram
}

// Name returns the canonical Prometheus-compatible metric name.
func (h *SafeFloat64Histogram) Name() string {
	return h.name
}

// Record observes value after rejecting NaN/Inf and validating all labels.
func (h *SafeFloat64Histogram) Record(ctx context.Context, value float64, attrs ...attribute.KeyValue) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("%w: histogram %q value must be finite (got %v)", ErrInvalidLabelValue, h.name, value)
	}
	if err := ValidateAttributes(attrs...); err != nil {
		return err
	}
	h.histogram.Record(ctx, value, metric.WithAttributes(attrs...))
	return nil
}

// Int64Counter builds a validated monotonic integer counter named
// princesspink_<domain>_<metricName>_<unit> (defaulting unit to "total" when
// empty).
func (b *MetricBuilder) Int64Counter(metricName, unit, description string) (*SafeInt64Counter, error) {
	if strings.TrimSpace(unit) == "" {
		unit = "total"
	}
	name, err := BuildMetricName(b.domain, metricName, unit)
	if err != nil {
		return nil, err
	}
	inst, err := b.meter.Int64Counter(name, metric.WithDescription(description))
	if err != nil {
		return nil, fmt.Errorf("create int64 counter %q: %w", name, err)
	}
	return &SafeInt64Counter{name: name, counter: inst}, nil
}

// Float64Counter builds a validated monotonic floating-point counter named
// princesspink_<domain>_<metricName>_<unit> (defaulting unit to "total" when
// empty). Pass an explicit OTel unit (for example, "s" for seconds) in otelUnit
// when appropriate.
func (b *MetricBuilder) Float64Counter(metricName, unit, otelUnit, description string) (*SafeFloat64Counter, error) {
	if strings.TrimSpace(unit) == "" {
		unit = "total"
	}
	name, err := BuildMetricName(b.domain, metricName, unit)
	if err != nil {
		return nil, err
	}
	opts := []metric.Float64CounterOption{metric.WithDescription(description)}
	if strings.TrimSpace(otelUnit) != "" {
		opts = append(opts, metric.WithUnit(otelUnit))
	}
	inst, err := b.meter.Float64Counter(name, opts...)
	if err != nil {
		return nil, fmt.Errorf("create float64 counter %q: %w", name, err)
	}
	return &SafeFloat64Counter{name: name, counter: inst}, nil
}

// Int64UpDownCounter builds a validated non-monotonic integer gauge/counter
// named princesspink_<domain>_<metricName>[_<unit>].
func (b *MetricBuilder) Int64UpDownCounter(metricName, unit, description string) (*SafeInt64UpDownCounter, error) {
	name, err := BuildMetricName(b.domain, metricName, unit)
	if err != nil {
		return nil, err
	}
	inst, err := b.meter.Int64UpDownCounter(name, metric.WithDescription(description))
	if err != nil {
		return nil, fmt.Errorf("create int64 up-down counter %q: %w", name, err)
	}
	return &SafeInt64UpDownCounter{name: name, counter: inst}, nil
}

// Int64Gauge builds a validated point-in-time integer gauge named
// princesspink_<domain>_<metricName>[_<unit>].
func (b *MetricBuilder) Int64Gauge(metricName, unit, description string) (*SafeInt64Gauge, error) {
	name, err := BuildMetricName(b.domain, metricName, unit)
	if err != nil {
		return nil, err
	}
	inst, err := b.meter.Int64Gauge(name, metric.WithDescription(description))
	if err != nil {
		return nil, fmt.Errorf("create int64 gauge %q: %w", name, err)
	}
	return &SafeInt64Gauge{name: name, gauge: inst}, nil
}

// Float64Histogram builds a validated histogram named
// princesspink_<domain>_<metricName>[_<unit>] with optional explicit bucket
// boundaries.
func (b *MetricBuilder) Float64Histogram(metricName, unit, otelUnit, description string, boundaries ...float64) (*SafeFloat64Histogram, error) {
	name, err := BuildMetricName(b.domain, metricName, unit)
	if err != nil {
		return nil, err
	}
	opts := []metric.Float64HistogramOption{metric.WithDescription(description)}
	if strings.TrimSpace(otelUnit) != "" {
		opts = append(opts, metric.WithUnit(otelUnit))
	}
	if len(boundaries) > 0 {
		opts = append(opts, metric.WithExplicitBucketBoundaries(boundaries...))
	}
	inst, err := b.meter.Float64Histogram(name, opts...)
	if err != nil {
		return nil, fmt.Errorf("create float64 histogram %q: %w", name, err)
	}
	return &SafeFloat64Histogram{name: name, histogram: inst}, nil
}

// Role identifies one of PrincessPink's four bounded RBAC roles used for
// low-cardinality active-role presence gauges (ADR-0004, ADR-0010, ADR-0015,
// ADR-0018).
type Role string

const (
	// RolePlayer represents a standard tabletop Player account.
	RolePlayer Role = "PLAYER"

	// RoleGameMaster represents a campaign Game Master account.
	RoleGameMaster Role = "GAME_MASTER"

	// RoleScientist represents a read-only biology researcher account.
	RoleScientist Role = "SCIENTIST"

	// RoleSystemAdmin represents an exclusive platform administrator account.
	RoleSystemAdmin Role = "SYSTEM_ADMIN"
)

// IsValid reports whether r is one of PrincessPink's four defined RBAC roles.
func (r Role) IsValid() bool {
	switch r {
	case RolePlayer, RoleGameMaster, RoleScientist, RoleSystemAdmin:
		return true
	default:
		return false
	}
}

// RolePresenceMetrics exports PrincessPink's low-cardinality active-role
// session presence gauge (princesspink_useradmin_active_sessions_by_role{role})
// driving Eco Modus role-aware activation (ADR-0004, ADR-0018).
type RolePresenceMetrics struct {
	activeSessions *SafeInt64Gauge
}

// NewRolePresenceMetrics registers princesspink_useradmin_active_sessions_by_role
// on meter.
func NewRolePresenceMetrics(meter metric.Meter) (*RolePresenceMetrics, error) {
	builder, err := NewMetricBuilder(meter, "useradmin")
	if err != nil {
		return nil, err
	}
	gauge, err := builder.Int64Gauge(
		"active_sessions_by_role",
		"",
		"Current number of active authenticated user sessions partitioned strictly by bounded RBAC role.",
	)
	if err != nil {
		return nil, err
	}
	return &RolePresenceMetrics{activeSessions: gauge}, nil
}

// SetActiveSessions records the current non-negative active session count for
// role, rejecting invalid roles or negative counts with [ErrInvalidLabelValue].
func (m *RolePresenceMetrics) SetActiveSessions(ctx context.Context, role Role, count int64) error {
	if !role.IsValid() {
		return fmt.Errorf("%w: role %q must be one of PLAYER, GAME_MASTER, SCIENTIST, SYSTEM_ADMIN", ErrInvalidLabelValue, string(role))
	}
	if count < 0 {
		return fmt.Errorf("%w: active session count must be >= 0 (got %d)", ErrInvalidLabelValue, count)
	}
	return m.activeSessions.Record(ctx, count, attribute.String(LabelRole, string(role)))
}

// EcoTier identifies a bounded Eco Modus activation tier (ADR-0018).
type EcoTier string

const (
	// EcoTierCore is Always-On Tier 0 infrastructure and core services.
	EcoTierCore EcoTier = "core"

	// EcoTierStatistics is Tier 1 Scientific Observatory & Biology Statistics.
	EcoTierStatistics EcoTier = "statistics"

	// EcoTierGameplaySheets is Tier 2 Interactive RPG Sheets & Character Registry.
	EcoTierGameplaySheets EcoTier = "gameplay-sheets"

	// EcoTierChat is Tier 3 Real-Time RPG Chat.
	EcoTierChat EcoTier = "chat"

	// EcoTierSimulationControl is Tier 4A Simulation Coordinator & Clock.
	EcoTierSimulationControl EcoTier = "simulation-control"

	// EcoTierSimulationWorkers is Tier 4B Simulation Biological Workers.
	EcoTierSimulationWorkers EcoTier = "simulation-workers"
)

// IsValid reports whether t is a defined [EcoTier].
func (t EcoTier) IsValid() bool {
	switch t {
	case EcoTierCore,
		EcoTierStatistics,
		EcoTierGameplaySheets,
		EcoTierChat,
		EcoTierSimulationControl,
		EcoTierSimulationWorkers:
		return true
	default:
		return false
	}
}

// EcoTierState represents the numeric lifecycle state of an Eco Modus tier
// exported via princesspink_eco_tier_state{tier} (ADR-0018).
type EcoTierState int64

const (
	// EcoTierStateSleeping indicates the tier is scaled to zero replicas.
	EcoTierStateSleeping EcoTierState = 0

	// EcoTierStateWakingInfra indicates AKS is provisioning a cold node pool VM.
	EcoTierStateWakingInfra EcoTierState = 1

	// EcoTierStateWakingPods indicates tier pods are starting toward /readyz.
	EcoTierStateWakingPods EcoTierState = 2

	// EcoTierStateCatchingUp indicates pods are ready and draining JetStream lag.
	EcoTierStateCatchingUp EcoTierState = 3

	// EcoTierStateReady indicates the tier is fully ready with zero backlog.
	EcoTierStateReady EcoTierState = 4

	// EcoTierStateDraining indicates the tier is gracefully draining to zero.
	EcoTierStateDraining EcoTierState = 5
)

// IsValid reports whether s is a defined [EcoTierState].
func (s EcoTierState) IsValid() bool {
	switch s {
	case EcoTierStateSleeping,
		EcoTierStateWakingInfra,
		EcoTierStateWakingPods,
		EcoTierStateCatchingUp,
		EcoTierStateReady,
		EcoTierStateDraining:
		return true
	default:
		return false
	}
}

// EcoScaleDirection identifies the direction of an Eco Modus scale transition.
type EcoScaleDirection string

const (
	// EcoScaleDirectionUp represents a 0 -> N wake transition.
	EcoScaleDirectionUp EcoScaleDirection = "up"

	// EcoScaleDirectionDown represents an N -> 0 sleep transition.
	EcoScaleDirectionDown EcoScaleDirection = "down"
)

// IsValid reports whether d is a defined [EcoScaleDirection].
func (d EcoScaleDirection) IsValid() bool {
	return d == EcoScaleDirectionUp || d == EcoScaleDirectionDown
}

// EcoWakePath distinguishes warm-node pod wakes from cold-VM node pool wakes.
type EcoWakePath string

const (
	// EcoWakePathWarmNode indicates a pod woke on an already warm AKS node.
	EcoWakePathWarmNode EcoWakePath = "warm_node"

	// EcoWakePathColdVM indicates AKS provisioned a cold node pool VM before pod startup.
	EcoWakePathColdVM EcoWakePath = "cold_vm"
)

// IsValid reports whether p is a defined [EcoWakePath].
func (p EcoWakePath) IsValid() bool {
	return p == EcoWakePathWarmNode || p == EcoWakePathColdVM
}

// EcoMetrics exports PrincessPink's standardized low-cardinality Eco Modus
// Prometheus metrics (ADR-0004, ADR-0018):
//
//   - princesspink_eco_tier_state{tier}
//   - princesspink_eco_wake_duration_seconds{tier,wake_path}
//   - princesspink_eco_scale_transitions_total{tier,direction,trigger}
//   - princesspink_eco_tier_sleep_seconds_total{tier}
//   - princesspink_sim_active_running_groups
type EcoMetrics struct {
	tierState           *SafeInt64Gauge
	wakeDuration        *SafeFloat64Histogram
	scaleTransitions    *SafeInt64Counter
	tierSleepSeconds    *SafeFloat64Counter
	activeRunningGroups *SafeInt64Gauge
}

// NewEcoMetrics registers PrincessPink's Eco Modus observability metrics on
// meter.
func NewEcoMetrics(meter metric.Meter) (*EcoMetrics, error) {
	ecoBuilder, err := NewMetricBuilder(meter, "eco")
	if err != nil {
		return nil, err
	}
	simBuilder, err := NewMetricBuilder(meter, "sim")
	if err != nil {
		return nil, err
	}

	tierState, err := ecoBuilder.Int64Gauge(
		"tier_state",
		"",
		"Current Eco Modus lifecycle state (0=SLEEPING..5=DRAINING) per tier.",
	)
	if err != nil {
		return nil, err
	}

	wakeDuration, err := ecoBuilder.Float64Histogram(
		"wake_duration",
		"seconds",
		"s",
		"Elapsed seconds from Eco Modus wake trigger to READY state.",
		0.5, 1, 2, 5, 10, 20, 45, 60, 90, 120,
	)
	if err != nil {
		return nil, err
	}

	scaleTransitions, err := ecoBuilder.Int64Counter(
		"scale_transitions",
		"total",
		"Total Eco Modus scale-up and scale-down transitions per tier, direction, and trigger.",
	)
	if err != nil {
		return nil, err
	}

	tierSleepSeconds, err := ecoBuilder.Float64Counter(
		"tier_sleep",
		"seconds_total",
		"s",
		"Cumulative seconds each Eco Modus tier spent sleeping at zero replicas.",
	)
	if err != nil {
		return nil, err
	}

	activeRunningGroups, err := simBuilder.Int64Gauge(
		"active_running_groups",
		"",
		"Current number of RPG campaign Groups with a RUNNING simulation clock.",
	)
	if err != nil {
		return nil, err
	}

	return &EcoMetrics{
		tierState:           tierState,
		wakeDuration:        wakeDuration,
		scaleTransitions:    scaleTransitions,
		tierSleepSeconds:    tierSleepSeconds,
		activeRunningGroups: activeRunningGroups,
	}, nil
}

// SetTierState updates princesspink_eco_tier_state{tier}.
func (m *EcoMetrics) SetTierState(ctx context.Context, tier EcoTier, state EcoTierState) error {
	if !tier.IsValid() {
		return fmt.Errorf("%w: eco tier %q is invalid", ErrInvalidLabelValue, string(tier))
	}
	if !state.IsValid() {
		return fmt.Errorf("%w: eco tier state %d is invalid", ErrInvalidLabelValue, state)
	}
	return m.tierState.Record(ctx, int64(state), attribute.String(LabelTier, string(tier)))
}

// ObserveWakeDuration records an Eco Modus wake duration in
// princesspink_eco_wake_duration_seconds{tier,wake_path}.
func (m *EcoMetrics) ObserveWakeDuration(ctx context.Context, tier EcoTier, wakePath EcoWakePath, duration time.Duration) error {
	if !tier.IsValid() {
		return fmt.Errorf("%w: eco tier %q is invalid", ErrInvalidLabelValue, string(tier))
	}
	if !wakePath.IsValid() {
		return fmt.Errorf("%w: eco wake_path %q is invalid", ErrInvalidLabelValue, string(wakePath))
	}
	if duration < 0 {
		return fmt.Errorf("%w: eco wake duration must be >= 0 (got %s)", ErrInvalidLabelValue, duration)
	}
	return m.wakeDuration.Record(
		ctx,
		duration.Seconds(),
		attribute.String(LabelTier, string(tier)),
		attribute.String(LabelWakePath, string(wakePath)),
	)
}

// RecordScaleTransition increments princesspink_eco_scale_transitions_total.
func (m *EcoMetrics) RecordScaleTransition(ctx context.Context, tier EcoTier, direction EcoScaleDirection, trigger string) error {
	if !tier.IsValid() {
		return fmt.Errorf("%w: eco tier %q is invalid", ErrInvalidLabelValue, string(tier))
	}
	if !direction.IsValid() {
		return fmt.Errorf("%w: eco direction %q is invalid", ErrInvalidLabelValue, string(direction))
	}
	cleanTrigger, err := validateBoundedToken(LabelTrigger, trigger)
	if err != nil {
		return err
	}
	return m.scaleTransitions.Add(
		ctx,
		1,
		attribute.String(LabelTier, string(tier)),
		attribute.String(LabelDirection, string(direction)),
		attribute.String(LabelTrigger, cleanTrigger),
	)
}

// AddSleepDuration adds elapsed sleep time to
// princesspink_eco_tier_sleep_seconds_total{tier}.
func (m *EcoMetrics) AddSleepDuration(ctx context.Context, tier EcoTier, duration time.Duration) error {
	if !tier.IsValid() {
		return fmt.Errorf("%w: eco tier %q is invalid", ErrInvalidLabelValue, string(tier))
	}
	if duration < 0 {
		return fmt.Errorf("%w: eco sleep duration must be >= 0 (got %s)", ErrInvalidLabelValue, duration)
	}
	return m.tierSleepSeconds.Add(ctx, duration.Seconds(), attribute.String(LabelTier, string(tier)))
}

// SetActiveRunningGroups updates princesspink_sim_active_running_groups.
func (m *EcoMetrics) SetActiveRunningGroups(ctx context.Context, count int64) error {
	if count < 0 {
		return fmt.Errorf("%w: active running groups count must be >= 0 (got %d)", ErrInvalidLabelValue, count)
	}
	return m.activeRunningGroups.Record(ctx, count)
}

// WebSocketDirection identifies message direction for ADR-0022 WebSocket
// counters.
type WebSocketDirection string

const (
	// WebSocketDirectionInbound represents frames received by the service.
	WebSocketDirectionInbound WebSocketDirection = "inbound"

	// WebSocketDirectionOutbound represents frames sent by the service.
	WebSocketDirectionOutbound WebSocketDirection = "outbound"
)

// IsValid reports whether d is a defined [WebSocketDirection].
func (d WebSocketDirection) IsValid() bool {
	return d == WebSocketDirectionInbound || d == WebSocketDirectionOutbound
}

// WebSocketMetrics exports ADR-0004 and ADR-0022 standardized low-cardinality
// WebSocket metrics for a domain (for example, "chat", "sheets", "gm",
// "science", or "sysadmin"):
//
//   - princesspink_<domain>_ws_active_connections{ws_class}
//   - princesspink_<domain>_ws_messages_total{ws_class,direction}
//   - princesspink_<domain>_ws_errors_total{ws_class,reason}
//   - princesspink_<domain>_ws_close_codes_total{ws_class,code}
//
// All labels are strictly bounded (ws_class in {"user_facing",
// "internal_data_transfer"}); user_uuid, character_uuid, group_id, and
// connection_id are structurally impossible to attach.
type WebSocketMetrics struct {
	activeConnections *SafeInt64UpDownCounter
	messagesTotal     *SafeInt64Counter
	errorsTotal       *SafeInt64Counter
	closeCodesTotal   *SafeInt64Counter
}

// NewWebSocketMetrics registers ADR-0022 WebSocket metrics under domain on
// meter.
func NewWebSocketMetrics(meter metric.Meter, domain string) (*WebSocketMetrics, error) {
	builder, err := NewMetricBuilder(meter, domain)
	if err != nil {
		return nil, err
	}

	activeConnections, err := builder.Int64UpDownCounter(
		"ws_active_connections",
		"",
		"Current number of active WebSocket connections classified by ADR-0022 ws_class.",
	)
	if err != nil {
		return nil, err
	}

	messagesTotal, err := builder.Int64Counter(
		"ws_messages",
		"total",
		"Total WebSocket messages processed classified by ws_class and direction.",
	)
	if err != nil {
		return nil, err
	}

	errorsTotal, err := builder.Int64Counter(
		"ws_errors",
		"total",
		"Total WebSocket errors classified by ws_class and bounded reason.",
	)
	if err != nil {
		return nil, err
	}

	closeCodesTotal, err := builder.Int64Counter(
		"ws_close_codes",
		"total",
		"Total WebSocket closures classified by ws_class and RFC 6455 or application close code.",
	)
	if err != nil {
		return nil, err
	}

	return &WebSocketMetrics{
		activeConnections: activeConnections,
		messagesTotal:     messagesTotal,
		errorsTotal:       errorsTotal,
		closeCodesTotal:   closeCodesTotal,
	}, nil
}

// ConnectionOpened increments princesspink_<domain>_ws_active_connections for
// wsClass.
func (m *WebSocketMetrics) ConnectionOpened(ctx context.Context, wsClass config.WebSocketClass) error {
	if !wsClass.IsValid() {
		return fmt.Errorf("%w: ws_class %q must be user_facing or internal_data_transfer", ErrInvalidLabelValue, string(wsClass))
	}
	return m.activeConnections.Add(ctx, 1, attribute.String(LabelWSClass, string(wsClass)))
}

// ConnectionClosed decrements princesspink_<domain>_ws_active_connections for
// wsClass.
func (m *WebSocketMetrics) ConnectionClosed(ctx context.Context, wsClass config.WebSocketClass) error {
	if !wsClass.IsValid() {
		return fmt.Errorf("%w: ws_class %q must be user_facing or internal_data_transfer", ErrInvalidLabelValue, string(wsClass))
	}
	return m.activeConnections.Add(ctx, -1, attribute.String(LabelWSClass, string(wsClass)))
}

// MessageRecorded increments princesspink_<domain>_ws_messages_total for
// wsClass and direction.
func (m *WebSocketMetrics) MessageRecorded(ctx context.Context, wsClass config.WebSocketClass, direction WebSocketDirection) error {
	if !wsClass.IsValid() {
		return fmt.Errorf("%w: ws_class %q must be user_facing or internal_data_transfer", ErrInvalidLabelValue, string(wsClass))
	}
	if !direction.IsValid() {
		return fmt.Errorf("%w: direction %q must be inbound or outbound", ErrInvalidLabelValue, string(direction))
	}
	return m.messagesTotal.Add(
		ctx,
		1,
		attribute.String(LabelWSClass, string(wsClass)),
		attribute.String(LabelDirection, string(direction)),
	)
}

// ErrorRecorded increments princesspink_<domain>_ws_errors_total for wsClass
// and a bounded reason token (for example, "origin_rejected", "rate_limited",
// or "frame_too_large").
func (m *WebSocketMetrics) ErrorRecorded(ctx context.Context, wsClass config.WebSocketClass, reason string) error {
	if !wsClass.IsValid() {
		return fmt.Errorf("%w: ws_class %q must be user_facing or internal_data_transfer", ErrInvalidLabelValue, string(wsClass))
	}
	cleanReason, err := validateBoundedToken(LabelReason, reason)
	if err != nil {
		return err
	}
	return m.errorsTotal.Add(
		ctx,
		1,
		attribute.String(LabelWSClass, string(wsClass)),
		attribute.String(LabelReason, cleanReason),
	)
}

// CloseCodeRecorded increments princesspink_<domain>_ws_close_codes_total for
// wsClass and an RFC 6455 or application close status code in [1000, 4999].
func (m *WebSocketMetrics) CloseCodeRecorded(ctx context.Context, wsClass config.WebSocketClass, closeCode int) error {
	if !wsClass.IsValid() {
		return fmt.Errorf("%w: ws_class %q must be user_facing or internal_data_transfer", ErrInvalidLabelValue, string(wsClass))
	}
	if closeCode < 1000 || closeCode > 4999 {
		return fmt.Errorf("%w: websocket close code %d must be in [1000, 4999]", ErrInvalidLabelValue, closeCode)
	}
	return m.closeCodesTotal.Add(
		ctx,
		1,
		attribute.String(LabelWSClass, string(wsClass)),
		attribute.String(LabelCode, strconv.Itoa(closeCode)),
	)
}

// FanOutMetrics exports gRPC client fan-out error and graceful-degradation
// counters (princesspink_<domain>_fanout_errors_total) critical for
// sheet-aggregator, stats-aggregator, and website-service visibility
// (ADR-0004).
type FanOutMetrics struct {
	errorsTotal *SafeInt64Counter
}

// NewFanOutMetrics registers princesspink_<domain>_fanout_errors_total on meter.
func NewFanOutMetrics(meter metric.Meter, domain string) (*FanOutMetrics, error) {
	builder, err := NewMetricBuilder(meter, domain)
	if err != nil {
		return nil, err
	}
	counter, err := builder.Int64Counter(
		"fanout_errors",
		"total",
		"Total downstream gRPC fan-out call failures classified by target_service, grpc_code, and degraded flag.",
	)
	if err != nil {
		return nil, err
	}
	return &FanOutMetrics{errorsTotal: counter}, nil
}

// RecordError increments princesspink_<domain>_fanout_errors_total with
// bounded target_service, grpc_code, and degraded labels.
func (m *FanOutMetrics) RecordError(ctx context.Context, targetService, grpcCode string, degraded bool) error {
	cleanTarget, err := validateBoundedToken(LabelTargetService, targetService)
	if err != nil {
		return err
	}
	cleanCode, err := validateBoundedToken(LabelGRPCCode, grpcCode)
	if err != nil {
		return err
	}
	return m.errorsTotal.Add(
		ctx,
		1,
		attribute.String(LabelTargetService, cleanTarget),
		attribute.String(LabelGRPCCode, cleanCode),
		attribute.Bool(LabelDegraded, degraded),
	)
}
