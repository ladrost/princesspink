// SPDX-License-Identifier: BSD-3-Clause

package outbox

import (
	"context"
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
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// DefaultGovernanceStreamName is the authoritative NATS JetStream stream
	// carrying non-PII user-admin governance events (ADR-0005, ADR-0017).
	DefaultGovernanceStreamName = "USERS_GOVERNANCE"
)

// GovernanceStreamSubjects returns the canonical subject hierarchy owned by
// the USERS_GOVERNANCE JetStream stream (docs/SETUP.md Stage 3).
func GovernanceStreamSubjects() []string {
	return []string{
		"user.>",
		"group.>",
		"eco.>",
		"system.bootstrap.>",
	}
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
	if err := natsCfg.Validate(); err != nil {
		return nil, nil, fmt.Errorf("validate nats config: %w", err)
	}
	if err := natsCfg.ValidateForEnvironment(env); err != nil {
		return nil, nil, fmt.Errorf("validate cloud nats config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	opts := []nats.Option{
		nats.Name("user-admin"),
		nats.Timeout(natsCfg.ConnectTimeout),
		nats.ReconnectWait(natsCfg.ReconnectWait),
		nats.MaxReconnects(natsCfg.MaxReconnects),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			if err != nil {
				logger.WarnContext(context.Background(), "nats connection disconnected", slog.String("error", err.Error()))
			}
		}),
		nats.ReconnectHandler(func(_ *nats.Conn) {
			logger.InfoContext(context.Background(), "nats connection reconnected")
		}),
	}

	if !natsCfg.Token.IsEmpty() {
		opts = append(opts, nats.Token(natsCfg.Token.Expose()))
	}
	if creds := strings.TrimSpace(natsCfg.CredsFile); creds != "" {
		opts = append(opts, nats.UserCredentials(creds))
	}

	if natsCfg.TLSEnabled || env.IsCloud() {
		tlsOpts := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
			MTLSEnabled:        natsCfg.MTLSEnabled,
			MinVersion:         natsCfg.TLSMinVersion,
			CertFile:           natsCfg.TLSCertFile,
			KeyFile:            natsCfg.TLSKeyFile,
			CAFile:             natsCfg.TLSCAFile,
			InsecureSkipVerify: natsCfg.TLSInsecureSkipVerify,
		})
		if natsCfg.TLSRequirePQ != nil {
			tlsOpts.RequirePQ = natsCfg.TLSRequirePQ
		}
		if natsCfg.TLSAllowPureMLKEM1024 {
			tlsOpts.AllowPureMLKEM1024 = true
		}

		tlsCfg, err := sharedcfg.BuildClientTLSConfig(env, tlsOpts)
		if err != nil {
			return nil, nil, fmt.Errorf("build nats PQ TLS 1.3 config: %w", err)
		}
		opts = append(opts, nats.Secure(tlsCfg))
	}

	nc, err := nats.Connect(natsCfg.URL, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("connect nats: %w", err)
	}

	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("initialize nats jetstream context: %w", err)
	}
	return nc, js, nil
}

// EnsureGovernanceStream idempotently creates or updates the USERS_GOVERNANCE
// JetStream stream with the requested replica count (R=1 in local/integration,
// R=3 in staging/prod; docs/SETUP.md Stage 3).
func EnsureGovernanceStream(ctx context.Context, js jetstream.JetStream, streamName string, replicas int) (jetstream.Stream, error) {
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	name := strings.TrimSpace(streamName)
	if name == "" {
		name = DefaultGovernanceStreamName
	}
	if replicas < 1 {
		replicas = 1
	}

	cfg := jetstream.StreamConfig{
		Name:       name,
		Subjects:   GovernanceStreamSubjects(),
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.LimitsPolicy,
		Replicas:   replicas,
		Duplicates: 2 * time.Minute,
	}
	stream, err := js.CreateOrUpdateStream(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("ensure jetstream stream %q: %w", name, err)
	}
	return stream, nil
}

// JetStreamPublisher publishes decrypted [domain.OutboxEvent] payloads onto
// NATS JetStream with W3C Trace Context / correlation propagation and native
// Nats-Msg-Id deduplication keyed by event.ID.
type JetStreamPublisher struct {
	js        jetstream.JetStream
	telemetry *telemetry.Runtime
}

// NewJetStreamPublisher constructs a [JetStreamPublisher] backed by js and an
// optional OpenTelemetry runtime rt.
func NewJetStreamPublisher(js jetstream.JetStream, rt *telemetry.Runtime) (*JetStreamPublisher, error) {
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	return &JetStreamPublisher{
		js:        js,
		telemetry: rt,
	}, nil
}

// Publish emits event to NATS JetStream with W3C headers and Nats-Msg-Id set
// to event.ID.String() so transient retries after crash never duplicate events.
func (p *JetStreamPublisher) Publish(ctx context.Context, event domain.OutboxEvent) error {
	if p == nil || p.js == nil {
		return fmt.Errorf("%w: jetstream publisher is not initialized", domain.ErrFailedPrecondition)
	}
	if err := event.Validate(); err != nil {
		return err
	}

	header := nats.Header{}
	for k, v := range event.Headers {
		if strings.TrimSpace(k) != "" && v != "" {
			header.Set(k, v)
		}
	}

	// Reconstruct caller correlation and W3C trace links from stored outbox
	// headers so JetStream producer spans link seamlessly to the originating
	// gRPC request.
	enrichedCtx := natslog.ExtractContext(ctx, header)
	enrichedCtx = natstel.Extract(enrichedCtx, header, natstel.WithRuntime(p.telemetry))

	return natstel.Publish(
		enrichedCtx,
		event.Subject,
		header,
		func(pubCtx context.Context, populated nats.Header) error {
			populated = natslog.InjectHeaders(pubCtx, populated)
			msg := &nats.Msg{
				Subject: event.Subject,
				Header:  populated,
				Data:    event.Payload,
			}
			_, err := p.js.PublishMsg(pubCtx, msg, jetstream.WithMsgID(event.ID.String()))
			if err != nil {
				return fmt.Errorf("jetstream publish %s: %w", event.Subject, err)
			}
			return nil
		},
		natstel.WithRuntime(p.telemetry),
	)
}
