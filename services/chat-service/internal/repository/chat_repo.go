// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const (
	messagesTableName      = "messages"
	messagesBodyCol        = "body_enc"
	messagesCardCol        = "tabletop_card_enc"
	channelsTableName      = "channels"
	channelsCustomNameCol  = "custom_name_enc"
	modLogsTableName       = "moderation_logs"
	modLogsReasonCol       = "reason_enc"
	exportSchemaVersion    = "2026-12-18"
	chatServiceContextName = "chat-service"
)

// SendMessageParams carries validated inputs for persisting an encrypted chat
// message and enqueueing its non-PII outbox notification atomically.
type SendMessageParams struct {
	ClientMsgID     *uuid.UUID
	TargetChannelID *uuid.UUID
	WorldServerID   *uuid.UUID
	GroupID         *uuid.GroupID
	RecipientUserID *uuid.UserID
	TabletopCard    *domain.TabletopEventCard
	SentAt          time.Time
	ChannelType     domain.ChannelType
	MessageKind     domain.MessageKind
	Body            string
	SenderUserID    uuid.UserID
	BodyCharLen     int32
	BypassGroupMute bool
}

// SendMessageResult returns the persisted message, resolved channel, and whether
// client_msg_id matched an already-committed message.
type SendMessageResult struct {
	Message      domain.ChatMessage
	Channel      domain.ChatChannel
	Deduplicated bool
}

// SwitchWorldResult captures the outcome of an anti-hopping World Server switch.
type SwitchWorldResult struct {
	PreviousWorldServerID *uuid.UUID
	Preference            domain.UserWorldPreference
	Changed               bool
}

// RedactMessageParams carries inputs for Group-GM message redaction.
type RedactMessageParams struct {
	Now            time.Time
	Reason         string
	ServiceVersion string
	ChannelID      uuid.UUID
	MessageID      uuid.UUID
	ActorUserID    uuid.UserID
}

// RecordModerationParams carries inputs for append-only chat.moderation_logs writes.
type RecordModerationParams struct {
	MessageID      *uuid.UUID
	TargetUserID   *uuid.UserID
	Now            time.Time
	Action         domain.ModerationAction
	Reason         string
	ServiceVersion string
	ChannelID      uuid.UUID
	ActorUserID    uuid.UserID
}

// OutboxEventBuilder constructs a strictly non-PII [domain.OutboxEvent] inside
// the active repository transaction once identifiers are known.
type OutboxEventBuilder func(channel domain.ChatChannel, msg domain.ChatMessage) (domain.OutboxEvent, error)

// ChatRepository implements encrypted persistence for chat.* tables owned by
// Bounded Context 3 using per-channel HKDF-SHA-384 subkeys via libs/crypto.
type ChatRepository struct {
	pool    txBeginner
	keyRing *crypto.KeyRing
	outbox  *OutboxStore
}

// NewChatRepository constructs a [ChatRepository] wired with an unwrapped
// [*crypto.KeyRing] and an [OutboxStore].
func NewChatRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing, outbox *OutboxStore) (*ChatRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	return newChatRepository(pool, keyRing, outbox)
}

func newChatRepository(db txBeginner, keyRing *crypto.KeyRing, outbox *OutboxStore) (*ChatRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool must not be nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring must not be nil", domain.ErrInvalidArgument)
	}
	if outbox == nil {
		return nil, fmt.Errorf("%w: outbox store must not be nil", domain.ErrInvalidArgument)
	}
	return &ChatRepository{
		pool:    db,
		keyRing: keyRing,
		outbox:  outbox,
	}, nil
}

func messageBodyAAD(msgID, channelID uuid.UUID, senderUserID uuid.UserID) crypto.AAD {
	return crypto.ScopedColumnAAD(schemaName, messagesTableName, messagesBodyCol, msgID.String(), channelID.String(), senderUserID.String())
}

func tabletopCardAAD(msgID, channelID uuid.UUID, senderUserID uuid.UserID) crypto.AAD {
	return crypto.ScopedColumnAAD(schemaName, messagesTableName, messagesCardCol, msgID.String(), channelID.String(), senderUserID.String())
}

func channelCustomNameAAD(channelID uuid.UUID) crypto.AAD {
	return crypto.ScopedColumnAAD(schemaName, channelsTableName, channelsCustomNameCol, channelID.String(), channelID.String())
}

func moderationReasonAAD(logID, channelID uuid.UUID, actorUserID uuid.UserID) crypto.AAD {
	return crypto.ScopedColumnAAD(schemaName, modLogsTableName, modLogsReasonCol, logID.String(), channelID.String(), actorUserID.String())
}

// GetChannelByID fetches and decrypts metadata for a single channel.
func (r *ChatRepository) GetChannelByID(ctx context.Context, channelID uuid.UUID) (domain.ChatChannel, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ChatChannel{}, err
	}
	if channelID.IsNil() {
		return domain.ChatChannel{}, fmt.Errorf("%w: channel_id is required", domain.ErrInvalidArgument)
	}
	return r.getChannelByID(ctx, r.pool, channelID)
}

func (r *ChatRepository) getChannelByID(ctx context.Context, db DBTX, channelID uuid.UUID) (domain.ChatChannel, error) {
	const sqlQuery = `
		SELECT id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
		FROM chat.channels
		WHERE id = $1
	`
	ch, err := r.scanChannelRow(ctx, db.QueryRow(ctx, sqlQuery, channelID))
	if err != nil {
		return domain.ChatChannel{}, mapPGError(err)
	}
	return ch, nil
}

// GetChannelByWorldServerID fetches the GLOBAL channel tied to worldServerID.
func (r *ChatRepository) GetChannelByWorldServerID(ctx context.Context, worldServerID uuid.UUID) (domain.ChatChannel, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ChatChannel{}, err
	}
	if worldServerID.IsNil() {
		return domain.ChatChannel{}, fmt.Errorf("%w: world_server_id is required", domain.ErrInvalidArgument)
	}
	const sqlQuery = `
		SELECT id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
		FROM chat.channels
		WHERE channel_type = 'GLOBAL' AND world_server_id = $1
	`
	ch, err := r.scanChannelRow(ctx, r.pool.QueryRow(ctx, sqlQuery, worldServerID))
	if err != nil {
		return domain.ChatChannel{}, mapPGError(err)
	}
	return ch, nil
}

// GetChannelByGroupID fetches an existing GROUP channel for groupID.
func (r *ChatRepository) GetChannelByGroupID(ctx context.Context, groupID uuid.GroupID) (domain.ChatChannel, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ChatChannel{}, err
	}
	if groupID.IsNil() {
		return domain.ChatChannel{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	const sqlQuery = `
		SELECT id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
		FROM chat.channels
		WHERE channel_type = 'GROUP' AND group_id = $1
	`
	ch, err := r.scanChannelRow(ctx, r.pool.QueryRow(ctx, sqlQuery, groupID.UUID()))
	if err != nil {
		return domain.ChatChannel{}, mapPGError(err)
	}
	return ch, nil
}

// GetChannelByDMPair fetches an existing DIRECT channel for two canonicalized users.
func (r *ChatRepository) GetChannelByDMPair(ctx context.Context, lowID, highID uuid.UserID) (domain.ChatChannel, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ChatChannel{}, err
	}
	low, high, pairErr := domain.CanonicalDMPair(lowID, highID)
	if pairErr != nil {
		return domain.ChatChannel{}, pairErr
	}
	const sqlQuery = `
		SELECT id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
		FROM chat.channels
		WHERE channel_type = 'DIRECT' AND dm_user_low_id = $1 AND dm_user_high_id = $2
	`
	ch, err := r.scanChannelRow(ctx, r.pool.QueryRow(ctx, sqlQuery, low.UUID(), high.UUID()))
	if err != nil {
		return domain.ChatChannel{}, mapPGError(err)
	}
	return ch, nil
}

// SetGroupChannelCustomName encrypts and persists an optional custom label for
// a GROUP channel using per-channel HKDF-SHA-384 AEAD (channels.custom_name_enc).
func (r *ChatRepository) SetGroupChannelCustomName(ctx context.Context, groupID uuid.GroupID, customName string, now time.Time) (domain.ChatChannel, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ChatChannel{}, err
	}
	if groupID.IsNil() {
		return domain.ChatChannel{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	cleanName, valErr := domain.ValidateCustomName(customName)
	if valErr != nil {
		return domain.ChatChannel{}, valErr
	}

	var updated domain.ChatChannel
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		ch, chErr := r.ensureGroupChannelTx(txCtx, tx, groupID, now)
		if chErr != nil {
			return chErr
		}
		sealed, sealErr := r.keyRing.Seal(txCtx, channelCustomNameAAD(ch.ID), []byte(cleanName))
		if sealErr != nil {
			return fmt.Errorf("seal channels.custom_name_enc: %w", sealErr)
		}
		const sqlUpdate = `
			UPDATE chat.channels
			SET custom_name_enc = $2
			WHERE id = $1 AND channel_type = 'GROUP'
			RETURNING id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
		`
		res, scanErr := r.scanChannelRow(txCtx, tx.QueryRow(txCtx, sqlUpdate, ch.ID, sealed))
		if scanErr != nil {
			return scanErr
		}
		updated = res
		return nil
	})
	if err != nil {
		return domain.ChatChannel{}, err
	}
	return updated, nil
}

// SendMessage atomically resolves or creates the target channel (GROUP/DIRECT),
// verifies bidirectional DM blocks and Group mutes inside the transaction,
// encrypts body_enc and optional tabletop_card_enc under per-channel HKDF-SHA-384
// subkeys, deduplicates client_msg_id retries, and enqueues an encrypted outbox
// notification when newly inserted.
func (r *ChatRepository) SendMessage(ctx context.Context, p SendMessageParams, buildOutbox OutboxEventBuilder) (SendMessageResult, error) {
	if err := r.ensureReady(); err != nil {
		return SendMessageResult{}, err
	}
	if p.SenderUserID.IsNil() {
		return SendMessageResult{}, fmt.Errorf("%w: sender_user_id is required", domain.ErrInvalidArgument)
	}
	if !p.MessageKind.IsValid() {
		return SendMessageResult{}, fmt.Errorf("%w: invalid message_kind", domain.ErrInvalidArgument)
	}

	var result SendMessageResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		ch, chErr := r.resolveOrCreateChannelForSendTx(txCtx, tx, p)
		if chErr != nil {
			return chErr
		}
		if guardErr := r.checkSendGuardsTx(txCtx, tx, ch, p.SenderUserID, p.BypassGroupMute); guardErr != nil {
			return guardErr
		}
		res, msgErr := r.insertMessageTx(txCtx, tx, ch, p)
		if msgErr != nil {
			return msgErr
		}
		if !res.Deduplicated && buildOutbox != nil {
			ev, evErr := buildOutbox(res.Channel, res.Message)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		result = res
		return nil
	})
	if err != nil {
		return SendMessageResult{}, err
	}
	return result, nil
}

func (r *ChatRepository) resolveOrCreateChannelForSendTx(ctx context.Context, tx pgx.Tx, p SendMessageParams) (domain.ChatChannel, error) {
	if p.TargetChannelID != nil && !p.TargetChannelID.IsNil() {
		ch, err := r.getChannelByID(ctx, tx, *p.TargetChannelID)
		if err != nil {
			return domain.ChatChannel{}, err
		}
		if p.ChannelType != "" && ch.ChannelType != p.ChannelType {
			return domain.ChatChannel{}, fmt.Errorf("%w: channel_type does not match target channel_id", domain.ErrInvalidArgument)
		}
		return ch, nil
	}

	switch p.ChannelType {
	case domain.ChannelTypeGlobal:
		if p.WorldServerID == nil || p.WorldServerID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: world_server_id or channel_id is required for GLOBAL chat", domain.ErrInvalidArgument)
		}
		const sqlGlobal = `
			SELECT id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
			FROM chat.channels
			WHERE channel_type = 'GLOBAL' AND world_server_id = $1
		`
		return r.scanChannelRow(ctx, tx.QueryRow(ctx, sqlGlobal, *p.WorldServerID))
	case domain.ChannelTypeGroup:
		if p.GroupID == nil || p.GroupID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: group_id or channel_id is required for GROUP chat", domain.ErrInvalidArgument)
		}
		return r.ensureGroupChannelTx(ctx, tx, *p.GroupID, p.SentAt)
	case domain.ChannelTypeDirect:
		if p.RecipientUserID == nil || p.RecipientUserID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: recipient_user_id or channel_id is required for DIRECT chat", domain.ErrInvalidArgument)
		}
		return r.ensureDirectChannelTx(ctx, tx, p.SenderUserID, *p.RecipientUserID, p.SentAt)
	default:
		return domain.ChatChannel{}, fmt.Errorf("%w: unsupported channel_type %q", domain.ErrInvalidArgument, p.ChannelType)
	}
}

func (r *ChatRepository) ensureGroupChannelTx(ctx context.Context, tx pgx.Tx, groupID uuid.GroupID, now time.Time) (domain.ChatChannel, error) {
	newID, idErr := uuid.NewV7()
	if idErr != nil {
		return domain.ChatChannel{}, fmt.Errorf("generate group channel uuidv7: %w", idErr)
	}
	const sqlUpsertGroup = `
		INSERT INTO chat.channels (id, channel_type, group_id, created_at)
		VALUES ($1, 'GROUP', $2, $3)
		ON CONFLICT (group_id) WHERE channel_type = 'GROUP' DO SELECT
		RETURNING id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
	`
	return r.scanChannelRow(ctx, tx.QueryRow(ctx, sqlUpsertGroup, newID, groupID.UUID(), now.UTC()))
}

func (r *ChatRepository) ensureDirectChannelTx(ctx context.Context, tx pgx.Tx, a, b uuid.UserID, now time.Time) (domain.ChatChannel, error) {
	low, high, pairErr := domain.CanonicalDMPair(a, b)
	if pairErr != nil {
		return domain.ChatChannel{}, pairErr
	}
	newID, idErr := uuid.NewV7()
	if idErr != nil {
		return domain.ChatChannel{}, fmt.Errorf("generate direct channel uuidv7: %w", idErr)
	}
	const sqlUpsertDirect = `
		INSERT INTO chat.channels (id, channel_type, dm_user_low_id, dm_user_high_id, created_at)
		VALUES ($1, 'DIRECT', $2, $3, $4)
		ON CONFLICT (dm_user_low_id, dm_user_high_id) WHERE channel_type = 'DIRECT' DO SELECT
		RETURNING id, channel_type, world_server_id, group_id, dm_user_low_id, dm_user_high_id, custom_name_enc, created_at
	`
	return r.scanChannelRow(ctx, tx.QueryRow(ctx, sqlUpsertDirect, newID, low.UUID(), high.UUID(), now.UTC()))
}

func (r *ChatRepository) checkSendGuardsTx(ctx context.Context, tx pgx.Tx, ch domain.ChatChannel, senderID uuid.UserID, bypassMute bool) error {
	switch ch.ChannelType {
	case domain.ChannelTypeDirect:
		if ch.DMUserLowID == nil || ch.DMUserHighID == nil {
			return fmt.Errorf("%w: direct channel participants missing", domain.ErrFailedPrecondition)
		}
		if senderID != *ch.DMUserLowID && senderID != *ch.DMUserHighID {
			return fmt.Errorf("%w: caller is not a participant in this direct channel", domain.ErrPermissionDenied)
		}
		aBlockedB, bBlockedA, blkErr := checkUsersBlockedDB(ctx, tx, *ch.DMUserLowID, *ch.DMUserHighID)
		if blkErr != nil {
			return blkErr
		}
		if aBlockedB || bBlockedA {
			return fmt.Errorf("%w: direct message blocked between participants", domain.ErrPermissionDenied)
		}
	case domain.ChannelTypeGroup:
		if !bypassMute {
			muted, muteErr := isUserMutedInChannelDB(ctx, tx, ch.ID, senderID)
			if muteErr != nil {
				return muteErr
			}
			if muted {
				return fmt.Errorf("%w: user is muted in this Group channel", domain.ErrPermissionDenied)
			}
		}
	case domain.ChannelTypeGlobal:
		// Global server eligibility is verified against WorldServer status at the service layer.
	}
	return nil
}

func (r *ChatRepository) insertMessageTx(ctx context.Context, tx pgx.Tx, ch domain.ChatChannel, p SendMessageParams) (SendMessageResult, error) {
	newMsgID, idErr := uuid.NewV7()
	if idErr != nil {
		return SendMessageResult{}, fmt.Errorf("generate chat.messages uuidv7: %w", idErr)
	}

	bodyEnc, sealErr := r.keyRing.Seal(ctx, messageBodyAAD(newMsgID, ch.ID, p.SenderUserID), []byte(p.Body))
	if sealErr != nil {
		return SendMessageResult{}, fmt.Errorf("seal chat.messages.body_enc: %w", sealErr)
	}

	var cardEnc []byte
	if p.TabletopCard != nil {
		rawCard, jsonErr := json.Marshal(p.TabletopCard)
		if jsonErr != nil {
			return SendMessageResult{}, fmt.Errorf("marshal tabletop card: %w", jsonErr)
		}
		sealedCard, cardSealErr := r.keyRing.Seal(ctx, tabletopCardAAD(newMsgID, ch.ID, p.SenderUserID), rawCard)
		if cardSealErr != nil {
			return SendMessageResult{}, fmt.Errorf("seal chat.messages.tabletop_card_enc: %w", cardSealErr)
		}
		cardEnc = sealedCard
	}

	var clientMsgArg uuid.NullUUID
	if p.ClientMsgID != nil && !p.ClientMsgID.IsNil() {
		clientMsgArg = uuid.NullUUID{UUID: *p.ClientMsgID, Valid: true}
	}
	if p.BodyCharLen < domain.MinMessageBodyRunes || p.BodyCharLen > domain.MaxMessageBodyRunes {
		return SendMessageResult{}, fmt.Errorf("%w: body_char_len %d out of bounds", domain.ErrInvalidArgument, p.BodyCharLen)
	}

	const sqlInsertWithDedup = `
		INSERT INTO chat.messages (
			id, channel_id, sender_user_id, client_msg_id, message_kind, body_enc, tabletop_card_enc, body_char_len, is_redacted, sent_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, false, $9)
		ON CONFLICT (channel_id, sender_user_id, client_msg_id) WHERE client_msg_id IS NOT NULL DO SELECT
		RETURNING id, channel_id, sender_user_id, client_msg_id, message_kind, body_enc, tabletop_card_enc, body_char_len, is_redacted, sent_at
	`
	row := tx.QueryRow(
		ctx,
		sqlInsertWithDedup,
		newMsgID,
		ch.ID,
		p.SenderUserID.UUID(),
		clientMsgArg,
		string(p.MessageKind),
		bodyEnc,
		cardEnc,
		int16(p.BodyCharLen),
		p.SentAt.UTC(),
	)
	msg, scanErr := r.scanAndOpenMessageRow(ctx, row, ch)
	if scanErr != nil {
		return SendMessageResult{}, scanErr
	}
	return SendMessageResult{
		Channel:      ch,
		Message:      msg,
		Deduplicated: msg.ID != newMsgID,
	}, nil
}

// FetchChannelHistory retrieves decrypted keyset-paginated chat history in
// chronological order (oldest-to-newest) up to limit (<= 50), filtering out
// messages from users blocked or muted by viewerUserID.
func (r *ChatRepository) FetchChannelHistory(
	ctx context.Context,
	ch domain.ChatChannel,
	viewerUserID uuid.UserID,
	beforeMsgID *uuid.UUID,
	afterMsgID *uuid.UUID,
	limit int,
) ([]domain.ChatMessage, bool, error) {
	if err := r.ensureReady(); err != nil {
		return nil, false, err
	}
	if viewerUserID.IsNil() {
		return nil, false, fmt.Errorf("%w: viewer user_id is required", domain.ErrInvalidArgument)
	}
	if limit < 1 || limit > domain.MaxHistoryLimit {
		return nil, false, fmt.Errorf("%w: history limit must be in [1, %d]", domain.ErrInvalidArgument, domain.MaxHistoryLimit)
	}
	if beforeMsgID != nil && !beforeMsgID.IsNil() && afterMsgID != nil && !afterMsgID.IsNil() {
		return nil, false, fmt.Errorf("%w: before_message_id and after_message_id are mutually exclusive", domain.ErrInvalidArgument)
	}

	fetchLimit := limit + 1
	var (
		rows    pgx.Rows
		qryErr  error
		reverse bool
	)

	switch {
	case beforeMsgID != nil && !beforeMsgID.IsNil():
		const sqlBefore = `
			SELECT m.id, m.channel_id, m.sender_user_id, m.client_msg_id, m.message_kind, m.body_enc, m.tabletop_card_enc, m.body_char_len, m.is_redacted, m.sent_at
			FROM chat.messages m
			WHERE m.channel_id = $1
				AND m.id < $3
				AND NOT EXISTS (
					SELECT 1 FROM chat.user_blocks ub
					WHERE ub.blocker_user_id = $2 AND ub.blocked_user_id = m.sender_user_id
				)
			ORDER BY m.id DESC
			LIMIT $4
		`
		rows, qryErr = r.pool.Query(ctx, sqlBefore, ch.ID, viewerUserID.UUID(), *beforeMsgID, fetchLimit)
		reverse = true
	case afterMsgID != nil && !afterMsgID.IsNil():
		const sqlAfter = `
			SELECT m.id, m.channel_id, m.sender_user_id, m.client_msg_id, m.message_kind, m.body_enc, m.tabletop_card_enc, m.body_char_len, m.is_redacted, m.sent_at
			FROM chat.messages m
			WHERE m.channel_id = $1
				AND m.id > $3
				AND NOT EXISTS (
					SELECT 1 FROM chat.user_blocks ub
					WHERE ub.blocker_user_id = $2 AND ub.blocked_user_id = m.sender_user_id
				)
			ORDER BY m.id ASC
			LIMIT $4
		`
		rows, qryErr = r.pool.Query(ctx, sqlAfter, ch.ID, viewerUserID.UUID(), *afterMsgID, fetchLimit)
	default:
		const sqlLatest = `
			SELECT m.id, m.channel_id, m.sender_user_id, m.client_msg_id, m.message_kind, m.body_enc, m.tabletop_card_enc, m.body_char_len, m.is_redacted, m.sent_at
			FROM chat.messages m
			WHERE m.channel_id = $1
				AND NOT EXISTS (
					SELECT 1 FROM chat.user_blocks ub
					WHERE ub.blocker_user_id = $2 AND ub.blocked_user_id = m.sender_user_id
				)
			ORDER BY m.id DESC
			LIMIT $3
		`
		rows, qryErr = r.pool.Query(ctx, sqlLatest, ch.ID, viewerUserID.UUID(), fetchLimit)
		reverse = true
	}
	if qryErr != nil {
		return nil, false, fmt.Errorf("query chat.messages history: %w", mapPGError(qryErr))
	}
	defer rows.Close()

	messages := make([]domain.ChatMessage, 0, fetchLimit)
	for rows.Next() {
		msg, scanErr := r.scanAndOpenMessageRow(ctx, rows, ch)
		if scanErr != nil {
			return nil, false, scanErr
		}
		messages = append(messages, msg)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, false, fmt.Errorf("iterate chat.messages history: %w", rowsErr)
	}

	hasMore := len(messages) > limit
	if hasMore {
		messages = messages[:limit]
	}
	if reverse {
		slices.Reverse(messages)
	}
	return messages, hasMore, nil
}

// ListUserChannels returns cursor-paginated accessible GLOBAL, GROUP (strictly
// bounded by allowedGroupIDs), and DIRECT channels enriched with unread counts.
func (r *ChatRepository) ListUserChannels(
	ctx context.Context,
	viewerUserID uuid.UserID,
	filter *domain.ChannelType,
	allowedGroupIDs []uuid.GroupID,
	cursor *uuid.UUID,
	pageSize int,
) ([]domain.ChatChannel, *uuid.UUID, bool, error) {
	if err := r.ensureReady(); err != nil {
		return nil, nil, false, err
	}
	if viewerUserID.IsNil() {
		return nil, nil, false, fmt.Errorf("%w: viewer user_id is required", domain.ErrInvalidArgument)
	}
	if pageSize < 1 || pageSize > domain.MaxPageSize {
		return nil, nil, false, fmt.Errorf("%w: page_size must be in [1, %d]", domain.ErrInvalidArgument, domain.MaxPageSize)
	}

	groupUUIDs := make([]uuid.UUID, 0, len(allowedGroupIDs))
	for _, gid := range allowedGroupIDs {
		if !gid.IsNil() {
			groupUUIDs = append(groupUUIDs, gid.UUID())
		}
	}

	var filterArg *string
	if filter != nil {
		f := string(*filter)
		filterArg = &f
	}
	var cursorArg *uuid.UUID
	if cursor != nil && !cursor.IsNil() {
		c := *cursor
		cursorArg = &c
	}

	const sqlList = `
		SELECT
			c.id,
			c.channel_type,
			c.world_server_id,
			c.group_id,
			c.dm_user_low_id,
			c.dm_user_high_id,
			c.custom_name_enc,
			c.created_at,
			rm.last_read_message_id,
			(
				SELECT COUNT(*)::int
				FROM chat.messages m
				WHERE m.channel_id = c.id
					AND m.sender_user_id <> $1
					AND (rm.last_read_message_id IS NULL OR m.id > rm.last_read_message_id)
					AND NOT EXISTS (
						SELECT 1 FROM chat.user_blocks ub
						WHERE ub.blocker_user_id = $1 AND ub.blocked_user_id = m.sender_user_id
					)
			) AS unread_count
		FROM chat.channels c
		LEFT JOIN chat.channel_read_markers rm
			ON rm.channel_id = c.id AND rm.user_id = $1
		WHERE (
			c.channel_type = 'GLOBAL'
			OR (c.channel_type = 'GROUP' AND c.group_id = ANY($2::uuid[]))
			OR (c.channel_type = 'DIRECT' AND (c.dm_user_low_id = $1 OR c.dm_user_high_id = $1))
		)
		AND ($3::text IS NULL OR c.channel_type = $3)
		AND ($4::uuid IS NULL OR c.id > $4)
		ORDER BY c.id ASC
		LIMIT $5
	`
	rows, err := r.pool.Query(ctx, sqlList, viewerUserID.UUID(), groupUUIDs, filterArg, cursorArg, pageSize+1)
	if err != nil {
		return nil, nil, false, fmt.Errorf("list accessible chat.channels: %w", mapPGError(err))
	}
	defer rows.Close()

	channels := make([]domain.ChatChannel, 0, pageSize+1)
	for rows.Next() {
		ch, scanErr := r.scanChannelWithMarkerRow(ctx, rows)
		if scanErr != nil {
			return nil, nil, false, scanErr
		}
		channels = append(channels, ch)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, nil, false, fmt.Errorf("iterate chat.channels: %w", rowsErr)
	}

	hasMore := len(channels) > pageSize
	if hasMore {
		channels = channels[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(channels) > 0 {
		id := channels[len(channels)-1].ID
		nextCursor = &id
	}
	return channels, nextCursor, hasMore, nil
}

// MarkChannelRead verifies lastReadMessageID belongs to channelID and advances
// the caller's read cursor monotonically in chat.channel_read_markers.
func (r *ChatRepository) MarkChannelRead(
	ctx context.Context,
	userID uuid.UserID,
	channelID uuid.UUID,
	lastReadMessageID uuid.UUID,
	now time.Time,
) (uuid.UUID, time.Time, error) {
	if err := r.ensureReady(); err != nil {
		return uuid.Nil, time.Time{}, err
	}
	if userID.IsNil() || channelID.IsNil() || lastReadMessageID.IsNil() {
		return uuid.Nil, time.Time{}, fmt.Errorf("%w: user_id, channel_id, and last_read_message_id are required", domain.ErrInvalidArgument)
	}

	var (
		persistedMsgID uuid.UUID
		updatedAt      time.Time
	)
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var exists bool
		const sqlCheckMsg = `SELECT EXISTS (SELECT 1 FROM chat.messages WHERE id = $1 AND channel_id = $2)`
		if chkErr := tx.QueryRow(txCtx, sqlCheckMsg, lastReadMessageID, channelID).Scan(&exists); chkErr != nil {
			return fmt.Errorf("verify read marker message: %w", mapPGError(chkErr))
		}
		if !exists {
			return fmt.Errorf("%w: message not found in channel", domain.ErrNotFound)
		}

		const sqlUpsertMarker = `
			INSERT INTO chat.channel_read_markers (user_id, channel_id, last_read_message_id, updated_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (user_id, channel_id) DO UPDATE
			SET last_read_message_id = CASE
					WHEN EXCLUDED.last_read_message_id > chat.channel_read_markers.last_read_message_id
					THEN EXCLUDED.last_read_message_id
					ELSE chat.channel_read_markers.last_read_message_id
				END,
				updated_at = EXCLUDED.updated_at
			RETURNING last_read_message_id, updated_at
		`
		if upErr := tx.QueryRow(txCtx, sqlUpsertMarker, userID.UUID(), channelID, lastReadMessageID, now.UTC()).Scan(&persistedMsgID, &updatedAt); upErr != nil {
			return fmt.Errorf("upsert chat.channel_read_markers: %w", mapPGError(upErr))
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	return persistedMsgID, updatedAt, nil
}

// GetUserWorldPreference retrieves userID's saved preference from chat.user_world_preferences.
func (r *ChatRepository) GetUserWorldPreference(ctx context.Context, userID uuid.UserID) (domain.UserWorldPreference, bool, error) {
	if err := r.ensureReady(); err != nil {
		return domain.UserWorldPreference{}, false, err
	}
	if userID.IsNil() {
		return domain.UserWorldPreference{}, false, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}
	const sqlSelect = `
		SELECT user_id, world_server_id, switched_at, updated_at
		FROM chat.user_world_preferences
		WHERE user_id = $1
	`
	var (
		rawUID uuid.UUID
		pref   domain.UserWorldPreference
	)
	err := r.pool.QueryRow(ctx, sqlSelect, userID.UUID()).Scan(&rawUID, &pref.WorldServerID, &pref.SwitchedAt, &pref.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserWorldPreference{}, false, nil
	}
	if err != nil {
		return domain.UserWorldPreference{}, false, fmt.Errorf("query chat.user_world_preferences: %w", mapPGError(err))
	}
	uid, uidErr := uuid.UserIDFromUUID(rawUID)
	if uidErr != nil {
		return domain.UserWorldPreference{}, false, uidErr
	}
	pref.UserID = uid
	return pref, true, nil
}

// InitOrRepairWorldPreference stores a recommended World Chat Server when no
// preference exists or when repairing an offline/unavailable server assignment
// without tripping SwitchWorldServer's manual hopping cooldown.
func (r *ChatRepository) InitOrRepairWorldPreference(
	ctx context.Context,
	userID uuid.UserID,
	worldServerID uuid.UUID,
	initialSwitchedAt time.Time,
	now time.Time,
) (domain.UserWorldPreference, bool, error) {
	if err := r.ensureReady(); err != nil {
		return domain.UserWorldPreference{}, false, err
	}
	if userID.IsNil() || worldServerID.IsNil() {
		return domain.UserWorldPreference{}, false, fmt.Errorf("%w: user_id and world_server_id are required", domain.ErrInvalidArgument)
	}

	var (
		pref    domain.UserWorldPreference
		changed bool
	)
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const sqlLock = `
			SELECT world_server_id, switched_at, updated_at
			FROM chat.user_world_preferences
			WHERE user_id = $1
			FOR UPDATE
		`
		var (
			existingWorld uuid.UUID
			switchedAt    time.Time
			updatedAt     time.Time
		)
		lockErr := tx.QueryRow(txCtx, sqlLock, userID.UUID()).Scan(&existingWorld, &switchedAt, &updatedAt)
		switch {
		case errors.Is(lockErr, pgx.ErrNoRows):
			const sqlInsert = `
				INSERT INTO chat.user_world_preferences (user_id, world_server_id, switched_at, updated_at)
				VALUES ($1, $2, $3, $4)
				RETURNING world_server_id, switched_at, updated_at
			`
			if insErr := tx.QueryRow(txCtx, sqlInsert, userID.UUID(), worldServerID, initialSwitchedAt.UTC(), now.UTC()).Scan(&pref.WorldServerID, &pref.SwitchedAt, &pref.UpdatedAt); insErr != nil {
				return fmt.Errorf("insert initial chat.user_world_preferences: %w", mapPGError(insErr))
			}
			pref.UserID = userID
			changed = true
			return nil
		case lockErr != nil:
			return fmt.Errorf("lock chat.user_world_preferences: %w", mapPGError(lockErr))
		case existingWorld == worldServerID:
			pref = domain.UserWorldPreference{
				UserID:        userID,
				WorldServerID: existingWorld,
				SwitchedAt:    switchedAt,
				UpdatedAt:     updatedAt,
			}
			return nil
		default:
			const sqlUpdate = `
				UPDATE chat.user_world_preferences
				SET world_server_id = $2, updated_at = $3
				WHERE user_id = $1
				RETURNING world_server_id, switched_at, updated_at
			`
			if upErr := tx.QueryRow(txCtx, sqlUpdate, userID.UUID(), worldServerID, now.UTC()).Scan(&pref.WorldServerID, &pref.SwitchedAt, &pref.UpdatedAt); upErr != nil {
				return fmt.Errorf("repair chat.user_world_preferences: %w", mapPGError(upErr))
			}
			pref.UserID = userID
			changed = true
			return nil
		}
	})
	if err != nil {
		return domain.UserWorldPreference{}, false, err
	}
	return pref, changed, nil
}

// SwitchWorldPreference atomically enforces anti-hopping cooldowns, upserts
// chat.user_world_preferences, and enqueues ChatWorldSwitchedEvent inside one
// PostgreSQL transaction.
func (r *ChatRepository) SwitchWorldPreference(
	ctx context.Context,
	userID uuid.UserID,
	targetWorldID uuid.UUID,
	cooldown time.Duration,
	now time.Time,
	buildOutbox func(prevWorldID *uuid.UUID, switchedAt time.Time) (domain.OutboxEvent, error),
) (SwitchWorldResult, error) {
	if err := r.ensureReady(); err != nil {
		return SwitchWorldResult{}, err
	}
	if userID.IsNil() || targetWorldID.IsNil() {
		return SwitchWorldResult{}, fmt.Errorf("%w: user_id and target_world_server_id are required", domain.ErrInvalidArgument)
	}

	var res SwitchWorldResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const sqlLock = `
			SELECT world_server_id, switched_at, updated_at
			FROM chat.user_world_preferences
			WHERE user_id = $1
			FOR UPDATE
		`
		var (
			prevID     uuid.UUID
			switchedAt time.Time
			updatedAt  time.Time
			hasPrev    bool
		)
		lockErr := tx.QueryRow(txCtx, sqlLock, userID.UUID()).Scan(&prevID, &switchedAt, &updatedAt)
		switch {
		case errors.Is(lockErr, pgx.ErrNoRows):
			hasPrev = false
		case lockErr != nil:
			return fmt.Errorf("lock chat.user_world_preferences: %w", mapPGError(lockErr))
		default:
			hasPrev = true
		}

		if hasPrev && prevID == targetWorldID {
			res = SwitchWorldResult{
				PreviousWorldServerID: &prevID,
				Preference: domain.UserWorldPreference{
					UserID:        userID,
					WorldServerID: prevID,
					SwitchedAt:    switchedAt,
					UpdatedAt:     updatedAt,
				},
				Changed: false,
			}
			return nil
		}

		if hasPrev && cooldown > 0 {
			elapsed := now.UTC().Sub(switchedAt.UTC())
			if elapsed < cooldown {
				remaining := (cooldown - elapsed).Round(time.Second)
				return fmt.Errorf("%w: world server switch cooldown active (%s remaining)", domain.ErrRateLimited, remaining)
			}
		}

		const sqlUpsert = `
			INSERT INTO chat.user_world_preferences (user_id, world_server_id, switched_at, updated_at)
			VALUES ($1, $2, $3, $3)
			ON CONFLICT (user_id) DO UPDATE
			SET world_server_id = EXCLUDED.world_server_id,
				switched_at = EXCLUDED.switched_at,
				updated_at = EXCLUDED.updated_at
			RETURNING world_server_id, switched_at, updated_at
		`
		var outPref domain.UserWorldPreference
		if upErr := tx.QueryRow(txCtx, sqlUpsert, userID.UUID(), targetWorldID, now.UTC()).Scan(&outPref.WorldServerID, &outPref.SwitchedAt, &outPref.UpdatedAt); upErr != nil {
			return fmt.Errorf("upsert chat.user_world_preferences: %w", mapPGError(upErr))
		}
		outPref.UserID = userID

		var prevPtr *uuid.UUID
		if hasPrev {
			p := prevID
			prevPtr = &p
		}
		if buildOutbox != nil {
			ev, evErr := buildOutbox(prevPtr, outPref.SwitchedAt)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		res = SwitchWorldResult{
			PreviousWorldServerID: prevPtr,
			Preference:            outPref,
			Changed:               true,
		}
		return nil
	})
	if err != nil {
		return SwitchWorldResult{}, err
	}
	return res, nil
}

// UpsertUserBlock inserts or updates a global BLOCK or MUTE entry in chat.user_blocks
// and enqueues ChatUserBlockedEvent atomically.
func (r *ChatRepository) UpsertUserBlock(
	ctx context.Context,
	blockerID, blockedID uuid.UserID,
	scope domain.BlockScope,
	now time.Time,
	buildOutbox func(rec domain.UserBlockRecord) (domain.OutboxEvent, error),
) (domain.UserBlockRecord, error) {
	if err := r.ensureReady(); err != nil {
		return domain.UserBlockRecord{}, err
	}
	if blockerID.IsNil() || blockedID.IsNil() {
		return domain.UserBlockRecord{}, fmt.Errorf("%w: blocker_user_id and blocked_user_id are required", domain.ErrInvalidArgument)
	}
	if blockerID == blockedID {
		return domain.UserBlockRecord{}, fmt.Errorf("%w: user cannot block or mute themselves", domain.ErrInvalidArgument)
	}
	if !scope.IsValid() {
		return domain.UserBlockRecord{}, fmt.Errorf("%w: invalid block scope %q", domain.ErrInvalidArgument, scope)
	}

	var rec domain.UserBlockRecord
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const sqlUpsert = `
			INSERT INTO chat.user_blocks (blocker_user_id, blocked_user_id, scope, created_at)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (blocker_user_id, blocked_user_id) DO UPDATE
			SET scope = EXCLUDED.scope,
				created_at = EXCLUDED.created_at
			RETURNING blocker_user_id, blocked_user_id, scope, created_at
		`
		var (
			rawBlocker uuid.UUID
			rawBlocked uuid.UUID
			rawScope   string
			createdAt  time.Time
		)
		if scanErr := tx.QueryRow(txCtx, sqlUpsert, blockerID.UUID(), blockedID.UUID(), string(scope), now.UTC()).Scan(&rawBlocker, &rawBlocked, &rawScope, &createdAt); scanErr != nil {
			return fmt.Errorf("upsert chat.user_blocks: %w", mapPGError(scanErr))
		}
		b1, e1 := uuid.UserIDFromUUID(rawBlocker)
		b2, e2 := uuid.UserIDFromUUID(rawBlocked)
		if e1 != nil || e2 != nil {
			return fmt.Errorf("%w: invalid user_blocks uuid", domain.ErrFailedPrecondition)
		}
		rec = domain.UserBlockRecord{
			BlockerUserID: b1,
			BlockedUserID: b2,
			Scope:         domain.BlockScope(rawScope),
			CreatedAt:     createdAt,
		}
		if buildOutbox != nil {
			ev, evErr := buildOutbox(rec)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		return nil
	})
	if err != nil {
		return domain.UserBlockRecord{}, err
	}
	return rec, nil
}

// DeleteUserBlock removes an existing global block/mute and enqueues an unblock
// outbox notification when a row was deleted.
func (r *ChatRepository) DeleteUserBlock(
	ctx context.Context,
	blockerID, blockedID uuid.UserID,
	buildOutbox func() (domain.OutboxEvent, error),
) (bool, error) {
	if err := r.ensureReady(); err != nil {
		return false, err
	}
	if blockerID.IsNil() || blockedID.IsNil() {
		return false, fmt.Errorf("%w: blocker_user_id and blocked_user_id are required", domain.ErrInvalidArgument)
	}

	var removed bool
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const sqlDelete = `DELETE FROM chat.user_blocks WHERE blocker_user_id = $1 AND blocked_user_id = $2`
		tag, delErr := tx.Exec(txCtx, sqlDelete, blockerID.UUID(), blockedID.UUID())
		if delErr != nil {
			return fmt.Errorf("delete chat.user_blocks: %w", mapPGError(delErr))
		}
		removed = tag.RowsAffected() > 0
		if removed && buildOutbox != nil {
			ev, evErr := buildOutbox()
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return removed, nil
}

// ListBlockedUsers returns cursor-paginated global blocks and mutes created by blockerID.
func (r *ChatRepository) ListBlockedUsers(
	ctx context.Context,
	blockerID uuid.UserID,
	cursorBlockedID *uuid.UUID,
	pageSize int,
) ([]domain.UserBlockRecord, *uuid.UUID, bool, error) {
	if err := r.ensureReady(); err != nil {
		return nil, nil, false, err
	}
	if blockerID.IsNil() {
		return nil, nil, false, fmt.Errorf("%w: blocker_user_id is required", domain.ErrInvalidArgument)
	}
	if pageSize < 1 || pageSize > domain.MaxPageSize {
		return nil, nil, false, fmt.Errorf("%w: page_size must be in [1, %d]", domain.ErrInvalidArgument, domain.MaxPageSize)
	}

	var cursorArg *uuid.UUID
	if cursorBlockedID != nil && !cursorBlockedID.IsNil() {
		c := *cursorBlockedID
		cursorArg = &c
	}

	const sqlList = `
		SELECT blocker_user_id, blocked_user_id, scope, created_at
		FROM chat.user_blocks
		WHERE blocker_user_id = $1
			AND ($2::uuid IS NULL OR blocked_user_id > $2)
		ORDER BY blocked_user_id ASC
		LIMIT $3
	`
	rows, err := r.pool.Query(ctx, sqlList, blockerID.UUID(), cursorArg, pageSize+1)
	if err != nil {
		return nil, nil, false, fmt.Errorf("list chat.user_blocks: %w", mapPGError(err))
	}
	defer rows.Close()

	blocks := make([]domain.UserBlockRecord, 0, pageSize+1)
	for rows.Next() {
		var (
			rawBlocker uuid.UUID
			rawBlocked uuid.UUID
			rawScope   string
			createdAt  time.Time
		)
		if scanErr := rows.Scan(&rawBlocker, &rawBlocked, &rawScope, &createdAt); scanErr != nil {
			return nil, nil, false, fmt.Errorf("scan chat.user_blocks: %w", scanErr)
		}
		b1, e1 := uuid.UserIDFromUUID(rawBlocker)
		b2, e2 := uuid.UserIDFromUUID(rawBlocked)
		if e1 != nil || e2 != nil {
			return nil, nil, false, fmt.Errorf("%w: invalid user_blocks uuid", domain.ErrFailedPrecondition)
		}
		blocks = append(blocks, domain.UserBlockRecord{
			BlockerUserID: b1,
			BlockedUserID: b2,
			Scope:         domain.BlockScope(rawScope),
			CreatedAt:     createdAt,
		})
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, nil, false, fmt.Errorf("iterate chat.user_blocks: %w", rowsErr)
	}

	hasMore := len(blocks) > pageSize
	if hasMore {
		blocks = blocks[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(blocks) > 0 {
		id := blocks[len(blocks)-1].BlockedUserID.UUID()
		nextCursor = &id
	}
	return blocks, nextCursor, hasMore, nil
}

// CheckUsersBlocked reports directional and symmetric BLOCK state between userA and userB.
func (r *ChatRepository) CheckUsersBlocked(ctx context.Context, userA, userB uuid.UserID) (aBlockedB, bBlockedA bool, err error) {
	if err := r.ensureReady(); err != nil {
		return false, false, err
	}
	if userA.IsNil() || userB.IsNil() {
		return false, false, fmt.Errorf("%w: user_a_id and user_b_id are required", domain.ErrInvalidArgument)
	}
	if userA == userB {
		return false, false, nil
	}
	return checkUsersBlockedDB(ctx, r.pool, userA, userB)
}

func checkUsersBlockedDB(ctx context.Context, db DBTX, userA, userB uuid.UserID) (aBlockedB, bBlockedA bool, err error) {
	const sqlCheck = `
		SELECT
			COALESCE(BOOL_OR(blocker_user_id = $1 AND blocked_user_id = $2), false) AS a_blocked_b,
			COALESCE(BOOL_OR(blocker_user_id = $2 AND blocked_user_id = $1), false) AS b_blocked_a
		FROM chat.user_blocks
		WHERE scope = 'BLOCK'
			AND (
				(blocker_user_id = $1 AND blocked_user_id = $2)
				OR (blocker_user_id = $2 AND blocked_user_id = $1)
			)
	`
	if qryErr := db.QueryRow(ctx, sqlCheck, userA.UUID(), userB.UUID()).Scan(&aBlockedB, &bBlockedA); qryErr != nil {
		return false, false, fmt.Errorf("check bidirectional user_blocks: %w", mapPGError(qryErr))
	}
	return aBlockedB, bBlockedA, nil
}

func (r *ChatRepository) isUserMutedInChannel(ctx context.Context, channelID uuid.UUID, targetUserID uuid.UserID) (bool, error) {
	if err := r.ensureReady(); err != nil {
		return false, err
	}
	return isUserMutedInChannelDB(ctx, r.pool, channelID, targetUserID)
}

func isUserMutedInChannelDB(ctx context.Context, db DBTX, channelID uuid.UUID, targetUserID uuid.UserID) (bool, error) {
	const sqlMuted = `
		SELECT EXISTS (
			SELECT 1
			FROM chat.moderation_logs
			WHERE channel_id = $1
				AND target_user_id = $2
				AND action = 'MUTE_IN_GROUP'
		)
	`
	var muted bool
	if err := db.QueryRow(ctx, sqlMuted, channelID, targetUserID.UUID()).Scan(&muted); err != nil {
		return false, fmt.Errorf("check group channel mute: %w", mapPGError(err))
	}
	return muted, nil
}

// RedactMessageAndLog atomically replaces the target message's encrypted body_enc
// with "[redacted]" under its per-channel HKDF-SHA-384 subkey, appends an
// immutable moderation_logs entry, and enqueues ChatMessageModeratedEvent.
func (r *ChatRepository) RedactMessageAndLog(
	ctx context.Context,
	p RedactMessageParams,
	buildOutbox func(log domain.ModerationLogRecord) (domain.OutboxEvent, error),
) (domain.ModerationLogRecord, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ModerationLogRecord{}, err
	}

	var modLog domain.ModerationLogRecord
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const sqlLockMsg = `
			SELECT sender_user_id
			FROM chat.messages
			WHERE id = $1 AND channel_id = $2
			FOR UPDATE
		`
		var rawSender uuid.UUID
		if lockErr := tx.QueryRow(txCtx, sqlLockMsg, p.MessageID, p.ChannelID).Scan(&rawSender); lockErr != nil {
			return mapPGError(lockErr)
		}
		senderID, senderErr := uuid.UserIDFromUUID(rawSender)
		if senderErr != nil {
			return senderErr
		}

		sealedRedacted, sealErr := r.keyRing.Seal(txCtx, messageBodyAAD(p.MessageID, p.ChannelID, senderID), []byte(domain.RedactedBodyPlaceholder))
		if sealErr != nil {
			return fmt.Errorf("seal redacted message body_enc: %w", sealErr)
		}
		const sqlUpdateMsg = `
			UPDATE chat.messages
			SET body_enc = $3,
				tabletop_card_enc = NULL,
				body_char_len = $4,
				is_redacted = true
			WHERE id = $1 AND channel_id = $2
		`
		if _, upErr := tx.Exec(txCtx, sqlUpdateMsg, p.MessageID, p.ChannelID, sealedRedacted, int16(len(domain.RedactedBodyPlaceholder))); upErr != nil {
			return fmt.Errorf("redact chat.messages row: %w", mapPGError(upErr))
		}

		rec, insErr := r.insertModerationLogTx(txCtx, tx, RecordModerationParams{
			ChannelID:      p.ChannelID,
			MessageID:      &p.MessageID,
			ActorUserID:    p.ActorUserID,
			TargetUserID:   &senderID,
			Action:         domain.ModerationActionRedactMessage,
			Reason:         p.Reason,
			ServiceVersion: p.ServiceVersion,
			Now:            p.Now,
		})
		if insErr != nil {
			return insErr
		}
		if buildOutbox != nil {
			ev, evErr := buildOutbox(rec)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		modLog = rec
		return nil
	})
	if err != nil {
		return domain.ModerationLogRecord{}, err
	}
	return modLog, nil
}

// RecordModerationLog inserts an encrypted immutable entry into chat.moderation_logs
// and enqueues ChatMessageModeratedEvent inside the same transaction.
func (r *ChatRepository) RecordModerationLog(
	ctx context.Context,
	p RecordModerationParams,
	buildOutbox func(log domain.ModerationLogRecord) (domain.OutboxEvent, error),
) (domain.ModerationLogRecord, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ModerationLogRecord{}, err
	}

	var modLog domain.ModerationLogRecord
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		if p.MessageID != nil && !p.MessageID.IsNil() {
			var exists bool
			const sqlCheckMsg = `SELECT EXISTS (SELECT 1 FROM chat.messages WHERE id = $1 AND channel_id = $2)`
			if chkErr := tx.QueryRow(txCtx, sqlCheckMsg, *p.MessageID, p.ChannelID).Scan(&exists); chkErr != nil {
				return fmt.Errorf("verify moderation message_id: %w", mapPGError(chkErr))
			}
			if !exists {
				return fmt.Errorf("%w: target message_id not found in channel", domain.ErrNotFound)
			}
		}
		rec, insErr := r.insertModerationLogTx(txCtx, tx, p)
		if insErr != nil {
			return insErr
		}
		if buildOutbox != nil {
			ev, evErr := buildOutbox(rec)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		modLog = rec
		return nil
	})
	if err != nil {
		return domain.ModerationLogRecord{}, err
	}
	return modLog, nil
}

func (r *ChatRepository) insertModerationLogTx(ctx context.Context, tx pgx.Tx, p RecordModerationParams) (domain.ModerationLogRecord, error) {
	logID, idErr := uuid.NewV7()
	if idErr != nil {
		return domain.ModerationLogRecord{}, fmt.Errorf("generate chat.moderation_logs uuidv7: %w", idErr)
	}
	reasonEnc, sealErr := r.keyRing.Seal(ctx, moderationReasonAAD(logID, p.ChannelID, p.ActorUserID), []byte(p.Reason))
	if sealErr != nil {
		return domain.ModerationLogRecord{}, fmt.Errorf("seal chat.moderation_logs.reason_enc: %w", sealErr)
	}

	var msgArg uuid.NullUUID
	if p.MessageID != nil && !p.MessageID.IsNil() {
		msgArg = uuid.NullUUID{UUID: *p.MessageID, Valid: true}
	}
	var targetArg uuid.NullUUID
	if p.TargetUserID != nil && !p.TargetUserID.IsNil() {
		targetArg = uuid.NullUUID{UUID: p.TargetUserID.UUID(), Valid: true}
	}

	const sqlInsert = `
		INSERT INTO chat.moderation_logs (id, channel_id, message_id, actor_user_id, target_user_id, action, reason_enc, service_version, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING occurred_at
	`
	var occurredAt time.Time
	if insErr := tx.QueryRow(
		ctx,
		sqlInsert,
		logID,
		p.ChannelID,
		msgArg,
		p.ActorUserID.UUID(),
		targetArg,
		string(p.Action),
		reasonEnc,
		p.ServiceVersion,
		p.Now.UTC(),
	).Scan(&occurredAt); insErr != nil {
		return domain.ModerationLogRecord{}, fmt.Errorf("insert chat.moderation_logs: %w", mapPGError(insErr))
	}

	return domain.ModerationLogRecord{
		ID:              logID,
		ChannelID:       p.ChannelID,
		TargetMessageID: p.MessageID,
		ActorUserID:     p.ActorUserID,
		TargetUserID:    p.TargetUserID,
		Action:          p.Action,
		Reason:          p.Reason,
		ServiceVersion:  p.ServiceVersion,
		OccurredAt:      occurredAt,
	}, nil
}

// CollectUserDataExport gathers strictly the data subject's own World Server
// preference, outgoing user blocks/mutes, channel read markers, and decrypted
// sent messages (never exposing third-party messages or moderation reports per
// GDPR Art. 15(4)).
func (r *ChatRepository) CollectUserDataExport(ctx context.Context, userID uuid.UserID, now time.Time) (domain.UserDataExport, error) {
	if err := r.ensureReady(); err != nil {
		return domain.UserDataExport{}, err
	}
	if userID.IsNil() {
		return domain.UserDataExport{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}

	out := domain.UserDataExport{
		SchemaVersion: exportSchemaVersion,
		Service:       chatServiceContextName,
		UserID:        userID.String(),
		ExportedAt:    now.UTC(),
	}

	pref, err := r.loadExportPreference(ctx, userID)
	if err != nil {
		return domain.UserDataExport{}, err
	}
	out.WorldPreference = pref

	blocks, err := r.loadExportBlocks(ctx, userID)
	if err != nil {
		return domain.UserDataExport{}, err
	}
	out.UserBlocks = blocks

	markers, err := r.loadExportReadMarkers(ctx, userID)
	if err != nil {
		return domain.UserDataExport{}, err
	}
	out.ReadMarkers = markers

	sentMsgs, err := r.loadExportSentMessages(ctx, userID)
	if err != nil {
		return domain.UserDataExport{}, err
	}
	out.SentMessages = sentMsgs

	return out, nil
}

func (r *ChatRepository) loadExportPreference(ctx context.Context, userID uuid.UserID) (*domain.ExportWorldPreference, error) {
	const sqlPref = `
		SELECT p.world_server_id, ws.slug, p.switched_at, p.updated_at
		FROM chat.user_world_preferences p
		JOIN chat.world_servers ws ON ws.id = p.world_server_id
		WHERE p.user_id = $1
	`
	var (
		worldID    uuid.UUID
		slug       string
		switchedAt time.Time
		updatedAt  time.Time
	)
	err := r.pool.QueryRow(ctx, sqlPref, userID.UUID()).Scan(&worldID, &slug, &switchedAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("export user_world_preferences: %w", mapPGError(err))
	}
	return &domain.ExportWorldPreference{
		WorldServerID:   worldID.String(),
		WorldServerSlug: slug,
		SwitchedAt:      switchedAt.UTC(),
		UpdatedAt:       updatedAt.UTC(),
	}, nil
}

func (r *ChatRepository) loadExportBlocks(ctx context.Context, userID uuid.UserID) ([]domain.ExportUserBlock, error) {
	const sqlBlocks = `
		SELECT blocked_user_id, scope, created_at
		FROM chat.user_blocks
		WHERE blocker_user_id = $1
		ORDER BY blocked_user_id ASC
	`
	rows, err := r.pool.Query(ctx, sqlBlocks, userID.UUID())
	if err != nil {
		return nil, fmt.Errorf("export user_blocks: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.ExportUserBlock
	for rows.Next() {
		var (
			blockedID uuid.UUID
			scope     string
			createdAt time.Time
		)
		if scanErr := rows.Scan(&blockedID, &scope, &createdAt); scanErr != nil {
			return nil, fmt.Errorf("scan export user_blocks: %w", scanErr)
		}
		out = append(out, domain.ExportUserBlock{
			BlockedUserID: blockedID.String(),
			Scope:         domain.BlockScope(scope),
			CreatedAt:     createdAt.UTC(),
		})
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate export user_blocks: %w", rowsErr)
	}
	return out, nil
}

func (r *ChatRepository) loadExportReadMarkers(ctx context.Context, userID uuid.UserID) ([]domain.ExportReadMarker, error) {
	const sqlMarkers = `
		SELECT channel_id, last_read_message_id, updated_at
		FROM chat.channel_read_markers
		WHERE user_id = $1
		ORDER BY channel_id ASC
	`
	rows, err := r.pool.Query(ctx, sqlMarkers, userID.UUID())
	if err != nil {
		return nil, fmt.Errorf("export channel_read_markers: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.ExportReadMarker
	for rows.Next() {
		var (
			channelID uuid.UUID
			msgID     uuid.UUID
			updatedAt time.Time
		)
		if scanErr := rows.Scan(&channelID, &msgID, &updatedAt); scanErr != nil {
			return nil, fmt.Errorf("scan export channel_read_markers: %w", scanErr)
		}
		out = append(out, domain.ExportReadMarker{
			ChannelID:         channelID.String(),
			LastReadMessageID: msgID.String(),
			UpdatedAt:         updatedAt.UTC(),
		})
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate export channel_read_markers: %w", rowsErr)
	}
	return out, nil
}

func (r *ChatRepository) loadExportSentMessages(ctx context.Context, userID uuid.UserID) ([]domain.ExportSentMessage, error) {
	const sqlMsgs = `
		SELECT
			m.id, m.channel_id, c.channel_type, c.world_server_id, c.group_id,
			c.dm_user_low_id, c.dm_user_high_id, m.message_kind, m.body_enc,
			m.tabletop_card_enc, m.body_char_len, m.is_redacted, m.sent_at
		FROM chat.messages m
		JOIN chat.channels c ON c.id = m.channel_id
		WHERE m.sender_user_id = $1
		ORDER BY m.id ASC
	`
	rows, err := r.pool.Query(ctx, sqlMsgs, userID.UUID())
	if err != nil {
		return nil, fmt.Errorf("export sent messages: %w", mapPGError(err))
	}
	defer rows.Close()

	var out []domain.ExportSentMessage
	for rows.Next() {
		var (
			msgID      uuid.UUID
			channelID  uuid.UUID
			chTypeStr  string
			worldID    uuid.NullUUID
			groupID    uuid.NullUUID
			dmLow      uuid.NullUUID
			dmHigh     uuid.NullUUID
			kindStr    string
			bodyEnc    []byte
			cardEnc    []byte
			charLen    int16
			isRedacted bool
			sentAt     time.Time
		)
		if scanErr := rows.Scan(
			&msgID, &channelID, &chTypeStr, &worldID, &groupID,
			&dmLow, &dmHigh, &kindStr, &bodyEnc,
			&cardEnc, &charLen, &isRedacted, &sentAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan export sent message: %w", scanErr)
		}

		bodyBytes, openErr := r.keyRing.Open(ctx, messageBodyAAD(msgID, channelID, userID), bodyEnc)
		if openErr != nil {
			return nil, fmt.Errorf("decrypt export message %s body_enc: %w", msgID, openErr)
		}
		card, cardErr := r.openOptionalCard(ctx, msgID, channelID, userID, cardEnc)
		if cardErr != nil {
			return nil, cardErr
		}

		entry := domain.ExportSentMessage{
			MessageID:    msgID.String(),
			ChannelID:    channelID.String(),
			ChannelType:  domain.ChannelType(chTypeStr),
			MessageKind:  domain.MessageKind(kindStr),
			Body:         string(bodyBytes),
			TabletopCard: card,
			BodyCharLen:  int32(charLen),
			IsRedacted:   isRedacted,
			SentAt:       sentAt.UTC(),
		}
		if worldID.Valid {
			entry.WorldServerID = worldID.UUID.String()
		}
		if groupID.Valid {
			entry.GroupID = groupID.UUID.String()
		}
		if entry.ChannelType == domain.ChannelTypeDirect && dmLow.Valid && dmHigh.Valid {
			if dmLow.UUID == userID.UUID() {
				entry.PeerUserID = dmHigh.UUID.String()
			} else {
				entry.PeerUserID = dmLow.UUID.String()
			}
		}
		out = append(out, entry)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate export sent messages: %w", rowsErr)
	}
	return out, nil
}

// ApplyUserErasure atomically redacts every sent message's body_enc to
// "[erased]" under its per-channel HKDF-SHA-384 subkey, clears tabletop cards,
// deletes user_world_preferences, user_blocks, and channel_read_markers for
// userID, and enqueues ChatUserErasureRedactedEvent (ADR-0025).
func (r *ChatRepository) ApplyUserErasure(
	ctx context.Context,
	userID uuid.UserID,
	buildOutbox func(res domain.ErasureResult) (domain.OutboxEvent, error),
) (domain.ErasureResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ErasureResult{}, err
	}
	if userID.IsNil() {
		return domain.ErasureResult{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}

	var result domain.ErasureResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		redactedCount, redactErr := r.redactSentMessagesForErasureTx(txCtx, tx, userID)
		if redactErr != nil {
			return redactErr
		}
		prefTag, prefErr := tx.Exec(txCtx, `DELETE FROM chat.user_world_preferences WHERE user_id = $1`, userID.UUID())
		if prefErr != nil {
			return fmt.Errorf("delete user_world_preferences on erasure: %w", mapPGError(prefErr))
		}
		blkTag, blkErr := tx.Exec(txCtx, `DELETE FROM chat.user_blocks WHERE blocker_user_id = $1 OR blocked_user_id = $1`, userID.UUID())
		if blkErr != nil {
			return fmt.Errorf("delete user_blocks on erasure: %w", mapPGError(blkErr))
		}
		mrkTag, mrkErr := tx.Exec(txCtx, `DELETE FROM chat.channel_read_markers WHERE user_id = $1`, userID.UUID())
		if mrkErr != nil {
			return fmt.Errorf("delete channel_read_markers on erasure: %w", mapPGError(mrkErr))
		}

		result = domain.ErasureResult{
			RedactedMessageCount:   redactedCount,
			DeletedPreferenceCount: clampRowsAffected(prefTag.RowsAffected()),
			DeletedBlockCount:      clampRowsAffected(blkTag.RowsAffected()),
			DeletedReadMarkerCount: clampRowsAffected(mrkTag.RowsAffected()),
		}
		if buildOutbox != nil {
			ev, evErr := buildOutbox(result)
			if evErr != nil {
				return evErr
			}
			if _, outErr := r.outbox.enqueue(txCtx, tx, ev); outErr != nil {
				return outErr
			}
		}
		return nil
	})
	if err != nil {
		return domain.ErasureResult{}, err
	}
	return result, nil
}

func (r *ChatRepository) redactSentMessagesForErasureTx(ctx context.Context, tx pgx.Tx, userID uuid.UserID) (int32, error) {
	const sqlSelect = `
		SELECT id, channel_id, body_enc, is_redacted
		FROM chat.messages
		WHERE sender_user_id = $1
		ORDER BY id ASC
		FOR UPDATE
	`
	rows, err := tx.Query(ctx, sqlSelect, userID.UUID())
	if err != nil {
		return 0, fmt.Errorf("lock sent messages for gdpr erasure: %w", mapPGError(err))
	}
	type msgTarget struct {
		bodyEnc    []byte
		id         uuid.UUID
		channelID  uuid.UUID
		isRedacted bool
	}
	var targets []msgTarget
	for rows.Next() {
		var item msgTarget
		if scanErr := rows.Scan(&item.id, &item.channelID, &item.bodyEnc, &item.isRedacted); scanErr != nil {
			rows.Close()
			return 0, fmt.Errorf("scan sent message for gdpr erasure: %w", scanErr)
		}
		targets = append(targets, item)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		return 0, fmt.Errorf("iterate sent messages for gdpr erasure: %w", rowsErr)
	}
	rows.Close()

	var redactedCount int32
	for _, tgt := range targets {
		aad := messageBodyAAD(tgt.id, tgt.channelID, userID)
		plainBytes, openErr := r.keyRing.Open(ctx, aad, tgt.bodyEnc)
		if openErr == nil && tgt.isRedacted && string(plainBytes) == domain.ErasedBodyPlaceholder {
			continue
		}
		sealed, sealErr := r.keyRing.Seal(ctx, aad, []byte(domain.ErasedBodyPlaceholder))
		if sealErr != nil {
			return 0, fmt.Errorf("seal erased message %s: %w", tgt.id, sealErr)
		}
		const sqlUpdate = `
			UPDATE chat.messages
			SET body_enc = $2,
				tabletop_card_enc = NULL,
				body_char_len = $3,
				is_redacted = true
			WHERE id = $1
		`
		if _, upErr := tx.Exec(ctx, sqlUpdate, tgt.id, sealed, int16(len(domain.ErasedBodyPlaceholder))); upErr != nil {
			return 0, fmt.Errorf("update erased message %s: %w", tgt.id, mapPGError(upErr))
		}
		redactedCount++
	}
	return redactedCount, nil
}

// GetWorldServerByID queries a read-only WorldServer projection from
// chat.world_servers joined with its GLOBAL channel when running without a
// remote chat-world-registry endpoint in local mode.
func (r *ChatRepository) GetWorldServerByID(ctx context.Context, worldServerID uuid.UUID) (domain.WorldServer, error) {
	if err := r.ensureReady(); err != nil {
		return domain.WorldServer{}, err
	}
	if worldServerID.IsNil() {
		return domain.WorldServer{}, fmt.Errorf("%w: world_server_id is required", domain.ErrInvalidArgument)
	}
	const sqlSelect = `
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language,
			ws.category, ws.status, ws.max_capacity, ws.active_occupancy,
			ws.population_band, ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers ws
		LEFT JOIN chat.channels ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		WHERE ws.id = $1
	`
	srv, err := scanWorldServerRow(r.pool.QueryRow(ctx, sqlSelect, worldServerID))
	if err != nil {
		return domain.WorldServer{}, mapPGError(err)
	}
	return srv, nil
}

// RecommendOnlineWorldServer selects the least-loaded ONLINE or HIGH_LOAD
// World Chat Server directly from chat.world_servers for local fallback mode.
func (r *ChatRepository) RecommendOnlineWorldServer(ctx context.Context) (domain.WorldServer, error) {
	if err := r.ensureReady(); err != nil {
		return domain.WorldServer{}, err
	}
	const sqlSelect = `
		SELECT
			ws.id, ws.slug, ws.display_name, ws.region, ws.language,
			ws.category, ws.status, ws.max_capacity, ws.active_occupancy,
			ws.population_band, ch.id, ws.created_at, ws.updated_at
		FROM chat.world_servers ws
		LEFT JOIN chat.channels ch
			ON ch.world_server_id = ws.id AND ch.channel_type = 'GLOBAL'
		WHERE ws.status IN ('ONLINE', 'HIGH_LOAD')
			AND ws.active_occupancy < ws.max_capacity
		ORDER BY (ws.active_occupancy::double precision / ws.max_capacity::double precision) ASC, ws.id ASC
		LIMIT 1
	`
	srv, err := scanWorldServerRow(r.pool.QueryRow(ctx, sqlSelect))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorldServer{}, fmt.Errorf("%w: no eligible online world server available", domain.ErrFailedPrecondition)
	}
	if err != nil {
		return domain.WorldServer{}, mapPGError(err)
	}
	return srv, nil
}

func (r *ChatRepository) ensureReady() error {
	if r == nil || r.pool == nil || r.keyRing == nil || r.outbox == nil {
		return fmt.Errorf("%w: chat repository is not initialized", domain.ErrFailedPrecondition)
	}
	return nil
}

func (r *ChatRepository) scanChannelRow(ctx context.Context, row pgx.Row) (domain.ChatChannel, error) {
	var (
		id        uuid.UUID
		rawType   string
		worldID   uuid.NullUUID
		groupID   uuid.NullUUID
		dmLow     uuid.NullUUID
		dmHigh    uuid.NullUUID
		customEnc []byte
		createdAt time.Time
	)
	if err := row.Scan(&id, &rawType, &worldID, &groupID, &dmLow, &dmHigh, &customEnc, &createdAt); err != nil {
		return domain.ChatChannel{}, err
	}
	return r.buildChatChannel(ctx, id, rawType, worldID, groupID, dmLow, dmHigh, customEnc, createdAt, uuid.NullUUID{}, 0)
}

func (r *ChatRepository) scanChannelWithMarkerRow(ctx context.Context, row pgx.Row) (domain.ChatChannel, error) {
	var (
		id          uuid.UUID
		rawType     string
		worldID     uuid.NullUUID
		groupID     uuid.NullUUID
		dmLow       uuid.NullUUID
		dmHigh      uuid.NullUUID
		customEnc   []byte
		createdAt   time.Time
		lastReadID  uuid.NullUUID
		unreadCount int32
	)
	if err := row.Scan(&id, &rawType, &worldID, &groupID, &dmLow, &dmHigh, &customEnc, &createdAt, &lastReadID, &unreadCount); err != nil {
		return domain.ChatChannel{}, err
	}
	return r.buildChatChannel(ctx, id, rawType, worldID, groupID, dmLow, dmHigh, customEnc, createdAt, lastReadID, unreadCount)
}

func (r *ChatRepository) buildChatChannel(
	ctx context.Context,
	id uuid.UUID,
	rawType string,
	worldID, groupID, dmLow, dmHigh uuid.NullUUID,
	customEnc []byte,
	createdAt time.Time,
	lastReadID uuid.NullUUID,
	unreadCount int32,
) (domain.ChatChannel, error) {
	ch := domain.ChatChannel{
		ID:          id,
		ChannelType: domain.ChannelType(rawType),
		CreatedAt:   createdAt.UTC(),
		UnreadCount: unreadCount,
	}
	if worldID.Valid {
		w := worldID.UUID
		ch.WorldServerID = &w
	}
	if groupID.Valid {
		gid, gidErr := uuid.GroupIDFromUUID(groupID.UUID)
		if gidErr != nil {
			return domain.ChatChannel{}, gidErr
		}
		ch.GroupID = &gid
	}
	if dmLow.Valid {
		uid, uidErr := uuid.UserIDFromUUID(dmLow.UUID)
		if uidErr != nil {
			return domain.ChatChannel{}, uidErr
		}
		ch.DMUserLowID = &uid
	}
	if dmHigh.Valid {
		uid, uidErr := uuid.UserIDFromUUID(dmHigh.UUID)
		if uidErr != nil {
			return domain.ChatChannel{}, uidErr
		}
		ch.DMUserHighID = &uid
	}
	if lastReadID.Valid {
		lr := lastReadID.UUID
		ch.LastReadMessageID = &lr
	}
	if len(customEnc) > 0 {
		plain, openErr := r.keyRing.Open(ctx, channelCustomNameAAD(id), customEnc)
		if openErr != nil {
			return domain.ChatChannel{}, fmt.Errorf("decrypt chat.channels %s custom_name_enc: %w", id, openErr)
		}
		name := string(plain)
		ch.CustomName = &name
	}
	return ch, nil
}

func (r *ChatRepository) scanAndOpenMessageRow(ctx context.Context, row pgx.Row, ch domain.ChatChannel) (domain.ChatMessage, error) {
	var (
		msgID       uuid.UUID
		channelID   uuid.UUID
		rawSender   uuid.UUID
		clientMsgID uuid.NullUUID
		rawKind     string
		bodyEnc     []byte
		cardEnc     []byte
		charLen     int16
		isRedacted  bool
		sentAt      time.Time
	)
	if err := row.Scan(&msgID, &channelID, &rawSender, &clientMsgID, &rawKind, &bodyEnc, &cardEnc, &charLen, &isRedacted, &sentAt); err != nil {
		return domain.ChatMessage{}, mapPGError(err)
	}
	senderID, senderErr := uuid.UserIDFromUUID(rawSender)
	if senderErr != nil {
		return domain.ChatMessage{}, senderErr
	}

	bodyPlain, openErr := r.keyRing.Open(ctx, messageBodyAAD(msgID, channelID, senderID), bodyEnc)
	if openErr != nil {
		return domain.ChatMessage{}, fmt.Errorf("decrypt chat.messages %s body_enc: %w", msgID, openErr)
	}
	card, cardErr := r.openOptionalCard(ctx, msgID, channelID, senderID, cardEnc)
	if cardErr != nil {
		return domain.ChatMessage{}, cardErr
	}

	var clientIDPtr *uuid.UUID
	if clientMsgID.Valid {
		cid := clientMsgID.UUID
		clientIDPtr = &cid
	}

	return domain.ChatMessage{
		ID:            msgID,
		ChannelID:     channelID,
		ChannelType:   ch.ChannelType,
		WorldServerID: ch.WorldServerID,
		GroupID:       ch.GroupID,
		SenderUserID:  senderID,
		ClientMsgID:   clientIDPtr,
		MessageKind:   domain.MessageKind(rawKind),
		Body:          string(bodyPlain),
		TabletopCard:  card,
		BodyCharLen:   int32(charLen),
		IsRedacted:    isRedacted,
		SentAt:        sentAt.UTC(),
	}, nil
}

func (r *ChatRepository) openOptionalCard(ctx context.Context, msgID, channelID uuid.UUID, senderID uuid.UserID, cardEnc []byte) (*domain.TabletopEventCard, error) {
	if len(cardEnc) == 0 {
		return nil, nil
	}
	plain, err := r.keyRing.Open(ctx, tabletopCardAAD(msgID, channelID, senderID), cardEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypt chat.messages %s tabletop_card_enc: %w", msgID, err)
	}
	var card domain.TabletopEventCard
	if jsonErr := json.Unmarshal(plain, &card); jsonErr != nil {
		return nil, fmt.Errorf("unmarshal chat.messages %s tabletop_card: %w", msgID, jsonErr)
	}
	return &card, nil
}

func scanWorldServerRow(row pgx.Row) (domain.WorldServer, error) {
	var rec worldServerScanRecord
	if err := row.Scan(
		&rec.id,
		&rec.slug,
		&rec.displayName,
		&rec.region,
		&rec.language,
		&rec.rawCategory,
		&rec.rawStatus,
		&rec.maxCapacity,
		&rec.activeOccupancy,
		&rec.rawBand,
		&rec.globalChannelID,
		&rec.createdAt,
		&rec.updatedAt,
	); err != nil {
		return domain.WorldServer{}, err
	}
	return rec.toDomain(), nil
}

type worldServerScanRecord struct {
	createdAt       time.Time
	updatedAt       time.Time
	slug            string
	displayName     string
	region          string
	language        string
	rawCategory     string
	rawStatus       string
	rawBand         string
	globalChannelID uuid.NullUUID
	id              uuid.UUID
	maxCapacity     int32
	activeOccupancy int32
}

func (r worldServerScanRecord) toDomain() domain.WorldServer {
	var globalCh *uuid.UUID
	if r.globalChannelID.Valid {
		ch := r.globalChannelID.UUID
		globalCh = &ch
	}
	return domain.WorldServer{
		ID:              r.id,
		Slug:            r.slug,
		DisplayName:     r.displayName,
		Region:          r.region,
		Language:        r.language,
		Category:        domain.WorldServerCategory(strings.TrimSpace(r.rawCategory)),
		Status:          domain.WorldServerStatus(strings.TrimSpace(r.rawStatus)),
		MaxCapacity:     r.maxCapacity,
		ActiveOccupancy: r.activeOccupancy,
		PopulationBand:  domain.PopulationBand(strings.TrimSpace(r.rawBand)),
		GlobalChannelID: globalCh,
		CreatedAt:       r.createdAt.UTC(),
		UpdatedAt:       r.updatedAt.UTC(),
	}
}

func clampRowsAffected(n int64) int32 {
	if n <= 0 {
		return 0
	}
	if n > 0x7fffffff {
		return 0x7fffffff
	}
	return int32(n)
}
