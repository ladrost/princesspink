// SPDX-License-Identifier: BSD-3-Clause

package logging_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
)

func stripTimestamp(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}

func ExampleNew() {
	var buf bytes.Buffer

	logger, levelVar, err := logging.New(
		logging.Config{
			Log: config.LogConfig{
				Level:  "INFO",
				Format: "json",
			},
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Environment: config.EnvironmentProd,
			},
			Build: config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
		logging.WithExtraReplaceAttr(stripTimestamp),
	)
	if err != nil {
		panic(err)
	}

	ctx := context.Background()
	logger.DebugContext(ctx, "filtered before level change")
	logger.InfoContext(ctx, "service started",
		slog.String("email", "alice@example.org"),
		slog.String("role", "PLAYER"),
	)

	levelVar.Set(slog.LevelDebug)
	logger.DebugContext(ctx, "debug enabled dynamically")

	fmt.Print(buf.String())
	// Output:
	// {"level":"INFO","msg":"service started","service_name":"user-admin","service_version":"0.1.0","git_commit":"a1b2c3d","environment":"prod","email":"[REDACTED]","role":"PLAYER"}
	// {"level":"DEBUG","msg":"debug enabled dynamically","service_name":"user-admin","service_version":"0.1.0","git_commit":"a1b2c3d","environment":"prod"}
}

func ExampleWithDomainContext() {
	var buf bytes.Buffer

	logger, _, err := logging.New(
		logging.Config{
			Log: config.LogConfig{
				Level:  "INFO",
				Format: "json",
			},
			Service: config.ServiceInfo{
				Name:        "character-registry",
				Environment: config.EnvironmentLocal,
			},
			Build: config.NewBuildInfo("0.2.0", "f00ba42", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
		logging.WithExtraReplaceAttr(stripTimestamp),
	)
	if err != nil {
		panic(err)
	}

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		panic(err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		panic(err)
	}

	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	}))
	ctx = logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"),
		UserID:        uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c"),
		GroupID:       uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d"),
		CharacterID:   uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e"),
	})

	logger.InfoContext(ctx, "sheet loaded")

	fmt.Print(buf.String())
	// Output:
	// {"level":"INFO","msg":"sheet loaded","service_name":"character-registry","service_version":"0.2.0","git_commit":"f00ba42","environment":"local","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","span_id":"00f067aa0ba902b7","correlation_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","user_uuid":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c","group_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d","character_uuid":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e"}
}

func ExampleReplaceAttr() {
	redacted := logging.ReplaceAttr(nil, slog.String("mfa_secret", "JBSWY3DPEHPK3PXP"))
	safe := logging.ReplaceAttr(nil, slog.String("user_uuid", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c"))

	fmt.Println(redacted.Key, redacted.Value.String())
	fmt.Println(safe.Key, safe.Value.String())
	// Output:
	// mfa_secret [REDACTED]
	// user_uuid 0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c
}
