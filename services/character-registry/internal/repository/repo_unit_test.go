// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	testRegistryHexKEK = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	testGametesHexKEK = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210" +
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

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
	for idx, srcVal := range src {
		if err := assignSingleCell(idx, srcVal, dest[idx]); err != nil {
			return err
		}
	}
	return nil
}

func assignSingleCell(colIdx int, srcVal, destPtr any) error {
	ptrVal := reflect.ValueOf(destPtr)
	if ptrVal.Kind() != reflect.Pointer || ptrVal.IsNil() {
		return fmt.Errorf("dest[%d] is not a non-nil pointer (%T)", colIdx, destPtr)
	}
	slot := ptrVal.Elem()
	if srcVal == nil {
		slot.SetZero()
		return nil
	}
	assignScalarValue(slot, srcVal)
	return nil
}

func assignScalarValue(target reflect.Value, val any) {
	rv := reflect.ValueOf(val)
	if rv.Type().AssignableTo(target.Type()) {
		target.Set(rv)
		return
	}
	if target.Kind() == reflect.Pointer {
		if rv.Kind() == reflect.Pointer && rv.Type().Elem().AssignableTo(target.Type().Elem()) {
			target.Set(rv)
			return
		}
		elem := reflect.New(target.Type().Elem())
		if rv.Type().AssignableTo(target.Type().Elem()) {
			elem.Elem().Set(rv)
			target.Set(elem)
			return
		}
	}
	if rv.Type().ConvertibleTo(target.Type()) {
		target.Set(rv.Convert(target.Type()))
	}
}

type stubDB struct {
	execFn     func(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	queryFn    func(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	queryRowFn func(ctx context.Context, sql string, args ...any) pgx.Row
	commitErr  error
	committed  bool
	rolledBack bool
}

func (s *stubDB) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) { return s, nil }
func (s *stubDB) Begin(context.Context) (pgx.Tx, error)                  { return s, nil }
func (s *stubDB) Commit(context.Context) error {
	if s.commitErr != nil {
		return s.commitErr
	}
	s.committed = true
	return nil
}
func (s *stubDB) Rollback(context.Context) error { s.rolledBack = true; return nil }
func (s *stubDB) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (s *stubDB) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (s *stubDB) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (s *stubDB) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (s *stubDB) Conn() *pgx.Conn { return nil }
func (s *stubDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if s.execFn != nil {
		return s.execFn(ctx, sql, args...)
	}
	return pgconn.CommandTag{}, nil
}
func (s *stubDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if s.queryFn != nil {
		return s.queryFn(ctx, sql, args...)
	}
	return &stubRows{}, nil
}
func (s *stubDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if s.queryRowFn != nil {
		return s.queryRowFn(ctx, sql, args...)
	}
	return stubRow{err: pgx.ErrNoRows}
}

func mustUnitUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func testKeyRingAndKEKs(t *testing.T) (*crypto.KeyRing, *crypto.KEKPrivateKey) {
	t.Helper()
	regCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testRegistryHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	gamCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testGametesHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	regKEK, err := DeriveRegistryKEK(regCfg)
	if err != nil {
		t.Fatalf("DeriveRegistryKEK: %v", err)
	}
	gamKEK, err := DeriveGametesKEK(gamCfg)
	if err != nil {
		t.Fatalf("DeriveGametesKEK: %v", err)
	}
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(dek)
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
	_ = regKEK
	return ring, gamKEK
}

func TestValidateClusterBaselineProbe(t *testing.T) {
	t.Parallel()

	id := mustUnitUUID(t)

	if _, err := validateClusterBaselineProbe(clusterBaselineProbe{
		versionNum: 190001,
		checksums:  "on",
		ioMethod:   "worker",
		rawUUID:    id.String(),
	}); err != nil {
		t.Fatalf("valid PG 19 baseline rejected: %v", err)
	}

	for _, bad := range []clusterBaselineProbe{
		{versionNum: 180004, checksums: "on", ioMethod: "worker", rawUUID: id.String()},
		{versionNum: 190001, checksums: "off", ioMethod: "worker", rawUUID: id.String()},
		{versionNum: 190001, checksums: "on", ioMethod: "io_uring", rawUUID: id.String()},
		{versionNum: 190001, checksums: "on", ioMethod: "worker", rawUUID: "invalid"},
	} {
		if _, err := validateClusterBaselineProbe(bad); !errors.Is(err, domain.ErrFailedPrecondition) {
			t.Fatalf("expected ErrFailedPrecondition for %+v, got %v", bad, err)
		}
	}
}

func TestDeriveDualKEKsAndGameteArtifactDEKRoundTrip(t *testing.T) {
	t.Parallel()

	regCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testRegistryHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	}
	gamCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testGametesHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	}

	regKEK, err := DeriveRegistryKEK(regCfg)
	if err != nil {
		t.Fatalf("DeriveRegistryKEK: %v", err)
	}
	gamKEK, err := DeriveGametesKEK(gamCfg)
	if err != nil {
		t.Fatalf("DeriveGametesKEK: %v", err)
	}

	charID := mustUnitUUID(t)
	rawDEK, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(rawDEK)

	wrapped, err := WrapGameteArtifactDEK(gamKEK, "egg_reserve", charID, rawDEK)
	if err != nil {
		t.Fatalf("WrapGameteArtifactDEK: %v", err)
	}
	unwrapped, err := UnwrapGameteArtifactDEK(gamKEK, "egg_reserve", charID, wrapped)
	if err != nil {
		t.Fatalf("UnwrapGameteArtifactDEK: %v", err)
	}
	defer crypto.ZeroBytes(unwrapped)

	if string(unwrapped) != string(rawDEK) {
		t.Fatal("unwrapped DEK mismatch")
	}
	if _, wrongKEKErr := UnwrapGameteArtifactDEK(regKEK, "egg_reserve", charID, wrapped); wrongKEKErr == nil {
		t.Fatal("expected failure unwrapping gamete DEK with registry schema KEK")
	}
	if _, wrongKindErr := UnwrapGameteArtifactDEK(gamKEK, "ejaculation", charID, wrapped); wrongKindErr == nil {
		t.Fatal("expected failure unwrapping gamete DEK with mismatched artifact kind")
	}
}

func TestRunMigrateAndLoadKeyRingWithStubDB(t *testing.T) {
	t.Parallel()

	regCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testRegistryHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	}
	gamCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(testGametesHexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	}
	regKEK, err := DeriveRegistryKEK(regCfg)
	if err != nil {
		t.Fatalf("DeriveRegistryKEK: %v", err)
	}

	probeUUID := mustUnitUUID(t)
	dek1, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(dek1)
	wrapped1, err := crypto.WrapDEK(regKEK.PublicKey(), dek1, schemaDEKWrapContext(1))
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	dekID1 := mustUnitUUID(t)
	dekID2 := mustUnitUUID(t)

	db := &stubDB{
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "server_version_num"):
				return stubRow{vals: []any{190001, "on", "worker", probeUUID.String()}}
			case strings.Contains(sql, "WHERE status = 'ACTIVE'"):
				return stubRow{err: pgx.ErrNoRows}
			case strings.Contains(sql, "INSERT INTO character_registry.encryption_keys"):
				return stubRow{vals: []any{int16(1), dekID1, crypto.WrapAlgHPKEMLKEM1024P384AES256GCM, wrapped1, crypto.AlgAES256GCM.String(), string(crypto.KeyStatusActive)}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			if strings.Contains(sql, "FROM character_registry.encryption_keys") {
				return &stubRows{
					data: [][]any{
						{int16(1), dekID1, crypto.WrapAlgHPKEMLKEM1024P384AES256GCM, wrapped1, crypto.AlgAES256GCM.String(), string(crypto.KeyStatusActive)},
						{int16(2), dekID2, crypto.WrapAlgHPKEMLKEM1024P384AES256GCM, []byte{}, crypto.AlgAES256GCM.String(), string(crypto.KeyStatusRetired)},
					},
				}, nil
			}
			return &stubRows{}, nil
		},
	}

	rep, err := runMigrate(
		context.Background(),
		func(_ context.Context, _ *slog.Logger, fn func(conn txBeginner) error) error {
			return fn(db)
		},
		regCfg,
		gamCfg,
		nil,
	)
	if err != nil {
		t.Fatalf("runMigrate: %v", err)
	}
	if len(rep.AppliedVersions) != 1 || rep.ActiveSchemaKey.KeyVersion != 1 {
		t.Fatalf("unexpected MigrationReport: %+v", rep)
	}

	ring, err := LoadKeyRing(context.Background(), db, regKEK)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	defer ring.Zeroize()
	if ver, ok := ring.ActiveVersion(); !ok || ver != 1 {
		t.Fatalf("expected active version 1, got %d (ok=%v)", ver, ok)
	}
}

func TestOutboxStoreEnqueueAndRelayBatchWithStubDB(t *testing.T) {
	t.Parallel()

	ring, _ := testKeyRingAndKEKs(t)
	evtID := mustUnitUUID(t)
	var storedCiphertext []byte
	var markedIDs []uuid.UUID

	db := &stubDB{
		execFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
			switch {
			case strings.Contains(sql, "INSERT INTO character_registry.outbox_events"):
				if b, ok := args[2].([]byte); ok {
					storedCiphertext = b
				}
			case strings.Contains(sql, "UPDATE character_registry.outbox_events"):
				if ids, ok := args[0].([]uuid.UUID); ok {
					markedIDs = ids
				}
			}
			return pgconn.CommandTag{}, nil
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			if strings.Contains(sql, "FROM character_registry.outbox_events") {
				return &stubRows{
					data: [][]any{
						{evtID, "character.history.appended", storedCiphertext, []byte(`{"X-Correlation-Id":"test"}`), time.Now().UTC()},
					},
				}, nil
			}
			return &stubRows{}, nil
		},
	}

	store, err := newOutboxStore(db, ring)
	if err != nil {
		t.Fatalf("newOutboxStore: %v", err)
	}
	gotID, err := store.enqueue(context.Background(), db, domain.OutboxEvent{
		ID:      evtID,
		Subject: "character.history.appended",
		Payload: []byte("protobuf-envelope-bytes"),
		Headers: map[string]string{"X-Correlation-Id": "test"},
	})
	if err != nil || gotID != evtID {
		t.Fatalf("enqueue: id=%s err=%v", gotID, err)
	}

	var decrypted domain.OutboxEvent
	count, err := store.RelayBatch(context.Background(), 10, func(_ context.Context, evt domain.OutboxEvent) error {
		decrypted = evt
		return nil
	})
	if err != nil || count != 1 || len(markedIDs) != 1 || string(decrypted.Payload) != "protobuf-envelope-bytes" {
		t.Fatalf("RelayBatch mismatch: count=%d marked=%v payload=%q err=%v", count, markedIDs, decrypted.Payload, err)
	}
}

func TestRegistryRepoAppendLoadAndCreateCharacterWithStubDB(t *testing.T) {
	t.Parallel()

	ring, gamKEK := testKeyRingAndKEKs(t)
	charID := mustUnitUUID(t)
	histID := mustUnitUUID(t)
	groupID := mustUnitUUID(t)
	pregID := mustUnitUUID(t)
	simRunID := mustUnitUUID(t)
	childID := mustUnitUUID(t)
	motherID := mustUnitUUID(t)
	fatherID := mustUnitUUID(t)
	eggDEK, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer crypto.ZeroBytes(eggDEK)

	nameEnc, err := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "characters", "name_enc", charID.String()), []byte("Elena"))
	if err != nil {
		t.Fatalf("seal name: %v", err)
	}
	effAt := time.Date(1945, 8, 1, 0, 0, 0, 0, time.UTC)
	histEnc, err := ring.Seal(context.Background(), historyValueAAD("new_value_enc", histID, charID, "weight_kg", effAt), []byte("68.5"))
	if err != nil {
		t.Fatalf("seal history: %v", err)
	}
	riskEnc, err := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "character_breast_profiles", "breast_cancer_genetic_risk_enc", charID.String()), []byte("2.15"))
	if err != nil {
		t.Fatalf("seal breast risk: %v", err)
	}
	gmEnc, err := json.Marshal(map[string]any{"pigmentation_trait_digest": "dark", "height_polygenic_score": 0.4, "has_breast_cancer_risk_marker": true})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	genomeRiskEnc, err := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "character_genomes", "genetic_risk_markers_enc", charID.String()), gmEnc)
	if err != nil {
		t.Fatalf("seal genome risk: %v", err)
	}

	dob := time.Date(1920, 10, 1, 0, 0, 0, 0, time.UTC)
	sealedSim := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	pregStart := time.Date(1945, 2, 1, 0, 0, 0, 0, time.UTC)
	pregResolved := time.Date(1945, 11, 8, 0, 0, 0, 0, time.UTC)
	pregRecov := time.Date(1945, 12, 20, 0, 0, 0, 0, time.UTC)
	hVal := float32(165)
	wVal := float32(58)

	db := &stubDB{
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "FROM character_registry.characters"):
				return stubRow{vals: []any{
					charID, nil, &groupID, "CONCEPTION", nameEnc,
					"FEMALE", "O-", "ALIVE", "COMPLETED",
					&sealedSim, &pregStart, &dob, nil,
					nil, &hVal, &wVal,
				}}
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return stubRow{vals: []any{groupID}}
			case strings.Contains(sql, "FROM character_registry.character_female_reproductive_profiles") && strings.Contains(sql, "date_of_first_menstruation"):
				return stubRow{vals: []any{
					false, &dob, &dob, "REPRODUCTIVE", nil, false, float32(82), effAt,
				}}
			case strings.Contains(sql, "SELECT rh_sensitized"):
				return stubRow{vals: []any{false}}
			case strings.Contains(sql, "FROM character_registry.pregnancies") && strings.Contains(sql, "FOR SHARE"):
				return stubRow{vals: []any{
					pregID, childID, charID, &groupID, simRunID,
					nil, "LIVE_BIRTH", nil, int32(280),
					true, "LOW", nil,
					pregStart, &pregResolved, pregRecov,
					true, "0.1.0",
				}}
			case strings.Contains(sql, "INSERT INTO character_registry.character_attribute_history"):
				return stubRow{vals: []any{time.Now().UTC()}}
			case strings.Contains(sql, "FROM character_registry.character_health_profiles"):
				return stubRow{vals: []any{
					"HEALTHY_NORMAL", float32(62), "NORMAL", int32(115), int32(74),
					"NORMAL", float32(41), "NORMAL", "NORMAL", "GOOD", "LOW", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.character_intercourse_profiles"):
				return stubRow{vals: []any{
					float32(80), float32(72), float32(75), int32(30), int32(20),
					float32(1.0), effAt, "1.0.0", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.character_breast_profiles"):
				return stubRow{vals: []any{
					float32(0.5), float32(1.0), float32(0.6), riskEnc,
					float32(450), "MEDIUM", "YOUTHFUL_FIRM", int32(75),
					float32(120), "MODERATE", int32(42), "1.0.0", effAt,
				}}
			case strings.Contains(sql, "FROM character_registry.group_desire_checkpoints"):
				return stubRow{vals: []any{groupID, charID, int32(18), nil, effAt, int32(1)}}
			case strings.Contains(sql, "FROM character_registry.character_genomes"):
				return stubRow{vals: []any{"1.0", "OO", "dd", genomeRiskEnc}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case strings.Contains(sql, "FROM character_registry.character_parents"):
				return &stubRows{data: [][]any{{"MOTHER", motherID}, {"FATHER", fatherID}}}, nil
			case strings.Contains(sql, "FROM character_registry.character_attribute_history"):
				return &stubRows{data: [][]any{{
					histID, charID, &groupID, &pregID, effAt,
					"ANTHROPOMETRIC", "weight_kg", nil, histEnc,
					"REAPPEARANCE_GESTATION", true, "0.1.0", effAt,
				}}}, nil
			case strings.Contains(sql, "FROM character_registry.pregnancies"):
				return &stubRows{data: [][]any{{
					pregID, childID, charID, fatherID, &groupID,
					simRunID, nil, "LIVE_BIRTH", nil,
					int32(280), true, "LOW", nil,
					pregStart, &pregResolved, pregRecov, true, "0.1.0",
				}}}, nil
			case strings.Contains(sql, "FROM character_registry.menstruation_cycles"):
				return &stubRows{data: [][]any{{mustUnitUUID(t), charID, dob, dob, &dob, nil, "NATURAL"}}}, nil
			case strings.Contains(sql, "FROM character_registry.character_medical_drugs"):
				return &stubRows{data: [][]any{{"CONTRACEPTION_PILL", true, dob, nil}}}, nil
			case strings.Contains(sql, "FROM character_registry.partner_bonds"):
				return &stubRows{data: [][]any{{mustUnitUUID(t), groupID, charID, fatherID, "PARTNER", float32(85), dob, effAt}}}, nil
			default:
				return &stubRows{}, nil
			}
		},
	}

	repo, err := newRegistryRepo(db, ring, gamKEK)
	if err != nil {
		t.Fatalf("newRegistryRepo: %v", err)
	}

	appEntry, err := repo.AppendAttributeHistory(context.Background(), AppendHistoryParams{
		CharacterID:                  charID,
		SourceGroupID:                &groupID,
		PregnancyID:                  &pregID,
		EffectiveAtSim:               effAt,
		AttributeDomain:              domain.AttributeDomainAnthropometric,
		AttributeKey:                 "weight_kg",
		PreviousValueJSON:            []byte("58.0"),
		NewValueJSON:                 []byte("68.5"),
		ChangeSource:                 domain.HistorySourceReappearanceGestation,
		IsReappearancePregnancyWrite: true,
		ServiceVersion:               "0.1.0",
		OutboxBuilder: func(e domain.AttributeHistoryEntry) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.history.appended", Payload: []byte(e.ID.String())}, nil
		},
	})
	if err != nil || appEntry.AttributeKey != "weight_kg" {
		t.Fatalf("AppendAttributeHistory: entry=%+v err=%v", appEntry, err)
	}

	loaded, err := repo.LoadCharacterStateInput(context.Background(), LoadStateParams{
		CharacterID:         charID,
		AtSim:               effAt,
		GroupID:             &groupID,
		DiscoveryMode:       domain.DiscoveryModeClinicalTransparent,
		IncludeGenomeDigest: true,
	})
	if err != nil {
		t.Fatalf("LoadCharacterStateInput: %v", err)
	}
	if loaded.Identity.Name != "Elena" || len(loaded.History) != 1 || loaded.BaselineBreast.BreastCancerGeneticRisk < 2.0 {
		t.Fatalf("unexpected loaded state input: %+v", loaded)
	}

	// Verify CreateCharacter executes cleanly across female + male profile branches.
	if err := repo.CreateCharacter(context.Background(), CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID:                   charID,
			CreationSource:       domain.CreationSourceConception,
			Name:                 "Elena",
			Gender:               domain.GenderFemale,
			BloodType:            domain.BloodTypeONeg,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &domain.SimDate{Year: 1920, Month: 10, Day: 1},
			MotherID:             &motherID,
			FatherID:             &fatherID,
		},
		Genome:           &domain.GenomeSummary{GenomeSchemaVersion: "1.0", ABOAlleles: "OO", RhDAlleles: "dd"},
		HealthProfile:    loaded.BaselineHealth,
		Intercourse:      loaded.BaselineIntercourse,
		FemaleProfile:    loaded.BaselineFemaleRepro,
		BreastProfile:    loaded.BaselineBreast,
		EggReserveURI:    "egg.sqlite.enc",
		EggReserveRawDEK: eggDEK,
	}); err != nil {
		t.Fatalf("CreateCharacter(female): %v", err)
	}

	if err := repo.CreateCharacter(context.Background(), CreateCharacterParams{
		Identity: domain.CharacterIdentity{
			ID:                   fatherID,
			CreationSource:       domain.CreationSourceSystemSeed,
			Gender:               domain.GenderMale,
			BloodType:            domain.BloodTypeAPos,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
		},
		MaleProfile: &domain.MaleReproductiveProfile{
			DateOfFirstFertility:    &domain.SimDate{Year: 1933, Month: 1, Day: 1},
			PreferredBreastSizeBand: domain.BreastSizeMedium,
			UpdatedAtSim:            effAt,
		},
	}); err != nil {
		t.Fatalf("CreateCharacter(male): %v", err)
	}
}

func TestLoadEmbeddedMigrationsPoolConfigAndPGErrorMapping(t *testing.T) {
	t.Parallel()

	migs, err := loadEmbeddedMigrations()
	if err != nil {
		t.Fatalf("loadEmbeddedMigrations: %v", err)
	}
	if len(migs) != 1 || migs[0].version != 1 {
		t.Fatalf("unexpected embedded migrations: %+v", migs)
	}

	if !errors.Is(mapPGError(&pgconn.PgError{Code: "23P01", Message: "overlap"}), domain.ErrConflict) {
		t.Fatal("expected exclusion violation mapped to ErrConflict")
	}
	if !errors.Is(mapPGError(&pgconn.PgError{Code: "23503", Message: "fk"}), domain.ErrInvalidArgument) {
		t.Fatal("expected fk violation mapped to ErrInvalidArgument")
	}
	if !errors.Is(mapPGError(&pgconn.PgError{Code: "23514", Message: "check"}), domain.ErrFailedPrecondition) {
		t.Fatal("expected check violation mapped to ErrFailedPrecondition")
	}
	if !errors.Is(mapPGError(&pgconn.PgError{Code: "42501", Message: "denied"}), domain.ErrPermissionDenied) {
		t.Fatal("expected insufficient_privilege mapped to ErrPermissionDenied")
	}
	if _, repoErr := NewRegistryRepo(nil, nil, nil); !errors.Is(repoErr, domain.ErrInvalidArgument) {
		t.Fatal("expected ErrInvalidArgument for nil pool")
	}
	if _, poolErr := NewPool(context.Background(), sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}); poolErr == nil {
		t.Fatal("expected NewPool validation error on empty PostgresConfig")
	}

	// Verify pool config tuning and cloud TLS enforcement.
	poolCfg, err := createPoolConfig(sharedcfg.PostgresConfig{
		Host:            "127.0.0.1",
		Port:            5432,
		Database:        "princesspink",
		User:            "character_registry_app",
		Password:        sharedcfg.NewSecret("dev-only"),
		SSLMode:         "disable",
		MinConns:        0,
		MaxConns:        4,
		ConnectTimeout:  5 * time.Second,
		ApplicationName: "character-registry",
	}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{})
	if err != nil || poolCfg.ConnConfig.RuntimeParams["search_path"] != schemaName {
		t.Fatalf("unexpected createPoolConfig result: cfg=%+v err=%v", poolCfg, err)
	}
	if _, tlsErr := resolvePostgresTLSConfig(sharedcfg.PostgresConfig{
		SSLMode:       "verify-full",
		TLSMinVersion: "1.2",
	}, sharedcfg.EnvironmentProd, sharedcfg.EncryptionConfig{TLSRequirePQ: true}, "pg.internal"); tlsErr == nil {
		t.Fatal("expected cloud TLS 1.3 rejection in prod")
	}

	// Verify male profile & ejaculation loading branch.
	ring, gamKEK := testKeyRingAndKEKs(t)
	fatherID := mustUnitUUID(t)
	malePrefsEnc, sealErr := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "character_male_reproductive_profiles", "visual_preferences_enc", fatherID.String()), []byte(`{"preferred_breast_size_band":"MEDIUM","breast_preference_tolerance":1.2,"breast_visual_salience":0.8}`))
	if sealErr != nil {
		t.Fatalf("seal male prefs: %v", sealErr)
	}
	maleNameEnc, sealErr := ring.Seal(context.Background(), crypto.ColumnAAD(schemaName, "characters", "name_enc", fatherID.String()), []byte("Arthur"))
	if sealErr != nil {
		t.Fatalf("seal male name: %v", sealErr)
	}
	effSim := time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)
	maleDB := &stubDB{
		queryRowFn: func(_ context.Context, sql string, _ ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "FROM character_registry.characters"):
				return stubRow{vals: []any{fatherID, nil, nil, "SYSTEM_SEED", maleNameEnc, "MALE", "A+", "ALIVE", "LIVE_SIMULATING", nil, nil, &effSim, nil, nil, nil, nil}}
			case strings.Contains(sql, "FROM character_registry.character_male_reproductive_profiles"):
				return stubRow{vals: []any{&effSim, float32(85), float32(90), int32(30), nil, malePrefsEnc, effSim}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			if strings.Contains(sql, "FROM character_registry.ejaculation_records") {
				return &stubRows{data: [][]any{{effSim.Add(-time.Hour)}}}, nil
			}
			return &stubRows{}, nil
		},
	}
	maleRepo, mErr := newRegistryRepo(maleDB, ring, gamKEK)
	if mErr != nil {
		t.Fatalf("newRegistryRepo(male): %v", mErr)
	}
	maleIn, lErr := maleRepo.LoadCharacterStateInput(context.Background(), LoadStateParams{CharacterID: fatherID, AtSim: effSim})
	if lErr != nil || maleIn.BaselineMaleRepro.PreferredBreastSizeBand != domain.BreastSizeMedium || len(maleIn.EjaculationTimestamps) != 1 {
		t.Fatalf("unexpected male LoadCharacterStateInput: %+v err=%v", maleIn, lErr)
	}

	// Cover initBasePoolConfig with DSN and syncFrontierAfterAppend baseline weight/rh branches.
	dsnCfg, dsnErr := initBasePoolConfig(sharedcfg.PostgresConfig{
		DSN: sharedcfg.NewSecret("postgres://character_registry_app:pass@127.0.0.1:5432/princesspink?sslmode=disable"),
	})
	if dsnErr != nil || dsnCfg.ConnConfig.Database != "princesspink" {
		t.Fatalf("initBasePoolConfig(DSN): cfg=%+v err=%v", dsnCfg, dsnErr)
	}
	if syncErr := syncFrontierAfterAppend(
		context.Background(),
		maleDB,
		domain.CharacterIdentity{ID: fatherID},
		AppendHistoryParams{CharacterID: fatherID, AttributeKey: "weight_kg", NewValueJSON: []byte("77.5")},
		effSim,
	); syncErr != nil {
		t.Fatalf("syncFrontierAfterAppend(weight_kg): %v", syncErr)
	}
	if syncErr := syncFrontierAfterAppend(
		context.Background(),
		maleDB,
		domain.CharacterIdentity{ID: fatherID},
		AppendHistoryParams{CharacterID: fatherID, AttributeKey: "rh_sensitized", NewValueJSON: []byte("true"), IsReappearancePregnancyWrite: true},
		effSim,
	); syncErr != nil {
		t.Fatalf("syncFrontierAfterAppend(rh_sensitized): %v", syncErr)
	}
}
