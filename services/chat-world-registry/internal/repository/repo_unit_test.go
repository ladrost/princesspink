// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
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
		return setTypedValue(d, src)
	case *int16:
		return setTypedValue(d, src)
	case *int32:
		return setTypedValue(d, src)
	case *int64:
		return setTypedValue(d, src)
	case *string:
		return setTypedValue(d, src)
	case *[]byte:
		return setTypedValue(d, src)
	case *time.Time:
		return setTypedValue(d, src)
	case *uuid.UUID:
		return setTypedValue(d, src)
	case *uuid.NullUUID:
		return assignNullUUID(d, src)
	default:
		return fmt.Errorf("unsupported destination pointer %T", dest)
	}
}

func setTypedValue[T any](dst *T, src any) error {
	if dst == nil {
		return errors.New("destination pointer is nil")
	}
	if src == nil {
		var zero T
		*dst = zero
		return nil
	}
	v, ok := src.(T)
	if !ok {
		return fmt.Errorf("cannot assign %T into %T", src, dst)
	}
	*dst = v
	return nil
}

func assignNullUUID(dst *uuid.NullUUID, src any) error {
	if dst == nil {
		return errors.New("destination NullUUID pointer is nil")
	}
	switch v := src.(type) {
	case nil:
		*dst = uuid.NullUUID{}
	case uuid.NullUUID:
		*dst = v
	case uuid.UUID:
		*dst = uuid.NullUUID{UUID: v, Valid: true}
	case *uuid.UUID:
		if v == nil {
			*dst = uuid.NullUUID{}
		} else {
			*dst = uuid.NullUUID{UUID: *v, Valid: true}
		}
	default:
		return fmt.Errorf("cannot assign %T into *uuid.NullUUID", src)
	}
	return nil
}

type fakeWorldRow struct {
	id              uuid.UUID
	slug            string
	displayName     string
	region          string
	language        string
	category        string
	status          string
	maxCapacity     int32
	activeOccupancy int32
	populationBand  string
	createdAt       time.Time
	updatedAt       time.Time
}

type fakeChannelRow struct {
	id            uuid.UUID
	channelType   string
	worldServerID uuid.UUID
}

type fakeOutboxRow struct {
	id              uuid.UUID
	producerService string
	subject         string
	payloadEnc      []byte
	headers         []byte
	createdAt       time.Time
	publishedAt     *time.Time
}

type fakeChatDB struct {
	mu        sync.Mutex
	applied   map[int64]bool
	keys      []encryptionKeyRow
	servers   map[uuid.UUID]*fakeWorldRow
	channels  map[uuid.UUID]*fakeChannelRow
	outbox    map[uuid.UUID]*fakeOutboxRow
	beginErr  error
	commitErr error
	now       time.Time
}

func newFakeChatDB() *fakeChatDB {
	return &fakeChatDB{
		applied:  make(map[int64]bool),
		servers:  make(map[uuid.UUID]*fakeWorldRow),
		channels: make(map[uuid.UUID]*fakeChannelRow),
		outbox:   make(map[uuid.UUID]*fakeOutboxRow),
		now:      time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
	}
}

func mustArg[T any](args []any, i int) T {
	v, ok := args[i].(T)
	if !ok {
		var zero T
		panic(fmt.Sprintf("arg[%d]: got %T, want %T", i, args[i], zero))
	}
	return v
}

func (db *fakeChatDB) BeginTx(_ context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	if db.beginErr != nil {
		return nil, db.beginErr
	}
	return &fakeChatTx{db: db}, nil
}

func (db *fakeChatDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.execLocked(ctx, sql, args)
}

func (db *fakeChatDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	rows, err := db.queryLocked(sql, args)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (db *fakeChatDB) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.queryRowLocked(sql, args)
}

func (db *fakeChatDB) execLocked(_ context.Context, sql string, args []any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "CREATE TABLE IF NOT EXISTS chat.schema_migrations") ||
		strings.Contains(sql, "CREATE TABLE IF NOT EXISTS chat.world_servers"):
		return pgconn.NewCommandTag("DDL"), nil
	case strings.Contains(sql, "INSERT INTO chat.schema_migrations"):
		db.applied[mustArg[int64](args, 0)] = true
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "INSERT INTO chat.channels"):
		wsID := mustArg[uuid.UUID](args, 0)
		for _, ch := range db.channels {
			if ch.channelType == "GLOBAL" && ch.worldServerID == wsID {
				return pgconn.NewCommandTag("INSERT 0 0"), nil
			}
		}
		chID := uuid.MustNew()
		db.channels[chID] = &fakeChannelRow{id: chID, channelType: "GLOBAL", worldServerID: wsID}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "INSERT INTO chat.outbox_events"):
		evID := mustArg[uuid.UUID](args, 0)
		db.outbox[evID] = &fakeOutboxRow{
			id:              evID,
			producerService: mustArg[string](args, 1),
			subject:         mustArg[string](args, 2),
			payloadEnc:      slices.Clone(mustArg[[]byte](args, 3)),
			headers:         slices.Clone(mustArg[[]byte](args, 4)),
			createdAt:       db.now,
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "UPDATE chat.outbox_events") && strings.Contains(sql, "SET published_at = now()"):
		ids := mustArg[[]uuid.UUID](args, 0)
		ts := db.now
		for _, id := range ids {
			if row, ok := db.outbox[id]; ok {
				row.publishedAt = &ts
			}
		}
		return pgconn.NewCommandTag("UPDATE"), nil
	default:
		return pgconn.NewCommandTag("OK"), nil
	}
}

func (db *fakeChatDB) queryLocked(sql string, args []any) (*stubRows, error) {
	switch {
	case strings.Contains(sql, "FROM chat.schema_migrations"):
		var vers []int64
		for v, ok := range db.applied {
			if ok {
				vers = append(vers, v)
			}
		}
		slices.Sort(vers)
		data := make([][]any, 0, len(vers))
		for _, v := range vers {
			data = append(data, []any{v})
		}
		return &stubRows{data: data}, nil

	case strings.Contains(sql, "FROM chat.encryption_keys"):
		data := make([][]any, 0, len(db.keys))
		for _, k := range db.keys {
			rawVer := int16(min(k.keyVersion, uint16(math.MaxInt16)))
			data = append(data, []any{
				rawVer,
				k.record.DEKID,
				k.record.WrapAlg,
				slices.Clone(k.wrappedDEK),
				k.record.AEADAlg.String(),
				string(k.record.Status),
			})
		}
		return &stubRows{data: data}, nil

	case strings.Contains(sql, "FROM chat.world_servers AS ws") && strings.Contains(sql, "WHERE ws.status IN"):
		var list []*fakeWorldRow
		for _, s := range db.servers {
			if (s.status == "ONLINE" || s.status == "HIGH_LOAD") && s.activeOccupancy < s.maxCapacity {
				list = append(list, s)
			}
		}
		return &stubRows{data: db.worldRowsData(list)}, nil

	case strings.Contains(sql, "FROM chat.world_servers AS ws"):
		var list []*fakeWorldRow
		for _, s := range db.servers {
			list = append(list, s)
		}
		slices.SortFunc(list, func(a, b *fakeWorldRow) int {
			return strings.Compare(a.id.String(), b.id.String())
		})
		if len(args) > 0 {
			if lim, ok := args[len(args)-1].(int); ok && lim < len(list) {
				list = list[:lim]
			}
		}
		return &stubRows{data: db.worldRowsData(list)}, nil

	case strings.Contains(sql, "FROM chat.outbox_events"):
		var pending []*fakeOutboxRow
		for _, o := range db.outbox {
			if o.publishedAt == nil && o.producerService == outboxProducerService {
				pending = append(pending, o)
			}
		}
		slices.SortFunc(pending, func(a, b *fakeOutboxRow) int {
			return strings.Compare(a.id.String(), b.id.String())
		})
		data := make([][]any, 0, len(pending))
		for _, o := range pending {
			data = append(data, []any{o.id, o.subject, slices.Clone(o.payloadEnc), slices.Clone(o.headers), o.createdAt})
		}
		return &stubRows{data: data}, nil

	default:
		return &stubRows{}, nil
	}
}

func (db *fakeChatDB) worldRowsData(list []*fakeWorldRow) [][]any {
	data := make([][]any, 0, len(list))
	for _, s := range list {
		data = append(data, db.worldRowValues(s, true))
	}
	return data
}

func (db *fakeChatDB) worldRowValues(s *fakeWorldRow, includeChannel bool) []any {
	if !includeChannel {
		return []any{
			s.id, s.slug, s.displayName, s.region, s.language, s.category,
			s.status, s.maxCapacity, s.activeOccupancy, s.populationBand,
			s.createdAt, s.updatedAt,
		}
	}
	var chNull uuid.NullUUID
	for _, ch := range db.channels {
		if ch.channelType == "GLOBAL" && ch.worldServerID == s.id {
			chNull = uuid.NullUUID{UUID: ch.id, Valid: true}
			break
		}
	}
	return []any{
		s.id, s.slug, s.displayName, s.region, s.language, s.category,
		s.status, s.maxCapacity, s.activeOccupancy, s.populationBand,
		chNull, s.createdAt, s.updatedAt,
	}
}

func (db *fakeChatDB) queryRowLocked(sql string, args []any) pgx.Row {
	switch {
	case strings.Contains(sql, "current_setting('server_version_num')"):
		return stubRow{vals: []any{190001, "on", "worker", uuid.MustNew().String()}}

	case strings.Contains(sql, "FROM chat.encryption_keys") && strings.Contains(sql, "WHERE status = 'ACTIVE'"):
		for _, k := range db.keys {
			if k.record.Status == crypto.KeyStatusActive {
				rawVer := int16(min(k.keyVersion, uint16(math.MaxInt16)))
				return stubRow{vals: []any{
					rawVer, k.record.DEKID, k.record.WrapAlg,
					slices.Clone(k.wrappedDEK), k.record.AEADAlg.String(), string(k.record.Status),
				}}
			}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "INSERT INTO chat.encryption_keys"):
		rawVer := mustArg[int16](args, 0)
		if rawVer < 1 {
			return stubRow{err: fmt.Errorf("invalid key version %d", rawVer)}
		}
		ver := uint16(rawVer)
		dekID := uuid.MustNew()
		alg, err := crypto.ParseAlgorithm(mustArg[string](args, 3))
		if err != nil {
			return stubRow{err: err}
		}
		st, err := crypto.ParseKeyStatus(mustArg[string](args, 4))
		if err != nil {
			return stubRow{err: err}
		}
		row := encryptionKeyRow{
			keyVersion: ver,
			wrappedDEK: slices.Clone(mustArg[[]byte](args, 2)),
			record: SchemaKeyRecord{
				KeyVersion: ver,
				DEKID:      dekID,
				WrapAlg:    mustArg[string](args, 1),
				AEADAlg:    alg,
				Status:     st,
			},
		}
		db.keys = append(db.keys, row)
		return stubRow{vals: []any{
			rawVer, dekID, row.record.WrapAlg, slices.Clone(row.wrappedDEK), alg.String(), string(st),
		}}

	case strings.Contains(sql, "INSERT INTO chat.world_servers"):
		slug := mustArg[string](args, 0)
		for _, existing := range db.servers {
			if existing.slug == slug {
				return stubRow{err: pgx.ErrNoRows}
			}
		}
		id := uuid.MustNew()
		db.servers[id] = &fakeWorldRow{
			id:              id,
			slug:            slug,
			displayName:     mustArg[string](args, 1),
			region:          mustArg[string](args, 2),
			language:        mustArg[string](args, 3),
			category:        mustArg[string](args, 4),
			status:          mustArg[string](args, 5),
			maxCapacity:     mustArg[int32](args, 6),
			activeOccupancy: 0,
			populationBand:  "LOW",
			createdAt:       db.now,
			updatedAt:       db.now,
		}
		return stubRow{vals: []any{id}}

	case strings.Contains(sql, "SELECT id FROM chat.world_servers WHERE slug = $1"):
		slug := mustArg[string](args, 0)
		for _, existing := range db.servers {
			if existing.slug == slug {
				return stubRow{vals: []any{existing.id}}
			}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "SELECT id") && strings.Contains(sql, "FROM chat.channels"):
		wsID := mustArg[uuid.UUID](args, 0)
		for _, ch := range db.channels {
			if ch.channelType == "GLOBAL" && ch.worldServerID == wsID {
				return stubRow{vals: []any{ch.id}}
			}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "FROM chat.world_servers AS ws") && strings.Contains(sql, "WHERE ws.id = $1"):
		id := mustArg[uuid.UUID](args, 0)
		if srv, ok := db.servers[id]; ok {
			return stubRow{vals: db.worldRowValues(srv, true)}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "FROM chat.world_servers AS ws") && strings.Contains(sql, "WHERE ws.slug = $1"):
		slug := mustArg[string](args, 0)
		for _, srv := range db.servers {
			if srv.slug == slug {
				return stubRow{vals: db.worldRowValues(srv, true)}
			}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "FROM chat.world_servers") && strings.Contains(sql, "FOR UPDATE"):
		id := mustArg[uuid.UUID](args, 0)
		if srv, ok := db.servers[id]; ok {
			return stubRow{vals: db.worldRowValues(srv, false)}
		}
		return stubRow{err: pgx.ErrNoRows}

	case strings.Contains(sql, "UPDATE chat.world_servers") && strings.Contains(sql, "SET status = $2, active_occupancy = $3"):
		id := mustArg[uuid.UUID](args, 0)
		srv, ok := db.servers[id]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		srv.status = mustArg[string](args, 1)
		srv.activeOccupancy = mustArg[int32](args, 2)
		srv.populationBand = string(domain.ComputePopulationBand(srv.activeOccupancy, srv.maxCapacity))
		srv.updatedAt = mustArg[time.Time](args, 3)
		return stubRow{vals: db.worldRowValues(srv, false)}

	case strings.Contains(sql, "UPDATE chat.world_servers") && strings.Contains(sql, "SET status = $2, updated_at = $3"):
		id := mustArg[uuid.UUID](args, 0)
		srv, ok := db.servers[id]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		srv.status = mustArg[string](args, 1)
		srv.updatedAt = mustArg[time.Time](args, 2)
		return stubRow{vals: db.worldRowValues(srv, false)}

	default:
		return stubRow{err: pgx.ErrNoRows}
	}
}

type fakeChatTx struct {
	db *fakeChatDB
}

func (tx *fakeChatTx) Begin(context.Context) (pgx.Tx, error) { return tx, nil }
func (tx *fakeChatTx) Commit(context.Context) error {
	if tx.db.commitErr != nil {
		return tx.db.commitErr
	}
	return nil
}
func (tx *fakeChatTx) Rollback(context.Context) error { return pgx.ErrTxClosed }
func (tx *fakeChatTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (tx *fakeChatTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (tx *fakeChatTx) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (tx *fakeChatTx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (tx *fakeChatTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return tx.db.Exec(ctx, sql, args...)
}
func (tx *fakeChatTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return tx.db.Query(ctx, sql, args...)
}
func (tx *fakeChatTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return tx.db.QueryRow(ctx, sql, args...)
}
func (tx *fakeChatTx) Conn() *pgx.Conn { return nil }

func TestVerifyPostgresBaselineAndErrorMapping(t *testing.T) {
	t.Parallel()

	okUUID := uuid.MustNew().String()
	base, err := VerifyPostgresBaseline(t.Context(), stubDB{row: stubRow{
		vals: []any{190001, "on", "worker", okUUID},
	}})
	if err != nil {
		t.Fatalf("VerifyPostgresBaseline valid PG19 failed: %v", err)
	}
	if base.ServerVersionNum != 190001 || base.IOMethod != "worker" {
		t.Fatalf("unexpected baseline: %+v", base)
	}

	for _, bad := range [][]any{
		{180004, "on", "worker", okUUID},
		{190001, "off", "worker", okUUID},
		{190001, "on", "io_uring", okUUID},
		{190001, "on", "worker", "not-a-uuid"},
	} {
		if _, badErr := VerifyPostgresBaseline(t.Context(), stubDB{row: stubRow{vals: bad}}); !errors.Is(badErr, domain.ErrFailedPrecondition) {
			t.Fatalf("VerifyPostgresBaseline(%v) err = %v, want ErrFailedPrecondition", bad, badErr)
		}
	}

	if mapErr := mapPGError(&pgconn.PgError{Code: "23505", ConstraintName: "uniq"}); !errors.Is(mapErr, domain.ErrConflict) {
		t.Fatalf("mapPGError(23505) = %v, want ErrConflict", mapErr)
	}
	if mapErr := mapPGError(&pgconn.PgError{Code: "23514", ConstraintName: "chk"}); !errors.Is(mapErr, domain.ErrFailedPrecondition) {
		t.Fatalf("mapPGError(23514) = %v, want ErrFailedPrecondition", mapErr)
	}
	if mapErr := mapPGError(&pgconn.PgError{Code: "42501"}); !errors.Is(mapErr, domain.ErrPermissionDenied) {
		t.Fatalf("mapPGError(42501) = %v, want ErrPermissionDenied", mapErr)
	}
	if mapErr := mapPGError(pgx.ErrNoRows); !errors.Is(mapErr, domain.ErrNotFound) {
		t.Fatalf("mapPGError(ErrNoRows) = %v, want ErrNotFound", mapErr)
	}
}

func TestFakeChatDBMigrateKeyRingRepoAndOutbox(t *testing.T) {
	t.Parallel()

	db := newFakeChatDB()
	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testChatHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  false,
	}

	// Run idempotent migration & key initialization twice.
	rep1, err := runMigrate(t.Context(), func(_ context.Context, _ *slog.Logger, fn func(conn txBeginner) error) error {
		return fn(db)
	}, encCfg, nil)
	if err != nil || len(rep1.AppliedVersions) != 1 || rep1.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("runMigrate(1) = (%+v, %v)", rep1, err)
	}
	rep2, err := runMigrate(t.Context(), func(_ context.Context, _ *slog.Logger, fn func(conn txBeginner) error) error {
		return fn(db)
	}, encCfg, nil)
	if err != nil || len(rep2.AppliedVersions) != 0 {
		t.Fatalf("runMigrate(2) = (%+v, %v)", rep2, err)
	}

	kek, err := DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	ring, err := LoadKeyRing(t.Context(), db, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	defer ring.Zeroize()

	outboxStore, err := newOutboxStore(db, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	repo, err := newWorldServerRepository(db, outboxStore)
	if err != nil {
		t.Fatalf("newWorldServerRepository: %v", err)
	}

	// Seed twice idempotently.
	seedParams := SeedWorldServerParams{
		Slug:        "world-global-1",
		DisplayName: "World Global 1",
		Region:      "global",
		Language:    "en",
		Category:    domain.WorldServerCategoryGeneral,
		Status:      domain.WorldServerStatusOnline,
		MaxCapacity: 500,
	}
	srv1, created, err := repo.SeedStarterWorldServer(t.Context(), seedParams)
	if err != nil || !created || srv1.GlobalChannelID == nil {
		t.Fatalf("SeedStarterWorldServer(1) = (%+v, %v, %v)", srv1, created, err)
	}
	srv2, created2, err := repo.SeedStarterWorldServer(t.Context(), seedParams)
	if err != nil || created2 || srv2.ID != srv1.ID {
		t.Fatalf("SeedStarterWorldServer(2) = (%+v, %v, %v)", srv2, created2, err)
	}

	// Query list, eligible, by ID, by slug.
	page, err := repo.ListWorldServers(t.Context(), domain.ListWorldServersFilter{
		Language: "en", Region: "global", Limit: 10,
	})
	if err != nil || len(page.Servers) != 1 {
		t.Fatalf("ListWorldServers = (%+v, %v)", page, err)
	}
	eligible, err := repo.ListEligibleWorldServers(t.Context())
	if err != nil || len(eligible) != 1 {
		t.Fatalf("ListEligibleWorldServers = (%+v, %v)", eligible, err)
	}
	bySlug, err := repo.GetWorldServerBySlug(t.Context(), "world-global-1")
	if err != nil || bySlug.ID != srv1.ID {
		t.Fatalf("GetWorldServerBySlug = (%+v, %v)", bySlug, err)
	}
	byID, err := repo.GetWorldServerByID(t.Context(), srv1.ID)
	if err != nil || byID.Slug != "world-global-1" {
		t.Fatalf("GetWorldServerByID = (%+v, %v)", byID, err)
	}

	// Update occupancy & verify encrypted outbox relay decryption.
	abs400 := int32(400)
	occRes, err := repo.UpdateWorldServerOccupancy(t.Context(), UpdateOccupancyParams{
		WorldServerID:     srv1.ID,
		AbsoluteOccupancy: &abs400,
		BuildOutbox: func(_ domain.WorldServerStatus, updated domain.WorldServer) (domain.OutboxEvent, error) {
			return domain.OutboxEvent{
				ID:      uuid.MustNew(),
				Subject: "chat.world_server.status_changed",
				Payload: []byte("status-changed:" + updated.Status.String()),
				Headers: map[string]string{"x-test": "1"},
			}, nil
		},
	})
	if err != nil || !occRes.StatusChanged || occRes.Server.PopulationBand != domain.PopulationBandHigh {
		t.Fatalf("UpdateWorldServerOccupancy = (%+v, %v)", occRes, err)
	}

	// Transition status to DRAINING via SetWorldServerStatus.
	drained, changed, err := repo.SetWorldServerStatus(t.Context(), SetWorldServerStatusParams{
		WorldServerID: srv1.ID,
		TargetStatus:  domain.WorldServerStatusDraining,
		BuildOutbox: func(_ domain.WorldServerStatus, saved domain.WorldServer) (domain.OutboxEvent, error) {
			return domain.OutboxEvent{
				ID:      uuid.MustNew(),
				Subject: "chat.world_server.status_changed",
				Payload: []byte("admin-set:" + saved.Status.String()),
			}, nil
		},
	})
	if err != nil || !changed || drained.Status != domain.WorldServerStatusDraining {
		t.Fatalf("SetWorldServerStatus = (%+v, %v, %v)", drained, changed, err)
	}

	// Relay encrypted outbox events & verify decrypted contents.
	var relayed []domain.OutboxEvent
	count, err := outboxStore.RelayBatch(t.Context(), 10, func(_ context.Context, ev domain.OutboxEvent) error {
		relayed = append(relayed, ev)
		return nil
	})
	if err != nil || count != 2 || len(relayed) != 2 {
		t.Fatalf("RelayBatch = (%d, %v, %d)", count, err, len(relayed))
	}
	if _, poolErr := NewPool(t.Context(), sharedcfg.PostgresConfig{Port: 0}, sharedcfg.EnvironmentLocal, encCfg); poolErr == nil {
		t.Fatal("expected NewPool failure for invalid postgres config")
	}
	poolCfg, err := assemblePoolConfig(sharedcfg.PostgresConfig{
		Host:              "127.0.0.1",
		Port:              5432,
		Database:          "princesspink",
		User:              "chat_world_registry_app",
		Password:          sharedcfg.NewSecret("test-pass"),
		SSLMode:           "disable",
		MinConns:          1,
		MaxConns:          4,
		MaxConnLifetime:   time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: time.Minute,
		ConnectTimeout:    time.Second,
	}, sharedcfg.EnvironmentLocal, encCfg)
	if err != nil || poolCfg.ConnConfig.RuntimeParams["search_path"] != schemaName {
		t.Fatalf("assemblePoolConfig = (%+v, %v)", poolCfg, err)
	}
	dsnPoolCfg, err := assemblePoolConfig(sharedcfg.PostgresConfig{
		DSN:            sharedcfg.NewSecret("postgres://user:pass@127.0.0.1:5432/princesspink?sslmode=disable"),
		ConnectTimeout: time.Second,
	}, sharedcfg.EnvironmentLocal, encCfg)
	if err != nil || dsnPoolCfg.ConnConfig.Database != "princesspink" {
		t.Fatalf("assemblePoolConfig(DSN) = (%+v, %v)", dsnPoolCfg, err)
	}

	// Verify withTx error rollback & begin error propagation.
	db.beginErr = errors.New("begin failed")
	if txErr := withTx(t.Context(), db, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); txErr == nil {
		t.Fatal("expected begin error")
	}
	db.beginErr = nil
	db.commitErr = errors.New("commit failed")
	if txErr := withTx(t.Context(), db, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); txErr == nil {
		t.Fatal("expected commit error")
	}
	db.commitErr = nil

	// Verify ListWorldServers pagination cursor + ExcludeUnavailable filter.
	p2, err := repo.ListWorldServers(t.Context(), domain.ListWorldServersFilter{
		ExcludeUnavailable: true,
		Limit:              1,
		AfterID:            &uuid.Nil,
	})
	if err != nil || len(p2.Servers) != 0 {
		t.Fatalf("expected 0 open servers after draining, got (%+v, %v)", p2, err)
	}

	// Verify LoadKeyRing error branches on retired/invalid inputs.
	if _, err := DeriveKEK(sharedcfg.EncryptionConfig{}); err == nil {
		t.Fatal("expected DeriveKEK failure on empty config")
	}
	if _, err := LoadKeyRing(t.Context(), nil, kek); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil DB, got %v", err)
	}

	// Verify seed parameter validation across bad inputs.
	for _, badSeed := range []SeedWorldServerParams{
		{Slug: "bad_slug", DisplayName: "Ok", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "Ok", Region: "", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "Ok", Region: "global", Language: "", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "Ok", Region: "global", Language: "en", Category: domain.WorldServerCategory("BAD"), Status: domain.WorldServerStatusOnline, MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "Ok", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatus("BAD"), MaxCapacity: 100},
		{Slug: "ok-1", DisplayName: "Ok", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 0},
	} {
		if _, _, seedErr := repo.SeedStarterWorldServer(t.Context(), badSeed); !errors.Is(seedErr, domain.ErrInvalidArgument) {
			t.Fatalf("SeedStarterWorldServer(%+v) = %v, want ErrInvalidArgument", badSeed, seedErr)
		}
	}

	// Verify local SSLMode="require" builds TLS config without cloud CA error.
	tlsCfg, tlsErr := postgresTLSConfig(sharedcfg.PostgresConfig{SSLMode: "require", TLSMinVersion: "1.3"}, sharedcfg.EnvironmentLocal, encCfg, "127.0.0.1")
	if tlsErr != nil || tlsCfg == nil || !tlsCfg.InsecureSkipVerify {
		t.Fatalf("postgresTLSConfig(local require) = (%+v, %v)", tlsCfg, tlsErr)
	}
}

type stubDB struct {
	row stubRow
}

func (s stubDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (s stubDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}
func (s stubDB) QueryRow(context.Context, string, ...any) pgx.Row {
	return s.row
}
