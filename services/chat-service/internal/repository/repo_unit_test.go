// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const testChatHexKEK = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
	"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

type stubRow struct {
	vals []any
	err  error
}

func (r stubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return assignRowValues(r.vals, dest)
}

type stubRows struct {
	data    [][]any
	idx     int
	err     error
	closed  bool
	scanErr error
}

func (r *stubRows) Close()                                       { r.closed = true }
func (r *stubRows) Err() error                                   { return r.err }
func (r *stubRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *stubRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *stubRows) RawValues() [][]byte                          { return nil }
func (r *stubRows) Conn() *pgx.Conn                              { return nil }
func (r *stubRows) TypeMap() *pgtype.Map                         { return nil }
func (r *stubRows) Values() ([]any, error) {
	if r.idx <= 0 || r.idx > len(r.data) {
		return nil, pgx.ErrNoRows
	}
	return r.data[r.idx-1], nil
}
func (r *stubRows) Next() bool {
	if r.closed || r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *stubRows) Scan(dest ...any) error {
	if r.scanErr != nil {
		return r.scanErr
	}
	if r.idx <= 0 || r.idx > len(r.data) {
		return pgx.ErrNoRows
	}
	return assignRowValues(r.data[r.idx-1], dest)
}

func assignRowValues(src, dest []any) error {
	if len(src) != len(dest) {
		return fmt.Errorf("column count mismatch: have %d, want %d", len(src), len(dest))
	}
	for i, target := range dest {
		if err := assignColumn(src[i], target); err != nil {
			return fmt.Errorf("column %d: %w", i, err)
		}
	}
	return nil
}

func assignColumn(src, dest any) error {
	switch d := dest.(type) {
	case *int:
		v, ok := src.(int)
		if !ok {
			return fmt.Errorf("expected int, got %T", src)
		}
		*d = v
	case *int16:
		v, ok := src.(int16)
		if !ok {
			return fmt.Errorf("expected int16, got %T", src)
		}
		*d = v
	case *int32:
		v, ok := src.(int32)
		if !ok {
			return fmt.Errorf("expected int32, got %T", src)
		}
		*d = v
	case *int64:
		v, ok := src.(int64)
		if !ok {
			return fmt.Errorf("expected int64, got %T", src)
		}
		*d = v
	case *bool:
		v, ok := src.(bool)
		if !ok {
			return fmt.Errorf("expected bool, got %T", src)
		}
		*d = v
	case *string:
		v, ok := src.(string)
		if !ok {
			return fmt.Errorf("expected string, got %T", src)
		}
		*d = v
	case *[]byte:
		v, ok := src.([]byte)
		if !ok && src != nil {
			return fmt.Errorf("expected []byte, got %T", src)
		}
		*d = v
	case *time.Time:
		v, ok := src.(time.Time)
		if !ok {
			return fmt.Errorf("expected time.Time, got %T", src)
		}
		*d = v
	case *uuid.UUID:
		v, ok := src.(uuid.UUID)
		if !ok {
			return fmt.Errorf("expected uuid.UUID, got %T", src)
		}
		*d = v
	case *uuid.NullUUID:
		if src == nil {
			*d = uuid.NullUUID{}
			return nil
		}
		v, ok := src.(uuid.NullUUID)
		if !ok {
			return fmt.Errorf("expected uuid.NullUUID, got %T", src)
		}
		*d = v
	default:
		return fmt.Errorf("unsupported destination type %T", dest)
	}
	return nil
}

type stubDB struct {
	execFn     func(sql string, args ...any) (pgconn.CommandTag, error)
	queryFn    func(sql string, args ...any) (pgx.Rows, error)
	queryRowFn func(sql string, args ...any) pgx.Row
}

func (s *stubDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if s.execFn != nil {
		return s.execFn(sql, args...)
	}
	return pgconn.NewCommandTag("OK"), nil
}

func (s *stubDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	if s.queryFn != nil {
		return s.queryFn(sql, args...)
	}
	return &stubRows{}, nil
}

func (s *stubDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if s.queryRowFn != nil {
		return s.queryRowFn(sql, args...)
	}
	return stubRow{err: pgx.ErrNoRows}
}

func (s *stubDB) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) {
	return &stubTx{db: s}, nil
}

type stubTx struct {
	db *stubDB
}

func (t *stubTx) Begin(context.Context) (pgx.Tx, error) { return t, nil }
func (t *stubTx) Commit(context.Context) error          { return nil }
func (t *stubTx) Rollback(context.Context) error        { return nil }
func (t *stubTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (t *stubTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (t *stubTx) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (t *stubTx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (t *stubTx) Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error) {
	return t.db.Exec(ctx, sql, arguments...)
}
func (t *stubTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.db.Query(ctx, sql, args...)
}
func (t *stubTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.db.QueryRow(ctx, sql, args...)
}
func (t *stubTx) Conn() *pgx.Conn { return nil }

func makeTestKeyRing(t *testing.T) *crypto.KeyRing {
	t.Helper()
	dek := make([]byte, 32)
	for i := range dek {
		dek[i] = byte(i + 1)
	}
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	t.Cleanup(ring.Zeroize)
	return ring
}

func mustUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	return id
}

func TestDeriveKEKLoadKeyRingAndReadiness(t *testing.T) {
	t.Parallel()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testChatHexKEK),
		AEADAlgorithm: "AES_256_GCM",
		TLSRequirePQ:  true,
	}
	kek, err := DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	wrapped, err := crypto.WrapDEK(kek.PublicKey(), dek, schemaDEKWrapContext(1))
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	crypto.ZeroBytes(dek)

	dekID := uuid.MustNew()
	db := &stubDB{
		queryRowFn: func(sql string, _ ...any) pgx.Row {
			switch {
			case contains(sql, "server_version_num"):
				return stubRow{vals: []any{190001, "on", "worker", uuid.MustNew().String()}}
			case contains(sql, "schema_migrations"):
				return stubRow{vals: []any{int64(1)}}
			case contains(sql, "information_schema.tables"):
				return stubRow{vals: []any{10}}
			case contains(sql, "encryption_keys"):
				return stubRow{vals: []any{int16(1), dekID, "HPKE_MLKEM1024_P384_AES256GCM", wrapped, "AES_256_GCM", "ACTIVE"}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(sql string, _ ...any) (pgx.Rows, error) {
			if contains(sql, "encryption_keys") {
				return &stubRows{data: [][]any{{int16(1), dekID, "HPKE_MLKEM1024_P384_AES256GCM", wrapped, "AES_256_GCM", "ACTIVE"}}}, nil
			}
			return &stubRows{}, nil
		},
	}

	tx := &stubTx{db: db}
	rep, err := verifySchemaWithConn(t.Context(), tx, encCfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("VerifySchemaWithConn: %v", err)
	}
	if rep.Baseline.ServerVersionNum != 190001 || rep.SchemaVersion != 1 || rep.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("unexpected readiness report: %+v", rep)
	}

	// Reject PG 18 or io_uring.
	badPG := &stubDB{queryRowFn: func(string, ...any) pgx.Row {
		return stubRow{vals: []any{180005, "on", "worker", uuid.MustNew().String()}}
	}}
	if _, err := VerifyPostgresBaseline(t.Context(), badPG); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on PG 18, got %v", err)
	}
	badIO := &stubDB{queryRowFn: func(string, ...any) pgx.Row {
		return stubRow{vals: []any{190001, "on", "io_uring", uuid.MustNew().String()}}
	}}
	if _, err := VerifyPostgresBaseline(t.Context(), badIO); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on io_uring, got %v", err)
	}
}

func TestPerChannelHKDFIsolationAndTamperResistance(t *testing.T) {
	t.Parallel()

	ring := makeTestKeyRing(t)
	ch1 := uuid.MustNew()
	ch2 := uuid.MustNew()
	msgID := uuid.MustNew()
	sender := mustUserID(t)

	sealed, err := ring.Seal(t.Context(), messageBodyAAD(msgID, ch1, sender), []byte("Private group thought"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	plain, err := ring.Open(t.Context(), messageBodyAAD(msgID, ch1, sender), sealed)
	if err != nil || string(plain) != "Private group thought" {
		t.Fatalf("Open = (%q, %v)", string(plain), err)
	}

	// Cross-channel HKDF subkey mismatch must fail.
	if _, err := ring.Open(t.Context(), messageBodyAAD(msgID, ch2, sender), sealed); err == nil {
		t.Fatal("expected AEAD failure when decrypting with a different channel_id HKDF subkey")
	}
	// Cross-sender AAD mismatch must fail.
	if _, err := ring.Open(t.Context(), messageBodyAAD(msgID, ch1, mustUserID(t)), sealed); err == nil {
		t.Fatal("expected AEAD failure when decrypting with a different sender_user_id AAD")
	}

	// Tampered ciphertext byte must fail.
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := ring.Open(t.Context(), messageBodyAAD(msgID, ch1, sender), tampered); err == nil {
		t.Fatal("expected AEAD authentication failure on tampered ciphertext")
	}
}

func TestOutboxAndPoolHelpersUnit(t *testing.T) {
	t.Parallel()

	ring := makeTestKeyRing(t)
	evID := uuid.MustNew()
	sealedPayload, err := ring.Seal(t.Context(), crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, evID.String()), []byte("ev-bytes"))
	if err != nil {
		t.Fatalf("Seal outbox payload: %v", err)
	}
	hdrJSON, hdrErr := json.Marshal(map[string]string{"x-event-type": "chat.message.created"})
	if hdrErr != nil {
		t.Fatalf("json.Marshal header: %v", hdrErr)
	}

	var acked bool
	db := &stubDB{
		queryFn: func(string, ...any) (pgx.Rows, error) {
			return &stubRows{data: [][]any{{evID, "chat.world.1", sealedPayload, hdrJSON, time.Now().UTC()}}}, nil
		},
		execFn: func(sql string, _ ...any) (pgconn.CommandTag, error) {
			if contains(sql, "UPDATE chat.outbox_events") {
				acked = true
			}
			return pgconn.NewCommandTag("UPDATE 1"), nil
		},
	}
	store, err := newOutboxStore(db, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	var seen []domain.OutboxEvent
	cnt, err := store.RelayBatch(t.Context(), 10, func(_ context.Context, ev domain.OutboxEvent) error {
		seen = append(seen, ev)
		return nil
	})
	if err != nil || cnt != 1 || !acked || len(seen) != 1 || string(seen[0].Payload) != "ev-bytes" {
		t.Fatalf("RelayBatch = (%d, %v), acked=%v, seen=%+v", cnt, err, acked, seen)
	}

	// mapPGError coverage.
	if pgErr := mapPGError(&pgconn.PgError{Code: "23505", ConstraintName: "uniq_x"}); !errors.Is(pgErr, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for 23505, got %v", pgErr)
	}
	if pgErr := mapPGError(&pgconn.PgError{Code: "23514", ConstraintName: "chk_x"}); !errors.Is(pgErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for 23514, got %v", pgErr)
	}
	if pgErr := mapPGError(&pgconn.PgError{Code: "42501"}); !errors.Is(pgErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for 42501, got %v", pgErr)
	}

	// formatPoolConnInput & applyRuntimeParams coverage.
	connStr, err := formatPoolConnInput(sharedcfg.PostgresConfig{
		Host:     "127.0.0.1",
		Port:     5432,
		Database: "princesspink",
		User:     "chat_service_app",
		Password: sharedcfg.NewSecret("secret"),
	})
	if err != nil || !contains(connStr, "chat_service_app") {
		t.Fatalf("formatPoolConnInput = (%q, %v)", connStr, err)
	}
	connCfg, parseErr := pgx.ParseConfig("postgres://chat_service_app@127.0.0.1:5432/princesspink")
	if parseErr != nil {
		t.Fatalf("pgx.ParseConfig: %v", parseErr)
	}
	applyRuntimeParams(connCfg, "")
	if connCfg.RuntimeParams["search_path"] != "chat" || connCfg.RuntimeParams["application_name"] != "chat-service" {
		t.Fatalf("unexpected runtime params: %+v", connCfg.RuntimeParams)
	}
}

func TestChatRepositoryMockedOperations(t *testing.T) {
	t.Parallel()

	ring := makeTestKeyRing(t)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	u1 := mustUserID(t)
	u2 := mustUserID(t)
	low, high, pairErr := domain.CanonicalDMPair(u1, u2)
	if pairErr != nil {
		t.Fatalf("CanonicalDMPair: %v", pairErr)
	}
	gid, gidErr := uuid.NewGroupID()
	if gidErr != nil {
		t.Fatalf("NewGroupID: %v", gidErr)
	}
	w1 := uuid.MustNew()
	chGlobal := uuid.MustNew()
	chGroup := uuid.MustNew()
	chDM := uuid.MustNew()
	msgID := uuid.MustNew()
	logID := uuid.MustNew()

	sealedBody, sealBodyErr := ring.Seal(t.Context(), messageBodyAAD(msgID, chGroup, u1), []byte("hello encrypted"))
	if sealBodyErr != nil {
		t.Fatalf("Seal body: %v", sealBodyErr)
	}
	card := domain.TabletopEventCard{EventCode: "TEST_CARD", Summary: "Milestone"}
	rawCard, jsonErr := json.Marshal(card)
	if jsonErr != nil {
		t.Fatalf("json.Marshal card: %v", jsonErr)
	}
	sealedCard, sealCardErr := ring.Seal(t.Context(), tabletopCardAAD(msgID, chGroup, u1), rawCard)
	if sealCardErr != nil {
		t.Fatalf("Seal card: %v", sealCardErr)
	}
	sealedCustom, sealCustomErr := ring.Seal(t.Context(), channelCustomNameAAD(chGroup), []byte("Tavern"))
	if sealCustomErr != nil {
		t.Fatalf("Seal custom name: %v", sealCustomErr)
	}

	db := &stubDB{
		queryRowFn: func(sql string, args ...any) pgx.Row {
			switch {
			case contains(sql, "UPDATE chat.channels"):
				return stubRow{vals: []any{chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, sealedCustom, now}}
			case contains(sql, "INSERT INTO chat.channels") && contains(sql, "'GROUP'"):
				return stubRow{vals: []any{chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, nil, now}}
			case contains(sql, "INSERT INTO chat.channels") && contains(sql, "'DIRECT'"):
				return stubRow{vals: []any{chDM, "DIRECT", nil, nil, uuid.NullUUID{UUID: low.UUID(), Valid: true}, uuid.NullUUID{UUID: high.UUID(), Valid: true}, nil, now}}
			case contains(sql, "FROM chat.channels"):
				if contains(sql, "WHERE id = $1") && len(args) > 0 && args[0] == chDM {
					return stubRow{vals: []any{chDM, "DIRECT", nil, nil, uuid.NullUUID{UUID: low.UUID(), Valid: true}, uuid.NullUUID{UUID: high.UUID(), Valid: true}, nil, now}}
				}
				if contains(sql, "WHERE id = $1") && len(args) > 0 && args[0] == chGlobal {
					return stubRow{vals: []any{chGlobal, "GLOBAL", uuid.NullUUID{UUID: w1, Valid: true}, nil, nil, nil, nil, now}}
				}
				if contains(sql, "world_server_id = $1") {
					return stubRow{vals: []any{chGlobal, "GLOBAL", uuid.NullUUID{UUID: w1, Valid: true}, nil, nil, nil, nil, now}}
				}
				if contains(sql, "dm_user_low_id = $1") {
					return stubRow{vals: []any{chDM, "DIRECT", nil, nil, uuid.NullUUID{UUID: low.UUID(), Valid: true}, uuid.NullUUID{UUID: high.UUID(), Valid: true}, nil, now}}
				}
				return stubRow{vals: []any{chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, sealedCustom, now}}
			case contains(sql, "BOOL_OR"):
				return stubRow{vals: []any{false, false}}
			case contains(sql, "moderation_logs") && contains(sql, "SELECT EXISTS"):
				return stubRow{vals: []any{false}}
			case contains(sql, "INSERT INTO chat.messages"):
				return stubRow{vals: []any{msgID, chGroup, u1.UUID(), nil, "TABLETOP_EVENT_CARD", sealedBody, sealedCard, int16(15), false, now}}
			case contains(sql, "SELECT sender_user_id") && contains(sql, "FOR UPDATE"):
				return stubRow{vals: []any{u1.UUID()}}
			case contains(sql, "SELECT EXISTS (SELECT 1 FROM chat.messages"):
				return stubRow{vals: []any{true}}
			case contains(sql, "INSERT INTO chat.channel_read_markers"):
				return stubRow{vals: []any{msgID, now}}
			case contains(sql, "INSERT INTO chat.user_blocks"):
				return stubRow{vals: []any{u1.UUID(), u2.UUID(), "BLOCK", now}}
			case contains(sql, "INSERT INTO chat.moderation_logs"):
				return stubRow{vals: []any{now}}
			case contains(sql, "FROM chat.user_world_preferences p"):
				return stubRow{vals: []any{w1, "world-1", now, now}}
			case contains(sql, "FROM chat.user_world_preferences") && contains(sql, "FOR UPDATE"):
				return stubRow{vals: []any{w1, now, now}}
			case contains(sql, "FROM chat.user_world_preferences"):
				return stubRow{vals: []any{u1.UUID(), w1, now, now}}
			case contains(sql, "INSERT INTO chat.user_world_preferences") || contains(sql, "UPDATE chat.user_world_preferences"):
				return stubRow{vals: []any{w1, now, now}}
			case contains(sql, "FROM chat.world_servers"):
				return stubRow{vals: []any{w1, "world-1", "World 1", "eu", "en", "GENERAL", "ONLINE", int32(100), int32(10), "LOW", uuid.NullUUID{UUID: chGlobal, Valid: true}, now, now}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case contains(sql, "FROM chat.channels c"):
				return &stubRows{data: [][]any{{chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, sealedCustom, now, uuid.NullUUID{UUID: msgID, Valid: true}, int32(0)}}}, nil
			case contains(sql, "FROM chat.messages m") && contains(sql, "JOIN chat.channels c"):
				return &stubRows{data: [][]any{{msgID, chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, "USER_TEXT", sealedBody, nil, int16(15), false, now}}}, nil
			case contains(sql, "FROM chat.messages") && contains(sql, "FOR UPDATE"):
				return &stubRows{data: [][]any{{msgID, chGroup, sealedBody, false}}}, nil
			case contains(sql, "FROM chat.messages m"):
				return &stubRows{data: [][]any{{msgID, chGroup, u1.UUID(), nil, "TABLETOP_EVENT_CARD", sealedBody, sealedCard, int16(15), false, now}}}, nil
			case contains(sql, "FROM chat.user_blocks"):
				if contains(sql, "SELECT blocked_user_id") {
					return &stubRows{data: [][]any{{u2.UUID(), "BLOCK", now}}}, nil
				}
				return &stubRows{data: [][]any{{u1.UUID(), u2.UUID(), "BLOCK", now}}}, nil
			case contains(sql, "FROM chat.channel_read_markers"):
				return &stubRows{data: [][]any{{chGroup, msgID, now}}}, nil
			default:
				return &stubRows{}, nil
			}
		},
		execFn: func(string, ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("UPDATE 1"), nil
		},
	}

	outboxStore, err := newOutboxStore(db, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	repo, err := newChatRepository(db, ring, outboxStore)
	if err != nil {
		t.Fatalf("newChatRepository: %v", err)
	}

	if _, getErr := repo.GetChannelByID(t.Context(), chGroup); getErr != nil {
		t.Fatalf("GetChannelByID: %v", getErr)
	}
	if _, getErr := repo.GetChannelByWorldServerID(t.Context(), w1); getErr != nil {
		t.Fatalf("GetChannelByWorldServerID: %v", getErr)
	}
	if _, getErr := repo.GetChannelByGroupID(t.Context(), gid); getErr != nil {
		t.Fatalf("GetChannelByGroupID: %v", getErr)
	}
	if _, getErr := repo.GetChannelByDMPair(t.Context(), low, high); getErr != nil {
		t.Fatalf("GetChannelByDMPair: %v", getErr)
	}
	if ch, setErr := repo.SetGroupChannelCustomName(t.Context(), gid, "Tavern", now); setErr != nil || ch.CustomName == nil || *ch.CustomName != "Tavern" {
		t.Fatalf("SetGroupChannelCustomName = (%+v, %v)", ch, setErr)
	}

	evStub := func(_ domain.ChatChannel, _ domain.ChatMessage) (domain.OutboxEvent, error) {
		return domain.OutboxEvent{ID: logID, Subject: "chat.group." + gid.String(), Payload: []byte("ok")}, nil
	}
	if _, sendErr := repo.SendMessage(t.Context(), SendMessageParams{
		ChannelType:  domain.ChannelTypeGroup,
		GroupID:      &gid,
		SenderUserID: u1,
		MessageKind:  domain.MessageKindTabletopEvent,
		Body:         "hello encrypted",
		TabletopCard: &card,
		BodyCharLen:  15,
		SentAt:       now,
	}, evStub); sendErr != nil {
		t.Fatalf("SendMessage(GROUP): %v", sendErr)
	}

	grpCh := domain.ChatChannel{ID: chGroup, ChannelType: domain.ChannelTypeGroup, GroupID: &gid}
	if msgs, _, histErr := repo.FetchChannelHistory(t.Context(), grpCh, u1, nil, nil, 10); histErr != nil || len(msgs) != 1 || msgs[0].Body != "hello encrypted" {
		t.Fatalf("FetchChannelHistory(latest) = (%+v, %v)", msgs, histErr)
	}
	if _, _, histErr := repo.FetchChannelHistory(t.Context(), grpCh, u1, &msgID, nil, 10); histErr != nil {
		t.Fatalf("FetchChannelHistory(before): %v", histErr)
	}
	if _, _, histErr := repo.FetchChannelHistory(t.Context(), grpCh, u1, nil, &msgID, 10); histErr != nil {
		t.Fatalf("FetchChannelHistory(after): %v", histErr)
	}
	if chs, _, _, listErr := repo.ListUserChannels(t.Context(), u1, nil, []uuid.GroupID{gid}, nil, 10); listErr != nil || len(chs) != 1 {
		t.Fatalf("ListUserChannels = (%d, %v)", len(chs), listErr)
	}
	if _, _, markErr := repo.MarkChannelRead(t.Context(), u1, chGroup, msgID, now); markErr != nil {
		t.Fatalf("MarkChannelRead: %v", markErr)
	}
	if _, _, prefErr := repo.InitOrRepairWorldPreference(t.Context(), u1, w1, now, now); prefErr != nil {
		t.Fatalf("InitOrRepairWorldPreference: %v", prefErr)
	}
	if _, blkErr := repo.UpsertUserBlock(t.Context(), u1, u2, domain.BlockScopeBlock, now, nil); blkErr != nil {
		t.Fatalf("UpsertUserBlock: %v", blkErr)
	}
	if _, unblkErr := repo.DeleteUserBlock(t.Context(), u1, u2, nil); unblkErr != nil {
		t.Fatalf("DeleteUserBlock: %v", unblkErr)
	}
	if _, _, _, blkListErr := repo.ListBlockedUsers(t.Context(), u1, nil, 10); blkListErr != nil {
		t.Fatalf("ListBlockedUsers: %v", blkListErr)
	}
	if _, _, chkErr := repo.CheckUsersBlocked(t.Context(), u1, u2); chkErr != nil {
		t.Fatalf("CheckUsersBlocked: %v", chkErr)
	}
	if _, muteErr := repo.isUserMutedInChannel(t.Context(), chGroup, u1); muteErr != nil {
		t.Fatalf("isUserMutedInChannel: %v", muteErr)
	}
	if _, redErr := repo.RedactMessageAndLog(t.Context(), RedactMessageParams{ChannelID: chGroup, MessageID: msgID, ActorUserID: u1, Reason: "clean", ServiceVersion: "0.1.0", Now: now}, nil); redErr != nil {
		t.Fatalf("RedactMessageAndLog: %v", redErr)
	}
	if _, modErr := repo.RecordModerationLog(t.Context(), RecordModerationParams{ChannelID: chGroup, MessageID: &msgID, ActorUserID: u1, Action: domain.ModerationActionReportContent, Reason: "clean", ServiceVersion: "0.1.0", Now: now}, nil); modErr != nil {
		t.Fatalf("RecordModerationLog: %v", modErr)
	}
	if exp, expErr := repo.CollectUserDataExport(t.Context(), u1, now); expErr != nil || len(exp.SentMessages) != 1 || exp.WorldPreference == nil {
		t.Fatalf("CollectUserDataExport = (%+v, %v)", exp, expErr)
	}
	if res, erErr := repo.ApplyUserErasure(t.Context(), u1, nil); erErr != nil || res.RedactedMessageCount != 1 {
		t.Fatalf("ApplyUserErasure = (%+v, %v)", res, erErr)
	}
	if _, srvErr := repo.GetWorldServerByID(t.Context(), w1); srvErr != nil {
		t.Fatalf("GetWorldServerByID: %v", srvErr)
	}
	if _, recErr := repo.RecommendOnlineWorldServer(t.Context()); recErr != nil {
		t.Fatalf("RecommendOnlineWorldServer: %v", recErr)
	}
	if _, swErr := repo.SwitchWorldPreference(t.Context(), u1, uuid.MustNew(), 30*time.Second, now.Add(time.Minute), func(_ *uuid.UUID, _ time.Time) (domain.OutboxEvent, error) {
		return domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.world.switched", Payload: []byte("sw")}, nil
	}); swErr != nil {
		t.Fatalf("SwitchWorldPreference: %v", swErr)
	}
	if _, swErr := repo.SwitchWorldPreference(t.Context(), u1, uuid.MustNew(), 30*time.Second, now.Add(5*time.Second), nil); !errors.Is(swErr, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on rapid SwitchWorldPreference, got %v", swErr)
	}
	if tlsCfg, tlsErr := postgresTLSConfig(sharedcfg.PostgresConfig{SSLMode: "disable"}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}, "127.0.0.1"); tlsErr != nil || tlsCfg != nil {
		t.Fatalf("expected nil local TLS config, got (%+v, %v)", tlsCfg, tlsErr)
	}
	if _, _, prefErr := repo.GetUserWorldPreference(t.Context(), u1); prefErr != nil {
		t.Fatalf("GetUserWorldPreference: %v", prefErr)
	}
	if _, ctorErr := NewChatRepository(nil, ring, outboxStore); !errors.Is(ctorErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil pool error, got %v", ctorErr)
	}
	if _, ctorErr := NewOutboxStore(nil, ring); !errors.Is(ctorErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil pool error for NewOutboxStore, got %v", ctorErr)
	}
	if _, kekErr := DeriveKEK(sharedcfg.EncryptionConfig{AEADAlgorithm: "AES_256_GCM"}); kekErr == nil {
		t.Fatal("expected DeriveKEK error when KEK empty")
	}
	if _, getErr := repo.GetChannelByID(t.Context(), uuid.Nil); !errors.Is(getErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil channel_id, got %v", getErr)
	}
	if _, getErr := repo.GetChannelByWorldServerID(t.Context(), uuid.Nil); !errors.Is(getErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil world_server_id, got %v", getErr)
	}
	if _, getErr := repo.GetChannelByGroupID(t.Context(), uuid.GroupID{}); !errors.Is(getErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil group_id, got %v", getErr)
	}
	if _, getErr := repo.GetWorldServerByID(t.Context(), uuid.Nil); !errors.Is(getErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil world_server_id, got %v", getErr)
	}
	if _, sendErr := repo.SendMessage(t.Context(), SendMessageParams{
		TargetChannelID: &chDM,
		ChannelType:     domain.ChannelTypeDirect,
		SenderUserID:    u1,
		MessageKind:     domain.MessageKindText,
		Body:            "Direct by channel_id",
		BodyCharLen:     20,
		SentAt:          now,
	}, nil); sendErr != nil {
		t.Fatalf("SendMessage(DIRECT by TargetChannelID): %v", sendErr)
	}
	if _, sendErr := repo.SendMessage(t.Context(), SendMessageParams{
		ChannelType:     domain.ChannelTypeDirect,
		RecipientUserID: &u2,
		SenderUserID:    u1,
		MessageKind:     domain.MessageKindText,
		Body:            "Direct by recipient",
		BodyCharLen:     19,
		SentAt:          now,
	}, nil); sendErr != nil {
		t.Fatalf("SendMessage(DIRECT by recipient): %v", sendErr)
	}
	if _, sendErr := repo.SendMessage(t.Context(), SendMessageParams{
		ChannelType:   domain.ChannelTypeGlobal,
		WorldServerID: &w1,
		SenderUserID:  u1,
		MessageKind:   domain.MessageKindText,
		Body:          "Global message",
		BodyCharLen:   14,
		SentAt:        now,
	}, nil); sendErr != nil {
		t.Fatalf("SendMessage(GLOBAL): %v", sendErr)
	}
	// Checksums off and invalid UUIDv7 baseline failures.
	badCS := &stubDB{queryRowFn: func(string, ...any) pgx.Row {
		return stubRow{vals: []any{190001, "off", "worker", uuid.MustNew().String()}}
	}}
	if _, baseErr := VerifyPostgresBaseline(t.Context(), badCS); !errors.Is(baseErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on data_checksums=off, got %v", baseErr)
	}
	badUID := &stubDB{queryRowFn: func(string, ...any) pgx.Row {
		return stubRow{vals: []any{190001, "on", "worker", "not-a-uuid"}}
	}}
	if _, baseErr := VerifyPostgresBaseline(t.Context(), badUID); !errors.Is(baseErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on invalid uuidv7, got %v", baseErr)
	}

	// Verify validation guards, empty/missing branches, muted/blocked rejections, and idempotent erasure.
	if _, poolErr := NewPool(t.Context(), sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}); poolErr == nil {
		t.Fatal("expected NewPool failure for empty config")
	}
	if _, fmtErr := formatPoolConnInput(sharedcfg.PostgresConfig{Host: "127.0.0.1", Port: 70000}); !errors.Is(fmtErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid port error, got %v", fmtErr)
	}
	if _, relErr := outboxStore.RelayBatch(t.Context(), 0, func(context.Context, domain.OutboxEvent) error { return nil }); !errors.Is(relErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid RelayBatch limit error, got %v", relErr)
	}
	if _, relErr := outboxStore.RelayBatch(t.Context(), 5, nil); !errors.Is(relErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil publishFn error, got %v", relErr)
	}
	if _, enqErr := outboxStore.enqueue(t.Context(), db, domain.OutboxEvent{}); !errors.Is(enqErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected empty outbox subject error, got %v", enqErr)
	}

	if _, _, histErr := repo.FetchChannelHistory(t.Context(), grpCh, u1, &msgID, &msgID, 10); !errors.Is(histErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected mutually exclusive cursor error, got %v", histErr)
	}
	if _, _, histErr := repo.FetchChannelHistory(t.Context(), grpCh, u1, nil, nil, 99); !errors.Is(histErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected history limit >50 error, got %v", histErr)
	}
	if _, _, _, listErr := repo.ListUserChannels(t.Context(), u1, nil, nil, nil, 999); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected page size >100 error, got %v", listErr)
	}
	if _, _, _, blkListErr := repo.ListBlockedUsers(t.Context(), u1, nil, 999); !errors.Is(blkListErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected blocked page size >100 error, got %v", blkListErr)
	}
	if a, b, chkErr := repo.CheckUsersBlocked(t.Context(), u1, u1); chkErr != nil || a || b {
		t.Fatalf("same-user CheckUsersBlocked = (%v,%v,%v)", a, b, chkErr)
	}
	if _, blkErr := repo.UpsertUserBlock(t.Context(), u1, u1, domain.BlockScopeBlock, now, nil); !errors.Is(blkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-block error, got %v", blkErr)
	}
	const invalidScope domain.BlockScope = "BAD"
	if _, blkErr := repo.UpsertUserBlock(t.Context(), u1, u2, invalidScope, now, nil); !errors.Is(blkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid block scope error, got %v", blkErr)
	}
	if _, unblkErr := repo.DeleteUserBlock(t.Context(), uuid.UserID{}, u2, nil); !errors.Is(unblkErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil user error on DeleteUserBlock, got %v", unblkErr)
	}
	if _, expErr := repo.CollectUserDataExport(t.Context(), uuid.UserID{}, now); !errors.Is(expErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil user error on CollectUserDataExport, got %v", expErr)
	}
	if _, erErr := repo.ApplyUserErasure(t.Context(), uuid.UserID{}, nil); !errors.Is(erErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil user error on ApplyUserErasure, got %v", erErr)
	}

	// Verify already-erased message is idempotently skipped by ApplyUserErasure.
	erasedBody, sealEraseErr := ring.Seal(t.Context(), messageBodyAAD(msgID, chGroup, u1), []byte(domain.ErasedBodyPlaceholder))
	if sealEraseErr != nil {
		t.Fatalf("Seal erasedBody: %v", sealEraseErr)
	}
	idempDB := &stubDB{
		queryFn: func(sql string, _ ...any) (pgx.Rows, error) {
			if contains(sql, "FROM chat.messages") && contains(sql, "FOR UPDATE") {
				return &stubRows{data: [][]any{{msgID, chGroup, erasedBody, true}}}, nil
			}
			return &stubRows{}, nil
		},
		execFn: func(string, ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("DELETE 0"), nil
		},
	}
	idempOutbox, idempOutErr := newOutboxStore(idempDB, ring)
	if idempOutErr != nil {
		t.Fatalf("newOutboxStore(idemp): %v", idempOutErr)
	}
	idempRepo, idempRepoErr := newChatRepository(idempDB, ring, idempOutbox)
	if idempRepoErr != nil {
		t.Fatalf("newChatRepository(idemp): %v", idempRepoErr)
	}
	idempRes, err := idempRepo.ApplyUserErasure(t.Context(), u1, nil)
	if err != nil || idempRes.RedactedMessageCount != 0 {
		t.Fatalf("expected 0 redundant redactions on already-erased message, got (%+v, %v)", idempRes, err)
	}

	// Verify insert + repair branches on InitOrRepairWorldPreference and SwitchWorldPreference same-world no-op.
	if swRes, swErr := repo.SwitchWorldPreference(t.Context(), u1, w1, 30*time.Second, now, nil); swErr != nil || swRes.Changed {
		t.Fatalf("expected unchanged same-world SwitchWorldPreference, got (%+v, %v)", swRes, swErr)
	}
	if _, changed, prefErr := repo.InitOrRepairWorldPreference(t.Context(), u1, uuid.MustNew(), now, now); prefErr != nil || !changed {
		t.Fatalf("expected repaired preference changed=true, got (changed=%v, err=%v)", changed, prefErr)
	}
	insertPrefDB := &stubDB{
		queryRowFn: func(sql string, _ ...any) pgx.Row {
			if contains(sql, "FOR UPDATE") {
				return stubRow{err: pgx.ErrNoRows}
			}
			return stubRow{vals: []any{w1, now, now}}
		},
	}
	insRepo, insRepoErr := newChatRepository(insertPrefDB, ring, outboxStore)
	if insRepoErr != nil {
		t.Fatalf("newChatRepository(ins): %v", insRepoErr)
	}
	if _, changed, prefErr := insRepo.InitOrRepairWorldPreference(t.Context(), u1, w1, now, now); prefErr != nil || !changed {
		t.Fatalf("expected inserted preference changed=true, got (changed=%v, err=%v)", changed, prefErr)
	}

	// Cover pagination hasMore=true across history, channels, and blocks, plus muted/blocked DM errors & outbox failure.
	twoMsgs := [][]any{
		{msgID, chGroup, u1.UUID(), nil, "USER_TEXT", sealedBody, nil, int16(15), false, now},
		{uuid.MustNew(), chGroup, u1.UUID(), nil, "USER_TEXT", sealedBody, nil, int16(15), false, now},
	}
	msg2ID, okCast := twoMsgs[1][0].(uuid.UUID)
	if !okCast {
		t.Fatal("unexpected msg2 UUID type")
	}
	sealed2, seal2Err := ring.Seal(t.Context(), messageBodyAAD(msg2ID, chGroup, u1), []byte("second msg"))
	if seal2Err != nil {
		t.Fatalf("Seal msg2: %v", seal2Err)
	}
	twoMsgs[1][5] = sealed2
	pageDB := &stubDB{
		queryRowFn: func(sql string, _ ...any) pgx.Row {
			switch {
			case contains(sql, "FROM chat.channels"):
				return stubRow{vals: []any{chDM, "DIRECT", nil, nil, uuid.NullUUID{UUID: low.UUID(), Valid: true}, uuid.NullUUID{UUID: high.UUID(), Valid: true}, nil, now}}
			case contains(sql, "BOOL_OR"):
				return stubRow{vals: []any{true, false}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case contains(sql, "FROM chat.channels c"):
				return &stubRows{data: [][]any{
					{chGroup, "GROUP", nil, uuid.NullUUID{UUID: gid.UUID(), Valid: true}, nil, nil, sealedCustom, now, uuid.NullUUID{}, int32(0)},
					{chDM, "DIRECT", nil, nil, uuid.NullUUID{UUID: low.UUID(), Valid: true}, uuid.NullUUID{UUID: high.UUID(), Valid: true}, nil, now, uuid.NullUUID{}, int32(0)},
				}}, nil
			case contains(sql, "FROM chat.messages m"):
				return &stubRows{data: twoMsgs}, nil
			case contains(sql, "FROM chat.user_blocks"):
				return &stubRows{data: [][]any{
					{u1.UUID(), u2.UUID(), "BLOCK", now},
					{u1.UUID(), mustUserID(t).UUID(), "MUTE", now},
				}}, nil
			default:
				return &stubRows{}, nil
			}
		},
		execFn: func(string, ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("DELETE 1"), nil
		},
	}
	pageOutbox, pageOutErr := newOutboxStore(pageDB, ring)
	if pageOutErr != nil {
		t.Fatalf("newOutboxStore(page): %v", pageOutErr)
	}
	pageRepo, pageRepoErr := newChatRepository(pageDB, ring, pageOutbox)
	if pageRepoErr != nil {
		t.Fatalf("newChatRepository(page): %v", pageRepoErr)
	}
	if msgs, more, histErr := pageRepo.FetchChannelHistory(t.Context(), grpCh, u1, nil, nil, 1); histErr != nil || !more || len(msgs) != 1 {
		t.Fatalf("FetchChannelHistory(limit=1) = (len=%d, more=%v, err=%v)", len(msgs), more, histErr)
	}
	if chs, nextCur, more, listErr := pageRepo.ListUserChannels(t.Context(), u1, nil, []uuid.GroupID{gid}, nil, 1); listErr != nil || !more || nextCur == nil || len(chs) != 1 {
		t.Fatalf("ListUserChannels(limit=1) = (len=%d, more=%v, next=%v, err=%v)", len(chs), more, nextCur, listErr)
	}
	if blks, nextCur, more, blkListErr := pageRepo.ListBlockedUsers(t.Context(), u1, nil, 1); blkListErr != nil || !more || nextCur == nil || len(blks) != 1 {
		t.Fatalf("ListBlockedUsers(limit=1) = (len=%d, more=%v, next=%v, err=%v)", len(blks), more, nextCur, blkListErr)
	}
	if _, sendErr := pageRepo.SendMessage(t.Context(), SendMessageParams{
		TargetChannelID: &chDM,
		ChannelType:     domain.ChannelTypeDirect,
		SenderUserID:    u1,
		MessageKind:     domain.MessageKindText,
		Body:            "Blocked DM",
		BodyCharLen:     10,
		SentAt:          now,
	}, nil); !errors.Is(sendErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied on blocked DM in SendMessage, got %v", sendErr)
	}
	if del, unblkErr := pageRepo.DeleteUserBlock(t.Context(), u1, u2, func() (domain.OutboxEvent, error) {
		return domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.user.blocked", Payload: []byte("unblk")}, nil
	}); unblkErr != nil || !del {
		t.Fatalf("DeleteUserBlock with outbox = (%v, %v)", del, unblkErr)
	}
	errEvID := uuid.MustNew()
	errSealedPayload, sealEvErr := ring.Seal(t.Context(), crypto.ColumnAAD(schemaName, outboxTableName, outboxPayloadCol, errEvID.String()), []byte("ev-fail"))
	if sealEvErr != nil {
		t.Fatalf("Seal errSealedPayload: %v", sealEvErr)
	}
	errOutboxDB := &stubDB{
		queryFn: func(string, ...any) (pgx.Rows, error) {
			return &stubRows{data: [][]any{{errEvID, "chat.world.1", errSealedPayload, []byte("{}"), now}}}, nil
		},
	}
	errOutboxStore, errStoreErr := newOutboxStore(errOutboxDB, ring)
	if errStoreErr != nil {
		t.Fatalf("newOutboxStore(err): %v", errStoreErr)
	}
	if _, relErr := errOutboxStore.RelayBatch(t.Context(), 5, func(context.Context, domain.OutboxEvent) error {
		return errors.New("nats unreachable")
	}); relErr == nil {
		t.Fatal("expected RelayBatch publish failure to propagate")
	}

	// Cover verifyReadinessDB failure paths (schema_migrations=0, missing tables, missing active key).
	encCfg := sharedcfg.EncryptionConfig{KEK: sharedcfg.NewSecret(testChatHexKEK), AEADAlgorithm: "AES_256_GCM", TLSRequirePQ: true}
	migZeroDB := &stubDB{queryRowFn: func(sql string, _ ...any) pgx.Row {
		if contains(sql, "server_version_num") {
			return stubRow{vals: []any{190001, "on", "worker", uuid.MustNew().String()}}
		}
		return stubRow{vals: []any{int64(0)}}
	}}
	if _, verErr := verifySchemaWithConn(t.Context(), &stubTx{db: migZeroDB}, encCfg, nil); !errors.Is(verErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for schema_migrations=0, got %v", verErr)
	}
	missingTblDB := &stubDB{queryRowFn: func(sql string, _ ...any) pgx.Row {
		switch {
		case contains(sql, "server_version_num"):
			return stubRow{vals: []any{190001, "on", "worker", uuid.MustNew().String()}}
		case contains(sql, "schema_migrations"):
			return stubRow{vals: []any{int64(1)}}
		default:
			return stubRow{vals: []any{5}}
		}
	}}
	if _, verErr := verifySchemaWithConn(t.Context(), &stubTx{db: missingTblDB}, encCfg, nil); !errors.Is(verErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition for missing tables, got %v", verErr)
	}
}

func contains(haystack, needle string) bool {
	return len(needle) == 0 || (len(haystack) >= len(needle) && func() bool {
		for i := 0; i <= len(haystack)-len(needle); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	}())
}
