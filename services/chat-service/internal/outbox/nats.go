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
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const (
	defaultStreamMaxBytes = 128 << 20
	defaultStreamMaxAge   = 14 * 24 * time.Hour
)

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

	tlsCfg, err := resolveNATSTLS(env, natsCfg, encCfg)
	if err != nil {
		return nil, nil, err
	}
	opts := assembleNATSOptions(natsCfg, tlsCfg, logger)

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

func assembleNATSOptions(
	natsCfg sharedcfg.NATSConfig,
	tlsCfg *tls.Config,
	logger *slog.Logger,
) []nats.Option {
	opts := make([]nats.Option, 0, 9)
	opts = append(opts,
		nats.Name("chat-service"),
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
	)
	if tlsCfg != nil {
		opts = append(opts, nats.Secure(tlsCfg))
	}
	if !natsCfg.Token.IsEmpty() {
		opts = append(opts, nats.Token(natsCfg.Token.Expose()))
	}
	if credsPath := strings.TrimSpace(natsCfg.CredsFile); credsPath != "" {
		opts = append(opts, nats.UserCredentials(credsPath))
	}
	return opts
}

func resolveNATSTLS(
	env sharedcfg.Environment,
	natsCfg sharedcfg.NATSConfig,
	encCfg sharedcfg.EncryptionConfig,
) (*tls.Config, error) {
	if !natsCfg.TLSEnabled && !env.IsCloud() {
		return nil, nil
	}
	requirePQ := encCfg.TLSRequirePQ
	if natsCfg.TLSRequirePQ != nil {
		requirePQ = *natsCfg.TLSRequirePQ
	}
	allowPure := natsCfg.TLSAllowPureMLKEM1024 || encCfg.TLSAllowPureMLKEM1024

	policy := encCfg.ApplyTLSPolicy(sharedcfg.TLSFileOptions{
		CAFile:             natsCfg.TLSCAFile,
		CertFile:           natsCfg.TLSCertFile,
		InsecureSkipVerify: natsCfg.TLSInsecureSkipVerify,
		KeyFile:            natsCfg.TLSKeyFile,
		MTLSEnabled:        natsCfg.MTLSEnabled,
		MinVersion:         natsCfg.TLSMinVersion,
		RequirePQ:          &requirePQ,
		AllowPureMLKEM1024: allowPure,
	})
	tlsCfg, err := sharedcfg.BuildClientTLSConfig(env, policy)
	if err != nil {
		return nil, fmt.Errorf("build nats PQ TLS 1.3 config: %w", err)
	}
	return tlsCfg, nil
}

// EnsureChatStreams idempotently creates or updates CHAT_WORLD, CHAT_GROUP, and
// CHAT_DM JetStream streams matching deploy/local/nats/streams/*.json.
func EnsureChatStreams(ctx context.Context, js jetstream.JetStream, cfg svccfg.OutboxConfig, replicas int) error {
	if js == nil {
		return fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	if replicas < 1 {
		replicas = 1
	}

	worldName := strings.TrimSpace(cfg.WorldStreamName)
	if worldName == "" {
		worldName = svccfg.DefaultWorldOutboxStreamName
	}
	groupName := strings.TrimSpace(cfg.GroupStreamName)
	if groupName == "" {
		groupName = svccfg.DefaultGroupOutboxStreamName
	}
	dmName := strings.TrimSpace(cfg.DMStreamName)
	if dmName == "" {
		dmName = svccfg.DefaultDMOutboxStreamName
	}

	specs := []jetstream.StreamConfig{
		{
			Name:       worldName,
			Subjects:   []string{"chat.world.*", "chat.world_server.*", "chat.user.*", "chat.message.*"},
			Storage:    jetstream.FileStorage,
			Retention:  jetstream.LimitsPolicy,
			Replicas:   replicas,
			MaxBytes:   defaultStreamMaxBytes,
			MaxAge:     defaultStreamMaxAge,
			Duplicates: 2 * time.Minute,
		},
		{
			Name:       groupName,
			Subjects:   []string{"chat.group.*"},
			Storage:    jetstream.FileStorage,
			Retention:  jetstream.LimitsPolicy,
			Replicas:   replicas,
			MaxBytes:   defaultStreamMaxBytes,
			MaxAge:     defaultStreamMaxAge,
			Duplicates: 2 * time.Minute,
		},
		{
			Name:       dmName,
			Subjects:   []string{"chat.dm.*", "chat.dm.*.*"},
			Storage:    jetstream.FileStorage,
			Retention:  jetstream.LimitsPolicy,
			Replicas:   replicas,
			MaxBytes:   defaultStreamMaxBytes,
			MaxAge:     defaultStreamMaxAge,
			Duplicates: 2 * time.Minute,
		},
	}

	for _, sc := range specs {
		if _, err := js.CreateOrUpdateStream(ctx, sc); err != nil {
			return fmt.Errorf("ensure jetstream stream %q: %w", sc.Name, err)
		}
	}
	return nil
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

// Publish emits event to NATS JetStream with W3C headers and Nats-Msg-Id set
// to event.ID.String() for idempotent deduplication.
func (p *jetStreamPublisher) Publish(ctx context.Context, event domain.OutboxEvent) error {
	if p == nil || p.js == nil {
		return fmt.Errorf("%w: jetstream publisher is not initialized", domain.ErrFailedPrecondition)
	}
	if strings.TrimSpace(event.Subject) == "" || len(event.Payload) == 0 || event.ID.IsNil() {
		return fmt.Errorf("%w: outbox event requires non-nil id, subject, and payload", domain.ErrInvalidArgument)
	}

	header := buildNATSHeaders(event.Headers)
	enrichedCtx := natstel.Extract(natslog.ExtractContext(ctx, header), header, natstel.WithRuntime(p.telemetry))
	return p.publishWithOTel(enrichedCtx, event, header)
}

func buildNATSHeaders(raw map[string]string) nats.Header {
	header := make(nats.Header, len(raw))
	for k, v := range raw {
		if trimmed := strings.TrimSpace(k); trimmed != "" && v != "" {
			header.Set(trimmed, v)
		}
	}
	return header
}

func (p *jetStreamPublisher) publishWithOTel(ctx context.Context, event domain.OutboxEvent, header nats.Header) error {
	return natstel.Publish(
		ctx,
		event.Subject,
		header,
		func(pubCtx context.Context, populated nats.Header) error {
			return p.sendMessage(pubCtx, event, populated)
		},
		natstel.WithRuntime(p.telemetry),
	)
}

func (p *jetStreamPublisher) sendMessage(ctx context.Context, event domain.OutboxEvent, header nats.Header) error {
	msg := &nats.Msg{
		Subject: event.Subject,
		Header:  natslog.InjectHeaders(ctx, header),
		Data:    event.Payload,
	}
	if _, err := p.js.PublishMsg(ctx, msg, jetstream.WithMsgID(event.ID.String())); err != nil {
		return fmt.Errorf("jetstream publish %s: %w", event.Subject, err)
	}
	return nil
}
