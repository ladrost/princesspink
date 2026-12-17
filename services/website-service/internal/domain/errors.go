// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

var (
	// ErrInvalidArgument indicates malformed request inputs, invalid slugs,
	// invalid UUIDv7 values, or unsupported enumeration values.
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrUnauthenticated indicates a missing or structurally invalid actor context.
	ErrUnauthenticated = errors.New("unauthenticated actor")

	// ErrPermissionDenied indicates that the authenticated caller lacks the RBAC
	// role, MFA verification, or account status required for the operation.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrNotFound indicates that the requested page, revision, or snapshot does
	// not exist (or is not yet published).
	ErrNotFound = errors.New("resource not found")

	// ErrConflict indicates a unique-constraint conflict (for example, creating a
	// CUSTOM_STATIC page with an existing (slug, locale)).
	ErrConflict = errors.New("resource conflict")

	// ErrFailedPrecondition indicates a domain state precondition violation such
	// as attempting to publish an already-published revision or unpublish a
	// non-published custom page.
	ErrFailedPrecondition = errors.New("failed precondition")

	// ErrProtectedSystemPage indicates an attempt to delete, unpublish, assign
	// custom RBAC roles to, or attach portal showcase widgets to a protected
	// public system page (landing, imprint, privacy; ADR-0013).
	ErrProtectedSystemPage = errors.New("protected system page violates public lock")

	// ErrImmutableRevision indicates an attempt to modify or delete a sealed
	// PUBLISHED page revision (ADR-0013, data-models.md §5.2).
	ErrImmutableRevision = errors.New("published page revision is immutable")

	// ErrVersionConflict indicates an optimistic-concurrency mismatch against
	// website.pages.version during draft, publish, rollback, or unpublish.
	ErrVersionConflict = errors.New("page version conflict")

	// ErrPolicyViolation indicates text or markup violating PrincessPink's
	// zero-violence, zero-nudity, or zero-arbitrary-image-upload policy.
	ErrPolicyViolation = errors.New("content policy violation")
)
