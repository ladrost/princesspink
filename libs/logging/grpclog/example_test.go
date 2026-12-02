// SPDX-License-Identifier: BSD-3-Clause

package grpclog_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/grpclog"
)

func ExampleUnaryServerInterceptor() {
	var buf bytes.Buffer
	logger, _, err := logging.New(
		logging.Config{
			Log:     config.LogConfig{Level: "INFO", Format: "json"},
			Service: config.ServiceInfo{Name: "user-admin", Environment: config.EnvironmentLocal},
			Build:   config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
		logging.WithExtraReplaceAttr(func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey, "duration", "duration_ms":
				return slog.Attr{}
			default:
				return a
			}
		}),
	)
	if err != nil {
		panic(err)
	}

	interceptor := grpclog.UnaryServerInterceptor(logger)
	inCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(
		grpclog.MetadataCorrelationID, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
		logging.HeaderTraceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
	))

	_, err = interceptor(
		inCtx,
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/princesspink.useradmin.v1.GroupService/GetGroup"},
		func(_ context.Context, _ any) (any, error) {
			return "ok", nil
		},
	)
	if err != nil {
		panic(err)
	}

	fmt.Print(buf.String())
	// Output:
	// {"level":"INFO","msg":"grpc request completed","service_name":"user-admin","service_version":"0.1.0","git_commit":"a1b2c3d","environment":"local","grpc_method":"/princesspink.useradmin.v1.GroupService/GetGroup","grpc_type":"unary","grpc_code":"OK","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","span_id":"00f067aa0ba902b7","correlation_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"}
}
