// SPDX-License-Identifier: BSD-3-Clause

package dataset_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/tools/refdata/internal/dataset"
)

func TestBuildVerifyReproducibilityAndTamperDetection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	signer, err := ppcrypto.GenerateMLDSASigner(ppcrypto.SigAlgMLDSA65, dataset.DefaultSigningKeyID)
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	const fixedBuiltAt = "2026-12-17T00:00:00Z"

	manA, err := dataset.BuildAll(ctx, dataset.BuildOptions{
		OutputDir: dirA,
		Signer:    signer,
		BuiltAt:   fixedBuiltAt,
	})
	if err != nil {
		t.Fatalf("BuildAll(dirA): %v", err)
	}
	manB, err := dataset.BuildAll(ctx, dataset.BuildOptions{
		OutputDir: dirB,
		Signer:    signer,
		BuiltAt:   fixedBuiltAt,
	})
	if err != nil {
		t.Fatalf("BuildAll(dirB): %v", err)
	}

	if len(manA.Datasets) != 2 || len(manB.Datasets) != 2 {
		t.Fatalf("expected 2 Phase 2 datasets, got %d and %d", len(manA.Datasets), len(manB.Datasets))
	}
	for i := range manA.Datasets {
		if manA.Datasets[i].ContentSHA384 != manB.Datasets[i].ContentSHA384 {
			t.Fatalf("dataset %s ContentSHA384 not deterministic across builds: %s vs %s",
				manA.Datasets[i].DatasetKey, manA.Datasets[i].ContentSHA384, manB.Datasets[i].ContentSHA384)
		}
	}

	report, err := dataset.VerifyDirWithTamperTest(ctx, dirA)
	if err != nil {
		t.Fatalf("VerifyDirWithTamperTest: %v", err)
	}
	if report.TamperChecksPassed != 6 {
		t.Fatalf("expected 6 tamper checks (3 offsets x 2 files), got %d", report.TamperChecksPassed)
	}

	// Verify ?mode=ro&immutable=1 query execution and strict write rejection.
	desireDSN, err := dataset.ReadOnlyImmutableDSN(filepath.Join(dirA, dataset.DesireFileName))
	if err != nil {
		t.Fatalf("ReadOnlyImmutableDSN: %v", err)
	}
	if !strings.Contains(desireDSN, "mode=ro&immutable=1") {
		t.Fatalf("expected mode=ro&immutable=1 in DSN %q", desireDSN)
	}
	db, err := sql.Open("sqlite", desireDSN)
	if err != nil {
		t.Fatalf("sql.Open(%q): %v", desireDSN, err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("close desire db: %v", closeErr)
		}
	}()

	var minMult, maxMult float64
	if err := db.QueryRowContext(ctx, `SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'min_multiplier';`).Scan(&minMult); err != nil {
		t.Fatalf("query min_multiplier: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'max_multiplier';`).Scan(&maxMult); err != nil {
		t.Fatalf("query max_multiplier: %v", err)
	}
	if minMult != 0.05 || maxMult != 3.00 {
		t.Fatalf("unexpected desire bounds: min=%v, max=%v", minMult, maxMult)
	}

	if _, writeErr := db.ExecContext(ctx, `UPDATE desire_bounds_config SET numeric_value = 9.99 WHERE config_key = 'max_multiplier';`); writeErr == nil {
		t.Fatal("expected UPDATE under ?mode=ro&immutable=1 to fail")
	}

	// Verify embedded canonical table tamper rejection even if file-level
	// manifest were re-signed over a modified SQLite row without updating
	// embedded dataset_metadata.
	tamperRowInDBAndResignFileOnly(ctx, t, dirA, signer)
}

func tamperRowInDBAndResignFileOnly(ctx context.Context, t *testing.T, dir string, signer *ppcrypto.MLDSASigner) {
	t.Helper()

	desirePath := filepath.Join(dir, dataset.DesireFileName)
	rwDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(desirePath))
	if err != nil {
		t.Fatalf("open RW sqlite for tamper test: %v", err)
	}
	if _, execErr := rwDB.ExecContext(ctx, `UPDATE desire_bounds_config SET numeric_value = 4.50 WHERE config_key = 'max_multiplier';`); execErr != nil {
		t.Fatalf("tamper row in sqlite: %v", errors.Join(execErr, rwDB.Close()))
	}
	if closeErr := rwDB.Close(); closeErr != nil {
		t.Fatalf("close tampered sqlite: %v", closeErr)
	}

	// Verification must reject immediately due to whole-file mismatch.
	if _, verifyErr := dataset.VerifyDir(ctx, dir); !errors.Is(verifyErr, ppcrypto.ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature after row edit, got %v", verifyErr)
	}

	// Even if an attacker re-signed the outer manifest file hash without a
	// matching canonical content signature inside dataset_metadata, embedded
	// CanonicalContentBytes verification still rejects with ErrInvalidSignature.
	manifestPath := filepath.Join(dir, dataset.ManifestFileName)
	rawMan, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var man dataset.Manifest
	if unmarshalErr := json.Unmarshal(rawMan, &man); unmarshalErr != nil {
		t.Fatalf("unmarshal manifest: %v", unmarshalErr)
	}
	tamperedBytes, err := os.ReadFile(desirePath)
	if err != nil {
		t.Fatalf("read tampered sqlite bytes: %v", err)
	}
	newFileSHA := ppcrypto.SHA384Hex(tamperedBytes)
	man.Datasets[0].FileSHA384 = newFileSHA
	fileSig, err := ppcrypto.SignManifest(signer, ppcrypto.SQLiteDatasetManifest{
		DatasetKey:        man.Datasets[0].DatasetKey,
		SemanticVersion:   man.Datasets[0].SemanticVersion,
		SchemaVersion:     man.Datasets[0].SchemaVersion,
		ContentSHA384:     newFileSHA,
		SigningKeyID:      man.Datasets[0].SigningKeyID,
		ScientificSources: man.Datasets[0].ScientificSources,
		BuiltAt:           man.Datasets[0].BuiltAt,
	})
	if err != nil {
		t.Fatalf("SignManifest(forged file): %v", err)
	}
	man.Datasets[0].FileSignatureMLDSA65Base64 = base64.StdEncoding.EncodeToString(fileSig)
	updatedMan, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		t.Fatalf("marshal updated manifest: %v", err)
	}
	if writeErr := os.WriteFile(manifestPath, updatedMan, 0o600); writeErr != nil {
		t.Fatalf("write updated manifest: %v", writeErr)
	}

	if _, verifyErr := dataset.VerifyDir(ctx, dir); !errors.Is(verifyErr, ppcrypto.ErrInvalidSignature) {
		t.Fatalf("expected embedded canonical verification ErrInvalidSignature, got %v", verifyErr)
	}
}

func TestInitAndLoadSigningKey(t *testing.T) {
	t.Parallel()

	keyPath := filepath.Join(t.TempDir(), "refdata-signing-key")
	created, err := dataset.InitSigningKey(keyPath, dataset.DefaultSigningKeyID)
	if err != nil {
		t.Fatalf("InitSigningKey(first): %v", err)
	}
	if !created {
		t.Fatal("expected InitSigningKey to create new key file")
	}

	firstBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions = %o, want 0600", info.Mode().Perm())
	}

	createdAgain, err := dataset.InitSigningKey(keyPath, dataset.DefaultSigningKeyID)
	if err != nil {
		t.Fatalf("InitSigningKey(second): %v", err)
	}
	if createdAgain {
		t.Fatal("expected second InitSigningKey to preserve existing key")
	}
	secondBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key file again: %v", err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatal("expected InitSigningKey to leave existing key bytes unchanged")
	}

	signer, err := dataset.LoadSignerFromFile(keyPath, dataset.DefaultSigningKeyID)
	if err != nil {
		t.Fatalf("LoadSignerFromFile: %v", err)
	}
	if signer.Algorithm() != ppcrypto.SigAlgMLDSA65 || signer.KeyID() != dataset.DefaultSigningKeyID {
		t.Fatalf("unexpected loaded signer metadata: alg=%s kid=%q", signer.Algorithm(), signer.KeyID())
	}
}

func TestCommittedReferenceDatasetsVerify(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	refDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data", "refdata"))
	if _, err := os.Stat(filepath.Join(refDir, dataset.ManifestFileName)); errors.Is(err, os.ErrNotExist) {
		t.Skip("committed data/refdata/manifest.json not generated yet")
	}

	report, err := dataset.VerifyDirWithTamperTest(ctx, refDir)
	if err != nil {
		t.Fatalf("VerifyDirWithTamperTest(%s): %v", refDir, err)
	}
	if len(report.Datasets) != 2 || report.TamperChecksPassed != 6 {
		t.Fatalf("unexpected committed refdata verification report: datasets=%d tamperChecks=%d",
			len(report.Datasets), report.TamperChecksPassed)
	}
}
