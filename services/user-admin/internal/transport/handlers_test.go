// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func startLoopbackTestGRPCConn(t *testing.T, h *testkit.Harness, opts ...transport.GRPCServerOption) *grpc.ClientConn {
	t.Helper()

	srv, err := transport.NewGRPCServer(
		h.Config,
		sharedcfg.NewBuildInfo("0.1.0-grpc-test", "abc1234", "2026-12-11"),
		h.Foundation,
		nil,
		nil,
		opts...,
	)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := srv.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("srv.Shutdown: %v", shutErr)
		}
		if serveErr := <-serveErrCh; serveErr != nil {
			t.Errorf("srv.Serve: %v", serveErr)
		}
	})

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close: %v", closeErr)
		}
	})
	return conn
}

func TestGRPCAuthAndUserHandlersEndToEnd(t *testing.T) {
	t.Parallel()

	// Structural invariant (ADR-0010): UserService MUST NOT expose any generic UpdateUserRole RPC.
	for _, m := range useradminv1.UserService_ServiceDesc.Methods {
		if strings.Contains(strings.ToLower(m.MethodName), "role") {
			t.Fatalf("unexpected generic role-mutation RPC found on UserService: %s", m.MethodName)
		}
	}

	h := testkit.NewHarness(t, "transport-kid-1", nil)
	authH, err := transport.NewAuthHandler(h.AuthService)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	userH, err := transport.NewUserHandler(h.UserService)
	if err != nil {
		t.Fatalf("NewUserHandler: %v", err)
	}

	conn := startLoopbackTestGRPCConn(t, h, transport.WithAuthService(authH), transport.WithUserService(userH))

	authClient := useradminv1.NewAuthServiceClient(conn)
	userClient := useradminv1.NewUserServiceClient(conn)
	healthClient := healthpb.NewHealthClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. Verify gRPC health reports SERVING for both AuthService and UserService.
	for _, svcName := range []string{useradminv1.AuthService_ServiceDesc.ServiceName, useradminv1.UserService_ServiceDesc.ServiceName} {
		hResp, hErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: svcName})
		if hErr != nil || hResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("health check(%s) = (%+v, %v), want SERVING", svcName, hResp, hErr)
		}
	}

	policyDigest := strings.Repeat("ef", 48)

	// 2. Tampered wire RegistrationRole (enum integer 99) -> PermissionDenied + REGISTRATION_PRIVILEGE_REJECTED audit!
	_, err = authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "tampered@example.org",
		Password:                   "StrongWirePass!2026",
		DisplayName:                "Tampered Attempt",
		RegistrationRole:           useradminv1.RegistrationRole(99),
		PrivacyPolicyVersion:       proto.String("2026.12-v1"),
		PrivacyPolicyContentSha384: proto.String(policyDigest),
		AgeThresholdAttested:       proto.Bool(true),
	})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.PermissionDenied {
		t.Fatalf("tampered RegistrationRole gRPC status = %v, want PermissionDenied", err)
	}
	if !h.Store.HasAuditAction("REGISTRATION_PRIVILEGE_REJECTED") {
		t.Fatal("expected REGISTRATION_PRIVILEGE_REJECTED audit entry")
	}

	// 3. Valid PLAYER registration -> Login -> GetUser -> UpdateProfile -> RefreshSession -> Token Reuse -> GetJwks.
	regResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "wire.player@example.org",
		Password:                   "StrongWirePass!2026",
		DisplayName:                "Wire Chronicler",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       proto.String("2026.12-v1"),
		PrivacyPolicyContentSha384: proto.String(policyDigest),
		AgeThresholdAttested:       proto.Bool(true),
	})
	if err != nil {
		t.Fatalf("gRPC Register(PLAYER) error: %v", err)
	}
	if regResp.GetUser().GetRole() != commonv1.Role_ROLE_PLAYER {
		t.Fatalf("unexpected registered role: %v", regResp.GetUser().GetRole())
	}

	loginResp, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "wire.player@example.org",
		Password: "StrongWirePass!2026",
		IpPrefix: "198.51.100.12",
	})
	if err != nil {
		t.Fatalf("gRPC Login error: %v", err)
	}
	if loginResp.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_FULL {
		t.Fatalf("unexpected login scope: %v", loginResp.GetTokens().GetSessionScope())
	}

	actorPB := &commonv1.ActorContext{
		UserId:    regResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: loginResp.GetTokens().GetSessionId(),
	}

	getResp, err := userClient.GetUser(ctx, &useradminv1.GetUserRequest{Actor: actorPB})
	if err != nil || getResp.GetUser().GetEmail() != "wire.player@example.org" {
		t.Fatalf("gRPC GetUser failed: (%+v, %v)", getResp, err)
	}

	updResp, err := userClient.UpdateProfile(ctx, &useradminv1.UpdateProfileRequest{
		Actor:       actorPB,
		DisplayName: "Updated Chronicler",
	})
	if err != nil || updResp.GetUser().GetDisplayName() != "Updated Chronicler" {
		t.Fatalf("gRPC UpdateProfile failed: (%+v, %v)", updResp, err)
	}

	refResp, err := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: loginResp.GetTokens().GetRefreshToken(),
	})
	if err != nil || refResp.GetTokens().GetRefreshToken() == "" {
		t.Fatalf("gRPC RefreshSession failed: (%+v, %v)", refResp, err)
	}
	_, err = authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: loginResp.GetTokens().GetRefreshToken(),
	})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.Unauthenticated {
		t.Fatalf("gRPC reused RefreshSession status = %v, want Unauthenticated", err)
	}

	jwksResp, err := authClient.GetJwks(ctx, &useradminv1.GetJwksRequest{})
	if err != nil || len(jwksResp.GetKeys()) != 1 || jwksResp.GetKeys()[0].GetKid() != "transport-kid-1" {
		t.Fatalf("gRPC GetJwks failed: (%+v, %v)", jwksResp, err)
	}

	if st := status.Code(transport.ToGRPCError(errors.New("raw sql leak"))); st != codes.Internal {
		t.Fatalf("unknown error mapped to %v, want Internal", st)
	}
	if st := status.Code(transport.ToGRPCError(domain.ErrAccountLocked)); st != codes.FailedPrecondition {
		t.Fatalf("ErrAccountLocked mapped to %v, want FailedPrecondition", st)
	}
	if st := status.Code(transport.ToGRPCError(domain.ErrTokenReuseDetected)); st != codes.Unauthenticated {
		t.Fatalf("ErrTokenReuseDetected mapped to %v, want Unauthenticated", st)
	}
}
