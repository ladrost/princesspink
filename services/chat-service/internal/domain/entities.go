// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

// Actor identifies the authenticated caller forwarding internal RPC requests.
type Actor struct {
	UserID        uuid.UserID
	SessionID     uuid.UUID
	CorrelationID uuid.CorrelationID
	Role          Role
	MFAVerified   bool
}

// WorldServer represents a logical World Chat Server from chat.world_servers
// joined with its provisioned GLOBAL channel identifier.
type WorldServer struct {
	GlobalChannelID *uuid.UUID
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Slug            string
	DisplayName     string
	Region          string
	Language        string
	Category        WorldServerCategory
	Status          WorldServerStatus
	PopulationBand  PopulationBand
	ID              uuid.UUID
	MaxCapacity     int32
	ActiveOccupancy int32
}

// ChatChannel represents a decrypted channel metadata view in chat.channels
// enriched with the caller's read marker and unread count.
type ChatChannel struct {
	WorldServerID     *uuid.UUID
	GroupID           *uuid.GroupID
	DMUserLowID       *uuid.UserID
	DMUserHighID      *uuid.UserID
	LastReadMessageID *uuid.UUID
	CustomName        *string
	CreatedAt         time.Time
	ChannelType       ChannelType
	ID                uuid.UUID
	UnreadCount       int32
}

// TabletopEventCard represents non-explicit tabletop RPG event card metadata
// encrypted alongside TABLETOP_EVENT_CARD messages.
type TabletopEventCard struct {
	GroupID    *uuid.GroupID `json:"group_id,omitempty"`
	D20Roll    *int32        `json:"d20_roll,omitempty"`
	EventCode  string        `json:"event_code"`
	Summary    string        `json:"summary"`
	D20Outcome string        `json:"d20_outcome,omitempty"`
}

// ChatMessage represents a decrypted chat message row in chat.messages.
type ChatMessage struct {
	WorldServerID *uuid.UUID
	GroupID       *uuid.GroupID
	ClientMsgID   *uuid.UUID
	TabletopCard  *TabletopEventCard
	SentAt        time.Time
	ChannelType   ChannelType
	MessageKind   MessageKind
	Body          string
	ID            uuid.UUID
	ChannelID     uuid.UUID
	SenderUserID  uuid.UserID
	BodyCharLen   int32
	IsRedacted    bool
}

// UserBlockRecord represents an entry in chat.user_blocks.
type UserBlockRecord struct {
	CreatedAt     time.Time
	Scope         BlockScope
	BlockerUserID uuid.UserID
	BlockedUserID uuid.UserID
}

// ModerationLogRecord represents a sanitized immutable entry in chat.moderation_logs.
type ModerationLogRecord struct {
	TargetUserID    *uuid.UserID
	TargetMessageID *uuid.UUID
	OccurredAt      time.Time
	Action          ModerationAction
	Reason          string
	ServiceVersion  string
	ID              uuid.UUID
	ChannelID       uuid.UUID
	ActorUserID     uuid.UserID
}

// UserWorldPreference represents a row in chat.user_world_preferences.
type UserWorldPreference struct {
	SwitchedAt    time.Time
	UpdatedAt     time.Time
	UserID        uuid.UserID
	WorldServerID uuid.UUID
}

// OutboxEvent represents a decrypted row persisted in chat.outbox_events for
// asynchronous relay onto NATS JetStream (CHAT_WORLD, CHAT_GROUP, or CHAT_DM).
type OutboxEvent struct {
	Headers     map[string]string
	CreatedAt   time.Time
	EventType   string
	Subject     string
	Payload     []byte
	ID          uuid.UUID
	AggregateID uuid.UUID
}

// ExportWorldPreference captures the data subject's saved World Server choice
// for GDPR Art. 15/20 export (ADR-0025).
type ExportWorldPreference struct {
	SwitchedAt      time.Time `json:"switched_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	WorldServerID   string    `json:"world_server_id"`
	WorldServerSlug string    `json:"world_server_slug,omitempty"`
}

// ExportUserBlock captures a block or mute created by the data subject.
type ExportUserBlock struct {
	CreatedAt     time.Time  `json:"created_at"`
	BlockedUserID string     `json:"blocked_user_id"`
	Scope         BlockScope `json:"scope"`
}

// ExportReadMarker captures a channel read cursor belonging strictly to the data subject.
type ExportReadMarker struct {
	UpdatedAt         time.Time `json:"updated_at"`
	ChannelID         string    `json:"channel_id"`
	LastReadMessageID string    `json:"last_read_message_id"`
}

// ExportSentMessage captures a decrypted message sent strictly by the data subject
// (never including messages sent by other users per GDPR Art. 15(4)).
type ExportSentMessage struct {
	TabletopCard  *TabletopEventCard `json:"tabletop_card,omitempty"`
	SentAt        time.Time          `json:"sent_at"`
	MessageID     string             `json:"message_id"`
	ChannelID     string             `json:"channel_id"`
	ChannelType   ChannelType        `json:"channel_type"`
	WorldServerID string             `json:"world_server_id,omitempty"`
	GroupID       string             `json:"group_id,omitempty"`
	PeerUserID    string             `json:"peer_user_id,omitempty"`
	MessageKind   MessageKind        `json:"message_kind"`
	Body          string             `json:"body"`
	BodyCharLen   int32              `json:"body_char_len"`
	IsRedacted    bool               `json:"is_redacted"`
}

// UserDataExport holds the complete GDPR Art. 15/20 chat-service export section
// for a single data subject, excluding third-party messages and moderation reports.
type UserDataExport struct {
	WorldPreference *ExportWorldPreference `json:"world_preference,omitempty"`
	ExportedAt      time.Time              `json:"exported_at"`
	SchemaVersion   string                 `json:"schema_version"`
	Service         string                 `json:"service"`
	UserID          string                 `json:"user_id"`
	UserBlocks      []ExportUserBlock      `json:"user_blocks,omitempty"`
	ReadMarkers     []ExportReadMarker     `json:"read_markers,omitempty"`
	SentMessages    []ExportSentMessage    `json:"sent_messages,omitempty"`
}

// HasAnyData reports whether the export contains at least one user-owned record.
func (e UserDataExport) HasAnyData() bool {
	return e.WorldPreference != nil ||
		len(e.UserBlocks) > 0 ||
		len(e.ReadMarkers) > 0 ||
		len(e.SentMessages) > 0
}

// ErasureResult summarizes rows redacted or deleted for a user during GDPR
// Art. 17 completion handling in chat-service (ADR-0025).
type ErasureResult struct {
	RedactedMessageCount   int32
	DeletedPreferenceCount int32
	DeletedBlockCount      int32
	DeletedReadMarkerCount int32
}
