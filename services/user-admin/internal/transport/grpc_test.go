// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

type noopTx struct{}

func (noopTx) WithTx(ctx context.Context, _ pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return fn(ctx, nil)
}

type noopAudit struct{}

func (noopAudit) Record(_ context.Context, _ repository.DBTX, _ domain.AuditEntry) (uuid.UUID, error) {
	return uuid.NewV7()
}

type noopOutbox struct{}

func (noopOutbox) Enqueue(_ context.Context, _ repository.DBTX, _ domain.OutboxEvent) (uuid.UUID, error) {
	return uuid.NewV7()
}

func TestToGRPCErrorSanitizesInternalDetails(t *testing.T) {
	t.Parallel()

	cases := []struct {
		err      error
		wantCode codes.Code
	}{
		{err: fmt.Errorf("bad field: %w", domain.ErrInvalidArgument), wantCode: codes.InvalidArgument},
		{err: fmt.Errorf("pii leak: %w", domain.ErrAuditPIIDetected), wantCode: codes.InvalidArgument},
		{err: domain.ErrUnauthenticated, wantCode: codes.Unauthenticated},
		{err: domain.ErrPermissionDenied, wantCode: codes.PermissionDenied},
		{err: domain.ErrRegistrationPrivilegeRejected, wantCode: codes.PermissionDenied},
		{err: domain.ErrNotFound, wantCode: codes.NotFound},
		{err: domain.ErrConflict, wantCode: codes.AlreadyExists},
		{err: domain.ErrFailedPrecondition, wantCode: codes.FailedPrecondition},
		{err: domain.ErrSystemAdminRoleImmutable, wantCode: codes.FailedPrecondition},
		{err: domain.ErrUserDeletedImmutable, wantCode: codes.FailedPrecondition},
		{err: domain.ErrUserKeyShredded, wantCode: codes.FailedPrecondition},
		{err: domain.ErrBootstrapAlreadySealed, wantCode: codes.FailedPrecondition},
		{err: domain.ErrInvalidTransition, wantCode: codes.FailedPrecondition},
		{err: context.Canceled, wantCode: codes.Canceled},
		{err: context.DeadlineExceeded, wantCode: codes.DeadlineExceeded},
		{err: errors.New("postgres://secret:pw@internal/db syntax error"), wantCode: codes.Internal},
	}

	for _, tc := range cases {
		grpcErr := transport.ToGRPCError(tc.err)
		st, ok := status.FromError(grpcErr)
		if !ok {
			t.Fatalf("ToGRPCError(%v) did not return a gRPC status", tc.err)
		}
		if st.Code() != tc.wantCode {
			t.Fatalf("ToGRPCError(%v) code = %s, want %s", tc.err, st.Code(), tc.wantCode)
		}
		if strings.Contains(st.Message(), "postgres://") || strings.Contains(st.Message(), "secret") {
			t.Fatalf("ToGRPCError leaked sensitive internal text: %q", st.Message())
		}
	}
}

func TestProtoEnumConversionsAndGRPCServerFactory(t *testing.T) {
	t.Parallel()

	if transport.RoleToProto(domain.RolePlayer) != commonv1.Role_ROLE_PLAYER ||
		transport.RoleToProto(domain.RoleGameMaster) != commonv1.Role_ROLE_GAME_MASTER ||
		transport.RoleToProto(domain.RoleSystemAdmin) != commonv1.Role_ROLE_SYSTEM_ADMIN ||
		transport.RoleToProto(domain.RoleScientist) != commonv1.Role_ROLE_SCIENTIST {
		t.Fatal("RoleToProto mismatch")
	}

	if transport.AccountStatusToProto(domain.AccountStatusRestricted) != commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED ||
		transport.AccountStatusToProto(domain.AccountStatusErasurePending) != commonv1.AccountStatus_ACCOUNT_STATUS_ERASURE_PENDING ||
		transport.AccountStatusToProto(domain.AccountStatusDeleted) != commonv1.AccountStatus_ACCOUNT_STATUS_DELETED {
		t.Fatal("AccountStatusToProto mismatch")
	}

	foundation, err := service.NewFoundation(noopTx{}, noopAudit{}, noopOutbox{})
	if err != nil {
		t.Fatalf("NewFoundation() error: %v", err)
	}

	localCfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: sharedcfg.EnvironmentLocal,
		},
		Server: sharedcfg.ServerConfig{
			Host:     "127.0.0.1",
			GRPCPort: 0,
		},
	}
	srv, err := transport.NewGRPCServer(localCfg, sharedcfg.NewBuildInfo("0.1.0", "abc", "2026-12-08T00:00:00Z"), foundation, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer(local) unexpected error: %v", err)
	}
	if srv == nil || srv.GRPCServer() == nil {
		t.Fatal("NewGRPCServer(local) returned nil server")
	}

	// Cloud prod without mTLS must fail fast via grpcutil.ErrInsecureCloudConfig.
	prodCfg := localCfg
	prodCfg.Service.Environment = sharedcfg.EnvironmentProd
	if _, err := transport.NewGRPCServer(prodCfg, sharedcfg.NewBuildInfo("0.1.0", "abc", "2026-12-08T00:00:00Z"), foundation, nil, nil); !errors.Is(err, grpcutil.ErrInsecureCloudConfig) {
		t.Fatalf("expected grpcutil.ErrInsecureCloudConfig in prod without mTLS, got %v", err)
	}
}
