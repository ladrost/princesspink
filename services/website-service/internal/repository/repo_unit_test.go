// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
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
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

const testWebsiteHexKEK = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff" +
	"ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"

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
	for i := range src {
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Pointer || dv.IsNil() {
			return fmt.Errorf("dest[%d] is not a non-nil pointer (%T)", i, dest[i])
		}
		target := dv.Elem()
		val := src[i]
		if val == nil {
			target.Set(reflect.Zero(target.Type()))
			continue
		}
		if nullUID, ok := dest[i].(*uuid.NullUUID); ok {
			switch v := val.(type) {
			case uuid.NullUUID:
				*nullUID = v
				continue
			case *uuid.UUID:
				if v == nil {
					*nullUID = uuid.NullUUID{}
				} else {
					*nullUID = uuid.NullUUID{UUID: *v, Valid: true}
				}
				continue
			case uuid.UUID:
				*nullUID = uuid.NullUUID{UUID: v, Valid: true}
				continue
			}
		}
		sv := reflect.ValueOf(val)
		if sv.Type().AssignableTo(target.Type()) {
			target.Set(sv)
			continue
		}
		if sv.Type().ConvertibleTo(target.Type()) {
			target.Set(sv.Convert(target.Type()))
			continue
		}
		return fmt.Errorf("cannot assign %T to %s at column %d", val, target.Type(), i)
	}
	return nil
}

type fakePageRow struct {
	id           uuid.UUID
	slug         string
	pageType     string
	locale       string
	isSystemPage bool
	accessScope  string
	version      int64
	createdAt    time.Time
	updatedAt    time.Time
}

type fakeRevRow struct {
	createdAt        time.Time
	title            string
	metaDescription  string
	contentSHA384    string
	status           string
	serviceVersion   string
	markdownEnc      []byte
	htmlEnc          []byte
	showcaseConfig   []byte
	changeSummaryEnc []byte
	id               uuid.UUID
	pageID           uuid.UUID
	authorUserID     uuid.UUID
	revisionNumber   int32
	requiresReview   bool
}

type fakePubRow struct {
	pageID            uuid.UUID
	revisionID        uuid.UUID
	publishedAt       time.Time
	publishedByUserID uuid.UUID
}

type fakeSnapRow struct {
	id             uuid.UUID
	widgetKey      string
	sourceService  string
	payloadEnc     []byte
	contentSHA384  string
	refreshedAt    time.Time
	expiresAt      time.Time
	serviceVersion string
}

type fakeOutboxRow struct {
	id          uuid.UUID
	subject     string
	payloadEnc  []byte
	headers     []byte
	createdAt   time.Time
	publishedAt *time.Time
}

type fakeWebsiteDB struct {
	mu sync.Mutex

	serverVersion int
	checksums     string
	ioMethod      string
	applied       map[int64]bool
	keys          []encryptionKeyRow
	pages         map[uuid.UUID]*fakePageRow
	allowedRoles  map[uuid.UUID][]string
	revisions     map[uuid.UUID]*fakeRevRow
	publications  map[uuid.UUID]*fakePubRow
	snapshots     map[uuid.UUID]*fakeSnapRow
	snapRoles     map[uuid.UUID][]string
	outbox        map[uuid.UUID]*fakeOutboxRow
	beginErr      error
	commitErr     error
	rollbackErr   error
	now           time.Time
}

func newFakeWebsiteDB() *fakeWebsiteDB {
	return &fakeWebsiteDB{
		serverVersion: 190001,
		checksums:     "on",
		ioMethod:      "worker",
		applied:       make(map[int64]bool),
		pages:         make(map[uuid.UUID]*fakePageRow),
		allowedRoles:  make(map[uuid.UUID][]string),
		revisions:     make(map[uuid.UUID]*fakeRevRow),
		publications:  make(map[uuid.UUID]*fakePubRow),
		snapshots:     make(map[uuid.UUID]*fakeSnapRow),
		snapRoles:     make(map[uuid.UUID][]string),
		outbox:        make(map[uuid.UUID]*fakeOutboxRow),
		now:           time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
	}
}

func (db *fakeWebsiteDB) BeginTx(_ context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	if db.beginErr != nil {
		return nil, db.beginErr
	}
	return &fakeWebsiteTx{db: db}, nil
}

func mustArg[T any](args []any, i int) T {
	v, ok := args[i].(T)
	if !ok {
		var zero T
		panic(fmt.Sprintf("arg[%d]: got %T, want %T", i, args[i], zero))
	}
	return v
}

func cloneArgBytes(args []any, i int) []byte {
	return slices.Clone(mustArg[[]byte](args, i))
}

func (db *fakeWebsiteDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.execLocked(ctx, sql, args)
}

func (db *fakeWebsiteDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.buildRowsLocked(sql, args)
}

func (db *fakeWebsiteDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.queryRowLocked(ctx, sql, args)
}

func (db *fakeWebsiteDB) execLocked(_ context.Context, sql string, args []any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "CREATE TABLE IF NOT EXISTS website.schema_migrations"):
		return pgconn.NewCommandTag("DO"), nil
	case strings.Contains(sql, "INSERT INTO website.schema_migrations"):
		db.applied[mustArg[int64](args, 0)] = true
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "CREATE EXTENSION") || strings.Contains(sql, "CREATE TABLE"):
		return pgconn.NewCommandTag("DDL"), nil
	case strings.Contains(sql, "DELETE FROM website.page_allowed_roles"):
		delete(db.allowedRoles, mustArg[uuid.UUID](args, 0))
		return pgconn.NewCommandTag("DELETE 1"), nil
	case strings.Contains(sql, "INSERT INTO website.page_allowed_roles"):
		pid := mustArg[uuid.UUID](args, 0)
		role := mustArg[string](args, 1)
		if !slices.Contains(db.allowedRoles[pid], role) {
			db.allowedRoles[pid] = append(db.allowedRoles[pid], role)
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "UPDATE website.page_revisions") && strings.Contains(sql, "SET status = 'PUBLISHED'"):
		pid := mustArg[uuid.UUID](args, 0)
		rid := mustArg[uuid.UUID](args, 1)
		if rev, ok := db.revisions[rid]; ok && rev.pageID == pid {
			rev.status = "PUBLISHED"
			return pgconn.NewCommandTag("UPDATE 1"), nil
		}
		return pgconn.NewCommandTag("UPDATE 0"), nil
	case strings.Contains(sql, "UPDATE website.page_revisions SET author_user_id"):
		rid := mustArg[uuid.UUID](args, 0)
		if rev, ok := db.revisions[rid]; ok && rev.status == "DRAFT" {
			rev.authorUserID = mustArg[uuid.UUID](args, 1)
			rev.changeSummaryEnc = cloneArgBytes(args, 2)
			return pgconn.NewCommandTag("UPDATE 1"), nil
		}
		return pgconn.NewCommandTag("UPDATE 0"), nil
	case strings.Contains(sql, "DELETE FROM website.page_publications"):
		pid := mustArg[uuid.UUID](args, 0)
		if p, ok := db.pages[pid]; ok && p.isSystemPage {
			return pgconn.CommandTag{}, &pgconn.PgError{Code: "23514", Message: "protected system page publication cannot be deleted"}
		}
		if _, ok := db.publications[pid]; ok {
			delete(db.publications, pid)
			return pgconn.NewCommandTag("DELETE 1"), nil
		}
		return pgconn.NewCommandTag("DELETE 0"), nil
	case strings.Contains(sql, "INSERT INTO website.page_publications") && strings.Contains(sql, "ON CONFLICT (page_id) DO NOTHING"):
		pid := mustArg[uuid.UUID](args, 0)
		if _, exists := db.publications[pid]; !exists {
			db.publications[pid] = &fakePubRow{
				pageID:            pid,
				revisionID:        mustArg[uuid.UUID](args, 1),
				publishedAt:       db.now,
				publishedByUserID: mustArg[uuid.UserID](args, 2).UUID(),
			}
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "INSERT INTO website.outbox_events"):
		id := mustArg[uuid.UUID](args, 0)
		db.outbox[id] = &fakeOutboxRow{
			id:         id,
			subject:    mustArg[string](args, 1),
			payloadEnc: cloneArgBytes(args, 2),
			headers:    cloneArgBytes(args, 3),
			createdAt:  db.now,
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "UPDATE website.outbox_events") && strings.Contains(sql, "SET published_at = now()"):
		ids := mustArg[[]uuid.UUID](args, 0)
		ts := db.now
		for _, id := range ids {
			if row, ok := db.outbox[id]; ok {
				row.publishedAt = &ts
			}
		}
		return pgconn.NewCommandTag(fmt.Sprintf("UPDATE %d", len(ids))), nil
	case strings.Contains(sql, "UPDATE website.service_result_snapshots"):
		id := mustArg[uuid.UUID](args, 0)
		if s, ok := db.snapshots[id]; ok {
			s.sourceService = mustArg[string](args, 1)
			s.payloadEnc = cloneArgBytes(args, 2)
			s.contentSHA384 = mustArg[string](args, 3)
			s.refreshedAt = mustArg[time.Time](args, 4)
			s.expiresAt = mustArg[time.Time](args, 5)
			s.serviceVersion = mustArg[string](args, 6)
			return pgconn.NewCommandTag("UPDATE 1"), nil
		}
		return pgconn.NewCommandTag("UPDATE 0"), nil
	case strings.Contains(sql, "INSERT INTO website.service_result_snapshots"):
		id := mustArg[uuid.UUID](args, 0)
		db.snapshots[id] = &fakeSnapRow{
			id:             id,
			widgetKey:      mustArg[string](args, 1),
			sourceService:  mustArg[string](args, 2),
			payloadEnc:     cloneArgBytes(args, 3),
			contentSHA384:  mustArg[string](args, 4),
			refreshedAt:    mustArg[time.Time](args, 5),
			expiresAt:      mustArg[time.Time](args, 6),
			serviceVersion: mustArg[string](args, 7),
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "DELETE FROM website.snapshot_required_roles"):
		delete(db.snapRoles, mustArg[uuid.UUID](args, 0))
		return pgconn.NewCommandTag("DELETE 1"), nil
	case strings.Contains(sql, "INSERT INTO website.snapshot_required_roles"):
		sid := mustArg[uuid.UUID](args, 0)
		db.snapRoles[sid] = append(db.snapRoles[sid], mustArg[string](args, 1))
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	default:
		return pgconn.CommandTag{}, fmt.Errorf("unexpected Exec SQL: %s", sql)
	}
}

func (db *fakeWebsiteDB) buildRowsLocked(sql string, args []any) (*stubRows, error) {
	switch {
	case strings.Contains(sql, "SELECT version FROM website.schema_migrations"):
		vers := make([]int64, 0, len(db.applied))
		for v := range db.applied {
			vers = append(vers, v)
		}
		slices.Sort(vers)
		out := make([][]any, 0, len(vers))
		for _, v := range vers {
			out = append(out, []any{v})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "FROM website.encryption_keys"):
		out := make([][]any, 0, len(db.keys))
		for _, k := range db.keys {
			out = append(out, []any{int16(k.keyVersion & 0x7fff), k.record.DEKID, k.record.WrapAlg, k.wrappedDEK, k.record.AEADAlg.String(), string(k.record.Status)})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "SELECT role_code FROM website.page_allowed_roles"):
		roles := slices.Clone(db.allowedRoles[mustArg[uuid.UUID](args, 0)])
		slices.Sort(roles)
		out := make([][]any, 0, len(roles))
		for _, r := range roles {
			out = append(out, []any{r})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "SELECT role_code FROM website.snapshot_required_roles"):
		roles := slices.Clone(db.snapRoles[mustArg[uuid.UUID](args, 0)])
		slices.Sort(roles)
		out := make([][]any, 0, len(roles))
		for _, r := range roles {
			out = append(out, []any{r})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "FROM website.pages AS p") && strings.Contains(sql, "ORDER BY p.is_system_page DESC"):
		var scopeFilter, localeFilter string
		argIdx := 0
		if strings.Contains(sql, "p.access_scope =") {
			scopeFilter = mustArg[string](args, argIdx)
			argIdx++
		}
		if strings.Contains(sql, "p.locale =") {
			localeFilter = mustArg[string](args, argIdx)
		}
		var out [][]any
		for _, p := range db.pages {
			if scopeFilter != "" && p.accessScope != scopeFilter {
				continue
			}
			if localeFilter != "" && p.locale != localeFilter {
				continue
			}
			var pubPtr *uuid.UUID
			if pub, ok := db.publications[p.id]; ok {
				id := pub.revisionID
				pubPtr = &id
			}
			out = append(out, []any{p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, pubPtr, p.createdAt, p.updatedAt})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "FROM website.page_revisions") && strings.Contains(sql, "ORDER BY revision_number DESC"):
		pid := mustArg[uuid.UUID](args, 0)
		var matched []*fakeRevRow
		for _, rev := range db.revisions {
			if rev.pageID == pid {
				matched = append(matched, rev)
			}
		}
		slices.SortFunc(matched, func(a, b *fakeRevRow) int { return int(b.revisionNumber - a.revisionNumber) })
		out := make([][]any, 0, len(matched))
		for _, rev := range matched {
			out = append(out, []any{rev.id, rev.pageID, rev.revisionNumber, rev.title, rev.metaDescription, rev.markdownEnc, rev.htmlEnc, rev.contentSHA384, rev.showcaseConfig, rev.status, rev.requiresReview, rev.changeSummaryEnc, rev.authorUserID, rev.serviceVersion, rev.createdAt})
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "WHERE r.author_user_id = $1"):
		uid := mustArg[uuid.UUID](args, 0)
		var out [][]any
		for _, rev := range db.revisions {
			if rev.authorUserID == uid {
				p := db.pages[rev.pageID]
				out = append(out, []any{p.id, p.slug, p.locale, p.pageType, rev.id, rev.revisionNumber, rev.title, rev.status, rev.createdAt})
			}
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "WHERE pub.published_by_user_id = $1"):
		uid := mustArg[uuid.UUID](args, 0)
		var out [][]any
		for _, pub := range db.publications {
			if pub.publishedByUserID == uid {
				p := db.pages[pub.pageID]
				out = append(out, []any{p.id, p.slug, p.locale, pub.revisionID, pub.publishedAt})
			}
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "SELECT id FROM website.page_revisions WHERE author_user_id = $1 AND status = 'DRAFT'"):
		uid := mustArg[uuid.UUID](args, 0)
		var out [][]any
		for _, rev := range db.revisions {
			if rev.authorUserID == uid && rev.status == "DRAFT" {
				out = append(out, []any{rev.id})
			}
		}
		return &stubRows{data: out}, nil
	case strings.Contains(sql, "FROM website.outbox_events") && strings.Contains(sql, "WHERE published_at IS NULL"):
		limit := mustArg[int](args, 0)
		var pending []*fakeOutboxRow
		for _, row := range db.outbox {
			if row.publishedAt == nil {
				pending = append(pending, row)
			}
		}
		slices.SortFunc(pending, func(a, b *fakeOutboxRow) int {
			if c := a.createdAt.Compare(b.createdAt); c != 0 {
				return c
			}
			return strings.Compare(a.id.String(), b.id.String())
		})
		if len(pending) > limit {
			pending = pending[:limit]
		}
		out := make([][]any, 0, len(pending))
		for _, row := range pending {
			out = append(out, []any{row.id, row.subject, row.payloadEnc, row.headers, row.createdAt})
		}
		return &stubRows{data: out}, nil
	default:
		return nil, fmt.Errorf("unexpected Query SQL: %s", sql)
	}
}

func publishedPageRowVals(p *fakePageRow, rev *fakeRevRow, pub *fakePubRow) []any {
	return []any{
		p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, p.createdAt, p.updatedAt,
		rev.id, rev.pageID, rev.revisionNumber, rev.title, rev.metaDescription,
		rev.markdownEnc, rev.htmlEnc, rev.contentSHA384, rev.showcaseConfig,
		rev.status, rev.requiresReview, rev.changeSummaryEnc, rev.authorUserID, rev.serviceVersion, rev.createdAt,
		pub.publishedAt, pub.publishedByUserID,
	}
}

func (db *fakeWebsiteDB) queryRowLocked(_ context.Context, sql string, args []any) pgx.Row {
	switch {
	case strings.Contains(sql, "current_setting('server_version_num')"):
		uid, err := uuid.NewV7()
		if err != nil {
			return stubRow{err: err}
		}
		return stubRow{vals: []any{db.serverVersion, db.checksums, db.ioMethod, uid.String()}}
	case strings.Contains(sql, "FROM website.encryption_keys") && strings.Contains(sql, "WHERE status = 'ACTIVE'"):
		for _, k := range db.keys {
			if k.record.Status == crypto.KeyStatusActive {
				return stubRow{vals: []any{int16(k.keyVersion & 0x7fff), k.record.DEKID, k.record.WrapAlg, k.wrappedDEK, k.record.AEADAlg.String(), string(k.record.Status)}}
			}
		}
		return stubRow{err: pgx.ErrNoRows}
	case strings.Contains(sql, "INSERT INTO website.encryption_keys"):
		rawKV := mustArg[int16](args, 0)
		kv := uint16(rawKV & 0x7fff)
		for _, k := range db.keys {
			if k.keyVersion == kv {
				return stubRow{vals: []any{int16(k.keyVersion & 0x7fff), k.record.DEKID, k.record.WrapAlg, k.wrappedDEK, k.record.AEADAlg.String(), string(k.record.Status)}}
			}
		}
		dekID, err := uuid.NewV7()
		if err != nil {
			return stubRow{err: err}
		}
		alg, err := crypto.ParseAlgorithm(mustArg[string](args, 3))
		if err != nil {
			return stubRow{err: err}
		}
		st, err := crypto.ParseKeyStatus(mustArg[string](args, 4))
		if err != nil {
			return stubRow{err: err}
		}
		row := encryptionKeyRow{
			keyVersion: kv,
			wrappedDEK: cloneArgBytes(args, 2),
			record: SchemaKeyRecord{
				KeyVersion: kv,
				DEKID:      dekID,
				WrapAlg:    mustArg[string](args, 1),
				AEADAlg:    alg,
				Status:     st,
			},
		}
		db.keys = append(db.keys, row)
		return stubRow{vals: []any{rawKV, row.record.DEKID, row.record.WrapAlg, row.wrappedDEK, row.record.AEADAlg.String(), string(row.record.Status)}}
	case strings.Contains(sql, "FROM website.pages AS p") && strings.Contains(sql, "INNER JOIN website.page_publications AS pub"):
		if strings.Contains(sql, "p.access_scope = 'PUBLIC'") {
			pt, loc := mustArg[string](args, 0), mustArg[string](args, 1)
			for _, p := range db.pages {
				if p.isSystemPage && p.accessScope == "PUBLIC" && p.pageType == pt && p.locale == loc {
					if pub, ok := db.publications[p.id]; ok {
						return stubRow{vals: publishedPageRowVals(p, db.revisions[pub.revisionID], pub)}
					}
				}
			}
			return stubRow{err: pgx.ErrNoRows}
		}
		slug, loc := mustArg[string](args, 0), mustArg[string](args, 1)
		for _, p := range db.pages {
			if p.accessScope == "AUTHENTICATED_RBAC" && p.pageType == "CUSTOM_STATIC" && p.slug == slug && p.locale == loc {
				if pub, ok := db.publications[p.id]; ok {
					return stubRow{vals: publishedPageRowVals(p, db.revisions[pub.revisionID], pub)}
				}
			}
		}
		return stubRow{err: pgx.ErrNoRows}
	case strings.Contains(sql, "INSERT INTO website.pages (id, slug, page_type, locale, version)"):
		if strings.Contains(sql, "ON CONFLICT (slug, locale) DO SELECT") {
			id := mustArg[uuid.UUID](args, 0)
			slug := mustArg[string](args, 1)
			pt := mustArg[string](args, 2)
			loc := mustArg[string](args, 3)
			for _, existing := range db.pages {
				if existing.slug == slug && existing.locale == loc {
					return stubRow{vals: []any{existing.id, existing.slug, existing.pageType, existing.locale, existing.isSystemPage, existing.accessScope, existing.version, nil, existing.createdAt, existing.updatedAt}}
				}
			}
			isSys := pt != "CUSTOM_STATIC"
			scope := "AUTHENTICATED_RBAC"
			if isSys {
				scope = "PUBLIC"
			}
			p := &fakePageRow{id: id, slug: slug, pageType: pt, locale: loc, isSystemPage: isSys, accessScope: scope, version: 1, createdAt: db.now, updatedAt: db.now}
			db.pages[id] = p
			return stubRow{vals: []any{p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, nil, p.createdAt, p.updatedAt}}
		}
		id := mustArg[uuid.UUID](args, 0)
		slug := mustArg[string](args, 1)
		loc := mustArg[string](args, 2)
		for _, existing := range db.pages {
			if existing.slug == slug && existing.locale == loc {
				return stubRow{err: &pgconn.PgError{Code: "23505", ConstraintName: "uq_website_pages_slug_locale"}}
			}
		}
		p := &fakePageRow{id: id, slug: slug, pageType: "CUSTOM_STATIC", locale: loc, isSystemPage: false, accessScope: "AUTHENTICATED_RBAC", version: 1, createdAt: db.now, updatedAt: db.now}
		db.pages[id] = p
		return stubRow{vals: []any{p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, nil, p.createdAt, p.updatedAt}}
	case strings.Contains(sql, "FROM website.pages AS p") && strings.Contains(sql, "WHERE p.id = $1"):
		pid := mustArg[uuid.UUID](args, 0)
		p, ok := db.pages[pid]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		var pubPtr *uuid.UUID
		if pub, ok := db.publications[p.id]; ok {
			id := pub.revisionID
			pubPtr = &id
		}
		return stubRow{vals: []any{p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, pubPtr, p.createdAt, p.updatedAt}}
	case strings.Contains(sql, "SELECT EXISTS (SELECT 1 FROM website.page_revisions WHERE page_id = $1)"):
		pid := mustArg[uuid.UUID](args, 0)
		exists := false
		for _, rev := range db.revisions {
			if rev.pageID == pid {
				exists = true
				break
			}
		}
		return stubRow{vals: []any{exists}}
	case strings.Contains(sql, "SELECT COALESCE(MAX(revision_number), 0) + 1 FROM website.page_revisions"):
		pid := mustArg[uuid.UUID](args, 0)
		var maxNum int32
		for _, rev := range db.revisions {
			if rev.pageID == pid && rev.revisionNumber > maxNum {
				maxNum = rev.revisionNumber
			}
		}
		return stubRow{vals: []any{maxNum + 1}}
	case strings.Contains(sql, "INSERT INTO website.page_revisions"):
		rev := &fakeRevRow{
			id:               mustArg[uuid.UUID](args, 0),
			pageID:           mustArg[uuid.UUID](args, 1),
			revisionNumber:   mustArg[int32](args, 2),
			title:            mustArg[string](args, 3),
			metaDescription:  mustArg[string](args, 4),
			markdownEnc:      cloneArgBytes(args, 5),
			htmlEnc:          cloneArgBytes(args, 6),
			contentSHA384:    mustArg[string](args, 7),
			showcaseConfig:   cloneArgBytes(args, 8),
			status:           mustArg[string](args, 9),
			requiresReview:   mustArg[bool](args, 10),
			changeSummaryEnc: cloneArgBytes(args, 11),
			authorUserID:     mustArg[uuid.UUID](args, 12),
			serviceVersion:   mustArg[string](args, 13),
			createdAt:        db.now,
		}
		db.revisions[rev.id] = rev
		return stubRow{vals: []any{rev.createdAt}}
	case strings.Contains(sql, "UPDATE website.page_revisions") && strings.Contains(sql, "WHERE page_id = $1 AND id = $2 AND status = 'DRAFT'"):
		pid, rid := mustArg[uuid.UUID](args, 0), mustArg[uuid.UUID](args, 1)
		rev, ok := db.revisions[rid]
		if !ok || rev.pageID != pid || rev.status != "DRAFT" {
			return stubRow{err: pgx.ErrNoRows}
		}
		rev.title = mustArg[string](args, 2)
		rev.metaDescription = mustArg[string](args, 3)
		rev.markdownEnc = cloneArgBytes(args, 4)
		rev.htmlEnc = cloneArgBytes(args, 5)
		rev.contentSHA384 = mustArg[string](args, 6)
		rev.showcaseConfig = cloneArgBytes(args, 7)
		rev.requiresReview = false
		rev.changeSummaryEnc = cloneArgBytes(args, 8)
		rev.authorUserID = mustArg[uuid.UUID](args, 9)
		rev.serviceVersion = mustArg[string](args, 10)
		return stubRow{vals: []any{rev.createdAt}}
	case strings.Contains(sql, "FROM website.page_revisions") && strings.Contains(sql, "WHERE page_id = $1 AND id = $2"):
		pid, rid := mustArg[uuid.UUID](args, 0), mustArg[uuid.UUID](args, 1)
		rev, ok := db.revisions[rid]
		if !ok || rev.pageID != pid {
			return stubRow{err: pgx.ErrNoRows}
		}
		return stubRow{vals: []any{rev.id, rev.pageID, rev.revisionNumber, rev.title, rev.metaDescription, rev.markdownEnc, rev.htmlEnc, rev.contentSHA384, rev.showcaseConfig, rev.status, rev.requiresReview, rev.changeSummaryEnc, rev.authorUserID, rev.serviceVersion, rev.createdAt}}
	case strings.Contains(sql, "INSERT INTO website.page_publications") && strings.Contains(sql, "RETURNING published_at"):
		pid := mustArg[uuid.UUID](args, 0)
		rid := mustArg[uuid.UUID](args, 1)
		uid := mustArg[uuid.UserID](args, 2).UUID()
		pub := &fakePubRow{pageID: pid, revisionID: rid, publishedAt: db.now, publishedByUserID: uid}
		db.publications[pid] = pub
		return stubRow{vals: []any{pub.publishedAt}}
	case strings.Contains(sql, "SELECT published_revision_id FROM website.page_publications"):
		pub, ok := db.publications[mustArg[uuid.UUID](args, 0)]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		return stubRow{vals: []any{pub.revisionID}}
	case strings.Contains(sql, "UPDATE website.page_publications") && strings.Contains(sql, "RETURNING published_at"):
		pid := mustArg[uuid.UUID](args, 0)
		pub, ok := db.publications[pid]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		pub.revisionID = mustArg[uuid.UUID](args, 1)
		pub.publishedByUserID = mustArg[uuid.UserID](args, 2).UUID()
		pub.publishedAt = db.now
		return stubRow{vals: []any{pub.publishedAt}}
	case strings.Contains(sql, "UPDATE website.pages") && strings.Contains(sql, "= version + 1"):
		pid := mustArg[uuid.UUID](args, 0)
		p, ok := db.pages[pid]
		if !ok {
			return stubRow{err: pgx.ErrNoRows}
		}
		p.version++
		p.updatedAt = db.now
		return stubRow{vals: []any{p.id, p.slug, p.pageType, p.locale, p.isSystemPage, p.accessScope, p.version, nil, p.createdAt, p.updatedAt}}
	case strings.Contains(sql, "FROM website.service_result_snapshots") && strings.Contains(sql, "WHERE widget_key = $1"):
		wk := mustArg[string](args, 0)
		for _, s := range db.snapshots {
			if s.widgetKey == wk {
				if strings.Contains(sql, "SELECT id FROM") {
					return stubRow{vals: []any{s.id}}
				}
				return stubRow{vals: []any{s.id, s.widgetKey, s.sourceService, s.payloadEnc, s.contentSHA384, s.refreshedAt, s.expiresAt, s.serviceVersion}}
			}
		}
		return stubRow{err: pgx.ErrNoRows}
	default:
		return stubRow{err: fmt.Errorf("unexpected QueryRow SQL: %s", sql)}
	}
}

type fakeWebsiteTx struct {
	db         *fakeWebsiteDB
	committed  bool
	rolledBack bool
}

func (t *fakeWebsiteTx) Begin(ctx context.Context) (pgx.Tx, error) {
	return t.db.BeginTx(ctx, pgx.TxOptions{})
}
func (t *fakeWebsiteTx) Commit(_ context.Context) error {
	if t.db.commitErr != nil {
		return t.db.commitErr
	}
	t.committed = true
	return nil
}
func (t *fakeWebsiteTx) Rollback(_ context.Context) error {
	if t.committed || t.rolledBack {
		return pgx.ErrTxClosed
	}
	if t.db.rollbackErr != nil {
		return t.db.rollbackErr
	}
	t.rolledBack = true
	return nil
}
func (t *fakeWebsiteTx) CopyFrom(_ context.Context, _ pgx.Identifier, _ []string, _ pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (t *fakeWebsiteTx) SendBatch(_ context.Context, _ *pgx.Batch) pgx.BatchResults { return nil }
func (t *fakeWebsiteTx) LargeObjects() pgx.LargeObjects                             { return pgx.LargeObjects{} }
func (t *fakeWebsiteTx) Prepare(_ context.Context, _, _ string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (t *fakeWebsiteTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return t.db.Exec(ctx, sql, args...)
}
func (t *fakeWebsiteTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return t.db.Query(ctx, sql, args...)
}
func (t *fakeWebsiteTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return t.db.QueryRow(ctx, sql, args...)
}
func (t *fakeWebsiteTx) Conn() *pgx.Conn { return nil }

func testSHA384Hex(s string) string {
	sum := sha512.Sum384([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestPoolConfigAndErrorMappingUnit(t *testing.T) {
	t.Parallel()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testWebsiteHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	if _, err := NewPool(context.Background(), sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, encCfg); err == nil {
		t.Fatalf("expected validation error for empty PostgresConfig")
	}
	if err := validatePoolInputs(nil, sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal); !errors.Is(err, domain.ErrInvalidArgument) { //nolint:staticcheck // SA1012: intentionally exercising nil-context guard
		t.Fatalf("validatePoolInputs(nil) = %v, want ErrInvalidArgument", err)
	}

	pgCfg := sharedcfg.PostgresConfig{
		Host:              "127.0.0.1",
		Port:              5432,
		Database:          "princesspink",
		User:              "website_app",
		SSLMode:           "disable",
		MinConns:          1,
		MaxConns:          4,
		MaxConnLifetime:   5 * time.Minute,
		MaxConnIdleTime:   time.Minute,
		HealthCheckPeriod: 30 * time.Second,
		ConnectTimeout:    2 * time.Second,
	}
	poolCfg, err := buildPoolConfig(pgCfg, sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("buildPoolConfig(local): %v", err)
	}
	if poolCfg.ConnConfig.RuntimeParams["application_name"] != "website-service" || poolCfg.ConnConfig.RuntimeParams["search_path"] != "website" {
		t.Fatalf("unexpected runtime params: %+v", poolCfg.ConnConfig.RuntimeParams)
	}

	pgCfgDSN := sharedcfg.PostgresConfig{
		DSN:             sharedcfg.NewSecret("postgres://website_app@127.0.0.1:5432/princesspink?sslmode=require"),
		ApplicationName: "custom-ws",
		ConnectTimeout:  time.Second,
	}
	poolCfgDSN, err := buildPoolConfig(pgCfgDSN, sharedcfg.EnvironmentLocal, encCfg)
	if err != nil {
		t.Fatalf("buildPoolConfig(dsn): %v", err)
	}
	if poolCfgDSN.ConnConfig.RuntimeParams["application_name"] != "custom-ws" || poolCfgDSN.ConnConfig.TLSConfig == nil {
		t.Fatalf("expected custom app name and TLS config for require mode")
	}

	if _, err := parseBasePoolConfig(sharedcfg.PostgresConfig{Port: 0}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid port error, got %v", err)
	}
	if _, err := parseBasePoolConfig(sharedcfg.PostgresConfig{DSN: sharedcfg.NewSecret("://bad-dsn")}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected bad dsn error, got %v", err)
	}

	db := newFakeWebsiteDB()
	if err := withTx(context.Background(), nil, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("withTx(nil pool) = %v", err)
	}
	if err := withTx(context.Background(), db, pgx.ReadCommitted, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("withTx(nil fn) = %v", err)
	}
	db.beginErr = errors.New("begin boom")
	if err := withTx(context.Background(), db, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); err == nil {
		t.Fatal("expected begin error")
	}
	db.beginErr = nil
	db.commitErr = errors.New("commit boom")
	if err := withTx(context.Background(), db, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); err == nil {
		t.Fatal("expected commit error")
	}
	db.commitErr = nil

	for _, tc := range []struct {
		name string
		in   error
		want error
	}{
		{"nil", nil, nil},
		{"no_rows", pgx.ErrNoRows, domain.ErrNotFound},
		{"unique", &pgconn.PgError{Code: "23505", ConstraintName: "uq"}, domain.ErrConflict},
		{"sys_page_check", &pgconn.PgError{Code: "23514", Message: "protected system page"}, domain.ErrProtectedSystemPage},
		{"immutable_rev", &pgconn.PgError{Code: "23514", Message: "published revision is immutable"}, domain.ErrImmutableRevision},
		{"other_check", &pgconn.PgError{Code: "23514", Message: "bad range"}, domain.ErrFailedPrecondition},
		{"fk", &pgconn.PgError{Code: "23503", ConstraintName: "fk"}, domain.ErrFailedPrecondition},
		{"priv", &pgconn.PgError{Code: "42501"}, domain.ErrPermissionDenied},
		{"other_pg", &pgconn.PgError{Code: "40001"}, nil},
	} {
		got := mapPGError(tc.in)
		if tc.want != nil && !errors.Is(got, tc.want) {
			t.Fatalf("mapPGError(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMigrateKeysPageSnapshotAndOutboxRepositoriesUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newFakeWebsiteDB()

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testWebsiteHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	if _, err := Migrate(ctx, nil, encCfg, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Migrate(nil) = %v, want ErrInvalidArgument", err)
	}
	if _, err := VerifyPostgresBaseline(ctx, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("VerifyPostgresBaseline(nil) = %v", err)
	}

	// Verify baseline failure branches cleanly.
	db.serverVersion = 180000
	if _, err := VerifyPostgresBaseline(ctx, db); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("old PG version = %v", err)
	}
	db.serverVersion = 190001
	db.checksums = "off"
	if _, err := VerifyPostgresBaseline(ctx, db); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("checksums off = %v", err)
	}
	db.checksums = "on"
	db.ioMethod = "io_uring"
	if _, err := VerifyPostgresBaseline(ctx, db); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("io_uring forbidden = %v", err)
	}
	db.ioMethod = "worker"

	report, err := runMigrate(ctx, func(_ context.Context, _ *slog.Logger, fn func(txBeginner) error) error {
		return fn(db)
	}, encCfg, nil)
	if err != nil {
		t.Fatalf("runMigrate(#1): %v", err)
	}
	if len(report.AppliedVersions) == 0 || report.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("unexpected migration report: %+v", report)
	}
	// Re-run idempotently.
	report2, err := runMigrate(ctx, func(_ context.Context, _ *slog.Logger, fn func(txBeginner) error) error {
		return fn(db)
	}, encCfg, slog.New(slog.DiscardHandler))
	if err != nil || len(report2.AppliedVersions) != 0 {
		t.Fatalf("runMigrate(#2) expected 0 newly applied migrations, got %+v err=%v", report2, err)
	}

	kek, err := DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}

	ring, err := LoadKeyRing(ctx, db, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	defer ring.Zeroize()

	if _, nilErr := NewOutboxStore(nil, ring); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewOutboxStore(nil) = %v", nilErr)
	}
	if _, nilErr := newOutboxStore(db, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("newOutboxStore(nil ring) = %v", nilErr)
	}
	if _, nilErr := NewPageRepository(nil, ring, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewPageRepository(nil) = %v", nilErr)
	}
	if _, nilErr := NewSnapshotRepository(nil, ring, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewSnapshotRepository(nil) = %v", nilErr)
	}

	outboxStore, err := newOutboxStore(db, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	pageRepo, err := newPageRepository(db, ring, outboxStore)
	if err != nil {
		t.Fatalf("newPageRepository: %v", err)
	}
	snapRepo, err := newSnapshotRepository(db, ring, outboxStore)
	if err != nil {
		t.Fatalf("newSnapshotRepository: %v", err)
	}

	// Seed protected PUBLIC landing page + idempotent second call.
	created, err := pageRepo.SeedBootstrapPage(ctx, BootstrapPageSeed{
		Slug:                   "/",
		PageType:               domain.PageTypeLandingPage,
		Locale:                 "en",
		Title:                  "Landing",
		MetaDescription:        "Welcome",
		ContentMarkdown:        "# Welcome",
		RenderedHTML:           "<h1>Welcome</h1>",
		ContentSHA384:          testSHA384Hex("# Welcome"),
		ChangeSummary:          "bootstrap seed",
		ServiceVersion:         "0.1.0",
		RequiresOperatorReview: true,
	})
	if err != nil || !created {
		t.Fatalf("SeedBootstrapPage(#1) = (%v, %v)", created, err)
	}
	created2, err := pageRepo.SeedBootstrapPage(ctx, BootstrapPageSeed{Slug: "/", PageType: domain.PageTypeLandingPage, Locale: "en"})
	if err != nil || created2 {
		t.Fatalf("SeedBootstrapPage(#2) expected idempotent false, got (%v, %v)", created2, err)
	}

	pubLanding, err := pageRepo.GetPublishedPublicSystemPage(ctx, domain.PublicSystemPageLandingPage, "en")
	if err != nil || pubLanding.Revision.Title != "Landing" {
		t.Fatalf("GetPublishedPublicSystemPage: (%+v, %v)", pubLanding, err)
	}
	// PUBLIC page rejects UnpublishCustomPage.
	if _, unpubErr := pageRepo.UnpublishCustomPage(ctx, pubLanding.Page.ID, pubLanding.Page.Version); !errors.Is(unpubErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("UnpublishCustomPage(system) = %v, want ErrProtectedSystemPage", unpubErr)
	}

	// Custom page lifecycle: CreateCustomPage -> SavePageDraft (with Tier 3 showcase _ppenc) -> Publish -> Save Draft -> Publish -> Rollback -> Unpublish.
	adminID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	customPage, customRev1, err := pageRepo.CreateCustomPage(ctx, CreateCustomPageParams{
		Slug:            "genetics-faq",
		Locale:          "en",
		Title:           "Genetics FAQ",
		MetaDescription: "Mendelian notes",
		ContentMarkdown: "Diploid model",
		RenderedHTML:    "<p>Diploid model</p>",
		ContentSHA384:   testSHA384Hex("Diploid model"),
		ChangeSummary:   "initial custom draft",
		ServiceVersion:  "0.1.0",
		AllowedRoles:    []domain.Role{domain.RolePlayer, domain.RoleScientist},
		AuthorUserID:    adminID,
		ShowcaseConfig: map[string]any{
			"editorial_notes": "Review population genetics terminology",
			"widget":          "stats_summary",
		},
	})
	if err != nil {
		t.Fatalf("CreateCustomPage: %v", err)
	}

	// Overwrite existing draft revision 1 with updated markdown and private note.
	customPage, customRev1Updated, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          customPage.ID,
		ExpectedVersion: customPage.Version,
		DraftRevisionID: &customRev1.ID,
		Title:           "Genetics FAQ v1",
		MetaDescription: "Updated summary",
		ContentMarkdown: "Updated diploid model",
		RenderedHTML:    "<p>Updated diploid model</p>",
		ContentSHA384:   testSHA384Hex("Updated diploid model"),
		ChangeSummary:   "refined wording",
		ServiceVersion:  "0.1.0",
		AllowedRoles:    []domain.Role{domain.RoleScientist},
		AuthorUserID:    adminID,
		ShowcaseConfig: map[string]any{
			"maintainer_note": "Confidential review note",
		},
	})
	if err != nil || customRev1Updated.ShowcaseConfig["maintainer_note"] != "Confidential review note" {
		t.Fatalf("SavePageDraft(overwrite): err=%v rev=%+v", err, customRev1Updated)
	}

	pubCustom1, err := pageRepo.PublishPageRevision(ctx, PublishPageRevisionParams{
		PageID:            customPage.ID,
		RevisionID:        customRev1Updated.ID,
		ExpectedVersion:   customPage.Version,
		PublishedByUserID: adminID,
		BuildOutbox: func(_ domain.StaticPage, _ domain.PageRevision, _ *uuid.UUID, _ time.Time) (domain.OutboxEvent, error) {
			id, idErr := uuid.NewV7()
			if idErr != nil {
				return domain.OutboxEvent{}, idErr
			}
			return domain.OutboxEvent{ID: id, Subject: "website.page.published", Payload: []byte(`{"slug":"genetics-faq"}`), Headers: map[string]string{"trace": "1"}}, nil
		},
	})
	if err != nil {
		t.Fatalf("PublishPageRevision(#1): %v", err)
	}

	gotCustom, err := pageRepo.GetPublishedCustomPage(ctx, "genetics-faq", "en")
	if err != nil || len(gotCustom.Page.AllowedRoles) != 1 || gotCustom.Page.AllowedRoles[0] != domain.RoleScientist {
		t.Fatalf("GetPublishedCustomPage: (%+v, %v)", gotCustom, err)
	}

	// Create draft 2, publish, rollback to rev 1, list pages/revisions, unpublish.
	customPage2, customRev2, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          pubCustom1.Page.ID,
		ExpectedVersion: pubCustom1.Page.Version,
		Title:           "Genetics FAQ v2",
		MetaDescription: "v2",
		ContentMarkdown: "v2 markdown",
		RenderedHTML:    "<p>v2</p>",
		ContentSHA384:   testSHA384Hex("v2 markdown"),
		ChangeSummary:   "rev 2",
		ServiceVersion:  "0.1.0",
		AuthorUserID:    adminID,
	})
	if err != nil {
		t.Fatalf("SavePageDraft(rev2): %v", err)
	}
	pubCustom2, err := pageRepo.PublishPageRevision(ctx, PublishPageRevisionParams{
		PageID:            customPage2.ID,
		RevisionID:        customRev2.ID,
		ExpectedVersion:   customPage2.Version,
		PublishedByUserID: adminID,
	})
	if err != nil {
		t.Fatalf("PublishPageRevision(#2): %v", err)
	}
	rolledBack, err := pageRepo.RollbackPage(ctx, RollbackPageParams{
		PageID:            pubCustom2.Page.ID,
		TargetRevisionID:  customRev1Updated.ID,
		ExpectedVersion:   pubCustom2.Page.Version,
		PublishedByUserID: adminID,
		BuildOutbox: func(domain.StaticPage, domain.PageRevision, *uuid.UUID, time.Time) (domain.OutboxEvent, error) {
			id, idErr := uuid.NewV7()
			if idErr != nil {
				return domain.OutboxEvent{}, idErr
			}
			return domain.OutboxEvent{ID: id, Subject: "website.page.rolledback", Payload: []byte(`{"rev":1}`)}, nil
		},
	})
	if err != nil || rolledBack.Revision.ID != customRev1Updated.ID {
		t.Fatalf("RollbackPage: (%+v, %v)", rolledBack, err)
	}

	pages, err := pageRepo.ListPages(ctx, nil, "en")
	if err != nil || len(pages) != 2 {
		t.Fatalf("ListPages: (%d, %v)", len(pages), err)
	}
	revs, err := pageRepo.ListPageRevisions(ctx, customPage.ID)
	if err != nil || len(revs) != 2 {
		t.Fatalf("ListPageRevisions: (%d, %v)", len(revs), err)
	}
	if _, gotRev, revErr := pageRepo.GetPageRevision(ctx, customPage.ID, customRev2.ID); revErr != nil || gotRev.RevisionNumber != 2 {
		t.Fatalf("GetPageRevision: (%+v, %v)", gotRev, revErr)
	}

	// Create draft 3 so GDPR ScrubDraftRevisionsForErasedUser + CollectUserDataExport execute end-to-end.
	pageWithDraft3, rev3, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          rolledBack.Page.ID,
		ExpectedVersion: rolledBack.Page.Version,
		Title:           "Draft 3",
		MetaDescription: "draft",
		ContentMarkdown: "draft3",
		RenderedHTML:    "<p>draft3</p>",
		ContentSHA384:   testSHA384Hex("draft3"),
		ChangeSummary:   "personal note",
		ServiceVersion:  "0.1.0",
		AuthorUserID:    adminID,
	})
	if err != nil {
		t.Fatalf("SavePageDraft(rev3): %v", err)
	}

	exportSec, err := pageRepo.CollectUserDataExport(ctx, adminID)
	if err != nil || len(exportSec.AuthoredRevisions) != 3 || len(exportSec.Publications) != 1 {
		t.Fatalf("CollectUserDataExport: (%+v, %v)", exportSec, err)
	}
	scrubbed, err := pageRepo.ScrubDraftRevisionsForErasedUser(ctx, adminID)
	if err != nil || scrubbed != 1 {
		t.Fatalf("ScrubDraftRevisionsForErasedUser = (%d, %v), want 1", scrubbed, err)
	}
	if _, scrubbedRev, revErr := pageRepo.GetPageRevision(ctx, pageWithDraft3.ID, rev3.ID); revErr != nil || scrubbedRev.ChangeSummary != "[erased]" {
		t.Fatalf("expected scrubbed draft summary [erased], got (%+v, %v)", scrubbedRev, revErr)
	}

	unpub, err := pageRepo.UnpublishCustomPage(ctx, pageWithDraft3.ID, pageWithDraft3.Version)
	if err != nil || unpub.PublishedRevisionID != nil {
		t.Fatalf("UnpublishCustomPage: (%+v, %v)", unpub, err)
	}

	// Snapshot Upsert (insert + update preserving row UUID) + GetByWidgetKey.
	now := db.now
	snap1, err := snapRepo.Upsert(ctx, UpsertSnapshotParams{
		WidgetKey:      domain.PortalWidgetPlatformStatus,
		SourceService:  "website-service",
		PayloadJSON:    []byte(`{"ok":true}`),
		ContentSHA384:  testSHA384Hex(`{"ok":true}`),
		RequiredRoles:  []domain.Role{domain.RolePlayer, domain.RoleScientist},
		RefreshedAt:    now,
		ExpiresAt:      now.Add(5 * time.Minute),
		ServiceVersion: "0.1.0",
		BuildOutbox: func(domain.PortalWidgetSnapshot) (domain.OutboxEvent, error) {
			id, idErr := uuid.NewV7()
			if idErr != nil {
				return domain.OutboxEvent{}, idErr
			}
			return domain.OutboxEvent{ID: id, Subject: "website.snapshot.refreshed", Payload: []byte(`{"ok":true}`)}, nil
		},
	})
	if err != nil {
		t.Fatalf("Snapshot Upsert(insert): %v", err)
	}
	snap2, err := snapRepo.Upsert(ctx, UpsertSnapshotParams{
		WidgetKey:      domain.PortalWidgetPlatformStatus,
		SourceService:  "website-service",
		PayloadJSON:    []byte(`{"ok":false}`),
		ContentSHA384:  testSHA384Hex(`{"ok":false}`),
		RequiredRoles:  []domain.Role{domain.RoleSystemAdmin},
		RefreshedAt:    now,
		ExpiresAt:      now.Add(10 * time.Minute),
		ServiceVersion: "0.1.0",
	})
	if err != nil || snap2.ID != snap1.ID {
		t.Fatalf("Snapshot Upsert(update): (%+v, %v), want preserved ID %s", snap2, err, snap1.ID)
	}
	loadedSnap, err := snapRepo.GetByWidgetKey(ctx, domain.PortalWidgetPlatformStatus, now.Add(11*time.Minute))
	if err != nil || !loadedSnap.IsStale || string(loadedSnap.PayloadJSON) != `{"ok":false}` {
		t.Fatalf("GetByWidgetKey: (%+v, %v)", loadedSnap, err)
	}

	// OutboxStore.RelayBatch partial-failure & completion coverage.
	var delivered []string
	count, relayErr := outboxStore.RelayBatch(ctx, 10, func(_ context.Context, ev domain.OutboxEvent) error {
		if len(delivered) == 1 {
			return errors.New("transient nats down")
		}
		delivered = append(delivered, ev.Subject)
		return nil
	})
	if relayErr == nil || count != 1 {
		t.Fatalf("expected partial batch count=1 + err, got (%d, %v)", count, relayErr)
	}
	count2, relayErr2 := outboxStore.RelayBatch(ctx, 10, func(_ context.Context, ev domain.OutboxEvent) error {
		delivered = append(delivered, ev.Subject)
		return nil
	})
	if relayErr2 != nil || count2 != 2 {
		t.Fatalf("expected remaining 2 events relayed, got (%d, %v)", count2, relayErr2)
	}

	// Negative & boundary paths across PageRepository, SnapshotRepository, and OutboxStore.
	if _, _, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          pubLanding.Page.ID,
		ExpectedVersion: pubLanding.Page.Version,
		AllowedRoles:    []domain.Role{domain.RolePlayer},
	}); !errors.Is(err, domain.ErrProtectedSystemPage) {
		t.Fatalf("SavePageDraft(PUBLIC allowed_roles) = %v", err)
	}
	if _, _, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          pubLanding.Page.ID,
		ExpectedVersion: pubLanding.Page.Version + 99,
	}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("SavePageDraft(version mismatch) = %v", err)
	}
	if _, _, err := pageRepo.SavePageDraft(ctx, SavePageDraftParams{
		PageID:          pubCustom1.Page.ID,
		ExpectedVersion: unpub.Version,
		DraftRevisionID: &customRev1Updated.ID,
		Title:           "x", MetaDescription: "y", ContentMarkdown: "z", RenderedHTML: "z", ContentSHA384: testSHA384Hex("z"), AuthorUserID: adminID,
	}); !errors.Is(err, domain.ErrImmutableRevision) {
		t.Fatalf("SavePageDraft(mutate published rev) = %v", err)
	}
	if _, err := pageRepo.PublishPageRevision(ctx, PublishPageRevisionParams{
		PageID:            pubCustom1.Page.ID,
		RevisionID:        customRev1Updated.ID,
		ExpectedVersion:   unpub.Version,
		PublishedByUserID: adminID,
	}); !errors.Is(err, domain.ErrImmutableRevision) {
		t.Fatalf("PublishPageRevision(already published) = %v", err)
	}
	if _, err := pageRepo.RollbackPage(ctx, RollbackPageParams{
		PageID:            unpub.ID,
		TargetRevisionID:  customRev1Updated.ID,
		ExpectedVersion:   unpub.Version,
		PublishedByUserID: adminID,
	}); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("RollbackPage(unpublished) = %v", err)
	}
	if _, err := pageRepo.GetPublishedPublicSystemPage(ctx, "BAD", "en"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("GetPublishedPublicSystemPage(bad type) = %v", err)
	}
	if _, err := pageRepo.GetPublishedCustomPage(ctx, "missing-page", "en"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetPublishedCustomPage(missing) = %v", err)
	}
	if _, err := snapRepo.GetByWidgetKey(ctx, "bad", now); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("GetByWidgetKey(bad key) = %v", err)
	}
	if _, err := snapRepo.GetByWidgetKey(ctx, domain.PortalWidgetCodexStats, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetByWidgetKey(missing) = %v", err)
	}
	if _, err := outboxStore.RelayBatch(ctx, 0, func(context.Context, domain.OutboxEvent) error { return nil }); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("RelayBatch(limit=0) = %v", err)
	}
	if _, err := outboxStore.RelayBatch(ctx, 1, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("RelayBatch(nil fn) = %v", err)
	}
}
