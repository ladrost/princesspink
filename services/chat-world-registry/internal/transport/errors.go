// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

// toGRPCError translates chat-world-registry domain errors into sanitized gRPC
// status codes without leaking raw SQL statements, DSNs, or encryption details.
func toGRPCError(err error) error {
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
	case errors.Is(err, domain.ErrInvalidArgument):
		return status.Error(codes.InvalidArgument, "invalid request parameters")
	case errors.Is(err, domain.ErrPolicyViolation):
		return status.Error(codes.InvalidArgument, "content violates zero-violence/zero-nudity safety policy")
	case errors.Is(err, domain.ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, "authentication required")
	case errors.Is(err, domain.ErrPermissionDenied):
		return status.Error(codes.PermissionDenied, "permission denied")
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, "world server not found")
	case errors.Is(err, domain.ErrConflict):
		return status.Error(codes.AlreadyExists, "world server already exists")
	case errors.Is(err, domain.ErrNoAvailableWorldServer):
		return status.Error(codes.FailedPrecondition, "no eligible online world server available")
	case errors.Is(err, domain.ErrFailedPrecondition):
		return status.Error(codes.FailedPrecondition, "operation violates precondition")
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}
