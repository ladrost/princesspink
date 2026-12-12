// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// Stable PostgreSQL advisory lock key for replica-safe user-admin gdpr-sweep
// coordination (distinct from outbox or migrate locks).
const gdprSweepAdvisoryLockID int64 = 0x5050474450525357

// GdprSweeperDeps configures [GdprSweeper] for automated GDPR Art. 5(1)(e)
// retention enforcement, due Art. 17 scheduled erasure execution, and Art.
// 12(3) SLA metric updates (ADR-0025).
type GdprSweeperDeps struct {
	// Config holds GDPR retention schedules, sweep interval, and batch size.
	Config svccfg.GDPRConfig

	// ReadDB executes non-transactional due-batch lookups and SLA metric counts.
	ReadDB repository.DBTX

	// Transactor wraps per-request scheduled erasures in atomic PostgreSQL transactions.
	Transactor Transactor

	// GdprService executes irreversible Phase B erasure inside executeErasureTx.
	GdprService *GdprService

	// Gdpr manages due erasures, export artifact purges, and SLA metrics.
	Gdpr GdprStore

	// DryRunCounter optionally inspects pending sweep counts without modifying rows.
	// When nil and Gdpr implements [GdprSweepDryRunCounter], that implementation is used.
	DryRunCounter GdprSweepDryRunCounter

	// Sessions purges expired/revoked sessions past GDPR_SESSION_RETENTION_DAYS.
	Sessions GdprSessionStore

	// Tokens purges expired verification, password-reset, and email-change tokens.
	Tokens GdprTokenStore

	// Groups expires stale PENDING Group invitations.
	Groups GdprGroupStore

	// Governance scrubs terminal promotion notes and expired Art. 17(3)(e) ban holds.
	Governance GdprGovernanceStore

	// SLAMetrics updates low-cardinality gdpr_requests and gdpr_overdue_requests metrics.
	SLAMetrics GdprSLAMetricsRecorder

	// Logger emits non-PII structured logs via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// GdprSweepReport summarizes one replica-safe [GdprSweeper.RunOnce] cycle.
type GdprSweepReport struct {
	// AdvisoryLockAcquired is false when another replica already held the sweep lock.
	AdvisoryLockAcquired bool

	// ExecutedErasures counts GRACE_PERIOD ERASURE DSRs shredded to DELETED.
	ExecutedErasures int64

	// PurgedExportArtifacts counts expired >72h gdpr_export_artifacts wiped.
	PurgedExportArtifacts int64

	// PurgedExpiredTokens counts expired >7d auth tokens hard-deleted.
	PurgedExpiredTokens int64

	// PurgedExpiredSessions counts expired/revoked sessions purged past retention.
	PurgedExpiredSessions int64

	// ExpiredInvitations counts stale PENDING group invitations transitioned to EXPIRED.
	ExpiredInvitations int64

	// ScrubbedPromotionNotes counts terminal >90d promotion notes wiped.
	ScrubbedPromotionNotes int64

	// ClearedExpiredBanHolds counts Art. 17(3)(e) user_bans holds cleared past retention_expires_at.
	ClearedExpiredBanHolds int64

	// OverdueRequests records open DSRs past their effective Art. 12(3) deadline.
	OverdueRequests int64
}

// GdprSweeper enforces GDPR Art. 5(1)(e) storage limitation across horizontal
// user-admin replicas using PostgreSQL advisory locks paired with FOR UPDATE
// SKIP LOCKED batch queries (ADR-0025).
type GdprSweeper struct {
	cfg           svccfg.GDPRConfig
	readDB        repository.DBTX
	tx            Transactor
	gdprSvc       *GdprService
	gdpr          GdprStore
	dryRunCounter GdprSweepDryRunCounter
	sessions      GdprSessionStore
	tokens        GdprTokenStore
	groups        GdprGroupStore
	governance    GdprGovernanceStore
	slaMetrics    GdprSLAMetricsRecorder
	logger        *slog.Logger
	nowFn         func() time.Time

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	doneCh  chan struct{}
}

// NewGdprSweeper validates dependencies and constructs a [GdprSweeper].
func NewGdprSweeper(deps GdprSweeperDeps) (*GdprSweeper, error) {
	if deps.Transactor == nil || deps.GdprService == nil || deps.Gdpr == nil ||
		deps.Sessions == nil || deps.Tokens == nil || deps.Groups == nil || deps.Governance == nil {
		return nil, fmt.Errorf("%w: GdprSweeper requires persistence and erasure service dependencies", domain.ErrInvalidArgument)
	}
	dryRunCounter := deps.DryRunCounter
	if dryRunCounter == nil {
		if c, ok := deps.Gdpr.(GdprSweepDryRunCounter); ok {
			dryRunCounter = c
		}
	}
	_, logger, nowFn, _ := resolveServiceDefaults(nil, deps.Logger, deps.Now, "")
	return &GdprSweeper{
		cfg:           deps.Config,
		readDB:        deps.ReadDB,
		tx:            deps.Transactor,
		gdprSvc:       deps.GdprService,
		gdpr:          deps.Gdpr,
		dryRunCounter: dryRunCounter,
		sessions:      deps.Sessions,
		tokens:        deps.Tokens,
		groups:        deps.Groups,
		governance:    deps.Governance,
		slaMetrics:    deps.SLAMetrics,
		logger:        logger,
		nowFn:         nowFn,
	}, nil
}

// DryRunOnce acquires the cluster advisory lock (skipping cleanly when another
// replica holds it) and counts all pending Art. 5(1)(e) retention purges and
// due Art. 17 scheduled erasures read-only without mutating any database rows or
// Prometheus gauges (ADR-0025).
func (w *GdprSweeper) DryRunOnce(ctx context.Context) (GdprSweepReport, error) {
	if w.dryRunCounter == nil {
		return GdprSweepReport{}, fmt.Errorf("%w: gdpr-sweep dry-run counter is not configured", domain.ErrFailedPrecondition)
	}
	var report GdprSweepReport
	acquired, lockErr := w.gdpr.WithSweepAdvisoryLock(ctx, gdprSweepAdvisoryLockID, func(runCtx context.Context) error {
		report.AdvisoryLockAcquired = true
		return w.executeDryRunCycle(runCtx, &report)
	})
	if lockErr != nil {
		return report, lockErr
	}
	if !acquired {
		return report, nil
	}
	return report, nil
}

func (w *GdprSweeper) executeDryRunCycle(ctx context.Context, report *GdprSweepReport) error {
	now := w.nowFn().UTC()
	tokenCutoff := now.Add(-time.Duration(w.cfg.EffectiveExpiredTokenRetentionDays()) * 24 * time.Hour)
	sessionDays := w.cfg.SessionRetentionDays
	if sessionDays <= 0 {
		sessionDays = 30
	}
	sessionCutoff := now.Add(-time.Duration(sessionDays) * 24 * time.Hour)
	noteCutoff := now.Add(-time.Duration(w.cfg.EffectiveTerminalNoteRetentionDays()) * 24 * time.Hour)

	counts, err := w.dryRunCounter.CountPendingSweepCandidates(ctx, w.readDB, repository.GdprSweepCutoffs{
		Now:           now,
		TokenCutoff:   tokenCutoff,
		SessionCutoff: sessionCutoff,
		NoteCutoff:    noteCutoff,
	})
	if err != nil {
		return err
	}
	metrics, err := w.gdpr.CollectGdprSLAMetrics(ctx, w.readDB, now)
	if err != nil {
		return err
	}

	report.ExecutedErasures = counts.DueErasures
	report.PurgedExportArtifacts = counts.ExpiredExportArtifacts
	report.PurgedExpiredTokens = counts.ExpiredTokens
	report.PurgedExpiredSessions = counts.ExpiredSessions
	report.ExpiredInvitations = counts.StaleInvitations
	report.ScrubbedPromotionNotes = counts.ExpiredPromotionNotes
	report.ClearedExpiredBanHolds = counts.ExpiredBanHolds
	report.OverdueRequests = metrics.OverdueCount
	return nil
}

// RunOnce acquires the cluster advisory lock (skipping cleanly when another
// replica holds it), executes all due GRACE_PERIOD erasures, enforces Art.
// 5(1)(e) retention purges using FOR UPDATE SKIP LOCKED batches, and refreshes
// low-cardinality GDPR SLA Prometheus metrics (ADR-0025).
func (w *GdprSweeper) RunOnce(ctx context.Context) (GdprSweepReport, error) {
	var report GdprSweepReport
	acquired, lockErr := w.gdpr.WithSweepAdvisoryLock(ctx, gdprSweepAdvisoryLockID, func(runCtx context.Context) error {
		report.AdvisoryLockAcquired = true
		return w.executeSweepCycle(runCtx, &report)
	})
	if lockErr != nil {
		return report, lockErr
	}
	if !acquired {
		return report, nil
	}
	return report, nil
}

func (w *GdprSweeper) executeSweepCycle(ctx context.Context, report *GdprSweepReport) error {
	now := w.nowFn().UTC()
	batchSize := w.cfg.EffectiveSweepBatchSize()
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		return fmt.Errorf("generate gdpr-sweep correlation UUIDv7: %w", err)
	}
	ctx = logging.WithCorrelationID(ctx, corrID)

	// 1. Execute all due GRACE_PERIOD Art. 17 erasures (execute_after <= now).
	for {
		dueIDs, listErr := w.gdpr.ListDueScheduledErasureIDs(ctx, w.readDB, now, batchSize)
		if listErr != nil {
			return listErr
		}
		if len(dueIDs) == 0 {
			break
		}
		var processedThisBatch int
		for _, reqID := range dueIDs {
			executed, execErr := w.executeDueErasureID(ctx, reqID, corrID, now)
			if execErr != nil {
				return execErr
			}
			if executed {
				report.ExecutedErasures++
				processedThisBatch++
			}
		}
		if len(dueIDs) < batchSize || processedThisBatch == 0 {
			break
		}
	}

	// 2. Purge expired >72h export artifact payloads (payload_enc = NULL).
	for {
		n, purgeErr := w.gdpr.PurgeExpiredExportArtifacts(ctx, w.readDB, now, batchSize)
		if purgeErr != nil {
			return purgeErr
		}
		report.PurgedExportArtifacts += n
		if n < int64(batchSize) {
			break
		}
	}

	// 3. Hard-delete expired auth tokens (> GDPR_EXPIRED_TOKEN_RETENTION_DAYS, default 7d).
	tokenCutoff := now.Add(-time.Duration(w.cfg.EffectiveExpiredTokenRetentionDays()) * 24 * time.Hour)
	for {
		n, tokErr := w.tokens.PurgeExpiredTokens(ctx, w.readDB, tokenCutoff, batchSize)
		if tokErr != nil {
			return tokErr
		}
		report.PurgedExpiredTokens += n
		if n < int64(batchSize) {
			break
		}
	}

	// 4. Hard-delete expired or revoked sessions (> GDPR_SESSION_RETENTION_DAYS, default 30d).
	sessionDays := w.cfg.SessionRetentionDays
	if sessionDays <= 0 {
		sessionDays = 30
	}
	sessionCutoff := now.Add(-time.Duration(sessionDays) * 24 * time.Hour)
	for {
		n, sessErr := w.sessions.PurgeExpiredSessions(ctx, w.readDB, sessionCutoff, batchSize)
		if sessErr != nil {
			return sessErr
		}
		report.PurgedExpiredSessions += n
		if n < int64(batchSize) {
			break
		}
	}

	// 5. Transition expired PENDING Group invitations to EXPIRED.
	for {
		n, invErr := w.groups.ExpireStalePendingInvitations(ctx, w.readDB, now, batchSize)
		if invErr != nil {
			return invErr
		}
		report.ExpiredInvitations += n
		if n < int64(batchSize) {
			break
		}
	}

	// 6. Scrub expired terminal GM promotion notes (> GDPR_TERMINAL_NOTE_RETENTION_DAYS, default 90d).
	noteCutoff := now.Add(-time.Duration(w.cfg.EffectiveTerminalNoteRetentionDays()) * 24 * time.Hour)
	for {
		n, noteErr := w.governance.ScrubExpiredTerminalPromotionNotes(ctx, w.readDB, noteCutoff, batchSize)
		if noteErr != nil {
			return noteErr
		}
		report.ScrubbedPromotionNotes += n
		if n < int64(batchSize) {
			break
		}
	}

	// 7. Clear expired Art. 17(3)(e) user_bans holds past retention_expires_at.
	for {
		n, banErr := w.governance.ScrubExpiredBanHolds(ctx, w.readDB, now, batchSize)
		if banErr != nil {
			return banErr
		}
		report.ClearedExpiredBanHolds += n
		if n < int64(batchSize) {
			break
		}
	}

	// 8. Refresh strictly low-cardinality GDPR SLA Prometheus gauges.
	metrics, metErr := w.gdpr.CollectGdprSLAMetrics(ctx, w.readDB, now)
	if metErr != nil {
		return metErr
	}
	report.OverdueRequests = metrics.OverdueCount
	if w.slaMetrics != nil {
		w.slaMetrics.SetOverdueRequests(ctx, metrics.OverdueCount)
	}

	return nil
}

func (w *GdprSweeper) executeDueErasureID(
	ctx context.Context,
	requestID uuid.UUID,
	corrID uuid.CorrelationID,
	now time.Time,
) (bool, error) {
	var (
		executed   bool
		priorRole  domain.Role
		finalState domain.GdprRequestStatus
	)
	err := runTx(ctx, w.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, claimErr := w.gdpr.LockDueScheduledErasureForUpdate(txCtx, tx, requestID, now)
		if claimErr != nil {
			if errors.Is(claimErr, domain.ErrNotFound) {
				return nil
			}
			return claimErr
		}
		lockedUser, userErr := w.gdprSvc.users.GetUserByIDForUpdate(txCtx, tx, req.UserID)
		if userErr != nil {
			return userErr
		}
		if lockedUser.Status == domain.AccountStatusDeleted {
			return nil
		}
		priorRole = lockedUser.Role

		doneReq, _, execErr := w.gdprSvc.executeErasureTx(
			txCtx,
			tx,
			req,
			lockedUser,
			nil,
			nil,
			nil,
			"AUTOMATED_GDPR_SWEEP_SCHEDULED_ERASURE",
			corrID,
			now,
		)
		if execErr != nil {
			return execErr
		}
		finalState = doneReq.Status
		executed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if executed {
		w.gdprSvc.refreshPresenceBestEffort(ctx, now, priorRole)
		if w.slaMetrics != nil && finalState.IsValid() {
			w.slaMetrics.RecordRequestTransition(ctx, domain.GdprRequestTypeErasure, finalState)
		}
	}
	return executed, nil
}

// Start launches the periodic background Art. 5(1)(e) retention-sweeper loop
// until ctx cancels or [GdprSweeper.Shutdown] is invoked.
func (w *GdprSweeper) Start(ctx context.Context) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.doneCh = make(chan struct{})
	w.started = true
	w.mu.Unlock()

	interval := w.cfg.EffectiveSweepInterval()

	go func() {
		defer close(w.doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				iterCtx, iterCancel := context.WithTimeout(runCtx, interval)
				report, err := w.RunOnce(iterCtx)
				iterCancel()
				if err != nil && !errors.Is(err, context.Canceled) {
					w.logger.WarnContext(runCtx, "gdpr-sweep cycle failed", slog.String("error", err.Error()))
					continue
				}
				if report.AdvisoryLockAcquired && (report.ExecutedErasures > 0 || report.PurgedExportArtifacts > 0 || report.PurgedExpiredTokens > 0 || report.PurgedExpiredSessions > 0 || report.ClearedExpiredBanHolds > 0) {
					w.logger.InfoContext(runCtx, "gdpr-sweep cycle completed",
						slog.Int64("executed_erasures", report.ExecutedErasures),
						slog.Int64("purged_export_artifacts", report.PurgedExportArtifacts),
						slog.Int64("purged_expired_tokens", report.PurgedExpiredTokens),
						slog.Int64("purged_expired_sessions", report.PurgedExpiredSessions),
						slog.Int64("cleared_expired_ban_holds", report.ClearedExpiredBanHolds),
						slog.Int64("overdue_requests", report.OverdueRequests),
					)
				}
			}
		}
	}()
}

// Shutdown stops the background retention-sweeper loop and waits for any
// in-flight cycle to finish until ctx expires.
func (w *GdprSweeper) Shutdown(ctx context.Context) error {
	w.mu.Lock()
	if !w.started {
		w.mu.Unlock()
		return nil
	}
	cancel := w.cancel
	done := w.doneCh
	w.mu.Unlock()

	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
