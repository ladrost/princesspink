// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

var (
	// ErrInvalidArgument indicates malformed UUIDv7 identifiers, invalid slugs,
	// invalid language/region tags, negative capacity bounds, or unsupported enums.
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrUnauthenticated indicates a missing or invalid authenticated actor context.
	ErrUnauthenticated = errors.New("unauthenticated actor")

	// ErrPermissionDenied indicates the caller lacks the required RBAC role,
	// active account status, or SYSTEM_ADMIN MFA verification.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrNotFound indicates the requested World Chat Server or GLOBAL channel
	// does not exist.
	ErrNotFound = errors.New("world server not found")

	// ErrConflict indicates a unique-constraint conflict on chat.world_servers.
	ErrConflict = errors.New("world server conflict")

	// ErrFailedPrecondition indicates a state precondition violation such as an
	// uninitialized key ring or invalid operational state transition.
	ErrFailedPrecondition = errors.New("failed precondition")

	// ErrNoAvailableWorldServer indicates all registered World Chat Servers are
	// unavailable (MAINTENANCE, DRAINING, or FULL) and cannot be recommended.
	ErrNoAvailableWorldServer = errors.New("no eligible online world server available")

	// ErrPolicyViolation indicates text violating PrincessPink's zero-violence
	// and zero-nudity content policy.
	ErrPolicyViolation = errors.New("content policy violation")
)
