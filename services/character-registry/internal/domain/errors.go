// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

var (
	// ErrInvalidArgument indicates malformed input fields, invalid UUIDs,
	// out-of-range metrics, or unsupported enum values.
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrUnauthenticated indicates a missing or invalid actor identity on a
	// user-facing RPC.
	ErrUnauthenticated = errors.New("unauthenticated")

	// ErrPermissionDenied indicates the caller lacks RBAC or resource ownership
	// authority for the requested action.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrNotFound indicates the requested character, pregnancy, or timeline
	// snapshot does not exist (including pre-conception / pre-birth timestamps).
	ErrNotFound = errors.New("not found")

	// ErrConflict indicates a uniqueness conflict (such as duplicate active
	// LIVE_PRIMARY participation or concurrent timeline modification).
	ErrConflict = errors.New("conflict")

	// ErrFailedPrecondition indicates a structural domain precondition failed.
	ErrFailedPrecondition = errors.New("failed precondition")

	// ErrReplayImmutable indicates an attempted non-pregnancy write to an
	// already-simulated (COMPLETED or T_sim <= simulated_until_sim) character
	// violating Concept §2.8.1 immutability.
	ErrReplayImmutable = errors.New("character history is REPLAY_IMMUTABLE")

	// ErrBiologicalWindowBlocked indicates a reappearance pregnancy write falls
	// outside a validated §2.8.3 pregnancy/recovery window or allow-list.
	ErrBiologicalWindowBlocked = errors.New("reappearance pregnancy biological window blocked")

	// ErrPolicyViolation indicates a violation of PrincessPink's zero-violence,
	// zero-nudity, or child-safety policies.
	ErrPolicyViolation = errors.New("content or safety policy violation")
)
