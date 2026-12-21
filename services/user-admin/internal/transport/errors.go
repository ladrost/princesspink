// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// ToGRPCError translates internal user-admin domain errors into sanitized gRPC
// status codes without leaking raw SQL statements, DSNs, or secret material
// (ADR-0005, ADR-0010).
func ToGRPCError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}

	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, domain.ErrInvalidArgument), errors.Is(err, domain.ErrAuditPIIDetected):
		return status.Error(codes.InvalidArgument, "invalid request parameters")
	case errors.Is(err, domain.ErrUnauthenticated), errors.Is(err, domain.ErrTokenReuseDetected):
		return status.Error(codes.Unauthenticated, "authentication required")
	case errors.Is(err, domain.ErrAccountLocked):
		return status.Error(codes.FailedPrecondition, "account temporarily locked")
	case errors.Is(err, domain.ErrPermissionDenied), errors.Is(err, domain.ErrRegistrationPrivilegeRejected):
		return status.Error(codes.PermissionDenied, "permission denied")
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, "resource not found")
	case errors.Is(err, domain.ErrConflict):
		return status.Error(codes.AlreadyExists, "resource conflict")
	case errors.Is(err, domain.ErrRateLimited):
		return status.Error(codes.ResourceExhausted, "rate limit or cooldown active")
	case errors.Is(err, domain.ErrUpstreamAborted):
		return status.Error(codes.Aborted, "upstream operation aborted")
	case errors.Is(err, domain.ErrUpstreamUnavailable):
		return status.Error(codes.Unavailable, "upstream service unavailable")
	case errors.Is(err, domain.ErrFailedPrecondition),
		errors.Is(err, domain.ErrSystemAdminRoleImmutable),
		errors.Is(err, domain.ErrUserDeletedImmutable),
		errors.Is(err, domain.ErrUserKeyShredded),
		errors.Is(err, domain.ErrBootstrapAlreadySealed),
		errors.Is(err, domain.ErrInvalidTransition):
		return status.Error(codes.FailedPrecondition, "operation violates precondition")
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}

// RoleToProto converts a pure domain [domain.Role] to its authoritative
// [commonv1.Role] Protobuf representation.
func RoleToProto(r domain.Role) commonv1.Role {
	switch r {
	case domain.RolePlayer:
		return commonv1.Role_ROLE_PLAYER
	case domain.RoleGameMaster:
		return commonv1.Role_ROLE_GAME_MASTER
	case domain.RoleSystemAdmin:
		return commonv1.Role_ROLE_SYSTEM_ADMIN
	case domain.RoleScientist:
		return commonv1.Role_ROLE_SCIENTIST
	default:
		return commonv1.Role_ROLE_UNSPECIFIED
	}
}

// AccountStatusToProto converts a pure domain [domain.AccountStatus] to its
// authoritative [commonv1.AccountStatus] Protobuf representation.
func AccountStatusToProto(s domain.AccountStatus) commonv1.AccountStatus {
	switch s {
	case domain.AccountStatusActive:
		return commonv1.AccountStatus_ACCOUNT_STATUS_ACTIVE
	case domain.AccountStatusPendingVerification:
		return commonv1.AccountStatus_ACCOUNT_STATUS_PENDING_VERIFICATION
	case domain.AccountStatusSuspended:
		return commonv1.AccountStatus_ACCOUNT_STATUS_SUSPENDED
	case domain.AccountStatusLocked:
		return commonv1.AccountStatus_ACCOUNT_STATUS_LOCKED
	case domain.AccountStatusBanned:
		return commonv1.AccountStatus_ACCOUNT_STATUS_BANNED
	case domain.AccountStatusRestricted:
		return commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED
	case domain.AccountStatusErasurePending:
		return commonv1.AccountStatus_ACCOUNT_STATUS_ERASURE_PENDING
	case domain.AccountStatusDeleted:
		return commonv1.AccountStatus_ACCOUNT_STATUS_DELETED
	default:
		return commonv1.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED
	}
}
