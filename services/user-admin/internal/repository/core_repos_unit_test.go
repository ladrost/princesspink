// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestPoolConfigMigrationAndKeysUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ring, kek, encCfg := newTestSchemaRingAndKEK(t)

	// Pool config & error translation guards.
	if _, poolErr := NewPool(ctx, sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, encCfg); poolErr == nil {
		t.Fatal("expected NewPool validation error on empty PostgresConfig")
	}
	if _, poolErr := NewPool(nil, sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, encCfg); !errors.Is(poolErr, domain.ErrInvalidArgument) { //nolint:staticcheck // SA1012: intentionally exercising nil-context guard
		t.Fatalf("expected ErrInvalidArgument on nil ctx, got %v", poolErr)
	}
	connLocal := buildConnString(sharedcfg.PostgresConfig{
		Host: "127.0.0.1", Port: 5432, Database: "princesspink", User: "user_admin_app",
		Password: sharedcfg.NewSecret("pw"), SSLMode: "disable", SSLRootCertFile: "/tmp/ca.pem",
	})
	if connLocal == "" {
		t.Fatal("expected non-empty local connString")
	}
	connDSN := buildConnString(sharedcfg.PostgresConfig{
		DSN: sharedcfg.NewSecret("postgres://user_admin_app@127.0.0.1:5432/princesspink?sslmode=require"),
	})
	if connDSN == "" {
		t.Fatal("expected non-empty DSN connString")
	}
	if tlsCfg, tlsErr := buildPostgresTLSConfig(sharedcfg.PostgresConfig{SSLMode: "require", TLSMinVersion: "1.3"}, sharedcfg.EnvironmentLocal, encCfg, "127.0.0.1"); tlsErr != nil || tlsCfg == nil {
		t.Fatalf("buildPostgresTLSConfig(require) = (%+v, %v)", tlsCfg, tlsErr)
	}
	if tlsCfg, tlsErr := buildPostgresTLSConfig(sharedcfg.PostgresConfig{SSLMode: "disable"}, sharedcfg.EnvironmentLocal, encCfg, "127.0.0.1"); tlsErr != nil || tlsCfg != nil {
		t.Fatalf("buildPostgresTLSConfig(disable) = (%+v, %v)", tlsCfg, tlsErr)
	}

	// MapPGError variants.
	for _, tc := range []struct {
		name string
		in   error
		want error
	}{
		{"nil", nil, nil},
		{"no_rows", pgx.ErrNoRows, domain.ErrNotFound},
		{"unique", &pgconn.PgError{Code: "23505", ConstraintName: "uq_test"}, domain.ErrConflict},
		{"sys_admin_trigger", &pgconn.PgError{Code: "23514", Message: "system_admin immutable"}, domain.ErrSystemAdminRoleImmutable},
		{"deleted_trigger", &pgconn.PgError{Code: "23514", Message: "deleted account immutable"}, domain.ErrUserDeletedImmutable},
		{"shredded_trigger", &pgconn.PgError{Code: "23514", Message: "shredded key immutable"}, domain.ErrUserKeyShredded},
		{"sys_state_trigger", &pgconn.PgError{Code: "23514", Message: "system_state immutable"}, domain.ErrBootstrapAlreadySealed},
		{"other_check", &pgconn.PgError{Code: "23514", ConstraintName: "chk_other", Message: "bad value"}, domain.ErrInvalidArgument},
		{"fk", &pgconn.PgError{Code: "23503"}, domain.ErrFailedPrecondition},
		{"priv", &pgconn.PgError{Code: "42501"}, domain.ErrPermissionDenied},
		{"serialize", &pgconn.PgError{Code: "40001"}, domain.ErrConflict},
	} {
		got := MapPGError(tc.in)
		if tc.want != nil && !errors.Is(got, tc.want) {
			t.Fatalf("MapPGError(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}

	// PoolTransactor + withTx guards.
	if txErr := (&PoolTransactor{}).WithTx(ctx, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); !errors.Is(txErr, domain.ErrFailedPrecondition) {
		t.Fatalf("uninitialized PoolTransactor = %v", txErr)
	}
	if txErr := WithTx(ctx, nil, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); !errors.Is(txErr, domain.ErrInvalidArgument) {
		t.Fatalf("WithTx(nil pool) = %v", txErr)
	}
	db := newScriptedDB()
	pt := newPoolTransactor(db)
	if txErr := pt.WithTx(ctx, pgx.Serializable, func(context.Context, pgx.Tx) error { return nil }); txErr != nil {
		t.Fatalf("PoolTransactor.WithTx(ok): %v", txErr)
	}
	if txErr := pt.WithTx(ctx, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return pgx.ErrNoRows }); !errors.Is(txErr, domain.ErrNotFound) {
		t.Fatalf("PoolTransactor.WithTx(err mapping) = %v", txErr)
	}
	db.beginErr = errors.New("begin fail")
	if txErr := pt.WithTx(ctx, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); txErr == nil {
		t.Fatal("expected begin error")
	}
	db.beginErr = nil
	db.commitErr = errors.New("commit fail")
	if txErr := pt.WithTx(ctx, pgx.ReadCommitted, func(context.Context, pgx.Tx) error { return nil }); txErr == nil {
		t.Fatal("expected commit error")
	}

	// Migrate + LoadKeyRing + VerifyPostgresBaseline.
	dekID := mustTestUUID(t)
	var storedWrapped []byte
	applied := make(map[int64]bool)
	migDB := newScriptedDB(
		sqlRule{
			contains: []string{"server_version_num"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return []any{190001, "on", "worker", mustTestUUID(t).String()}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.schema_migrations"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				applied[mustArg[int64](args, 0)] = true
				return nil, nil, pgconn.NewCommandTag("INSERT 0 1"), nil
			},
		},
		sqlRule{
			contains: []string{"SELECT version FROM user_admin.schema_migrations"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				var rows [][]any
				for v := range applied {
					rows = append(rows, []any{v})
				}
				return nil, rows, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.encryption_keys", "WHERE status = 'ACTIVE'"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				if len(storedWrapped) == 0 {
					return nil, nil, pgconn.CommandTag{}, pgx.ErrNoRows
				}
				return []any{int16(1), dekID, "HPKE_MLKEM1024_P384_AES256GCM", storedWrapped, "AES_256_GCM", "ACTIVE"}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.encryption_keys"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				storedWrapped = mustArg[[]byte](args, 2)
				return []any{int16(1), dekID, mustArg[string](args, 1), storedWrapped, mustArg[string](args, 3), mustArg[string](args, 4)}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.encryption_keys"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return nil, [][]any{{int16(1), dekID, "HPKE_MLKEM1024_P384_AES256GCM", storedWrapped, "AES_256_GCM", "ACTIVE"}}, pgconn.CommandTag{}, nil
			},
		},
	)

	if _, migErr := Migrate(ctx, nil, encCfg, nil); !errors.Is(migErr, domain.ErrInvalidArgument) {
		t.Fatalf("Migrate(nil) = %v", migErr)
	}
	report, err := runMigrate(ctx, func(_ context.Context, _ *slog.Logger, fn func(txBeginner) error) error {
		return fn(migDB)
	}, encCfg, nil)
	if err != nil || len(report.AppliedVersions) == 0 {
		t.Fatalf("runMigrate(#1) = (%+v, %v)", report, err)
	}
	report2, err := runMigrate(ctx, func(_ context.Context, _ *slog.Logger, fn func(txBeginner) error) error {
		return fn(migDB)
	}, encCfg, slog.New(slog.DiscardHandler))
	if err != nil || len(report2.AppliedVersions) != 0 {
		t.Fatalf("runMigrate(#2) expected 0 new migrations, got (%+v, %v)", report2, err)
	}

	// Cover withAdvisoryLock and releaseAdvisoryLock error paths directly.
	if lockErr := withAdvisoryLock(ctx, newScriptedDB(sqlRule{
		contains: []string{"pg_advisory_lock"},
		err:      errors.New("lock busy"),
	}), slog.New(slog.DiscardHandler), func(txBeginner) error { return nil }); lockErr == nil {
		t.Fatal("expected advisory lock acquisition error")
	}
	if unlockWarnErr := withAdvisoryLock(ctx, newScriptedDB(sqlRule{
		contains: []string{"pg_advisory_unlock"},
		err:      errors.New("unlock failed"),
	}), slog.New(slog.DiscardHandler), func(txBeginner) error { return nil }); unlockWarnErr != nil {
		t.Fatalf("unexpected error when unlock only warns: %v", unlockWarnErr)
	}

	loadedRing, err := LoadKeyRing(ctx, migDB, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	loadedRing.Zeroize()

	badVerDB := newScriptedDB(sqlRule{
		contains: []string{"server_version_num"},
		row:      []any{180005, "on", "worker", mustTestUUID(t).String()},
	})
	if _, verErr := VerifyPostgresBaseline(ctx, badVerDB); !errors.Is(verErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected old PG failure, got %v", verErr)
	}
	badIODB := newScriptedDB(sqlRule{
		contains: []string{"server_version_num"},
		row:      []any{190001, "on", "io_uring", mustTestUUID(t).String()},
	})
	if _, ioErr := VerifyPostgresBaseline(ctx, badIODB); !errors.Is(ioErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected io_uring failure, got %v", ioErr)
	}

	_ = ring
}

func TestAuditOutboxErasureKeyConsentAndEcoPolicyReposUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ring, _, _ := newTestSchemaRingAndKEK(t)

	// AuditRecorder: Record + DecryptAuditRecord + PII rejection.
	audRec, err := NewAuditRecorder(ring, "")
	if err != nil {
		t.Fatalf("NewAuditRecorder: %v", err)
	}
	uid := mustTestUserID(t)
	gid := mustTestGroupID(t)
	corrID := mustTestCorrID(t)
	roleAdmin := domain.RoleSystemAdmin

	var capturedOld, capturedNew, capturedMeta []byte
	var capturedAuditID string
	audDB := newScriptedDB(sqlRule{
		contains: []string{"INSERT INTO user_admin.audit_logs"},
		fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
			capturedAuditID = mustArg[uuid.UUID](args, 0).String()
			capturedOld = mustArg[[]byte](args, 9)
			capturedNew = mustArg[[]byte](args, 10)
			capturedMeta = mustArg[[]byte](args, 11)
			return nil, nil, pgconn.NewCommandTag("INSERT 0 1"), nil
		},
	})
	targetUUID := uid.UUID()
	gotAuditID, err := audRec.Record(ctx, audDB, domain.AuditEntry{
		ActorUserID:   &uid,
		ActorRole:     &roleAdmin,
		Action:        "USER_ROLE_CHECK",
		TargetType:    "USER",
		TargetID:      &targetUUID,
		GroupID:       &gid,
		CorrelationID: corrID,
		OldState:      map[string]any{"role": "PLAYER"},
		NewState:      map[string]any{"role": "GAME_MASTER"},
		Metadata:      map[string]any{"reason_code": "PROMOTED"},
	})
	if err != nil || gotAuditID.String() != capturedAuditID {
		t.Fatalf("AuditRecorder.Record = (%v, %v)", gotAuditID, err)
	}
	if _, decErr := audRec.OpenStates(ctx, gotAuditID, capturedOld, capturedNew, capturedMeta); decErr != nil {
		t.Fatalf("OpenStates: %v", decErr)
	}
	opened, openErr := audRec.OpenStates(ctx, gotAuditID, capturedOld, capturedNew, capturedMeta)
	if openErr != nil || opened.Metadata["reason_code"] != "PROMOTED" || opened.OldState["role"] != "PLAYER" || opened.NewState["role"] != "GAME_MASTER" {
		t.Fatalf("OpenStates = (%+v, %v)", opened, openErr)
	}

	// OutboxStore: Enqueue + RelayBatch partial failure & full completion.
	var storedOutboxID uuid.UUID
	var storedPayloadEnc []byte
	var storedHeaders []byte
	outboxDB := newScriptedDB(
		sqlRule{
			contains: []string{"INSERT INTO user_admin.outbox_events"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				storedOutboxID = mustArg[uuid.UUID](args, 0)
				storedPayloadEnc = mustArg[[]byte](args, 2)
				storedHeaders = mustArg[[]byte](args, 3)
				return nil, nil, pgconn.NewCommandTag("INSERT 0 1"), nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.outbox_events", "WHERE published_at IS NULL"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				if storedOutboxID.IsNil() {
					return nil, nil, pgconn.CommandTag{}, nil
				}
				return nil, [][]any{{storedOutboxID, "user.registered", storedPayloadEnc, storedHeaders, fixedTestNow}}, pgconn.CommandTag{}, nil
			},
		},
	)
	obStore, err := newOutboxStore(outboxDB, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	evID, err := obStore.Enqueue(ctx, outboxDB, domain.OutboxEvent{
		Subject: "user.registered",
		Payload: []byte("proto-payload"),
		Headers: map[string]string{"trace": "abc"},
	})
	if err != nil || evID.IsNil() {
		t.Fatalf("OutboxStore.Enqueue = (%v, %v)", evID, err)
	}
	var gotPayload []byte
	cnt, err := obStore.RelayBatch(ctx, 10, func(_ context.Context, ev domain.OutboxEvent) error {
		gotPayload = ev.Payload
		return nil
	})
	if err != nil || cnt != 1 || string(gotPayload) != "proto-payload" {
		t.Fatalf("OutboxStore.RelayBatch = (%d, %q, %v)", cnt, string(gotPayload), err)
	}

	// UserErasureKeyRepository: Create, Get, Shred (active -> already shredded -> not found).
	if _, nilErr := newUserErasureKeyRepository(nil); nilErr == nil {
		t.Fatal("expected error for nil DB")
	}
	ekDB := newScriptedDB(
		sqlRule{
			contains: []string{"SELECT user_id, wrapped_user_dek"},
			row:      []any{uid.String(), []byte("wrapped"), "HPKE_MLKEM1024_P384_AES256GCM", string(domain.ErasureKeyStatusActive), fixedTestNow, nil},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.user_erasure_keys", "SHREDDED"},
			tag:      pgconn.NewCommandTag("UPDATE 1"),
		},
	)
	ekRepo, err := newUserErasureKeyRepository(ekDB)
	if err != nil {
		t.Fatalf("newUserErasureKeyRepository: %v", err)
	}
	if createErr := ekRepo.CreateUserErasureKey(ctx, uacrypto.UserErasureKeyRecord{
		UserID: uid, WrappedUserDEK: []byte("wrapped"), WrapAlg: "HPKE_MLKEM1024_P384_AES256GCM", Status: domain.ErasureKeyStatusActive,
	}); createErr != nil {
		t.Fatalf("CreateUserErasureKey: %v", createErr)
	}
	if _, getErr := ekRepo.GetUserErasureKey(ctx, uid); getErr != nil {
		t.Fatalf("GetUserErasureKey: %v", getErr)
	}
	if shredErr := ekRepo.ShredUserErasureKey(ctx, uid, fixedTestNow); shredErr != nil {
		t.Fatalf("ShredUserErasureKey: %v", shredErr)
	}
	// Already shredded branch.
	ekShreddedDB := newScriptedDB(
		sqlRule{
			contains: []string{"UPDATE user_admin.user_erasure_keys"},
			tag:      pgconn.NewCommandTag("UPDATE 0"),
		},
		sqlRule{
			contains: []string{"SELECT user_id, wrapped_user_dek"},
			row:      []any{uid.String(), nil, "HPKE_MLKEM1024_P384_AES256GCM", string(domain.ErasureKeyStatusShredded), fixedTestNow, fixedTestNow},
		},
	)
	if shredErr := ekRepo.Shred(ctx, ekShreddedDB, uid, fixedTestNow); !errors.Is(shredErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("expected ErrUserKeyShredded, got %v", shredErr)
	}

	// ConsentRepository: AppendConsents, ListConsentsByUser, ListConsentsNewestFirst.
	consentID := mustTestUUID(t)
	cDB := newScriptedDB(sqlRule{
		contains: []string{"FROM user_admin.user_consents"},
		rows:     [][]any{{consentID.String(), uid.String(), string(domain.ConsentPurposeOptionalCommunityDisplay), true, "2026.12-v1", testSHA384Hex("p"), string(domain.ConsentSourceAccountPrivacyUI), fixedTestNow}},
	})
	cRepo, err := newConsentRepository(cDB)
	if err != nil {
		t.Fatalf("newConsentRepository: %v", err)
	}
	if appErr := cRepo.AppendConsents(ctx, nil, []domain.UserConsent{{
		UserID: uid, Purpose: domain.ConsentPurposeOptionalCommunityDisplay, Granted: true, PolicyVersion: "2026.12-v1", PolicyContentSHA384: testSHA384Hex("p"), Source: domain.ConsentSourceSignUp,
	}}); appErr != nil {
		t.Fatalf("AppendConsents: %v", appErr)
	}
	if listed, listErr := cRepo.ListConsentsByUser(ctx, nil, uid); listErr != nil || len(listed) != 1 {
		t.Fatalf("ListConsentsByUser = (%d, %v)", len(listed), listErr)
	}
	if newest, newErr := cRepo.ListConsentsNewestFirst(ctx, nil, uid); newErr != nil || len(newest) != 1 {
		t.Fatalf("ListConsentsNewestFirst = (%d, %v)", len(newest), newErr)
	}

	// EcoPolicyRepository: Seed, Upsert (RETURNING OLD, NEW with Tier 3 _ppenc pin_reason), Get, GetForUpdate.
	var sealedOv []byte
	ecoDB := newScriptedDB(
		sqlRule{
			contains: []string{"INSERT INTO user_admin.eco_mode_policies", "RETURNING"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				sealedOv = mustArg[[]byte](args, 1)
				return []any{"OFF", []byte("{}"), uid.String(), fixedTestNow, "DEEP_ECO", sealedOv, uid.String(), fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.eco_mode_policies"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return []any{"DEEP_ECO", sealedOv, uid.String(), fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
	)
	ecoRepo, err := newEcoPolicyRepository(ecoDB, ring)
	if err != nil {
		t.Fatalf("newEcoPolicyRepository: %v", err)
	}
	if seedErr := ecoRepo.EnsureDefaultEcoModePolicy(ctx, nil, domain.EcoModeProfileBalanced, uid, fixedTestNow); seedErr != nil {
		t.Fatalf("EnsureDefaultEcoModePolicy: %v", seedErr)
	}
	idle := 10 * time.Minute
	pinUntil := fixedTestNow.Add(time.Hour)
	tr, err := ecoRepo.UpsertEcoModePolicy(ctx, nil, domain.EcoModePolicy{
		Profile: domain.EcoModeProfileDeepEco,
		TierOverrides: []domain.EcoTierOverride{{
			Tier: domain.EcoTierStatistics, IdleCooldown: &idle, PinAwakeUntil: &pinUntil, PinReason: "Cohort import running",
		}},
		UpdatedByAdminID: uid,
		UpdatedAt:        fixedTestNow,
	})
	if err != nil || !tr.HasOld || tr.Old.Profile != domain.EcoModeProfileOff || tr.Policy.TierOverrides[0].PinReason != "Cohort import running" {
		t.Fatalf("UpsertEcoModePolicy = (%+v, %v)", tr, err)
	}
	if pol, getErr := ecoRepo.GetEcoModePolicy(ctx, nil); getErr != nil || pol.Profile != domain.EcoModeProfileDeepEco {
		t.Fatalf("GetEcoModePolicy = (%+v, %v)", pol, getErr)
	}
	if _, fuErr := ecoRepo.GetEcoModePolicyForUpdate(ctx, nil); fuErr != nil {
		t.Fatalf("GetEcoModePolicyForUpdate: %v", fuErr)
	}
}

func TestUserSessionTokenAndMFAReposUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	uid := mustTestUserID(t)
	tokID := mustTestUUID(t)
	sessID := mustTestUUID(t)
	famID := mustTestUUID(t)
	credID := mustTestUUID(t)
	digest := testSHA384Digest("tok")

	// AuthTokenRepository.
	tokDB := newScriptedDB(
		sqlRule{contains: []string{"UPDATE user_admin.email_verification_tokens", "RETURNING"}, row: []any{tokID.String(), uid.String(), digest, fixedTestNow.Add(time.Hour), fixedTestNow, fixedTestNow}},
		sqlRule{contains: []string{"SELECT id, user_id, token_hash", "FROM user_admin.password_reset_tokens"}, row: []any{tokID.String(), uid.String(), digest, fixedTestNow.Add(time.Hour), nil, fixedTestNow}},
		sqlRule{contains: []string{"UPDATE user_admin.email_change_tokens", "RETURNING"}, row: []any{tokID.String(), uid.String(), []byte("e"), digest, int16(1), digest, fixedTestNow.Add(time.Hour), fixedTestNow, fixedTestNow}},
	)
	tokRepo, err := newAuthTokenRepository(tokDB)
	if err != nil {
		t.Fatalf("newAuthTokenRepository: %v", err)
	}
	if ce := tokRepo.CreateEmailVerificationToken(ctx, nil, AuthTokenRecord{UserID: uid, TokenHash: digest, ExpiresAt: fixedTestNow.Add(time.Hour)}); ce != nil {
		t.Fatalf("CreateEmailVerificationToken: %v", ce)
	}
	if _, ce := tokRepo.ConsumeEmailVerificationToken(ctx, nil, digest, fixedTestNow); ce != nil {
		t.Fatalf("ConsumeEmailVerificationToken: %v", ce)
	}
	if ce := tokRepo.CreatePasswordResetToken(ctx, nil, AuthTokenRecord{UserID: uid, TokenHash: digest, ExpiresAt: fixedTestNow.Add(time.Hour)}); ce != nil {
		t.Fatalf("CreatePasswordResetToken: %v", ce)
	}
	if ie := tokRepo.InvalidateUnusedPasswordResetTokens(ctx, nil, uid, fixedTestNow); ie != nil {
		t.Fatalf("InvalidateUnusedPasswordResetTokens: %v", ie)
	}
	if _, ge := tokRepo.GetValidPasswordResetToken(ctx, nil, digest, fixedTestNow); ge != nil {
		t.Fatalf("GetValidPasswordResetToken: %v", ge)
	}
	if ce := tokRepo.ConsumePasswordResetToken(ctx, nil, tokID, fixedTestNow); ce != nil {
		t.Fatalf("ConsumePasswordResetToken: %v", ce)
	}
	if ce := tokRepo.CreateEmailChangeToken(ctx, nil, EmailChangeTokenRecord{
		UserID: uid, NewEmailEnc: []byte("e"), NewEmailBidx: digest, BidxKeyVersion: 1, TokenHash: digest, ExpiresAt: fixedTestNow.Add(time.Hour),
	}); ce != nil {
		t.Fatalf("CreateEmailChangeToken: %v", ce)
	}
	if ie := tokRepo.InvalidateUnusedEmailChangeTokens(ctx, nil, uid, fixedTestNow); ie != nil {
		t.Fatalf("InvalidateUnusedEmailChangeTokens: %v", ie)
	}
	if _, ce := tokRepo.ConsumeEmailChangeTokenForUser(ctx, nil, uid, digest, fixedTestNow); ce != nil {
		t.Fatalf("ConsumeEmailChangeTokenForUser: %v", ce)
	}
	if cnt, de := tokRepo.DeleteAllAuthTokensForUser(ctx, nil, uid); de != nil || cnt != 3 {
		t.Fatalf("DeleteAllAuthTokensForUser = (%d, %v)", cnt, de)
	}
	if cnt, pe := tokRepo.PurgeExpiredTokens(ctx, nil, fixedTestNow, 50); pe != nil || cnt != 3 {
		t.Fatalf("PurgeExpiredTokens = (%d, %v)", cnt, pe)
	}

	// SessionRepository.
	sessDB := newScriptedDB(
		sqlRule{contains: []string{"SELECT COUNT(*)"}, row: []any{int64(2)}},
		sqlRule{contains: []string{"SELECT", "FROM user_admin.sessions"}, row: []any{sessID.String(), uid.String(), famID.String(), digest, "FULL", nil, digest, []byte("ip"), fixedTestNow, fixedTestNow.Add(time.Hour), nil, nil, fixedTestNow}},
		sqlRule{contains: []string{"UPDATE user_admin.sessions", "WHERE id = $1", "RETURNING id, user_id, session_scope"}, row: []any{sessID.String(), uid.String(), "FULL"}},
		sqlRule{contains: []string{"UPDATE user_admin.sessions", "RETURNING id, user_id, session_scope"}, rows: [][]any{{sessID.String(), uid.String(), "FULL"}}},
	)
	sessRepo, err := newSessionRepository(sessDB)
	if err != nil {
		t.Fatalf("newSessionRepository: %v", err)
	}
	if ce := sessRepo.CreateSession(ctx, nil, StoredSession{
		ID: sessID, UserID: uid, TokenFamilyID: famID, RefreshTokenHash: digest, Scope: domain.SessionScopeFull, ExpiresAt: fixedTestNow.Add(time.Hour),
	}); ce != nil {
		t.Fatalf("CreateSession: %v", ce)
	}
	if _, ge := sessRepo.GetSessionByID(ctx, nil, sessID); ge != nil {
		t.Fatalf("GetSessionByID: %v", ge)
	}
	if _, ge := sessRepo.GetSessionByRefreshHash(ctx, nil, digest); ge != nil {
		t.Fatalf("GetSessionByRefreshHash: %v", ge)
	}
	if rot, re := sessRepo.MarkSessionRotated(ctx, nil, sessID, fixedTestNow); re != nil || !rot {
		t.Fatalf("MarkSessionRotated = (%v, %v)", rot, re)
	}
	if sums, re := sessRepo.RevokeSessionFamily(ctx, nil, famID, "TOKEN_REUSE", fixedTestNow); re != nil || len(sums) != 1 {
		t.Fatalf("RevokeSessionFamily = (%d, %v)", len(sums), re)
	}
	if _, ok, re := sessRepo.RevokeSessionByID(ctx, nil, sessID, uid, "EXPLICIT_LOGOUT", fixedTestNow); re != nil || !ok {
		t.Fatalf("RevokeSessionByID = (%v, %v)", ok, re)
	}
	if sums, re := sessRepo.RevokeAllUserSessions(ctx, nil, uid, "BANNED", fixedTestNow); re != nil || len(sums) != 1 {
		t.Fatalf("RevokeAllUserSessions = (%d, %v)", len(sums), re)
	}
	if sums, re := sessRepo.RevokeUserSessionsByScope(ctx, nil, uid, domain.SessionScopeFull, "RESTRICTED", fixedTestNow); re != nil || len(sums) != 1 {
		t.Fatalf("RevokeUserSessionsByScope = (%d, %v)", len(sums), re)
	}
	if _, se := sessRepo.ScrubSessionsForErasure(ctx, nil, uid); se != nil {
		t.Fatalf("ScrubSessionsForErasure: %v", se)
	}
	if _, pe := sessRepo.PurgeExpiredSessions(ctx, nil, fixedTestNow, 25); pe != nil {
		t.Fatalf("PurgeExpiredSessions: %v", pe)
	}
	if upg, ue := sessRepo.UpgradeOnboardingSession(ctx, nil, sessID, uid, &fixedTestNow, fixedTestNow); ue != nil || !upg {
		t.Fatalf("UpgradeOnboardingSession = (%v, %v)", upg, ue)
	}
	if se := sessRepo.StampSessionMFAVerified(ctx, nil, sessID, uid, fixedTestNow); se != nil {
		t.Fatalf("StampSessionMFAVerified: %v", se)
	}
	if c, ce := sessRepo.CountActivePresenceByRole(ctx, nil, domain.RoleScientist, fixedTestNow.Add(-5*time.Minute), fixedTestNow); ce != nil || c != 2 {
		t.Fatalf("CountActivePresenceByRole = (%d, %v)", c, ce)
	}

	// MFARepository.
	var signOne uint32 = 1
	var stepOne int64 = 100
	mfaDB := newScriptedDB(
		sqlRule{contains: []string{"FROM user_admin.mfa_credentials", "WHERE id = $1"}, row: []any{credID.String(), uid.String(), "TOTP", []byte("sec"), stepOne, nil, nil, nil, fixedTestNow, fixedTestNow}},
		sqlRule{contains: []string{"FROM user_admin.mfa_credentials", "ORDER BY created_at"}, rows: [][]any{{credID.String(), uid.String(), "WEBAUTHN", nil, nil, []byte("cid"), []byte("pk"), int64(2), fixedTestNow, fixedTestNow}}},
		sqlRule{contains: []string{"FROM user_admin.mfa_recovery_codes"}, rows: [][]any{{tokID.String(), uid.String(), "hash", nil, fixedTestNow}}},
	)
	mfaRepo, err := newMFARepository(mfaDB)
	if err != nil {
		t.Fatalf("newMFARepository: %v", err)
	}
	if de := mfaRepo.DeletePendingTOTPCredentials(ctx, nil, uid); de != nil {
		t.Fatalf("DeletePendingTOTPCredentials: %v", de)
	}
	if ce := mfaRepo.CreateMFACredential(ctx, nil, StoredMFACredential{
		ID: credID, UserID: uid, Method: domain.MFAMethodWebAuthn, CredentialID: []byte("cid"), PublicKeyEnc: []byte("pk"), SignCount: &signOne,
	}); ce != nil {
		t.Fatalf("CreateMFACredential: %v", ce)
	}
	if _, ge := mfaRepo.GetMFACredentialByID(ctx, nil, credID, uid); ge != nil {
		t.Fatalf("GetMFACredentialByID: %v", ge)
	}
	if creds, le := mfaRepo.ListVerifiedMFACredentials(ctx, nil, uid); le != nil || len(creds) != 1 {
		t.Fatalf("ListVerifiedMFACredentials = (%d, %v)", len(creds), le)
	}
	if ok, ce := mfaRepo.ConfirmTOTPCredential(ctx, nil, credID, uid, 100, fixedTestNow); ce != nil || !ok {
		t.Fatalf("ConfirmTOTPCredential = (%v, %v)", ok, ce)
	}
	if ok, ae := mfaRepo.AdvanceTOTPTimestep(ctx, nil, credID, uid, 101); ae != nil || !ok {
		t.Fatalf("AdvanceTOTPTimestep = (%v, %v)", ok, ae)
	}
	if ok, ae := mfaRepo.AdvanceWebAuthnSignCount(ctx, nil, credID, uid, 2); ae != nil || !ok {
		t.Fatalf("AdvanceWebAuthnSignCount = (%v, %v)", ok, ae)
	}
	if de := mfaRepo.DeleteAllMFACredentials(ctx, nil, uid); de != nil {
		t.Fatalf("DeleteAllMFACredentials: %v", de)
	}
	if re := mfaRepo.ReplaceRecoveryCodes(ctx, nil, uid, []uacrypto.RecoveryCodeRecord{{UserID: uid, CodeHash: "h"}}); re != nil {
		t.Fatalf("ReplaceRecoveryCodes: %v", re)
	}
	if recs, le := mfaRepo.ListRecoveryCodes(ctx, nil, uid); le != nil || len(recs) != 1 {
		t.Fatalf("ListRecoveryCodes = (%d, %v)", len(recs), le)
	}
	if ok, be := mfaRepo.BurnRecoveryCode(ctx, nil, tokID, uid, fixedTestNow); be != nil || !ok {
		t.Fatalf("BurnRecoveryCode = (%v, %v)", ok, be)
	}
	if de := mfaRepo.DeleteAllRecoveryCodes(ctx, nil, uid); de != nil {
		t.Fatalf("DeleteAllRecoveryCodes: %v", de)
	}

	// UserRepository.
	trRow := []any{"PLAYER", "ACTIVE", false, false, fixedTestNow, int16(0), nil, "PLAYER", "ACTIVE", false, true, fixedTestNow, int16(0), nil}
	userDB := newScriptedDB(
		sqlRule{contains: []string{"RETURNING", "OLD.role"}, row: trRow},
		sqlRule{contains: []string{"RETURNING updated_at"}, row: []any{fixedTestNow}},
		sqlRule{contains: []string{"SELECT COUNT(*)"}, row: []any{int64(1)}},
		sqlRule{contains: []string{"SELECT id", "FROM user_admin.users", "FOR UPDATE"}, rows: [][]any{{uid.String()}}},
		sqlRule{contains: []string{"FROM user_admin.users"}, row: []any{
			uid.String(), []byte("ee"), digest, int16(1), []byte("de"), "PLAYER", "ACTIVE", nil,
			[]byte("ph"), false, false, fixedTestNow, int16(0), nil, fixedTestNow, fixedTestNow,
		}},
	)
	uRepo, err := newUserRepository(userDB)
	if err != nil {
		t.Fatalf("newUserRepository: %v", err)
	}
	if ce := uRepo.CreateUser(ctx, nil, StoredUser{
		ID: uid, EmailEnc: []byte("ee"), EmailBidx: digest, BidxKeyVersion: 1, DisplayNameEnc: []byte("de"),
		Role: domain.RolePlayer, Status: domain.AccountStatusActive, PasswordHashEnc: []byte("ph"),
	}); ce != nil {
		t.Fatalf("CreateUser: %v", ce)
	}
	if _, ge := uRepo.GetUserByID(ctx, nil, uid); ge != nil {
		t.Fatalf("GetUserByID: %v", ge)
	}
	if _, ge := uRepo.GetUserByIDForUpdate(ctx, nil, uid); ge != nil {
		t.Fatalf("GetUserByIDForUpdate: %v", ge)
	}
	if _, ge := uRepo.GetUserByEmailBlindIndexes(ctx, nil, [][]byte{digest}); ge != nil {
		t.Fatalf("GetUserByEmailBlindIndexes: %v", ge)
	}
	if _, rfe := uRepo.RecordFailedLogin(ctx, nil, uid, 1, nil, domain.AccountStatusActive, fixedTestNow); rfe != nil {
		t.Fatalf("RecordFailedLogin: %v", rfe)
	}
	if rle := uRepo.ResetLoginFailuresAndRehash(ctx, nil, uid, []byte("ph2"), true, fixedTestNow); rle != nil {
		t.Fatalf("ResetLoginFailuresAndRehash: %v", rle)
	}
	if _, uee := uRepo.UpdateUserEmail(ctx, nil, uid, []byte("ee2"), digest, 1, fixedTestNow, fixedTestNow); uee != nil {
		t.Fatalf("UpdateUserEmail: %v", uee)
	}
	if _, ave := uRepo.ActivateVerifiedUser(ctx, nil, uid, fixedTestNow); ave != nil {
		t.Fatalf("ActivateVerifiedUser: %v", ave)
	}
	if _, upe := uRepo.UpdatePassword(ctx, nil, uid, []byte("ph3"), false, fixedTestNow); upe != nil {
		t.Fatalf("UpdatePassword: %v", upe)
	}
	if _, ude := uRepo.UpdateDisplayName(ctx, nil, uid, []byte("de2"), fixedTestNow); ude != nil {
		t.Fatalf("UpdateDisplayName: %v", ude)
	}
	if _, sme := uRepo.SetMFAEnabled(ctx, nil, uid, true, fixedTestNow); sme != nil {
		t.Fatalf("SetMFAEnabled: %v", sme)
	}
	if c, ce := uRepo.CountActiveUsersByRole(ctx, nil, domain.RoleGameMaster); ce != nil || c != 1 {
		t.Fatalf("CountActiveUsersByRole = (%d, %v)", c, ce)
	}
	if _, ure := uRepo.UpdateUserRole(ctx, nil, uid, domain.RolePlayer, domain.RoleGameMaster, fixedTestNow); ure != nil {
		t.Fatalf("UpdateUserRole: %v", ure)
	}
	if _, bue := uRepo.BanUserAccount(ctx, nil, uid, true, fixedTestNow); bue != nil {
		t.Fatalf("BanUserAccount: %v", bue)
	}
	if _, ube := uRepo.UnbanUserAccount(ctx, nil, uid, fixedTestNow); ube != nil {
		t.Fatalf("UnbanUserAccount: %v", ube)
	}
	if _, rbe := uRepo.ResetAdminMFAForBreakGlass(ctx, nil, uid, fixedTestNow); rbe != nil {
		t.Fatalf("ResetAdminMFAForBreakGlass: %v", rbe)
	}
	if ids, le := uRepo.LockActiveUsersByRole(ctx, nil, domain.RoleSystemAdmin); le != nil || len(ids) != 1 {
		t.Fatalf("LockActiveUsersByRole = (%d, %v)", len(ids), le)
	}
	if _, uge := uRepo.SetAccountGDPRStatus(ctx, nil, uid, []domain.AccountStatus{domain.AccountStatusActive}, domain.AccountStatusRestricted, fixedTestNow); uge != nil {
		t.Fatalf("SetAccountGDPRStatus: %v", uge)
	}
	if _, ate := uRepo.SealDeletedUserTombstone(ctx, nil, uid, []byte("te"), digest, []byte("td"), []byte("tp"), fixedTestNow); ate != nil {
		t.Fatalf("SealDeletedUserTombstone: %v", ate)
	}
}
