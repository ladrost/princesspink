// SPDX-License-Identifier: BSD-3-Clause

package natslog_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/natslog"
)

func ExampleExtractContext() {
	var buf bytes.Buffer
	logger, _, err := logging.New(
		logging.Config{
			Log:     config.LogConfig{Level: "INFO", Format: "json"},
			Service: config.ServiceInfo{Name: "sim-dna", Environment: config.EnvironmentLocal},
			Build:   config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
		logging.WithExtraReplaceAttr(func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}),
	)
	if err != nil {
		panic(err)
	}

	header := nats.Header{}
	header.Set(logging.HeaderCorrelationID, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	header.Set(logging.HeaderGroupID, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	header.Set(logging.HeaderCharacterID, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	header.Set(logging.HeaderTraceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

	ctx := natslog.ExtractContext(context.Background(), header)
	logger.InfoContext(ctx, "genome synthesized")

	fmt.Print(buf.String())
	// Output:
	// {"level":"INFO","msg":"genome synthesized","service_name":"sim-dna","service_version":"0.1.0","git_commit":"a1b2c3d","environment":"local","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","span_id":"00f067aa0ba902b7","correlation_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","group_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d","character_uuid":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e"}
}
