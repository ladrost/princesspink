// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
)

type fakeAuthorizer struct {
	roles         map[uuid.UserID]domain.Role
	banned        map[uuid.UserID]bool
	groupMembers  map[uuid.GroupID]map[uuid.UserID]bool
	groupGMs      map[uuid.GroupID]uuid.UserID
	groupStatuses map[uuid.GroupID]domain.GroupStatus
}

func newFakeAuthorizer() *fakeAuthorizer {
	return &fakeAuthorizer{
		roles:         make(map[uuid.UserID]domain.Role),
		banned:        make(map[uuid.UserID]bool),
		groupMembers:  make(map[uuid.GroupID]map[uuid.UserID]bool),
		groupGMs:      make(map[uuid.GroupID]uuid.UserID),
		groupStatuses: make(map[uuid.GroupID]domain.GroupStatus),
	}
}

func (a *fakeAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.GroupID,
	_ *uuid.UUID,
	requireMFA bool,
) (service.AuthorizationDecision, error) {
	if a.banned[actor.UserID] {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}
	role := a.roles[actor.UserID]
	if role != domain.RolePlayer && role != domain.RoleGameMaster {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}
	if requireMFA && !actor.MFAVerified {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}

	var gsPtr *domain.GroupStatus
	if groupID != nil {
		if gs, ok := a.groupStatuses[*groupID]; ok {
			gsPtr = &gs
		}
		switch action {
		case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP:
			if a.groupGMs[*groupID] != actor.UserID {
				return service.AuthorizationDecision{}, domain.ErrPermissionDenied
			}
		case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE:
			if a.groupGMs[*groupID] != actor.UserID && !a.groupMembers[*groupID][actor.UserID] {
				return service.AuthorizationDecision{}, domain.ErrPermissionDenied
			}
		}
	}
	return service.AuthorizationDecision{Role: role, GroupStatus: gsPtr}, nil
}

func (a *fakeAuthorizer) ListAccessibleGroupIDs(_ context.Context, actor domain.Actor) ([]uuid.GroupID, error) {
	var out []uuid.GroupID
	for gid, gm := range a.groupGMs {
		if gm == actor.UserID {
			out = append(out, gid)
			continue
		}
		if a.groupMembers[gid][actor.UserID] {
			out = append(out, gid)
		}
	}
	return out, nil
}

type fakeWorldDir struct {
	servers map[uuid.UUID]domain.WorldServer
	recID   uuid.UUID
	deltas  map[uuid.UUID]int32
}

func (d *fakeWorldDir) GetWorldServer(_ context.Context, id uuid.UUID, _ uuid.CorrelationID) (domain.WorldServer, error) {
	srv, ok := d.servers[id]
	if !ok {
		return domain.WorldServer{}, domain.ErrNotFound
	}
	return srv, nil
}

func (d *fakeWorldDir) RecommendWorldServer(_ context.Context, _ uuid.UserID, _ uuid.CorrelationID) (domain.WorldServer, error) {
	srv, ok := d.servers[d.recID]
	if !ok {
		return domain.WorldServer{}, domain.ErrFailedPrecondition
	}
	return srv, nil
}

func (d *fakeWorldDir) AdjustOccupancy(_ context.Context, id uuid.UUID, delta int32, _ uuid.CorrelationID) error {
	if d.deltas == nil {
		d.deltas = make(map[uuid.UUID]int32)
	}
	d.deltas[id] += delta
	return nil
}

type fakeChatStore struct {
	channels    map[uuid.UUID]domain.ChatChannel
	messages    map[uuid.UUID][]domain.ChatMessage
	prefs       map[uuid.UserID]domain.UserWorldPreference
	blocks      map[uuid.UserID]map[uuid.UserID]domain.UserBlockRecord
	readMarkers map[uuid.UserID]map[uuid.UUID]uuid.UUID
	modLogs     []domain.ModerationLogRecord
	outbox      []domain.OutboxEvent
	muted       map[uuid.UUID]map[uuid.UserID]bool
}

func newFakeChatStore() *fakeChatStore {
	return &fakeChatStore{
		channels:    make(map[uuid.UUID]domain.ChatChannel),
		messages:    make(map[uuid.UUID][]domain.ChatMessage),
		prefs:       make(map[uuid.UserID]domain.UserWorldPreference),
		blocks:      make(map[uuid.UserID]map[uuid.UserID]domain.UserBlockRecord),
		readMarkers: make(map[uuid.UserID]map[uuid.UUID]uuid.UUID),
		muted:       make(map[uuid.UUID]map[uuid.UserID]bool),
	}
}

func (s *fakeChatStore) GetChannelByID(_ context.Context, id uuid.UUID) (domain.ChatChannel, error) {
	ch, ok := s.channels[id]
	if !ok {
		return domain.ChatChannel{}, domain.ErrNotFound
	}
	return ch, nil
}

func (s *fakeChatStore) GetChannelByWorldServerID(_ context.Context, worldID uuid.UUID) (domain.ChatChannel, error) {
	for _, ch := range s.channels {
		if ch.ChannelType == domain.ChannelTypeGlobal && ch.WorldServerID != nil && *ch.WorldServerID == worldID {
			return ch, nil
		}
	}
	return domain.ChatChannel{}, domain.ErrNotFound
}

func (s *fakeChatStore) GetChannelByGroupID(_ context.Context, groupID uuid.GroupID) (domain.ChatChannel, error) {
	for _, ch := range s.channels {
		if ch.ChannelType == domain.ChannelTypeGroup && ch.GroupID != nil && *ch.GroupID == groupID {
			return ch, nil
		}
	}
	return domain.ChatChannel{}, domain.ErrNotFound
}

func (s *fakeChatStore) GetChannelByDMPair(_ context.Context, lowID, highID uuid.UserID) (domain.ChatChannel, error) {
	for _, ch := range s.channels {
		if ch.ChannelType == domain.ChannelTypeDirect && ch.DMUserLowID != nil && ch.DMUserHighID != nil && *ch.DMUserLowID == lowID && *ch.DMUserHighID == highID {
			return ch, nil
		}
	}
	return domain.ChatChannel{}, domain.ErrNotFound
}

func (s *fakeChatStore) SendMessage(_ context.Context, p repository.SendMessageParams, buildOutbox repository.OutboxEventBuilder) (repository.SendMessageResult, error) {
	var ch domain.ChatChannel
	switch {
	case p.TargetChannelID != nil:
		existing, ok := s.channels[*p.TargetChannelID]
		if !ok {
			return repository.SendMessageResult{}, domain.ErrNotFound
		}
		ch = existing
	case p.ChannelType == domain.ChannelTypeGroup:
		existing, err := s.GetChannelByGroupID(context.Background(), *p.GroupID)
		if err == nil {
			ch = existing
		} else {
			ch = domain.ChatChannel{ID: uuid.MustNew(), ChannelType: domain.ChannelTypeGroup, GroupID: p.GroupID, CreatedAt: p.SentAt}
			s.channels[ch.ID] = ch
		}
	case p.ChannelType == domain.ChannelTypeDirect:
		low, high, pairErr := domain.CanonicalDMPair(p.SenderUserID, *p.RecipientUserID)
		if pairErr != nil {
			return repository.SendMessageResult{}, pairErr
		}
		existing, err := s.GetChannelByDMPair(context.Background(), low, high)
		if err == nil {
			ch = existing
		} else {
			ch = domain.ChatChannel{ID: uuid.MustNew(), ChannelType: domain.ChannelTypeDirect, DMUserLowID: &low, DMUserHighID: &high, CreatedAt: p.SentAt}
			s.channels[ch.ID] = ch
		}
	}

	if ch.ChannelType == domain.ChannelTypeGroup && !p.BypassGroupMute && s.muted[ch.ID][p.SenderUserID] {
		return repository.SendMessageResult{}, domain.ErrPermissionDenied
	}

	if p.ClientMsgID != nil {
		for _, m := range s.messages[ch.ID] {
			if m.SenderUserID == p.SenderUserID && m.ClientMsgID != nil && *m.ClientMsgID == *p.ClientMsgID {
				return repository.SendMessageResult{Channel: ch, Message: m, Deduplicated: true}, nil
			}
		}
	}

	msg := domain.ChatMessage{
		ID:            uuid.MustNew(),
		ChannelID:     ch.ID,
		ChannelType:   ch.ChannelType,
		WorldServerID: ch.WorldServerID,
		GroupID:       ch.GroupID,
		SenderUserID:  p.SenderUserID,
		ClientMsgID:   p.ClientMsgID,
		MessageKind:   p.MessageKind,
		Body:          p.Body,
		TabletopCard:  p.TabletopCard,
		BodyCharLen:   p.BodyCharLen,
		SentAt:        p.SentAt,
	}
	s.messages[ch.ID] = append(s.messages[ch.ID], msg)
	if buildOutbox != nil {
		ev, err := buildOutbox(ch, msg)
		if err != nil {
			return repository.SendMessageResult{}, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return repository.SendMessageResult{Channel: ch, Message: msg}, nil
}

func (s *fakeChatStore) FetchChannelHistory(_ context.Context, ch domain.ChatChannel, viewerUserID uuid.UserID, beforeMsgID, afterMsgID *uuid.UUID, limit int) ([]domain.ChatMessage, bool, error) {
	var out []domain.ChatMessage
	for _, m := range s.messages[ch.ID] {
		if _, blocked := s.blocks[viewerUserID][m.SenderUserID]; blocked {
			continue
		}
		if beforeMsgID != nil && m.ID.String() >= beforeMsgID.String() {
			continue
		}
		if afterMsgID != nil && m.ID.String() <= afterMsgID.String() {
			continue
		}
		out = append(out, m)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[len(out)-limit:]
	}
	return out, hasMore, nil
}

func (s *fakeChatStore) ListUserChannels(_ context.Context, viewerUserID uuid.UserID, filter *domain.ChannelType, allowedGroupIDs []uuid.GroupID, _ *uuid.UUID, pageSize int) ([]domain.ChatChannel, *uuid.UUID, bool, error) {
	allowed := make(map[uuid.GroupID]bool, len(allowedGroupIDs))
	for _, gid := range allowedGroupIDs {
		allowed[gid] = true
	}
	out := make([]domain.ChatChannel, 0, len(s.channels))
	for _, ch := range s.channels {
		if filter != nil && ch.ChannelType != *filter {
			continue
		}
		switch ch.ChannelType {
		case domain.ChannelTypeGroup:
			if ch.GroupID == nil || !allowed[*ch.GroupID] {
				continue
			}
		case domain.ChannelTypeDirect:
			if ch.DMUserLowID == nil || ch.DMUserHighID == nil || (*ch.DMUserLowID != viewerUserID && *ch.DMUserHighID != viewerUserID) {
				continue
			}
		}
		if lr, ok := s.readMarkers[viewerUserID][ch.ID]; ok {
			ch.LastReadMessageID = &lr
		}
		out = append(out, ch)
	}
	if pageSize > 0 && len(out) > pageSize {
		next := out[pageSize-1].ID
		return out[:pageSize], &next, true, nil
	}
	return out, nil, false, nil
}

func (s *fakeChatStore) MarkChannelRead(_ context.Context, userID uuid.UserID, channelID, msgID uuid.UUID, now time.Time) (uuid.UUID, time.Time, error) {
	found := false
	for _, m := range s.messages[channelID] {
		if m.ID == msgID {
			found = true
			break
		}
	}
	if !found {
		return uuid.Nil, time.Time{}, domain.ErrNotFound
	}
	if s.readMarkers[userID] == nil {
		s.readMarkers[userID] = make(map[uuid.UUID]uuid.UUID)
	}
	s.readMarkers[userID][channelID] = msgID
	return msgID, now, nil
}

func (s *fakeChatStore) GetUserWorldPreference(_ context.Context, userID uuid.UserID) (domain.UserWorldPreference, bool, error) {
	pref, ok := s.prefs[userID]
	return pref, ok, nil
}

func (s *fakeChatStore) InitOrRepairWorldPreference(_ context.Context, userID uuid.UserID, worldID uuid.UUID, initialSwitchedAt, now time.Time) (domain.UserWorldPreference, bool, error) {
	if cur, ok := s.prefs[userID]; ok {
		if cur.WorldServerID == worldID {
			return cur, false, nil
		}
		cur.WorldServerID = worldID
		cur.UpdatedAt = now
		s.prefs[userID] = cur
		return cur, true, nil
	}
	pref := domain.UserWorldPreference{UserID: userID, WorldServerID: worldID, SwitchedAt: initialSwitchedAt, UpdatedAt: now}
	s.prefs[userID] = pref
	return pref, true, nil
}

func (s *fakeChatStore) SwitchWorldPreference(_ context.Context, userID uuid.UserID, targetWorldID uuid.UUID, cooldown time.Duration, now time.Time, buildOutbox func(*uuid.UUID, time.Time) (domain.OutboxEvent, error)) (repository.SwitchWorldResult, error) {
	cur, ok := s.prefs[userID]
	if ok && cur.WorldServerID == targetWorldID {
		prev := cur.WorldServerID
		return repository.SwitchWorldResult{PreviousWorldServerID: &prev, Preference: cur, Changed: false}, nil
	}
	if ok && cooldown > 0 && now.Sub(cur.SwitchedAt) < cooldown {
		return repository.SwitchWorldResult{}, domain.ErrRateLimited
	}
	var prevPtr *uuid.UUID
	if ok {
		prev := cur.WorldServerID
		prevPtr = &prev
	}
	next := domain.UserWorldPreference{UserID: userID, WorldServerID: targetWorldID, SwitchedAt: now, UpdatedAt: now}
	s.prefs[userID] = next
	if buildOutbox != nil {
		ev, err := buildOutbox(prevPtr, now)
		if err != nil {
			return repository.SwitchWorldResult{}, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return repository.SwitchWorldResult{PreviousWorldServerID: prevPtr, Preference: next, Changed: true}, nil
}

func (s *fakeChatStore) UpsertUserBlock(_ context.Context, blockerID, blockedID uuid.UserID, scope domain.BlockScope, now time.Time, buildOutbox func(domain.UserBlockRecord) (domain.OutboxEvent, error)) (domain.UserBlockRecord, error) {
	if s.blocks[blockerID] == nil {
		s.blocks[blockerID] = make(map[uuid.UserID]domain.UserBlockRecord)
	}
	rec := domain.UserBlockRecord{BlockerUserID: blockerID, BlockedUserID: blockedID, Scope: scope, CreatedAt: now}
	s.blocks[blockerID][blockedID] = rec
	if buildOutbox != nil {
		ev, err := buildOutbox(rec)
		if err != nil {
			return domain.UserBlockRecord{}, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return rec, nil
}

func (s *fakeChatStore) DeleteUserBlock(_ context.Context, blockerID, blockedID uuid.UserID, buildOutbox func() (domain.OutboxEvent, error)) (bool, error) {
	if _, ok := s.blocks[blockerID][blockedID]; !ok {
		return false, nil
	}
	delete(s.blocks[blockerID], blockedID)
	if buildOutbox != nil {
		ev, err := buildOutbox()
		if err != nil {
			return false, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return true, nil
}

func (s *fakeChatStore) ListBlockedUsers(_ context.Context, blockerID uuid.UserID, _ *uuid.UUID, _ int) ([]domain.UserBlockRecord, *uuid.UUID, bool, error) {
	var out []domain.UserBlockRecord
	for _, rec := range s.blocks[blockerID] {
		out = append(out, rec)
	}
	return out, nil, false, nil
}

func (s *fakeChatStore) CheckUsersBlocked(_ context.Context, userA, userB uuid.UserID) (bool, bool, error) {
	aBlk := s.blocks[userA][userB].Scope == domain.BlockScopeBlock
	bBlk := s.blocks[userB][userA].Scope == domain.BlockScopeBlock
	return aBlk, bBlk, nil
}

func (s *fakeChatStore) RedactMessageAndLog(_ context.Context, p repository.RedactMessageParams, buildOutbox func(domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error) {
	msgs := s.messages[p.ChannelID]
	for i := range msgs {
		if msgs[i].ID == p.MessageID {
			msgs[i].Body = domain.RedactedBodyPlaceholder
			msgs[i].BodyCharLen = int32(len(domain.RedactedBodyPlaceholder))
			msgs[i].IsRedacted = true
			target := msgs[i].SenderUserID
			rec := domain.ModerationLogRecord{
				ID:              uuid.MustNew(),
				ChannelID:       p.ChannelID,
				TargetMessageID: &p.MessageID,
				ActorUserID:     p.ActorUserID,
				TargetUserID:    &target,
				Action:          domain.ModerationActionRedactMessage,
				Reason:          p.Reason,
				ServiceVersion:  p.ServiceVersion,
				OccurredAt:      p.Now,
			}
			s.modLogs = append(s.modLogs, rec)
			if buildOutbox != nil {
				ev, err := buildOutbox(rec)
				if err != nil {
					return domain.ModerationLogRecord{}, err
				}
				s.outbox = append(s.outbox, ev)
			}
			return rec, nil
		}
	}
	return domain.ModerationLogRecord{}, domain.ErrNotFound
}

func (s *fakeChatStore) RecordModerationLog(_ context.Context, p repository.RecordModerationParams, buildOutbox func(domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error) {
	if p.Action == domain.ModerationActionMuteInGroup && p.TargetUserID != nil {
		if s.muted[p.ChannelID] == nil {
			s.muted[p.ChannelID] = make(map[uuid.UserID]bool)
		}
		s.muted[p.ChannelID][*p.TargetUserID] = true
	}
	rec := domain.ModerationLogRecord{
		ID:              uuid.MustNew(),
		ChannelID:       p.ChannelID,
		TargetMessageID: p.MessageID,
		ActorUserID:     p.ActorUserID,
		TargetUserID:    p.TargetUserID,
		Action:          p.Action,
		Reason:          p.Reason,
		ServiceVersion:  p.ServiceVersion,
		OccurredAt:      p.Now,
	}
	s.modLogs = append(s.modLogs, rec)
	if buildOutbox != nil {
		ev, err := buildOutbox(rec)
		if err != nil {
			return domain.ModerationLogRecord{}, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return rec, nil
}

func (s *fakeChatStore) CollectUserDataExport(_ context.Context, userID uuid.UserID, now time.Time) (domain.UserDataExport, error) {
	out := domain.UserDataExport{
		SchemaVersion: "2026-12-18",
		Service:       "chat-service",
		UserID:        userID.String(),
		ExportedAt:    now,
	}
	if pref, ok := s.prefs[userID]; ok {
		out.WorldPreference = &domain.ExportWorldPreference{
			WorldServerID: pref.WorldServerID.String(),
			SwitchedAt:    pref.SwitchedAt,
			UpdatedAt:     pref.UpdatedAt,
		}
	}
	for _, blk := range s.blocks[userID] {
		out.UserBlocks = append(out.UserBlocks, domain.ExportUserBlock{
			BlockedUserID: blk.BlockedUserID.String(),
			Scope:         blk.Scope,
			CreatedAt:     blk.CreatedAt,
		})
	}
	for chID, msgs := range s.messages {
		for _, m := range msgs {
			if m.SenderUserID == userID {
				out.SentMessages = append(out.SentMessages, domain.ExportSentMessage{
					MessageID:   m.ID.String(),
					ChannelID:   chID.String(),
					ChannelType: m.ChannelType,
					MessageKind: m.MessageKind,
					Body:        m.Body,
					BodyCharLen: m.BodyCharLen,
					IsRedacted:  m.IsRedacted,
					SentAt:      m.SentAt,
				})
			}
		}
	}
	return out, nil
}

func (s *fakeChatStore) ApplyUserErasure(_ context.Context, userID uuid.UserID, buildOutbox func(domain.ErasureResult) (domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	var res domain.ErasureResult
	for chID, msgs := range s.messages {
		for i := range msgs {
			if msgs[i].SenderUserID == userID && msgs[i].Body != domain.ErasedBodyPlaceholder {
				msgs[i].Body = domain.ErasedBodyPlaceholder
				msgs[i].TabletopCard = nil
				msgs[i].BodyCharLen = int32(len(domain.ErasedBodyPlaceholder))
				msgs[i].IsRedacted = true
				res.RedactedMessageCount++
			}
		}
		s.messages[chID] = msgs
	}
	if _, ok := s.prefs[userID]; ok {
		delete(s.prefs, userID)
		res.DeletedPreferenceCount = 1
	}
	if cnt := len(s.blocks[userID]); cnt > 0 {
		delete(s.blocks, userID)
		res.DeletedBlockCount = int32(min(cnt, 0x7fffffff))
	}
	if buildOutbox != nil {
		ev, err := buildOutbox(res)
		if err != nil {
			return domain.ErasureResult{}, err
		}
		s.outbox = append(s.outbox, ev)
	}
	return res, nil
}

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

type fakeNotifier struct {
	count atomic.Int32
}

func (n *fakeNotifier) Notify() { n.count.Add(1) }

type fakeGdprAck struct {
	acks []uuid.UUID
	err  error
}

func (a *fakeGdprAck) RecordErasureAck(_ context.Context, reqID, _ uuid.UUID, _ string, _ uuid.CorrelationID) error {
	if a.err != nil {
		return a.err
	}
	a.acks = append(a.acks, reqID)
	return nil
}

func mustUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	return id
}

func mustGroupID(t *testing.T) uuid.GroupID {
	t.Helper()
	id, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	return id
}

func mustCorrID(t *testing.T) uuid.CorrelationID {
	t.Helper()
	id, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	return id
}

func TestChatServiceWorldGroupDMBlocksModerationAndGDPR(t *testing.T) {
	t.Parallel()

	p1 := mustUserID(t)
	p2 := mustUserID(t)
	gm := mustUserID(t)
	sci := mustUserID(t)
	admin := mustUserID(t)
	banned := mustUserID(t)

	gid := mustGroupID(t)
	archivedGID := mustGroupID(t)
	w1ID := uuid.MustNew()
	w2ID := uuid.MustNew()
	wFullID := uuid.MustNew()
	gCh1ID := uuid.MustNew()
	gCh2ID := uuid.MustNew()
	gArchChID := uuid.MustNew()

	authz := newFakeAuthorizer()
	authz.roles[p1] = domain.RolePlayer
	authz.roles[p2] = domain.RolePlayer
	authz.roles[gm] = domain.RoleGameMaster
	authz.roles[sci] = domain.RoleScientist
	authz.roles[admin] = domain.RoleSystemAdmin
	authz.roles[banned] = domain.RolePlayer
	authz.banned[banned] = true

	authz.groupGMs[gid] = gm
	authz.groupMembers[gid] = map[uuid.UserID]bool{p1: true}
	authz.groupStatuses[gid] = domain.GroupStatusActive
	authz.groupGMs[archivedGID] = gm
	authz.groupStatuses[archivedGID] = domain.GroupStatusArchived

	worldDir := &fakeWorldDir{
		recID: w1ID,
		servers: map[uuid.UUID]domain.WorldServer{
			w1ID:    {ID: w1ID, Slug: "world-1", Status: domain.WorldServerStatusOnline, MaxCapacity: 100, ActiveOccupancy: 10, GlobalChannelID: &gCh1ID},
			w2ID:    {ID: w2ID, Slug: "world-2", Status: domain.WorldServerStatusHighLoad, MaxCapacity: 100, ActiveOccupancy: 75, GlobalChannelID: &gCh2ID},
			wFullID: {ID: wFullID, Slug: "world-full", Status: domain.WorldServerStatusFull, MaxCapacity: 100, ActiveOccupancy: 100},
		},
	}

	store := newFakeChatStore()
	store.channels[gCh1ID] = domain.ChatChannel{ID: gCh1ID, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &w1ID}
	store.channels[gCh2ID] = domain.ChatChannel{ID: gCh2ID, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &w2ID}
	store.channels[gArchChID] = domain.ChatChannel{ID: gArchChID, ChannelType: domain.ChannelTypeGroup, GroupID: &archivedGID}

	clk := &fakeClock{now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	notifier := &fakeNotifier{}
	rt, err := telemetry.Init(t.Context(), telemetry.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{GRPCPort: 50051, AdminPort: 9090, ShutdownTimeout: time.Second},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry shutdown: %v", shutErr)
		}
	}()

	cfg := svccfg.Config{
		ChatPolicy: svccfg.ChatPolicyConfig{
			WorldSwitchCooldown: 30 * time.Second,
			MessageRateLimit:    20,
			MessageRateWindow:   10 * time.Second,
		},
		Upstreams: svccfg.UpstreamClientsConfig{CallTimeout: time.Second},
	}
	svc, err := service.NewChatService(service.ChatServiceDeps{
		Config:         cfg,
		Store:          store,
		Authorizer:     authz,
		GroupReader:    authz,
		WorldDir:       worldDir,
		Outbox:         notifier,
		Clock:          clk,
		Telemetry:      rt,
		ServiceVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("NewChatService: %v", err)
	}

	// 1. Role denials: SCIENTIST, SYSTEM_ADMIN, and BANNED users denied unconditionally.
	for _, denied := range []domain.Actor{
		{UserID: sci, Role: domain.RoleScientist},
		{UserID: admin, Role: domain.RoleSystemAdmin},
		{UserID: banned, Role: domain.RolePlayer},
	} {
		if _, getErr := svc.GetActiveWorldServer(t.Context(), denied); !errors.Is(getErr, domain.ErrPermissionDenied) {
			t.Fatalf("expected ErrPermissionDenied for %s, got %v", denied.UserID, getErr)
		}
	}

	// 2. GetActiveWorldServer & live SwitchWorldServer with cooldown.
	activeOut, err := svc.GetActiveWorldServer(t.Context(), domain.Actor{UserID: p1, Role: domain.RolePlayer})
	if err != nil {
		t.Fatalf("GetActiveWorldServer unexpected error: %v", err)
	}
	if activeOut.WorldServer.ID != w1ID {
		t.Fatalf("GetActiveWorldServer = %s, want %s", activeOut.WorldServer.ID, w1ID)
	}
	clk.now = clk.now.Add(40 * time.Second)
	swOut, err := svc.SwitchWorldServer(t.Context(), service.SwitchWorldServerInput{
		Actor:               domain.Actor{UserID: p1, Role: domain.RolePlayer},
		TargetWorldServerID: w2ID,
		HistoryLimit:        10,
	})
	if err != nil || swOut.WorldServer.ID != w2ID {
		t.Fatalf("SwitchWorldServer = (%+v, %v), want %s", swOut, err, w2ID)
	}
	// Immediate hop rejected by anti-hopping cooldown.
	if _, swErr := svc.SwitchWorldServer(t.Context(), service.SwitchWorldServerInput{
		Actor:               domain.Actor{UserID: p1, Role: domain.RolePlayer},
		TargetWorldServerID: w1ID,
	}); !errors.Is(swErr, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on rapid world switch, got %v", swErr)
	}
	// FULL world server rejected.
	clk.now = clk.now.Add(40 * time.Second)
	if _, swErr := svc.SwitchWorldServer(t.Context(), service.SwitchWorldServerInput{
		Actor:               domain.Actor{UserID: p1, Role: domain.RolePlayer},
		TargetWorldServerID: wFullID,
	}); !errors.Is(swErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on FULL server switch, got %v", swErr)
	}

	// 3. Group isolation & archived Group guard.
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p2, Role: domain.RolePlayer},
		ChannelType: domain.ChannelTypeGroup,
		GroupID:     &gid,
		MessageKind: domain.MessageKindText,
		Body:        "Non-member intrusion",
	}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for non-member Group send, got %v", sendErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelType: domain.ChannelTypeGroup,
		GroupID:     &archivedGID,
		MessageKind: domain.MessageKindText,
		Body:        "Archived message",
	}); !errors.Is(sendErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for archived Group send, got %v", sendErr)
	}

	// 4. Safety filter + deduplication + tabletop card + Group moderation.
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:         domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType:   domain.ChannelTypeGlobal,
		WorldServerID: &w2ID,
		MessageKind:   domain.MessageKindText,
		Body:          "graphic gore violence",
	}); !errors.Is(sendErr, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation on unsafe body, got %v", sendErr)
	}
	clientMsgID := uuid.MustNew()
	roll := int32(19)
	grpOut, err := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ClientMsgID: &clientMsgID,
		ChannelType: domain.ChannelTypeGroup,
		GroupID:     &gid,
		MessageKind: domain.MessageKindTabletopEvent,
		Body:        "Recorded lineage fertility milestone",
		TabletopCard: &domain.TabletopEventCard{
			EventCode:  "MILESTONE_CHECK",
			Summary:    "Successful tabletop genetics roll",
			GroupID:    &gid,
			D20Roll:    &roll,
			D20Outcome: "SUCCESS",
		},
	})
	if err != nil || grpOut.Deduplicated {
		t.Fatalf("SendMessage(GROUP) = (%+v, %v)", grpOut, err)
	}
	dupOut, err := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ClientMsgID: &clientMsgID,
		ChannelType: domain.ChannelTypeGroup,
		GroupID:     &gid,
		MessageKind: domain.MessageKindText,
		Body:        "Retry message",
	})
	if err != nil || !dupOut.Deduplicated || dupOut.Message.ID != grpOut.Message.ID {
		t.Fatalf("expected deduplicated retry, got (%+v, %v)", dupOut, err)
	}

	// Non-GM player cannot redact Group messages; managing GM can.
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{
		Actor:     domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID: grpOut.Channel.ID,
		MessageID: &grpOut.Message.ID,
		Action:    domain.ModerationActionRedactMessage,
		Reason:    "Attempted player redact",
	}); !errors.Is(modErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected non-GM redact denial, got %v", modErr)
	}
	modOut, err := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{
		Actor:     domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelID: grpOut.Channel.ID,
		MessageID: &grpOut.Message.ID,
		Action:    domain.ModerationActionRedactMessage,
		Reason:    "GM redact for " + p1.String() + " alice@example.com",
	})
	if err != nil || !modOut.MessageRedacted {
		t.Fatalf("GM ModerateMessage = (%+v, %v)", modOut, err)
	}

	// 5. DM to SCIENTIST denied; bidirectional user_blocks enforcement.
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:           domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &sci,
		MessageKind:     domain.MessageKindText,
		Body:            "Cannot DM scientist",
	}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied DM to SCIENTIST, got %v", sendErr)
	}
	dmOut, err := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:           domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &p2,
		MessageKind:     domain.MessageKindText,
		Body:            "Hello campaign neighbor",
	})
	if err != nil {
		t.Fatalf("SendMessage(DIRECT) unexpected error: %v", err)
	}
	if _, markErr := svc.MarkChannelRead(t.Context(), service.MarkChannelReadInput{
		Actor:             domain.Actor{UserID: p2, Role: domain.RolePlayer},
		ChannelID:         dmOut.Channel.ID,
		LastReadMessageID: dmOut.Message.ID,
	}); markErr != nil {
		t.Fatalf("MarkChannelRead unexpected error: %v", markErr)
	}
	if _, blkErr := svc.BlockUser(t.Context(), service.BlockUserInput{
		Actor:         domain.Actor{UserID: p2, Role: domain.RolePlayer},
		BlockedUserID: p1,
		Scope:         domain.BlockScopeBlock,
	}); blkErr != nil {
		t.Fatalf("BlockUser unexpected error: %v", blkErr)
	}
	blkStatus, err := svc.CheckUsersBlocked(t.Context(), p1, p2, uuid.CorrelationID{})
	if err != nil || !blkStatus.Blocked || !blkStatus.BBlockedA || blkStatus.ABlockedB {
		t.Fatalf("unexpected CheckUsersBlocked: %+v, err=%v", blkStatus, err)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:           domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &p2,
		MessageKind:     domain.MessageKindText,
		Body:            "Blocked DM",
	}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied on blocked DM, got %v", sendErr)
	}

	// 6. Export excludes p1's private messages when exporting p2.
	p2Export, err := svc.CollectUserDataExport(t.Context(), p2, uuid.CorrelationID{})
	if err != nil || !p2Export.HasData {
		t.Fatalf("CollectUserDataExport(p2) = (%+v, %v)", p2Export, err)
	}
	var parsedExport domain.UserDataExport
	if unmErr := json.Unmarshal(p2Export.PayloadJSON, &parsedExport); unmErr != nil {
		t.Fatalf("unmarshal p2 export: %v", unmErr)
	}
	if len(parsedExport.SentMessages) != 0 {
		t.Fatalf("p2 export must strictly exclude p1's messages, got %d", len(parsedExport.SentMessages))
	}

	// 7. ListUserChannels + FetchChannelHistory + UnblockUser.
	chList, err := svc.ListUserChannels(t.Context(), service.ListUserChannelsInput{
		Actor:    domain.Actor{UserID: p2, Role: domain.RolePlayer},
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListUserChannels unexpected error: %v", err)
	}
	if len(chList.Channels) == 0 {
		t.Fatal("ListUserChannels returned empty slice, expected accessible channels")
	}
	if _, unblkErr := svc.UnblockUser(t.Context(), service.UnblockUserInput{
		Actor:         domain.Actor{UserID: p2, Role: domain.RolePlayer},
		BlockedUserID: p1,
	}); unblkErr != nil {
		t.Fatalf("UnblockUser unexpected error: %v", unblkErr)
	}

	// 8. SendMessage by ChannelID across GLOBAL, GROUP, and DIRECT + MUTE_IN_GROUP + REPORT_CONTENT + GetActiveWorldServer repair.
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID:   &gCh2ID,
		ChannelType: domain.ChannelTypeGlobal,
		MessageKind: domain.MessageKindText,
		Body:        "Global message by ChannelID",
	}); sendErr != nil {
		t.Fatalf("SendMessage(GLOBAL by ChannelID) unexpected error: %v", sendErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID:   &grpOut.Channel.ID,
		ChannelType: domain.ChannelTypeGroup,
		MessageKind: domain.MessageKindText,
		Body:        "Group message by ChannelID",
	}); sendErr != nil {
		t.Fatalf("SendMessage(GROUP by ChannelID) unexpected error: %v", sendErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID:   &dmOut.Channel.ID,
		ChannelType: domain.ChannelTypeDirect,
		MessageKind: domain.MessageKindText,
		Body:        "Direct message by ChannelID",
	}); sendErr != nil {
		t.Fatalf("SendMessage(DIRECT by ChannelID) unexpected error: %v", sendErr)
	}

	// Non-participant cannot send or read DM channel by ChannelID.
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelID:   &dmOut.Channel.ID,
		MessageKind: domain.MessageKindText,
		Body:        "Intruder DM",
	}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected non-participant DM ErrPermissionDenied, got %v", sendErr)
	}
	if _, histErr := svc.FetchChannelHistory(t.Context(), service.FetchChannelHistoryInput{
		Actor:     domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelID: &dmOut.Channel.ID,
		Limit:     10,
	}); !errors.Is(histErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected non-participant DM history ErrPermissionDenied, got %v", histErr)
	}

	// MUTE_IN_GROUP by managing GM prevents muted player from sending while GM still succeeds.
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{
		Actor:        domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelID:    grpOut.Channel.ID,
		TargetUserID: &p1,
		Action:       domain.ModerationActionMuteInGroup,
		Reason:       "Pause off-topic chatter",
	}); modErr != nil {
		t.Fatalf("ModerateMessage(MUTE_IN_GROUP): %v", modErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: p1, Role: domain.RolePlayer},
		ChannelID:   &grpOut.Channel.ID,
		MessageKind: domain.MessageKindText,
		Body:        "Should be muted",
	}); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for muted user, got %v", sendErr)
	}
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{
		Actor:     domain.Actor{UserID: p2, Role: domain.RolePlayer},
		ChannelID: dmOut.Channel.ID,
		MessageID: &dmOut.Message.ID,
		Action:    domain.ModerationActionReportContent,
		Reason:    "Reporting message in DM",
	}); modErr != nil {
		t.Fatalf("ModerateMessage(REPORT_CONTENT): %v", modErr)
	}
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{
		Actor:     domain.Actor{UserID: gm, Role: domain.RoleGameMaster},
		ChannelID: grpOut.Channel.ID,
		Action:    domain.ModerationActionFilterRejected,
		Reason:    "Cannot forge automated action",
	}); !errors.Is(modErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on forged FILTER_REJECTED, got %v", modErr)
	}

	// Repair unavailable preferred world server in GetActiveWorldServer.
	worldDir.servers[w2ID] = domain.WorldServer{ID: w2ID, Slug: "world-2", Status: domain.WorldServerStatusMaintenance, MaxCapacity: 100}
	repairedOut, err := svc.GetActiveWorldServer(t.Context(), domain.Actor{UserID: p1, Role: domain.RolePlayer})
	if err != nil || repairedOut.WorldServer.ID != w1ID {
		t.Fatalf("expected GetActiveWorldServer repair to %s, got (%+v, %v)", w1ID, repairedOut, err)
	}

	// Empty GDPR export returns HasData == false.
	emptyExp, err := svc.CollectUserDataExport(t.Context(), mustUserID(t), uuid.CorrelationID{})
	if err != nil || emptyExp.HasData {
		t.Fatalf("expected empty export HasData=false, got (%+v, %v)", emptyExp, err)
	}

	// Cover input validation guard branches across all ChatService methods.
	p1Actor := domain.Actor{UserID: p1, Role: domain.RolePlayer}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{Actor: domain.Actor{}}); !errors.Is(sendErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated, got %v", sendErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{Actor: p1Actor, MessageKind: domain.MessageKindText, Body: "x"}); !errors.Is(sendErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing target ErrInvalidArgument, got %v", sendErr)
	}
	if _, sendErr := svc.SendMessage(t.Context(), service.SendMessageInput{Actor: p1Actor, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &w2ID, MessageKind: domain.MessageKindText, Body: "closed"}); !errors.Is(sendErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected MAINTENANCE world ErrFailedPrecondition, got %v", sendErr)
	}
	if _, histErr := svc.FetchChannelHistory(t.Context(), service.FetchChannelHistoryInput{Actor: p1Actor, ChannelID: &gCh1ID, BeforeMessageID: &gCh1ID, AfterMessageID: &gCh2ID, Limit: 10}); !errors.Is(histErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected mutually exclusive cursor ErrInvalidArgument, got %v", histErr)
	}
	if _, histErr := svc.FetchChannelHistory(t.Context(), service.FetchChannelHistoryInput{Actor: p1Actor, ChannelType: domain.ChannelTypeGroup, GroupID: &gid, Limit: 10}); histErr != nil {
		t.Fatalf("FetchChannelHistory by GroupID: %v", histErr)
	}
	if _, histErr := svc.FetchChannelHistory(t.Context(), service.FetchChannelHistoryInput{Actor: p1Actor, ChannelType: domain.ChannelTypeDirect, PeerUserID: &p2, Limit: 10}); histErr != nil {
		t.Fatalf("FetchChannelHistory by PeerUserID: %v", histErr)
	}
	if _, histErr := svc.FetchChannelHistory(t.Context(), service.FetchChannelHistoryInput{Actor: p1Actor, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &w1ID, Limit: 10}); histErr != nil {
		t.Fatalf("FetchChannelHistory by WorldServerID: %v", histErr)
	}
	badFilter := domain.ChannelType("BAD")
	if _, listErr := svc.ListUserChannels(t.Context(), service.ListUserChannelsInput{Actor: p1Actor, ChannelTypeFilter: &badFilter}); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid filter error, got %v", listErr)
	}
	if _, markErr := svc.MarkChannelRead(t.Context(), service.MarkChannelReadInput{Actor: p1Actor}); !errors.Is(markErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected MarkChannelRead missing IDs error, got %v", markErr)
	}
	if _, blkErr := svc.BlockUser(t.Context(), service.BlockUserInput{Actor: p1Actor, BlockedUserID: p1, Scope: domain.BlockScopeBlock}); !errors.Is(blkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-block error, got %v", blkErr)
	}
	if _, unblkErr := svc.UnblockUser(t.Context(), service.UnblockUserInput{Actor: p1Actor, BlockedUserID: p1}); !errors.Is(unblkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-unblock error, got %v", unblkErr)
	}
	if _, listBlkErr := svc.ListBlockedUsers(t.Context(), service.ListBlockedUsersInput{Actor: p1Actor, PageSize: 20}); listBlkErr != nil {
		t.Fatalf("ListBlockedUsers: %v", listBlkErr)
	}
	if _, chkErr := svc.CheckUsersBlocked(t.Context(), uuid.UserID{}, p2, uuid.CorrelationID{}); !errors.Is(chkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected CheckUsersBlocked nil user error, got %v", chkErr)
	}
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{Actor: domain.Actor{UserID: gm, Role: domain.RoleGameMaster}, ChannelID: gCh1ID, MessageID: &dmOut.Message.ID, Action: domain.ModerationActionRedactMessage, Reason: "Not a group"}); !errors.Is(modErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected REDACT_MESSAGE on GLOBAL denial, got %v", modErr)
	}
	if _, modErr := svc.ModerateMessage(t.Context(), service.ModerateMessageInput{Actor: domain.Actor{UserID: gm, Role: domain.RoleGameMaster}, ChannelID: grpOut.Channel.ID, TargetUserID: &gm, Action: domain.ModerationActionMuteInGroup, Reason: "Self mute"}); !errors.Is(modErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-mute ErrInvalidArgument, got %v", modErr)
	}
	if _, expErr := svc.CollectUserDataExport(t.Context(), uuid.UserID{}, uuid.CorrelationID{}); !errors.Is(expErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected CollectUserDataExport nil user error, got %v", expErr)
	}
}

func TestRateLimiterPruningAndRejections(t *testing.T) {
	t.Parallel()

	lim := service.NewSlidingWindowRateLimiter(2, 5*time.Second)
	u := mustUserID(t)
	now := time.Now().UTC()
	if !lim.Allow(u, now) || !lim.Allow(u, now.Add(time.Second)) {
		t.Fatal("first two sends inside window should be allowed")
	}
	if lim.Allow(u, now.Add(2*time.Second)) {
		t.Fatal("third send inside window should be rate limited")
	}
	if !lim.Allow(u, now.Add(6*time.Second)) {
		t.Fatal("send after window expiration should succeed")
	}
	if lim.Allow(uuid.UserID{}, now) {
		t.Fatal("nil user_id must be denied")
	}
}
