// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	ecoPoliciesTableName      = "eco_mode_policies"
	ecoPoliciesOverridesCol   = "tier_overrides"
	ecoPoliciesSingletonRowID = "1"
)

type storedEcoTierOverrideJSON struct {
	IdleCooldownSeconds   *int64     `json:"idle_cooldown_seconds,omitempty"`
	LogoutCooldownSeconds *int64     `json:"logout_cooldown_seconds,omitempty"`
	PinAwakeUntil         *time.Time `json:"pin_awake_until,omitempty"`
	PinReason             string     `json:"pin_reason,omitempty"`
}

// EcoPolicyAuditState captures strictly non-PII structural attributes of
// user_admin.eco_mode_policies returned by PostgreSQL 19 RETURNING OLD, NEW
// (excluding free-text pin_reason notes per ADR-0025).
type EcoPolicyAuditState struct {
	// Profile is the Eco Modus scaling profile (OFF, BALANCED, DEEP_ECO).
	Profile domain.EcoModeProfile

	// OverrideCount is the count of tiers carrying explicit overrides.
	OverrideCount int

	// PinnedTierCount is the count of tiers carrying an active wake pin.
	PinnedTierCount int

	// UpdatedByAdminID is the acting SYSTEM_ADMIN UUIDv7.
	UpdatedByAdminID uuid.UserID

	// UpdatedAt is the UTC timestamp of this policy state.
	UpdatedAt time.Time
}

// ToAuditMap renders s into a zero-PII structural map accepted by [SanitizeAuditMap].
func (s EcoPolicyAuditState) ToAuditMap() map[string]any {
	return map[string]any{
		"profile":             s.Profile,
		"override_count":      s.OverrideCount,
		"pinned_tier_count":   s.PinnedTierCount,
		"updated_by_admin_id": s.UpdatedByAdminID.String(),
		"updated_at":          s.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// EcoPolicyTransition pairs the newly persisted [domain.EcoModePolicy] with
// its atomic PostgreSQL 19 RETURNING OLD, NEW audit snapshots.
type EcoPolicyTransition struct {
	// Policy is the post-mutation decrypted EcoModePolicy.
	Policy domain.EcoModePolicy

	// HasOld reports whether a prior row existed before this upsert.
	HasOld bool

	// Old holds the pre-mutation structural snapshot when HasOld is true.
	Old EcoPolicyAuditState

	// New holds the post-mutation structural snapshot.
	New EcoPolicyAuditState
}

// EcoPolicyRepository persists and queries the singleton
// user_admin.eco_mode_policies row, sealing sensitive pin_reason notes inside
// tier_overrides JSONB using Tier 3 field-level _ppenc AEAD envelopes bound to
// each field's exact JSON Pointer (ADR-0018, ADR-0024).
type EcoPolicyRepository struct {
	pool    DBTX
	keyRing *crypto.KeyRing
}

// NewEcoPolicyRepository constructs an [EcoPolicyRepository] backed by pool
// and user-admin's schema [crypto.KeyRing].
func NewEcoPolicyRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing) (*EcoPolicyRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newEcoPolicyRepository(pool, keyRing)
}

func newEcoPolicyRepository(db DBTX, keyRing *crypto.KeyRing) (*EcoPolicyRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring is nil", domain.ErrInvalidArgument)
	}
	return &EcoPolicyRepository{
		pool:    db,
		keyRing: keyRing,
	}, nil
}

// GetEcoModePolicy reads the singleton user_admin.eco_mode_policies (id = 1) row.
func (r *EcoPolicyRepository) GetEcoModePolicy(ctx context.Context, db DBTX) (domain.EcoModePolicy, error) {
	return r.getEcoModePolicy(ctx, db, false)
}

// GetEcoModePolicyForUpdate reads and row-locks singleton
// user_admin.eco_mode_policies (id = 1) inside a transaction.
func (r *EcoPolicyRepository) GetEcoModePolicyForUpdate(ctx context.Context, db DBTX) (domain.EcoModePolicy, error) {
	return r.getEcoModePolicy(ctx, db, true)
}

func (r *EcoPolicyRepository) getEcoModePolicy(ctx context.Context, db DBTX, forUpdate bool) (domain.EcoModePolicy, error) {
	if db == nil {
		db = r.pool
	}
	query := `
		SELECT profile, tier_overrides, updated_by_admin_id, updated_at
		FROM user_admin.eco_mode_policies
		WHERE id = 1
	`
	if forUpdate {
		query += " FOR UPDATE"
	}
	return r.scanEcoModePolicy(ctx, db.QueryRow(ctx, query))
}

// EnsureDefaultEcoModePolicy idempotently seeds the singleton
// user_admin.eco_mode_policies (id = 1) row if absent (invoked during initial
// SYSTEM_ADMIN bootstrap without overwriting existing operator settings).
func (r *EcoPolicyRepository) EnsureDefaultEcoModePolicy(
	ctx context.Context,
	db DBTX,
	profile domain.EcoModeProfile,
	adminID uuid.UserID,
	now time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if !profile.IsValid() || adminID.IsNil() {
		return fmt.Errorf("%w: invalid default eco policy arguments", domain.ErrInvalidArgument)
	}
	const seedSQL = `
		INSERT INTO user_admin.eco_mode_policies (id, profile, tier_overrides, updated_by_admin_id, updated_at)
		VALUES (1, $1, '{}'::jsonb, $2, $3)
		ON CONFLICT (id) DO NOTHING
	`
	if _, err := db.Exec(ctx, seedSQL, string(profile), adminID.String(), now.UTC()); err != nil {
		return fmt.Errorf("seed default eco_mode_policies: %w", MapPGError(err))
	}
	return nil
}

// UpsertEcoModePolicy atomically inserts or replaces the singleton
// user_admin.eco_mode_policies (id = 1) row with Tier 3 _ppenc-sealed
// tier_overrides JSONB and captures PostgreSQL 19 RETURNING OLD, NEW snapshots
// (ADR-0001, ADR-0018, ADR-0024).
func (r *EcoPolicyRepository) UpsertEcoModePolicy(
	ctx context.Context,
	db DBTX,
	policy domain.EcoModePolicy,
) (EcoPolicyTransition, error) {
	if db == nil {
		db = r.pool
	}
	if !policy.Profile.IsValid() || policy.UpdatedByAdminID.IsNil() {
		return EcoPolicyTransition{}, fmt.Errorf("%w: invalid eco_mode_policies record", domain.ErrInvalidArgument)
	}
	updatedAt := policy.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}

	sealedOverrides, err := r.sealTierOverrides(ctx, policy.TierOverrides)
	if err != nil {
		return EcoPolicyTransition{}, err
	}

	const upsertSQL = `
		INSERT INTO user_admin.eco_mode_policies (
			id,
			profile,
			tier_overrides,
			updated_by_admin_id,
			updated_at
		)
		VALUES (1, $1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE
		SET profile = EXCLUDED.profile,
		    tier_overrides = EXCLUDED.tier_overrides,
		    updated_by_admin_id = EXCLUDED.updated_by_admin_id,
		    updated_at = EXCLUDED.updated_at
		RETURNING
			OLD.profile, OLD.tier_overrides, OLD.updated_by_admin_id, OLD.updated_at,
			NEW.profile, NEW.tier_overrides, NEW.updated_by_admin_id, NEW.updated_at
	`
	var (
		oldProfileRaw   *string
		oldOverridesRaw []byte
		oldAdminRaw     *string
		oldUpdatedAt    *time.Time

		newProfileRaw   string
		newOverridesRaw []byte
		newAdminRaw     string
		newUpdatedAt    time.Time
	)
	if scanErr := db.QueryRow(
		ctx,
		upsertSQL,
		string(policy.Profile),
		sealedOverrides,
		policy.UpdatedByAdminID.String(),
		updatedAt,
	).Scan(
		&oldProfileRaw, &oldOverridesRaw, &oldAdminRaw, &oldUpdatedAt,
		&newProfileRaw, &newOverridesRaw, &newAdminRaw, &newUpdatedAt,
	); scanErr != nil {
		return EcoPolicyTransition{}, fmt.Errorf("upsert user_admin.eco_mode_policies: %w", MapPGError(scanErr))
	}

	newPolicy, err := r.buildEcoModePolicy(ctx, newProfileRaw, newOverridesRaw, newAdminRaw, newUpdatedAt)
	if err != nil {
		return EcoPolicyTransition{}, err
	}

	tr := EcoPolicyTransition{
		Policy: newPolicy,
		New:    BuildEcoPolicyAuditState(newPolicy),
	}
	if oldProfileRaw != nil && oldAdminRaw != nil && oldUpdatedAt != nil {
		oldPolicy, oldErr := r.buildEcoModePolicy(ctx, *oldProfileRaw, oldOverridesRaw, *oldAdminRaw, *oldUpdatedAt)
		if oldErr != nil {
			return EcoPolicyTransition{}, oldErr
		}
		tr.HasOld = true
		tr.Old = BuildEcoPolicyAuditState(oldPolicy)
	}
	return tr, nil
}

// BuildEcoPolicyAuditState projects policy into a strictly zero-PII structural
// [EcoPolicyAuditState].
func BuildEcoPolicyAuditState(policy domain.EcoModePolicy) EcoPolicyAuditState {
	pinned := 0
	for _, ov := range policy.TierOverrides {
		if ov.PinAwakeUntil != nil {
			pinned++
		}
	}
	return EcoPolicyAuditState{
		Profile:          policy.Profile,
		OverrideCount:    len(policy.TierOverrides),
		PinnedTierCount:  pinned,
		UpdatedByAdminID: policy.UpdatedByAdminID,
		UpdatedAt:        policy.UpdatedAt.UTC(),
	}
}

func (r *EcoPolicyRepository) scanEcoModePolicy(ctx context.Context, row pgx.Row) (domain.EcoModePolicy, error) {
	var (
		rawProfile   string
		rawOverrides []byte
		rawAdminID   string
		updatedAt    time.Time
	)
	if err := row.Scan(&rawProfile, &rawOverrides, &rawAdminID, &updatedAt); err != nil {
		return domain.EcoModePolicy{}, MapPGError(err)
	}
	return r.buildEcoModePolicy(ctx, rawProfile, rawOverrides, rawAdminID, updatedAt)
}

func (r *EcoPolicyRepository) buildEcoModePolicy(
	ctx context.Context,
	rawProfile string,
	rawOverrides []byte,
	rawAdminID string,
	updatedAt time.Time,
) (domain.EcoModePolicy, error) {
	profile, err := domain.ParseEcoModeProfile(rawProfile)
	if err != nil {
		return domain.EcoModePolicy{}, err
	}
	adminID, err := uuid.ParseUserID(rawAdminID)
	if err != nil {
		return domain.EcoModePolicy{}, fmt.Errorf("parse eco_mode_policies.updated_by_admin_id: %w", err)
	}
	overrides, err := r.openTierOverrides(ctx, rawOverrides)
	if err != nil {
		return domain.EcoModePolicy{}, err
	}
	return domain.EcoModePolicy{
		Profile:          profile,
		TierOverrides:    overrides,
		UpdatedByAdminID: adminID,
		UpdatedAt:        updatedAt.UTC(),
	}, nil
}

func (r *EcoPolicyRepository) sealTierOverrides(ctx context.Context, overrides []domain.EcoTierOverride) ([]byte, error) {
	if len(overrides) == 0 {
		return []byte("{}"), nil
	}

	docMap := make(map[string]storedEcoTierOverrideJSON, len(overrides))
	var pointers []string
	for _, ov := range overrides {
		entry := storedEcoTierOverrideJSON{
			PinReason: ov.PinReason,
		}
		if ov.IdleCooldown != nil {
			sec := int64(ov.IdleCooldown.Seconds())
			entry.IdleCooldownSeconds = &sec
		}
		if ov.LogoutCooldown != nil {
			sec := int64(ov.LogoutCooldown.Seconds())
			entry.LogoutCooldownSeconds = &sec
		}
		if ov.PinAwakeUntil != nil {
			ts := ov.PinAwakeUntil.UTC()
			entry.PinAwakeUntil = &ts
		}
		tierKey := ov.Tier.String()
		docMap[tierKey] = entry
		if ov.PinReason != "" {
			pointers = append(pointers, "/"+tierKey+"/pin_reason")
		}
	}

	plainBytes, err := json.Marshal(docMap)
	if err != nil {
		return nil, fmt.Errorf("marshal eco_mode_policies.tier_overrides: %w", err)
	}
	if len(pointers) == 0 {
		return plainBytes, nil
	}

	sort.Strings(pointers)
	baseAAD := crypto.ColumnAAD(schemaName, ecoPoliciesTableName, ecoPoliciesOverridesCol, ecoPoliciesSingletonRowID)
	sealed, err := crypto.SealJSONDocument(ctx, r.keyRing, baseAAD, plainBytes, pointers...)
	if err != nil {
		return nil, fmt.Errorf("seal eco_mode_policies.tier_overrides tier-3 fields: %w", err)
	}
	return sealed, nil
}

func (r *EcoPolicyRepository) openTierOverrides(ctx context.Context, raw []byte) ([]domain.EcoTierOverride, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var probe map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("decode eco_mode_policies.tier_overrides jsonb: %w", err)
	}
	if len(probe) == 0 {
		return nil, nil
	}

	var pointers []string
	for tierKey, fields := range probe {
		if rawReason, ok := fields["pin_reason"]; ok && crypto.IsSealedJSONField(rawReason) {
			pointers = append(pointers, "/"+tierKey+"/pin_reason")
		}
	}

	docBytes := raw
	if len(pointers) > 0 {
		sort.Strings(pointers)
		baseAAD := crypto.ColumnAAD(schemaName, ecoPoliciesTableName, ecoPoliciesOverridesCol, ecoPoliciesSingletonRowID)
		opened, err := crypto.OpenJSONDocument(ctx, r.keyRing, baseAAD, raw, pointers...)
		if err != nil {
			return nil, fmt.Errorf("open eco_mode_policies.tier_overrides tier-3 fields: %w", err)
		}
		docBytes = opened
	}

	var decoded map[string]storedEcoTierOverrideJSON
	if err := json.Unmarshal(docBytes, &decoded); err != nil {
		return nil, fmt.Errorf("unmarshal eco_mode_policies.tier_overrides: %w", err)
	}

	overrides := make([]domain.EcoTierOverride, 0, len(decoded))
	for tierKey, entry := range decoded {
		tier, err := domain.ParseEcoTier(tierKey)
		if err != nil {
			return nil, err
		}
		ov := domain.EcoTierOverride{
			Tier:      tier,
			PinReason: entry.PinReason,
		}
		if entry.IdleCooldownSeconds != nil {
			d := time.Duration(*entry.IdleCooldownSeconds) * time.Second
			ov.IdleCooldown = &d
		}
		if entry.LogoutCooldownSeconds != nil {
			d := time.Duration(*entry.LogoutCooldownSeconds) * time.Second
			ov.LogoutCooldown = &d
		}
		if entry.PinAwakeUntil != nil {
			ts := entry.PinAwakeUntil.UTC()
			ov.PinAwakeUntil = &ts
		}
		overrides = append(overrides, ov)
	}
	sort.Slice(overrides, func(i, j int) bool {
		return overrides[i].Tier.Order() < overrides[j].Tier.Order()
	})
	return overrides, nil
}
