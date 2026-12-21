// SPDX-License-Identifier: BSD-3-Clause

package outbox

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging/natslog"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/natstel"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	defaultStreamName     = "SIMULATION_LIFECYCLE"
	defaultStreamMaxBytes = 512 << 20
	defaultStreamMaxAge   = 30 * 24 * time.Hour
	defaultMaxMsgSize     = 1 << 20
)

func simulationLifecycleSubjects() []string {
	return []string{"sim.>", "character.>", "roleplay.>", "gamification.>"}
}

// ConnectNATS establishes a validated NATS connection and JetStream context,
// enforcing Post-Quantum Hybrid TLS 1.3 / mTLS whenever NATS_TLS_ENABLED=true
// or running in a cloud environment (dev, staging, prod; ADR-0012, ADR-0024).
func ConnectNATS(
	env sharedcfg.Environment,
	natsCfg sharedcfg.NATSConfig,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) (*nats.Conn, jetstream.JetStream, error) {
	opts, err := prepareNATSConnect(env, natsCfg, encCfg, logger)
	if err != nil {
		return nil, nil, err
	}
	conn, err := nats.Connect(natsCfg.URL, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("connect nats: %w", err)
	}
	jsCtx, err := jetstream.New(conn)
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("initialize nats jetstream context: %w", err)
	}
	return conn, jsCtx, nil
}

func prepareNATSConnect(
	env sharedcfg.Environment,
	natsCfg sharedcfg.NATSConfig,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) ([]nats.Option, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if err := natsCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate nats config: %w", err)
	}
	if err := natsCfg.ValidateForEnvironment(env); err != nil {
		return nil, fmt.Errorf("validate cloud nats config: %w", err)
	}
	return buildNATSOptions(env, natsCfg, encCfg, logger)
}

func buildNATSOptions(
	env sharedcfg.Environment,
	natsCfg sharedcfg.NATSConfig,
	encCfg sharedcfg.EncryptionConfig,
	logger *slog.Logger,
) ([]nats.Option, error) {
	tlsCfg, err := buildNATSTLSConfig(env, natsCfg, encCfg)
	if err != nil {
		return nil, err
	}

	opts := []nats.Option{
		nats.Name("character-registry"),
		nats.Timeout(natsCfg.ConnectTimeout),
		nats.ReconnectWait(natsCfg.ReconnectWait),
		nats.MaxReconnects(natsCfg.MaxReconnects),
		nats.DisconnectErrHandler(func(_ *nats.Conn, discErr error) {
			if discErr != nil {
				logger.WarnContext(context.Background(), "nats connection disconnected", slog.String("error", discErr.Error()))
			}
		}),
		nats.ReconnectHandler(func(_ *nats.Conn) {
			logger.InfoContext(context.Background(), "nats connection reconnected")
		}),
	}
	return appendNATSAuthAndTLS(opts, natsCfg, tlsCfg), nil
}

func appendNATSAuthAndTLS(opts []nats.Option, natsCfg sharedcfg.NATSConfig, tlsCfg *tls.Config) []nats.Option {
	if tok := natsCfg.Token.Expose(); !natsCfg.Token.IsEmpty() {
		opts = append(opts, nats.Token(tok))
	}
	if credsFile := strings.TrimSpace(natsCfg.CredsFile); credsFile != "" {
		opts = append(opts, nats.UserCredentials(credsFile))
	}
	if tlsCfg != nil {
		opts = append(opts, nats.Secure(tlsCfg))
	}
	return opts
}

func buildNATSTLSConfig(
	env sharedcfg.Environment,
	natsCfg sharedcfg.NATSConfig,
	encCfg sharedcfg.EncryptionConfig,
) (*tls.Config, error) {
	if !natsCfg.TLSEnabled && !env.IsCloud() {
		return nil, nil
	}
	fileOpts := resolveNATSTLSFileOptions(natsCfg, encCfg)
	tlsCfg, err := sharedcfg.BuildClientTLSConfig(env, fileOpts)
	if err != nil {
		return nil, fmt.Errorf("build nats PQ TLS 1.3 config: %w", err)
	}
	return tlsCfg, nil
}

func resolveNATSTLSFileOptions(natsCfg sharedcfg.NATSConfig, encCfg sharedcfg.EncryptionConfig) sharedcfg.TLSFileOptions {
	reqPQ := encCfg.TLSRequirePQ
	if natsCfg.TLSRequirePQ != nil {
		reqPQ = *natsCfg.TLSRequirePQ
	}
	applied := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		MTLSEnabled:        natsCfg.MTLSEnabled,
		MinVersion:         natsCfg.TLSMinVersion,
		CertFile:           natsCfg.TLSCertFile,
		KeyFile:            natsCfg.TLSKeyFile,
		CAFile:             natsCfg.TLSCAFile,
		InsecureSkipVerify: natsCfg.TLSInsecureSkipVerify,
		RequirePQ:          &reqPQ,
		AllowPureMLKEM1024: natsCfg.TLSAllowPureMLKEM1024 || encCfg.TLSAllowPureMLKEM1024,
	})
	return applied
}

// EnsureSimulationLifecycleStream idempotently creates or updates the
// SIMULATION_LIFECYCLE JetStream stream matching deploy/local/nats/streams/simulation-lifecycle.json.
func EnsureSimulationLifecycleStream(ctx context.Context, js jetstream.JetStream, streamName string, replicas int) (jetstream.Stream, error) {
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	name := strings.TrimSpace(streamName)
	if name == "" {
		name = defaultStreamName
	}
	if replicas < 1 {
		replicas = 1
	}

	cfg := jetstream.StreamConfig{
		Name:        name,
		Subjects:    simulationLifecycleSubjects(),
		Storage:     jetstream.FileStorage,
		Retention:   jetstream.LimitsPolicy,
		Replicas:    replicas,
		MaxBytes:    defaultStreamMaxBytes,
		MaxAge:      defaultStreamMaxAge,
		MaxMsgSize:  defaultMaxMsgSize,
		Duplicates:  2 * time.Minute,
		AllowDirect: true,
	}
	stream, err := js.CreateOrUpdateStream(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("ensure jetstream stream %q: %w", name, err)
	}
	return stream, nil
}

type jetStreamPublisher struct {
	js        jetstream.JetStream
	telemetry *telemetry.Runtime
}

// NewJetStreamPublisher constructs a [Publisher] backed by js and optional
// OpenTelemetry runtime rt.
func NewJetStreamPublisher(js jetstream.JetStream, rt *telemetry.Runtime) (Publisher, error) {
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	return &jetStreamPublisher{
		js:        js,
		telemetry: rt,
	}, nil
}

// Publish emits event to NATS JetStream with W3C Trace Context headers and
// Nats-Msg-Id set to event.ID.String() for idempotent deduplication.
func (p *jetStreamPublisher) Publish(ctx context.Context, event domain.OutboxEvent) error {
	if p == nil || p.js == nil {
		return fmt.Errorf("%w: jetstream publisher is not initialized", domain.ErrFailedPrecondition)
	}
	if event.ID.IsNil() || strings.TrimSpace(event.Subject) == "" || len(event.Payload) == 0 {
		return fmt.Errorf("%w: outbox event requires non-nil ID, subject, and payload", domain.ErrInvalidArgument)
	}

	msg := nats.NewMsg(event.Subject)
	msg.Data = event.Payload
	msg.Header = buildEventNATSHeaders(event.Headers)

	spanCtx := natstel.Extract(natslog.ExtractContext(ctx, msg.Header), msg.Header, natstel.WithRuntime(p.telemetry))
	return natstel.Publish(
		spanCtx,
		msg.Subject,
		msg.Header,
		func(pubCtx context.Context, populated nats.Header) error {
			msg.Header = natslog.InjectHeaders(pubCtx, populated)
			if _, err := p.js.PublishMsg(pubCtx, msg, jetstream.WithMsgID(event.ID.String())); err != nil {
				return fmt.Errorf("jetstream publish %s (%s): %w", event.ID, event.Subject, err)
			}
			return nil
		},
		natstel.WithRuntime(p.telemetry),
	)
}

func buildEventNATSHeaders(raw map[string]string) nats.Header {
	headers := make(nats.Header, len(raw))
	for k, v := range raw {
		if trimmed := strings.TrimSpace(k); trimmed != "" && v != "" {
			headers.Set(trimmed, v)
		}
	}
	return headers
}
