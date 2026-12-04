// SPDX-License-Identifier: BSD-3-Clause

package logging

import (
	"context"

	"github.com/ladrost/princesspink/libs/uuid"
)

// Unexported zero-sized key structs prevent context.Value key collisions across
// packages without allocating heap memory.
type (
	correlationIDKey struct{}
	userIDKey        struct{}
	groupIDKey       struct{}
	characterIDKey   struct{}
	worldServerIDKey struct{}
)

// DomainContext groups optional PrincessPink correlation and entity identifiers
// for bulk attachment via [WithDomainContext]. Nil/zero-value identifiers are
// ignored so callers only populate fields available in the current scope.
type DomainContext struct {
	// CorrelationID links HTTP, gRPC, NATS, and audit records across a workflow.
	CorrelationID uuid.CorrelationID

	// UserID identifies the authenticated non-PII user account (logged as user_uuid).
	UserID uuid.UserID

	// GroupID identifies the active RPG campaign Group (logged as group_id).
	GroupID uuid.GroupID

	// CharacterID identifies the target Character entity (logged as character_uuid).
	CharacterID uuid.CharacterID

	// WorldServerID identifies the active World Chat server (logged as world_server_id).
	WorldServerID uuid.WorldServerID
}

// WithCorrelationID returns a derived context carrying id so [ContextHandler]
// automatically emits [FieldCorrelationID] ("correlation_id") on every *Context
// log call. If ctx is nil, [context.Background] is used. If id is nil (zero
// value), ctx is returned unchanged so nil UUIDs are never logged.
func WithCorrelationID(ctx context.Context, id uuid.CorrelationID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id.IsNil() {
		return ctx
	}
	return context.WithValue(ctx, correlationIDKey{}, id)
}

// CorrelationIDFromContext extracts the [uuid.CorrelationID] stored by
// [WithCorrelationID]. It returns (zero, false) if ctx is nil or carries no
// valid non-nil correlation ID.
func CorrelationIDFromContext(ctx context.Context) (uuid.CorrelationID, bool) {
	if ctx == nil {
		return uuid.CorrelationID{}, false
	}
	id, ok := ctx.Value(correlationIDKey{}).(uuid.CorrelationID)
	if !ok || id.IsNil() {
		return uuid.CorrelationID{}, false
	}
	return id, true
}

// WithUserID returns a derived context carrying the non-PII user identifier so
// [ContextHandler] automatically emits [FieldUserUUID] ("user_uuid") on every
// *Context log call. If ctx is nil, [context.Background] is used. If id is nil,
// ctx is returned unchanged.
func WithUserID(ctx context.Context, id uuid.UserID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id.IsNil() {
		return ctx
	}
	return context.WithValue(ctx, userIDKey{}, id)
}

// UserIDFromContext extracts the [uuid.UserID] stored by [WithUserID]. It
// returns (zero, false) if ctx is nil or carries no valid non-nil user ID.
func UserIDFromContext(ctx context.Context) (uuid.UserID, bool) {
	if ctx == nil {
		return uuid.UserID{}, false
	}
	id, ok := ctx.Value(userIDKey{}).(uuid.UserID)
	if !ok || id.IsNil() {
		return uuid.UserID{}, false
	}
	return id, true
}

// WithGroupID returns a derived context carrying id so [ContextHandler]
// automatically emits [FieldGroupID] ("group_id") on every *Context log call.
// If ctx is nil, [context.Background] is used. If id is nil, ctx is returned
// unchanged.
func WithGroupID(ctx context.Context, id uuid.GroupID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id.IsNil() {
		return ctx
	}
	return context.WithValue(ctx, groupIDKey{}, id)
}

// GroupIDFromContext extracts the [uuid.GroupID] stored by [WithGroupID]. It
// returns (zero, false) if ctx is nil or carries no valid non-nil group ID.
func GroupIDFromContext(ctx context.Context) (uuid.GroupID, bool) {
	if ctx == nil {
		return uuid.GroupID{}, false
	}
	id, ok := ctx.Value(groupIDKey{}).(uuid.GroupID)
	if !ok || id.IsNil() {
		return uuid.GroupID{}, false
	}
	return id, true
}

// WithCharacterID returns a derived context carrying id so [ContextHandler]
// automatically emits [FieldCharacterUUID] ("character_uuid") on every *Context
// log call. If ctx is nil, [context.Background] is used. If id is nil, ctx is
// returned unchanged.
func WithCharacterID(ctx context.Context, id uuid.CharacterID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id.IsNil() {
		return ctx
	}
	return context.WithValue(ctx, characterIDKey{}, id)
}

// CharacterIDFromContext extracts the [uuid.CharacterID] stored by
// [WithCharacterID]. It returns (zero, false) if ctx is nil or carries no valid
// non-nil character ID.
func CharacterIDFromContext(ctx context.Context) (uuid.CharacterID, bool) {
	if ctx == nil {
		return uuid.CharacterID{}, false
	}
	id, ok := ctx.Value(characterIDKey{}).(uuid.CharacterID)
	if !ok || id.IsNil() {
		return uuid.CharacterID{}, false
	}
	return id, true
}

// WithWorldServerID returns a derived context carrying id so [ContextHandler]
// automatically emits [FieldWorldServerID] ("world_server_id") on every
// *Context log call. If ctx is nil, [context.Background] is used. If id is nil,
// ctx is returned unchanged.
func WithWorldServerID(ctx context.Context, id uuid.WorldServerID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if id.IsNil() {
		return ctx
	}
	return context.WithValue(ctx, worldServerIDKey{}, id)
}

// WorldServerIDFromContext extracts the [uuid.WorldServerID] stored by
// [WithWorldServerID]. It returns (zero, false) if ctx is nil or carries no
// valid non-nil world server ID.
func WorldServerIDFromContext(ctx context.Context) (uuid.WorldServerID, bool) {
	if ctx == nil {
		return uuid.WorldServerID{}, false
	}
	id, ok := ctx.Value(worldServerIDKey{}).(uuid.WorldServerID)
	if !ok || id.IsNil() {
		return uuid.WorldServerID{}, false
	}
	return id, true
}

// WithDomainContext attaches all non-nil identifiers in dc to ctx in a single
// helper call. If ctx is nil, [context.Background] is used.
func WithDomainContext(ctx context.Context, dc DomainContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = WithCorrelationID(ctx, dc.CorrelationID)
	ctx = WithUserID(ctx, dc.UserID)
	ctx = WithGroupID(ctx, dc.GroupID)
	ctx = WithCharacterID(ctx, dc.CharacterID)
	ctx = WithWorldServerID(ctx, dc.WorldServerID)
	return ctx
}

// DomainContextFromContext extracts all non-nil correlation and domain entity
// identifiers stored in ctx into a [DomainContext]. Identifiers absent from ctx
// remain zero-valued.
func DomainContextFromContext(ctx context.Context) DomainContext {
	corrID, _ := CorrelationIDFromContext(ctx)
	userID, _ := UserIDFromContext(ctx)
	groupID, _ := GroupIDFromContext(ctx)
	charID, _ := CharacterIDFromContext(ctx)
	worldID, _ := WorldServerIDFromContext(ctx)
	return DomainContext{
		CorrelationID: corrID,
		UserID:        userID,
		GroupID:       groupID,
		CharacterID:   charID,
		WorldServerID: worldID,
	}
}
