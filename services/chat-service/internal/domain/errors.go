// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

var (
	// ErrInvalidArgument indicates malformed request inputs, invalid UUIDs, or out-of-bounds pagination.
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrUnauthenticated indicates missing or invalid caller identity context.
	ErrUnauthenticated = errors.New("unauthenticated")

	// ErrPermissionDenied indicates RBAC, Group membership, DM participant, or block policy denial.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrNotFound indicates the requested World Server, channel, message, or block was not found.
	ErrNotFound = errors.New("not found")

	// ErrConflict indicates a uniqueness conflict or duplicate idempotency token.
	ErrConflict = errors.New("conflict")

	// ErrFailedPrecondition indicates target server capacity/status or Group archival restrictions.
	ErrFailedPrecondition = errors.New("failed precondition")

	// ErrPolicyViolation indicates text violates PrincessPink's zero-violence/zero-nudity policy.
	ErrPolicyViolation = errors.New("content policy violation")

	// ErrRateLimited indicates per-user message rate limit or world-switch anti-hopping cooldown exceeded.
	ErrRateLimited = errors.New("rate limit exceeded")
)
