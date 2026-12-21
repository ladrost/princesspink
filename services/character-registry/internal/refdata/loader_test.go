// SPDX-License-Identifier: BSD-3-Clause

package refdata

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	ppcrypto "github.com/ladrost/princesspink/libs/crypto"
)

func TestLoadAndVerifyRealDatasetsAndTamperRejection(t *testing.T) {
	t.Parallel()

	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	manifestPath := filepath.Join(refDir, "manifest.json")
	desirePath := filepath.Join(refDir, "desire_reference_curves.sqlite")
	mammaryPath := filepath.Join(refDir, "mammary_reference_curves.sqlite")

	loaded, err := LoadAndVerify(context.Background(), manifestPath, desirePath, mammaryPath)
	if err != nil {
		t.Fatalf("LoadAndVerify real data/refdata: %v", err)
	}
	if loaded.DesireVersion != "1.0.0" || loaded.MammaryVersion != "1.0.0" {
		t.Fatalf("unexpected dataset versions: desire=%q mammary=%q", loaded.DesireVersion, loaded.MammaryVersion)
	}
	if loaded.DesireBounds.AdultAgeFloorYears != 18 || loaded.DesireBounds.MinAdultDP != 6 || loaded.DesireBounds.MaxAdultDPCap != 60 {
		t.Fatalf("unexpected DesireBounds: %+v", loaded.DesireBounds)
	}
	if cf := loaded.ComfortFactorForAcheScore(0); cf != 1.0 {
		t.Fatalf("ComfortFactorForAcheScore(0) = %v, want 1.0", cf)
	}
	if cf := loaded.ComfortFactorForAcheScore(85); cf < 0.35 || cf > 0.60 {
		t.Fatalf("ComfortFactorForAcheScore(85) = %v, want in [0.35, 0.60]", cf)
	}
	if c, ok := loaded.BaseDPFor("MALE", 21); !ok || c.BaseDPMax != 42.0 {
		t.Fatalf("BaseDPFor(MALE, 21) = (%+v, %v), want BaseDPMax=42", c, ok)
	}
	if rec, ok := loaded.BaseRecoveryFor("FEMALE", 26); !ok || rec.DPPerSimHour <= 0 {
		t.Fatalf("BaseRecoveryFor(FEMALE, 26) = (%+v, %v)", rec, ok)
	}
	if mod, ok := loaded.ModifierFor("STRESS_LEVEL", "STRESS_HIGH", "MALE"); !ok || mod.RecoveryRateMultiplier != 0.40 {
		t.Fatalf("ModifierFor(STRESS_HIGH) = (%+v, %v)", mod, ok)
	}
	if bands := loaded.CircadianBandsFor("MALE"); len(bands) != 5 {
		t.Fatalf("CircadianBandsFor(MALE) len = %d, want 5", len(bands))
	}
	if idx, ok := loaded.SizeBandIndex("MEDIUM"); !ok || idx != 5 {
		t.Fatalf("SizeBandIndex(MEDIUM) = (%d, %v), want (5, true)", idx, ok)
	}
	if fv, ok := loaded.FirmnessVisualFor(27, "PARITY_1"); !ok || fv.BaseFirmness <= 0 {
		t.Fatalf("FirmnessVisualFor(27, PARITY_1) = (%+v, %v)", fv, ok)
	}
	if mr, ok := loaded.MaleAgeReactivityFor(22); !ok || mr.ReactivityMultiplier <= 1.0 {
		t.Fatalf("MaleAgeReactivityFor(22) = (%+v, %v)", mr, ok)
	}

	// Verify bit-flip tampering fails fast with ErrInvalidSignature.
	tmpDir := t.TempDir()
	root, err := os.OpenRoot(tmpDir)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Errorf("close root: %v", closeErr)
		}
	}()
	for _, name := range []string{"manifest.json", "desire_reference_curves.sqlite", "mammary_reference_curves.sqlite"} {
		raw, readErr := os.ReadFile(filepath.Join(refDir, name))
		if readErr != nil {
			t.Fatalf("read %s: %v", name, readErr)
		}
		if name == "desire_reference_curves.sqlite" {
			raw[len(raw)/2] ^= 0x01
		}
		if writeErr := root.WriteFile(name, raw, 0o600); writeErr != nil {
			t.Fatalf("write %s: %v", name, writeErr)
		}
	}

	_, tamperErr := LoadAndVerify(
		context.Background(),
		filepath.Join(tmpDir, "manifest.json"),
		filepath.Join(tmpDir, "desire_reference_curves.sqlite"),
		filepath.Join(tmpDir, "mammary_reference_curves.sqlite"),
	)
	if !errors.Is(tamperErr, ppcrypto.ErrInvalidSignature) {
		t.Fatalf("expected ppcrypto.ErrInvalidSignature on tampered SQLite file, got %v", tamperErr)
	}
}
