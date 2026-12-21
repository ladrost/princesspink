// SPDX-License-Identifier: BSD-3-Clause

package refdata

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver (CGO_ENABLED=0, ADR-0023).

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
)

const (
	// ManifestFormatVersion identifies the supported manifest.json schema version.
	ManifestFormatVersion = "1"

	// DesireDatasetKey is the dataset_metadata key for ADR-0020 Desire Points curves.
	DesireDatasetKey = "desire_reference_curves"

	// MammaryDatasetKey is the dataset_metadata key for ADR-0021 mammary curves.
	MammaryDatasetKey = "mammary_reference_curves"

	canonicalDomainTag = "princesspink:sqlite-canonical-tables:v1"
)

// ErrVerificationFailed indicates a signed reference SQLite artifact,
// manifest, canonical digest, or schema invariant failed verification.
var ErrVerificationFailed = errors.New("reference SQLite dataset verification failed")

// SigningKeyEntry declares a trusted FIPS 204 ML-DSA-65 public SPKI key from
// manifest.json.
type SigningKeyEntry struct {
	SigningKeyID     string `json:"signing_key_id"`
	Algorithm        string `json:"algorithm"`
	PublicKeySPKIPEM string `json:"public_key_spki_pem"`
}

// Record holds signed metadata and SHA-384 / ML-DSA-65 digests for one
// read-only SQLite reference file.
type Record struct {
	FileName                      string `json:"file_name"`
	DatasetKey                    string `json:"dataset_key"`
	SemanticVersion               string `json:"semantic_version"`
	SchemaVersion                 string `json:"schema_version"`
	SigningKeyID                  string `json:"signing_key_id"`
	ScientificSources             string `json:"scientific_sources"`
	BuiltAt                       string `json:"built_at"`
	ContentSHA384                 string `json:"content_sha384"`
	ContentSignatureMLDSA65Base64 string `json:"content_signature_mldsa65_base64"`
	FileSHA384                    string `json:"file_sha384"`
	FileSignatureMLDSA65Base64    string `json:"file_signature_mldsa65_base64"`
}

// Manifest mirrors data/refdata/manifest.json.
type Manifest struct {
	SchemaVersion string            `json:"schema_version"`
	SigningKeys   []SigningKeyEntry `json:"signing_keys"`
	Datasets      []Record          `json:"datasets"`
}

func (r Record) contentManifest() ppcrypto.SQLiteDatasetManifest {
	return ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        r.DatasetKey,
		SemanticVersion:   r.SemanticVersion,
		SchemaVersion:     r.SchemaVersion,
		ContentSHA384:     r.ContentSHA384,
		SigningKeyID:      r.SigningKeyID,
		ScientificSources: r.ScientificSources,
		BuiltAt:           r.BuiltAt,
	}
}

func (r Record) fileManifest() ppcrypto.SQLiteDatasetManifest {
	return ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        r.DatasetKey,
		SemanticVersion:   r.SemanticVersion,
		SchemaVersion:     r.SchemaVersion,
		ContentSHA384:     r.FileSHA384,
		SigningKeyID:      r.SigningKeyID,
		ScientificSources: r.ScientificSources,
		BuiltAt:           r.BuiltAt,
	}
}

func (m Manifest) verifierForKey(signingKeyID string) (*ppcrypto.MLDSAVerifier, error) {
	if strings.TrimSpace(signingKeyID) == "" {
		return nil, fmt.Errorf("empty signing_key_id: %w", ErrVerificationFailed)
	}
	for _, entry := range m.SigningKeys {
		if entry.SigningKeyID != signingKeyID {
			continue
		}
		if entry.Algorithm != "" && entry.Algorithm != ppcrypto.SigAlgMLDSA65.String() {
			return nil, fmt.Errorf("unsupported algorithm %q for key %q: %w", entry.Algorithm, signingKeyID, ErrVerificationFailed)
		}
		verifier, err := ppcrypto.ParseMLDSAVerifierPEM([]byte(entry.PublicKeySPKIPEM), entry.SigningKeyID)
		if err != nil {
			return nil, fmt.Errorf("parse public verifying key %q: %w", signingKeyID, errors.Join(ErrVerificationFailed, err))
		}
		if verifier.Algorithm() != ppcrypto.SigAlgMLDSA65 {
			return nil, fmt.Errorf("key %q algorithm %s must be ML-DSA-65: %w", signingKeyID, verifier.Algorithm(), ErrVerificationFailed)
		}
		return verifier, nil
	}
	return nil, fmt.Errorf("signing_key_id %q not found in manifest: %w", signingKeyID, ErrVerificationFailed)
}

// DesireBounds holds the versioned adult Desire Points configuration bounds
// loaded from desire_reference_curves.sqlite (ADR-0020).
type DesireBounds struct {
	AdultAgeFloorYears         int
	MinAdultDP                 int32
	MaxAdultDPCap              int32
	MinMultiplier              float64
	MaxMultiplier              float64
	PeakDesirePctMin           float64
	HighDesirePctMin           float64
	ReceptivePctMin            float64
	LowDesirePctMin            float64
	ViagraRefractoryTailMin    float64
	ViagraRefractoryTailMax    float64
	StandalonePartnerBondBase  float64
	PartnerVisualMinMultiplier float64
	PartnerVisualMaxMultiplier float64
}

// MastalgiaComfortBand maps clinical breast-ache score ranges loaded from
// mammary_reference_curves.sqlite to severity and comfort multipliers (ADR-0021).
type MastalgiaComfortBand struct {
	AcheScoreMin      int32
	AcheScoreMax      int32
	SeverityCode      string
	ComfortFactorLow  float64
	ComfortFactorHigh float64
}

// LoadedDatasets caches verified semantic versions and curve bounds read from
// desire_reference_curves.sqlite and mammary_reference_curves.sqlite in memory.
type LoadedDatasets struct {
	DesireVersion          string
	MammaryVersion         string
	DesireBounds           DesireBounds
	BaseDPCurves           []BaseDPCurve
	BaseRecoveryCurves     []BaseRecoveryCurve
	BiologicalModifiers    map[modifierKey]BiologicalModifier
	DiurnalCircadianCurves []DiurnalCircadianBand
	EncounterDPCosts       map[costKey]EncounterDPCost
	MammaryBounds          MammaryBounds
	MastalgiaComfort       []MastalgiaComfortBand
	SizeBandIndices        map[string]int
	FirmnessVisualCurves   []FirmnessVisualCurve
	MaleAgeReactivity      []MaleAgeReactivityCurve
}

// ComfortFactorForAcheScore interpolates the monotone ADR-0020/ADR-0021 comfort
// factor in [0.35, 1.00] from the verified mastalgia_comfort_curve SQLite rows.
func (d *LoadedDatasets) ComfortFactorForAcheScore(score int32) float64 {
	if d == nil || len(d.MastalgiaComfort) == 0 {
		return 1.0
	}
	clamped := max(int32(0), min(int32(100), score))
	for _, band := range d.MastalgiaComfort {
		if clamped >= band.AcheScoreMin && clamped <= band.AcheScoreMax {
			span := float64(band.AcheScoreMax - band.AcheScoreMin)
			if span <= 0 {
				return band.ComfortFactorHigh
			}
			frac := float64(clamped-band.AcheScoreMin) / span
			// Higher ache score corresponds to lower comfort factor within the band.
			return band.ComfortFactorHigh - frac*(band.ComfortFactorHigh-band.ComfortFactorLow)
		}
	}
	return 1.0
}

// ReadOnlyImmutableDSN constructs a validated SQLite URI DSN opening path
// strictly in ?mode=ro&immutable=1 mode for horizontal read scaling (ADR-0024).
func ReadOnlyImmutableDSN(sqlitePath string) (string, error) {
	if strings.ContainsRune(sqlitePath, 0) {
		return "", fmt.Errorf("sqlite path contains NUL byte: %w", ErrVerificationFailed)
	}
	absPath, err := filepath.Abs(filepath.Clean(sqlitePath))
	if err != nil {
		return "", fmt.Errorf("resolve sqlite path %q: %w", sqlitePath, errors.Join(ErrVerificationFailed, err))
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: "mode=ro&immutable=1",
	}
	return u.String(), nil
}

// LoadAndVerify parses manifestPath, verifies both whole-file and embedded
// canonical-table SHA-384 + ML-DSA-65 signatures for desirePath and mammaryPath,
// opens both SQLite databases strictly with ?mode=ro&immutable=1 via pure-Go
// modernc.org/sqlite, and loads versioned curve bounds into memory.
func LoadAndVerify(ctx context.Context, manifestPath, desirePath, mammaryPath string) (datasets *LoadedDatasets, retErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawManifest, err := os.ReadFile(filepath.Clean(manifestPath))
	if err != nil {
		return nil, fmt.Errorf("read manifest %s: %w", manifestPath, errors.Join(ErrVerificationFailed, err))
	}

	var manifest Manifest
	if unmarshalErr := json.Unmarshal(rawManifest, &manifest); unmarshalErr != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", manifestPath, errors.Join(ErrVerificationFailed, unmarshalErr))
	}
	if manifest.SchemaVersion != ManifestFormatVersion {
		return nil, fmt.Errorf("unsupported manifest schema_version %q: %w", manifest.SchemaVersion, ErrVerificationFailed)
	}

	recordsByKey := make(map[string]Record, len(manifest.Datasets))
	for _, rec := range manifest.Datasets {
		recordsByKey[rec.DatasetKey] = rec
	}

	desireRec, ok := recordsByKey[DesireDatasetKey]
	if !ok {
		return nil, fmt.Errorf("manifest missing %q record: %w", DesireDatasetKey, ErrVerificationFailed)
	}
	mammaryRec, ok := recordsByKey[MammaryDatasetKey]
	if !ok {
		return nil, fmt.Errorf("manifest missing %q record: %w", MammaryDatasetKey, ErrVerificationFailed)
	}

	desireDB, err := verifyAndOpenSQLite(ctx, manifest, desireRec, desirePath)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := desireDB.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close desire sqlite: %w", closeErr))
		}
	}()

	mammaryDB, err := verifyAndOpenSQLite(ctx, manifest, mammaryRec, mammaryPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := mammaryDB.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close mammary sqlite: %w", closeErr))
		}
	}()

	bounds, err := loadDesireBounds(ctx, desireDB)
	if err != nil {
		return nil, err
	}
	comfortBands, err := loadMastalgiaComfortBands(ctx, mammaryDB)
	if err != nil {
		return nil, err
	}

	out := &LoadedDatasets{
		DesireVersion:    desireRec.SemanticVersion,
		MammaryVersion:   mammaryRec.SemanticVersion,
		DesireBounds:     bounds,
		MastalgiaComfort: comfortBands,
	}
	if err := loadExtendedDesireCurves(ctx, desireDB, out); err != nil {
		return nil, err
	}
	if err := loadExtendedMammaryCurves(ctx, mammaryDB, out); err != nil {
		return nil, err
	}
	return out, nil
}

func verifyAndOpenSQLite(ctx context.Context, manifest Manifest, rec Record, sqlitePath string) (*sql.DB, error) {
	if strings.TrimSpace(sqlitePath) == "" {
		return nil, fmt.Errorf("sqlite path for %q is empty: %w", rec.DatasetKey, ErrVerificationFailed)
	}

	verifier, err := manifest.verifierForKey(rec.SigningKeyID)
	if err != nil {
		return nil, err
	}
	fileSig, err := base64.StdEncoding.DecodeString(rec.FileSignatureMLDSA65Base64)
	if err != nil {
		return nil, fmt.Errorf("decode file_signature_mldsa65_base64 for %s: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature, err))
	}

	cleanPath := filepath.Clean(sqlitePath)
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", cleanPath, errors.Join(ErrVerificationFailed, err))
	}
	verifyFileErr := ppcrypto.VerifyManifestAndContent(verifier, rec.fileManifest(), fileSig, f)
	closeErr := f.Close()
	if verifyFileErr != nil {
		return nil, errors.Join(fmt.Errorf("whole-file signature verification failed for %s: %w", rec.DatasetKey, verifyFileErr), closeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close %s: %w", cleanPath, closeErr)
	}

	dsn, err := ReadOnlyImmutableDSN(cleanPath)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open read-only immutable sqlite %s: %w", cleanPath, errors.Join(ErrVerificationFailed, err))
	}

	if err := verifyEmbeddedMetadata(ctx, db, verifier, rec); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

func verifyEmbeddedMetadata(ctx context.Context, db *sql.DB, verifier *ppcrypto.MLDSAVerifier, rec Record) error {
	var (
		meta     ppcrypto.SQLiteDatasetManifest
		metaSig  []byte
		rowCount int
	)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dataset_metadata;`).Scan(&rowCount); err != nil {
		return fmt.Errorf("count dataset_metadata in %s: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, err))
	}
	if rowCount != 1 {
		return fmt.Errorf("dataset_metadata in %s has %d rows, want 1: %w", rec.DatasetKey, rowCount, ErrVerificationFailed)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT dataset_key, semantic_version, schema_version, content_sha384,
		       signature_mldsa65, signing_key_id, scientific_sources, built_at
		FROM dataset_metadata
		LIMIT 1;
	`).Scan(
		&meta.DatasetKey,
		&meta.SemanticVersion,
		&meta.SchemaVersion,
		&meta.ContentSHA384,
		&metaSig,
		&meta.SigningKeyID,
		&meta.ScientificSources,
		&meta.BuiltAt,
	); err != nil {
		return fmt.Errorf("read dataset_metadata from %s: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, err))
	}

	if meta != rec.contentManifest() {
		return fmt.Errorf("embedded dataset_metadata in %s diverges from manifest.json: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature))
	}
	manifestSig, err := base64.StdEncoding.DecodeString(rec.ContentSignatureMLDSA65Base64)
	if err != nil {
		return fmt.Errorf("decode content_signature_mldsa65_base64 for %s: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature, err))
	}
	if !bytes.Equal(metaSig, manifestSig) {
		return fmt.Errorf("embedded signature_mldsa65 in %s mismatches manifest.json: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, ppcrypto.ErrInvalidSignature))
	}

	canonicalPayload, err := canonicalContentBytes(ctx, db)
	if err != nil {
		return fmt.Errorf("canonical table digest for %s: %w", rec.DatasetKey, err)
	}
	if err := ppcrypto.VerifyManifestAndContent(verifier, meta, metaSig, bytes.NewReader(canonicalPayload)); err != nil {
		return fmt.Errorf("embedded canonical table signature failed for %s: %w", rec.DatasetKey, errors.Join(ErrVerificationFailed, err))
	}
	return nil
}

func loadDesireBounds(ctx context.Context, db *sql.DB) (_ DesireBounds, retErr error) {
	rows, err := db.QueryContext(ctx, `SELECT config_key, numeric_value FROM desire_bounds_config;`)
	if err != nil {
		return DesireBounds{}, fmt.Errorf("query desire_bounds_config: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()

	vals := make(map[string]float64)
	for rows.Next() {
		var k string
		var v float64
		if scanErr := rows.Scan(&k, &v); scanErr != nil {
			return DesireBounds{}, fmt.Errorf("scan desire_bounds_config: %w", scanErr)
		}
		vals[k] = v
	}
	if err := rows.Err(); err != nil {
		return DesireBounds{}, fmt.Errorf("iterate desire_bounds_config: %w", err)
	}

	required := []string{
		"adult_age_floor_years",
		"dp_min_adult",
		"dp_max_cap",
		"min_multiplier",
		"max_multiplier",
		"peak_desire_pct_min",
		"high_desire_pct_min",
		"receptive_pct_min",
		"low_desire_pct_min",
		"viagra_refractory_tail_min_mult",
		"viagra_refractory_tail_max_mult",
		"standalone_partner_bond_baseline",
		"partner_visual_min_mult",
		"partner_visual_max_mult",
	}
	for _, key := range required {
		if _, ok := vals[key]; !ok {
			return DesireBounds{}, fmt.Errorf("desire_bounds_config missing required key %q: %w", key, ErrVerificationFailed)
		}
	}

	return DesireBounds{
		AdultAgeFloorYears:         int(math.Round(vals["adult_age_floor_years"])),
		MinAdultDP:                 int32(math.Round(vals["dp_min_adult"])),
		MaxAdultDPCap:              int32(math.Round(vals["dp_max_cap"])),
		MinMultiplier:              vals["min_multiplier"],
		MaxMultiplier:              vals["max_multiplier"],
		PeakDesirePctMin:           vals["peak_desire_pct_min"],
		HighDesirePctMin:           vals["high_desire_pct_min"],
		ReceptivePctMin:            vals["receptive_pct_min"],
		LowDesirePctMin:            vals["low_desire_pct_min"],
		ViagraRefractoryTailMin:    vals["viagra_refractory_tail_min_mult"],
		ViagraRefractoryTailMax:    vals["viagra_refractory_tail_max_mult"],
		StandalonePartnerBondBase:  vals["standalone_partner_bond_baseline"],
		PartnerVisualMinMultiplier: vals["partner_visual_min_mult"],
		PartnerVisualMaxMultiplier: vals["partner_visual_max_mult"],
	}, nil
}

func loadMastalgiaComfortBands(ctx context.Context, db *sql.DB) (_ []MastalgiaComfortBand, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT ache_score_min, ache_score_max, severity_code, comfort_factor_low, comfort_factor_high
		FROM mastalgia_comfort_curve
		ORDER BY ache_score_min ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query mastalgia_comfort_curve: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()

	var out []MastalgiaComfortBand
	for rows.Next() {
		var b MastalgiaComfortBand
		if scanErr := rows.Scan(&b.AcheScoreMin, &b.AcheScoreMax, &b.SeverityCode, &b.ComfortFactorLow, &b.ComfortFactorHigh); scanErr != nil {
			return nil, fmt.Errorf("scan mastalgia_comfort_curve: %w", scanErr)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mastalgia_comfort_curve: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mastalgia_comfort_curve is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func canonicalContentBytes(ctx context.Context, db *sql.DB) ([]byte, error) {
	var buf bytes.Buffer
	appendLenPrefixedString(&buf, canonicalDomainTag)

	objects, err := readSQLiteMasterObjects(ctx, db)
	if err != nil {
		return nil, err
	}

	appendUint32(&buf, len(objects))
	var tableNames []string
	for _, obj := range objects {
		appendLenPrefixedString(&buf, obj.objType)
		appendLenPrefixedString(&buf, obj.name)
		appendLenPrefixedString(&buf, obj.ddl)
		if obj.objType == "table" {
			tableNames = append(tableNames, obj.name)
		}
	}

	for _, tableName := range tableNames {
		if err := serializeTableRows(ctx, db, &buf, tableName); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

type sqliteMasterObject struct {
	objType string
	name    string
	ddl     string
}

func readSQLiteMasterObjects(ctx context.Context, db *sql.DB) (_ []sqliteMasterObject, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT type, name, COALESCE(sql, '')
		FROM sqlite_master
		WHERE name NOT LIKE 'sqlite_%'
		  AND name <> 'dataset_metadata'
		  AND COALESCE(tbl_name, '') <> 'dataset_metadata'
		ORDER BY type ASC, name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query sqlite_master: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()

	var objects []sqliteMasterObject
	for rows.Next() {
		var obj sqliteMasterObject
		if scanErr := rows.Scan(&obj.objType, &obj.name, &obj.ddl); scanErr != nil {
			return nil, fmt.Errorf("scan sqlite_master: %w", scanErr)
		}
		if !isSafeSQLIdentifier(obj.name) {
			return nil, fmt.Errorf("unsafe sqlite object identifier %q: %w", obj.name, ErrVerificationFailed)
		}
		objects = append(objects, obj)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return objects, nil
}

func serializeTableRows(ctx context.Context, db *sql.DB, buf *bytes.Buffer, tableName string) (retErr error) {
	cols, pkCols, err := inspectTableColumns(ctx, db, tableName)
	if err != nil {
		return err
	}
	appendLenPrefixedString(buf, tableName)
	appendUint32(buf, len(cols))
	for _, c := range cols {
		appendLenPrefixedString(buf, c)
	}

	orderCols := pkCols
	if len(orderCols) == 0 {
		orderCols = cols
	}
	query := buildOrderedSelectSQL(tableName, cols, orderCols)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("query canonical rows from %q: %w", tableName, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()

	values := make([]any, len(cols))
	scanTargets := make([]any, len(cols))
	for i := range values {
		scanTargets[i] = &values[i]
	}

	var rowCount int
	for rows.Next() {
		if err := rows.Scan(scanTargets...); err != nil {
			return fmt.Errorf("scan row from %q: %w", tableName, err)
		}
		rowCount++
		for _, v := range values {
			if err := appendSQLiteValue(buf, v); err != nil {
				return fmt.Errorf("encode value in %q: %w", tableName, err)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate rows from %q: %w", tableName, err)
	}
	appendUint32(buf, rowCount)
	return nil
}

func inspectTableColumns(ctx context.Context, db *sql.DB, tableName string) (_ []string, _ []string, retErr error) {
	if !isSafeSQLIdentifier(tableName) {
		return nil, nil, fmt.Errorf("unsafe table identifier %q: %w", tableName, ErrVerificationFailed)
	}
	rows, err := db.QueryContext(ctx, `SELECT cid, name, pk FROM pragma_table_info(?) ORDER BY cid ASC;`, tableName)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect pragma_table_info(%q): %w", tableName, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()

	type pkCol struct {
		name string
		pk   int
	}
	var allCols []string
	var pks []pkCol
	for rows.Next() {
		var cid, pkOrder int
		var name string
		if scanErr := rows.Scan(&cid, &name, &pkOrder); scanErr != nil {
			return nil, nil, fmt.Errorf("scan table_info(%q): %w", tableName, scanErr)
		}
		if !isSafeSQLIdentifier(name) {
			return nil, nil, fmt.Errorf("unsafe column identifier %q.%q: %w", tableName, name, ErrVerificationFailed)
		}
		allCols = append(allCols, name)
		if pkOrder > 0 {
			pks = append(pks, pkCol{name: name, pk: pkOrder})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate table_info(%q): %w", tableName, err)
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].pk < pks[j].pk })
	pkCols := make([]string, len(pks))
	for i, pk := range pks {
		pkCols[i] = pk.name
	}
	return allCols, pkCols, nil
}

func buildOrderedSelectSQL(tableName string, cols, orderCols []string) string {
	var b strings.Builder
	b.WriteString("SELECT ")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('"')
		b.WriteString(c)
		b.WriteByte('"')
	}
	b.WriteString(` FROM "`)
	b.WriteString(tableName)
	b.WriteString(`" ORDER BY `)
	for i, c := range orderCols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('"')
		b.WriteString(c)
		b.WriteString(`" ASC`)
	}
	b.WriteByte(';')
	return b.String()
}

func isSafeSQLIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		ch := name[i]
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' {
			return false
		}
	}
	return true
}

func appendSQLiteValue(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteByte('N')
	case int64:
		buf.WriteByte('I')
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], uint64(val)) //nolint:gosec // Intentional bitwise serialization of signed 64-bit SQLite integer matching tools/refdata.
		buf.Write(raw[:])
	case float64:
		buf.WriteByte('F')
		if val == 0 {
			val = 0
		}
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], math.Float64bits(val))
		buf.Write(raw[:])
	case string:
		buf.WriteByte('T')
		appendLenPrefixedString(buf, val)
	case []byte:
		buf.WriteByte('B')
		appendLenPrefixedBytes(buf, val)
	default:
		return fmt.Errorf("unsupported sqlite storage class %T", v)
	}
	return nil
}

func appendUint32(buf *bytes.Buffer, n int) {
	var raw [4]byte
	u := uint32(max(n, 0)) //nolint:gosec // Bounded schema counts and field lengths fit well within uint32.
	binary.BigEndian.PutUint32(raw[:], u)
	buf.Write(raw[:])
}

func appendLenPrefixedString(buf *bytes.Buffer, s string) {
	appendUint32(buf, len(s))
	buf.WriteString(s)
}

func appendLenPrefixedBytes(buf *bytes.Buffer, b []byte) {
	appendUint32(buf, len(b))
	buf.Write(b)
}
