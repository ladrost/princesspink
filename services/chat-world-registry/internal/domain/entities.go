// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

// Actor carries verified non-PII caller claims forwarded from internal mTLS
// services and validated synchronously against user-admin when required.
type Actor struct {
	// MFAVerifiedAt carries the latest MFA verification UTC timestamp, if set.
	MFAVerifiedAt *time.Time

	// Role is the caller's single mutually exclusive platform role.
	Role Role

	// UserID is the permanent RFC 9562 UUIDv7 of the authenticated user.
	UserID uuid.UserID

	// SessionID is the UUIDv7 of the active user_admin.sessions row.
	SessionID uuid.UUID

	// CorrelationID propagates request correlation across service boundaries.
	CorrelationID uuid.CorrelationID

	// MFAVerified reports whether MFA was satisfied for this session.
	MFAVerified bool

	// BootstrapOnboardingOnly indicates an uncompleted initial SYSTEM_ADMIN onboarding session.
	BootstrapOnboardingOnly bool
}

// WorldServer represents a logical World Chat Server registered in
// chat.world_servers alongside its bound GLOBAL channel ID (ADR-0002).
type WorldServer struct {
	// GlobalChannelID is the UUIDv7 of the single GLOBAL channel bound to this realm.
	GlobalChannelID *uuid.UUID

	// CreatedAt is the UTC timestamp when this realm was registered.
	CreatedAt time.Time

	// UpdatedAt is the UTC timestamp of the latest occupancy or status change.
	UpdatedAt time.Time

	// Slug is the unique lowercase machine slug (for example, "world-global-1").
	Slug string

	// DisplayName is the user-visible realm name.
	DisplayName string

	// Region identifies the geographic or logical realm region (for example, "global").
	Region string

	// Language identifies the primary BCP-47 realm language tag (for example, "en").
	Language string

	// Category classifies GENERAL, ROLEPLAY, SCIENCE, or NEWCOMER focus.
	Category WorldServerCategory

	// Status reports current operational availability.
	Status WorldServerStatus

	// PopulationBand reports the low-cardinality occupancy bucket.
	PopulationBand PopulationBand

	// ID is the permanent RFC 9562 UUIDv7 identifier of the World Chat Server.
	ID uuid.UUID

	// MaxCapacity is the positive concurrent user ceiling before FULL status.
	MaxCapacity int32

	// ActiveOccupancy is the current connected session count (>= 0).
	ActiveOccupancy int32
}

// Occupancy extracts a [WorldServerOccupancy] snapshot from w.
func (w WorldServer) Occupancy() WorldServerOccupancy {
	return WorldServerOccupancy{
		WorldServerID:   w.ID,
		Slug:            w.Slug,
		Status:          w.Status,
		ActiveOccupancy: w.ActiveOccupancy,
		MaxCapacity:     w.MaxCapacity,
		PopulationBand:  w.PopulationBand,
		UpdatedAt:       w.UpdatedAt,
	}
}

// WorldServerOccupancy summarizes real-time capacity and population band for a
// single World Chat Server.
type WorldServerOccupancy struct {
	// UpdatedAt is the UTC timestamp of this occupancy observation.
	UpdatedAt time.Time

	// Slug is the unique machine slug of the server.
	Slug string

	// Status is the authoritative operational [WorldServerStatus].
	Status WorldServerStatus

	// PopulationBand is the low-cardinality occupancy bucket.
	PopulationBand PopulationBand

	// WorldServerID is the permanent UUIDv7 identifier of the World Chat Server.
	WorldServerID uuid.UUID

	// ActiveOccupancy is the current connected session count.
	ActiveOccupancy int32

	// MaxCapacity is the configured capacity ceiling.
	MaxCapacity int32
}

// ListWorldServersFilter specifies validated filtering and UUIDv7 keyset
// pagination criteria for listing World Chat Servers.
type ListWorldServersFilter struct {
	// AfterID restricts results to rows with id > *AfterID (UUIDv7 cursor).
	AfterID *uuid.UUID

	// Category optionally restricts results to a single [WorldServerCategory].
	Category *WorldServerCategory

	// Language optionally filters by normalized lowercase BCP-47 language tag.
	Language string

	// Region optionally filters by normalized lowercase region identifier.
	Region string

	// Limit caps returned servers in [1, 100].
	Limit int

	// ExcludeUnavailable omits MAINTENANCE, DRAINING, FULL, and over-capacity realms.
	ExcludeUnavailable bool
}

// OutboxEvent represents a decrypted transactional outbox event ready to be
// encrypted into chat.outbox_events or published onto NATS JetStream CHAT_WORLD.
type OutboxEvent struct {
	// CreatedAt is the UTC enqueue timestamp.
	CreatedAt time.Time

	// Headers carries non-PII W3C trace and correlation metadata.
	Headers map[string]string

	// Subject names the target NATS JetStream subject.
	Subject string

	// Payload holds serialized commonv1.EventEnvelope Protobuf bytes.
	Payload []byte

	// ID is the permanent RFC 9562 UUIDv7 identifier and Nats-Msg-Id key.
	ID uuid.UUID
}

// Validate verifies required fields on an [OutboxEvent].
func (e OutboxEvent) Validate() error {
	if e.ID.IsNil() {
		return fmt.Errorf("%w: outbox event id must not be nil", ErrInvalidArgument)
	}
	if strings.TrimSpace(e.Subject) == "" {
		return fmt.Errorf("%w: outbox event subject must not be empty", ErrInvalidArgument)
	}
	if len(e.Payload) == 0 {
		return fmt.Errorf("%w: outbox event payload must not be empty", ErrInvalidArgument)
	}
	return nil
}
