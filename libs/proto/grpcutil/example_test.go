// SPDX-License-Identifier: BSD-3-Clause

package grpcutil_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
	"github.com/ladrost/princesspink/libs/logging"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
)

type exampleAuthServer struct {
	useradminv1.UnimplementedAuthServiceServer
	serverVersion string
}

func (s *exampleAuthServer) GetJwks(ctx context.Context, _ *useradminv1.GetJwksRequest) (*useradminv1.GetJwksResponse, error) {
	callerVersion, _ := grpcutil.ServiceVersionFromContext(ctx)
	return &useradminv1.GetJwksResponse{
		Keys: []*useradminv1.JsonWebKey{
			{
				Kid: "ed25519-" + callerVersion,
				Kty: "OKP",
				Crv: "Ed25519",
				Alg: "EdDSA",
				Use: "sig",
			},
		},
		ServiceVersion: s.serverVersion,
	}, nil
}

func ExampleValidateTransportCredentials() {
	localErr := grpcutil.ValidateTransportCredentials(config.EnvironmentLocal, insecure.NewCredentials())
	prodErr := grpcutil.ValidateTransportCredentials(config.EnvironmentProd, insecure.NewCredentials())

	fmt.Printf("local allowed: %v\n", localErr == nil)
	fmt.Printf("prod rejected: %v\n", errors.Is(prodErr, grpcutil.ErrInsecureCloudConfig))
	// Output:
	// local allowed: true
	// prod rejected: true
}

func ExampleNewServerTLSConfig() {
	dir, err := os.MkdirTemp("", "princesspink-grpcutil-tls-*")
	if err != nil {
		panic(err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			panic(rmErr)
		}
	}()

	pki, err := configtest.GeneratePKI(dir, "frontend-gateway")
	if err != nil {
		panic(err)
	}

	tlsCfg, err := grpcutil.NewServerTLSConfig(config.EnvironmentProd, grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
	})
	if err != nil {
		panic(err)
	}
	if tlsCfg == nil {
		panic("expected non-nil server TLS config")
	}

	disablePQ := false
	_, pqErr := grpcutil.NewServerTLSConfig(config.EnvironmentProd, grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      pki.CACertFile,
		RequirePQ:   &disablePQ,
	})

	fmt.Printf("tls13=%v pq_first=%v pq_opt_out_rejected=%v\n",
		tlsCfg.MinVersion == tls.VersionTLS13,
		len(tlsCfg.CurvePreferences) > 0 && tlsCfg.CurvePreferences[0] == tls.SecP384r1MLKEM1024,
		errors.Is(pqErr, grpcutil.ErrInsecureCloudConfig),
	)
	// Output:
	// tls13=true pq_first=true pq_opt_out_rejected=true
}

func startExampleLoopbackServer(ctx context.Context, srv *grpcutil.Server) (string, func()) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil {
			panic(serveErr)
		}
	}()
	return ln.Addr().String(), func() {
		if shutErr := srv.Shutdown(ctx); shutErr != nil {
			panic(shutErr)
		}
	}
}

func dialExampleLocalClient(target string) (*grpc.ClientConn, func()) {
	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         target,
		Environment:    config.EnvironmentLocal,
		ServiceVersion: "0.2.0",
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		panic(err)
	}
	return conn, func() {
		if closeErr := conn.Close(); closeErr != nil {
			panic(closeErr)
		}
	}
}

func startExampleAuthServer(ctx context.Context, serverVersion string) (string, func()) {
	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
		},
		Build: config.NewBuildInfo(serverVersion, "a1b2c3d", "2026-12-03T18:00:00Z"),
	})
	if err != nil {
		panic(err)
	}
	useradminv1.RegisterAuthServiceServer(srv, &exampleAuthServer{serverVersion: serverVersion})
	return startExampleLoopbackServer(ctx, srv)
}

func ExampleNewServer() {
	ctx := context.Background()

	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
		},
		Build: config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-03T18:00:00Z"),
	})
	if err != nil {
		panic(err)
	}

	addr, stopServer := startExampleLoopbackServer(ctx, srv)
	defer stopServer()

	conn, closeConn := dialExampleLocalClient(addr)
	defer closeConn()

	healthClient := healthpb.NewHealthClient(conn)
	before, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		panic(err)
	}

	srv.MarkNotServing()
	after, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		panic(err)
	}

	fmt.Printf("reflection=%v before=%s after=%s\n",
		srv.ReflectionEnabled(),
		before.GetStatus(),
		after.GetStatus(),
	)
	// Output:
	// reflection=true before=SERVING after=NOT_SERVING
}

func ExampleNewClient() {
	ctx := context.Background()

	addr, stopServer := startExampleAuthServer(ctx, "0.1.0")
	defer stopServer()

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		ServiceVersion: "0.2.0",
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		panic(err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			panic(closeErr)
		}
	}()

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	callCtx := logging.WithCorrelationID(ctx, corrID)

	var respHeader metadata.MD
	resp, err := useradminv1.NewAuthServiceClient(conn).GetJwks(
		callCtx,
		&useradminv1.GetJwksRequest{},
		grpc.Header(&respHeader),
	)
	if err != nil {
		panic(err)
	}

	headerCorr := ""
	if vals := respHeader.Get(grpcutil.MetadataCorrelationID); len(vals) > 0 {
		headerCorr = vals[0]
	}
	headerVer := ""
	if vals := respHeader.Get(grpcutil.MetadataServiceVersion); len(vals) > 0 {
		headerVer = vals[0]
	}

	fmt.Printf("kid=%s resp_version=%s header_version=%s corr_match=%v\n",
		resp.GetKeys()[0].GetKid(),
		resp.GetServiceVersion(),
		headerVer,
		headerCorr == corrID.String(),
	)
	// Output:
	// kid=ed25519-0.2.0 resp_version=0.1.0 header_version=0.1.0 corr_match=true
}

func ExampleTLSConfigFromFileOptions() {
	pqRequired := true
	serverCfg := config.ServerConfig{
		TLSEnabled:            true,
		MTLSEnabled:           true,
		TLSMinVersion:         "1.3",
		TLSCertFile:           "/mnt/certs/tls.crt",
		TLSKeyFile:            "/mnt/certs/tls.key",
		TLSCAFile:             "/mnt/certs/ca.crt",
		TLSRequirePQ:          &pqRequired,
		TLSAllowPureMLKEM1024: true,
	}
	encCfg := config.EncryptionConfig{
		TLSRequirePQ:          true,
		TLSAllowPureMLKEM1024: true,
	}

	fromOpts := grpcutil.TLSConfigFromFileOptions(serverCfg.TLSEnabled, encCfg.ApplyTLSPolicy(serverCfg.TLSFileOptions()))
	fromServer := grpcutil.TLSConfigFromServerConfig(serverCfg)
	fromBoth := grpcutil.TLSConfigFromServerAndEncryption(serverCfg, encCfg)

	fmt.Println(
		fromOpts.Enabled && fromOpts.MTLSEnabled && fromOpts.AllowPureMLKEM1024,
		fromServer.RequirePQ != nil && *fromServer.RequirePQ,
		fromBoth.CertFile == serverCfg.TLSCertFile,
	)
	// Output:
	// true true true
}

func ExampleDialClient() {
	ctx := context.Background()

	addr, stopServer := startExampleAuthServer(ctx, "0.2.0")
	defer stopServer()

	conn, err := grpcutil.DialClient(
		addr,
		config.EnvironmentLocal,
		"0.2.5",
		2*time.Second,
		grpcutil.TLSConfig{},
		nil,
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			panic(closeErr)
		}
	}()

	resp, err := useradminv1.NewAuthServiceClient(conn).GetJwks(ctx, &useradminv1.GetJwksRequest{})
	if err != nil {
		panic(err)
	}
	fmt.Println(resp.GetServiceVersion(), resp.GetKeys()[0].GetKid())
	// Output:
	// 0.2.0 ed25519-0.2.5
}
