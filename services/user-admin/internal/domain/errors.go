// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

var (
	// ErrNotFound indicates that a requested user, session, group, or GDPR
	// governance record does not exist.
	ErrNotFound = errors.New("user-admin: resource not found")

	// ErrConflict indicates a uniqueness or concurrency conflict (such as a
	// duplicate email blind index, open promotion request, or active seat).
	ErrConflict = errors.New("user-admin: resource conflict")

	// ErrInvalidArgument indicates that caller input violated a domain format,
	// enum, length, or structural validation rule.
	ErrInvalidArgument = errors.New("user-admin: invalid argument")

	// ErrUnauthenticated indicates missing, expired, revoked, or invalid
	// authentication credentials.
	ErrUnauthenticated = errors.New("user-admin: unauthenticated")

	// ErrPermissionDenied indicates that the authenticated actor lacks the
	// required RBAC role, group ownership, MFA step-up, or session scope.
	ErrPermissionDenied = errors.New("user-admin: permission denied")

	// ErrFailedPrecondition indicates that an operation cannot execute in the
	// current lifecycle state (for example, nominating an initial GM when an
	// active GM already exists or erasing the sole remaining SYSTEM_ADMIN).
	ErrFailedPrecondition = errors.New("user-admin: failed precondition")

	// ErrSystemAdminRoleImmutable indicates an attempted transition into or out
	// of the exclusive setup-provisioned SYSTEM_ADMIN role (ADR-0010).
	ErrSystemAdminRoleImmutable = errors.New("user-admin: SYSTEM_ADMIN role is permanently immutable")

	// ErrUserDeletedImmutable indicates an attempted mutation on a permanently
	// erased (DELETED) GDPR tombstone user row (ADR-0025).
	ErrUserDeletedImmutable = errors.New("user-admin: DELETED user tombstone is permanently immutable")

	// ErrUserKeyShredded indicates that a user's per-user PII DEK in
	// user_admin.user_erasure_keys has been permanently crypto-shredded
	// (ADR-0025).
	ErrUserKeyShredded = errors.New("user-admin: per-user PII encryption key has been permanently shredded")

	// ErrBootstrapAlreadySealed indicates a replay attempt against an already
	// sealed user_admin.system_state bootstrap record (ADR-0017).
	ErrBootstrapAlreadySealed = errors.New("user-admin: system bootstrap is already sealed")

	// ErrRegistrationPrivilegeRejected indicates a public registration attempt
	// requesting a privileged role outside {PLAYER, SCIENTIST} (ADR-0010).
	ErrRegistrationPrivilegeRejected = errors.New("user-admin: public registration allows only PLAYER or SCIENTIST")

	// ErrAuditPIIDetected indicates that an audit payload attempted to record
	// raw PII, secrets, or disallowed free-text fields in user_admin.audit_logs
	// (ADR-0025).
	ErrAuditPIIDetected = errors.New("user-admin: raw PII or disallowed field detected in audit log payload")

	// ErrInvalidTransition indicates an illegal domain state machine transition.
	ErrInvalidTransition = errors.New("user-admin: invalid state transition")

	// ErrAccountLocked indicates that an account is temporarily locked due to
	// repeated consecutive failed login attempts (ADR-0010).
	ErrAccountLocked = errors.New("user-admin: account temporarily locked")

	// ErrTokenReuseDetected indicates that a previously rotated or revoked
	// refresh token was re-presented, triggering immediate token-family
	// revocation and high-severity security auditing (ADR-0010).
	ErrTokenReuseDetected = errors.New("user-admin: refresh token reuse detected")

	// ErrRateLimited indicates that a caller exceeded an operational cooldown
	// (such as GDPR_EXPORT_COOLDOWN between Art. 15/20 data exports; ADR-0025).
	ErrRateLimited = errors.New("user-admin: rate limit or cooldown active")

	// ErrUpstreamUnavailable indicates that an authoritative downstream or
	// federated microservice (character-registry, chat-service, website-service)
	// was unreachable, failed TLS/mTLS verification, or returned Unavailable.
	ErrUpstreamUnavailable = errors.New("user-admin: upstream dependency unavailable")

	// ErrUpstreamAborted indicates that an upstream microservice aborted a
	// synchronous verification or export RPC (codes.Aborted).
	ErrUpstreamAborted = errors.New("user-admin: upstream operation aborted")
)
