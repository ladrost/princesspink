// SPDX-License-Identifier: BSD-3-Clause

package grpctel_test

import (
	"context"
	"fmt"

	"google.golang.org/grpc"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/grpctel"
)

func ExampleNewServerHandler() {
	ctx := context.Background()
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			panic(shutErr)
		}
	}()

	srv := grpc.NewServer(grpc.StatsHandler(grpctel.NewServerHandler(grpctel.WithRuntime(rt))))
	clientOpt := grpc.WithStatsHandler(grpctel.NewClientHandler(grpctel.WithRuntime(rt)))

	fmt.Println("server ready:", srv != nil)
	fmt.Println("client dial option ready:", clientOpt != nil)
	// Output:
	// server ready: true
	// client dial option ready: true
}
