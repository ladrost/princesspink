// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func TestGdprSweeperLifecycleDryRunAndConstructorValidation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "sweeper-kid", func(c *svccfg.Config) {
		c.GDPR.SweepInterval = 25 * time.Millisecond
		c.AuthPolicy.RequireAdminMFA = false
	})

	// Constructor nil-dependency rejections across core services.
	if _, err := service.NewAuthService(service.AuthServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewAuthService(empty) = %v", err)
	}
	if _, err := service.NewUserService(service.UserServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewUserService(empty) = %v", err)
	}
	if _, err := service.NewGroupService(service.GroupServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGroupService(empty) = %v", err)
	}
	if _, err := service.NewRoleGovernanceService(service.RoleGovernanceServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewRoleGovernanceService(empty) = %v", err)
	}
	if _, err := service.NewBootstrapService(service.BootstrapServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewBootstrapService(empty) = %v", err)
	}
	if _, err := service.NewEcoPolicyService(service.EcoPolicyServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewEcoPolicyService(empty) = %v", err)
	}
	if _, err := service.NewGdprService(service.GdprServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGdprService(empty) = %v", err)
	}
	if _, err := service.NewGdprSweeper(service.GdprSweeperDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewGdprSweeper(empty) = %v", err)
	}
	if _, err := service.NewAuthorizationService(service.AuthorizationServiceDeps{}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewAuthorizationService(empty) = %v", err)
	}

	// DryRunOnce + RunOnce + Start/Shutdown background ticker coverage.
	dryReport, err := h.GdprSweeper.DryRunOnce(ctx)
	if err != nil || !dryReport.AdvisoryLockAcquired {
		t.Fatalf("DryRunOnce = (%+v, %v)", dryReport, err)
	}
	runReport, err := h.GdprSweeper.RunOnce(ctx)
	if err != nil || !runReport.AdvisoryLockAcquired {
		t.Fatalf("RunOnce = (%+v, %v)", runReport, err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	h.GdprSweeper.Start(runCtx)
	h.GdprSweeper.Start(runCtx) // idempotent double-start check
	time.Sleep(60 * time.Millisecond)
	cancel()
	shutCtx, shutCancel := context.WithTimeout(ctx, 2*time.Second)
	defer shutCancel()
	if shutErr := h.GdprSweeper.Shutdown(shutCtx); shutErr != nil {
		t.Fatalf("GdprSweeper.Shutdown: %v", shutErr)
	}

	// Exercise AdminExtendGdprDeadline, RequestRectificationReview, AdminFulfillBannedUserDsr, and Pause/ArchivePausedGroup.
	adminID := h.SeedDirectUser(t, "swp-admin@example.org", "AdminPass!2026", "Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	adminLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "swp-admin@example.org", Password: "AdminPass!2026"})
	if err != nil {
		t.Fatalf("Login(admin): %v", err)
	}
	_, confOut := h.EnrollAndConfirmTOTP(ctx, t, service.Actor{
		UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: adminLogin.Tokens.SessionID,
	})
	adminChal, err := h.AuthService.Login(ctx, service.LoginInput{Email: "swp-admin@example.org", Password: "AdminPass!2026"})
	if err != nil {
		t.Fatalf("Login(admin MFA): %v", err)
	}
	adminVerified, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: adminChal.MFAChallengeToken,
		Method:            domain.MFAMethodTOTP,
		UseRecoveryCode:   true,
		TOTPCode:          confOut.RecoveryCodes[0],
	})
	if err != nil {
		t.Fatalf("VerifyMFA(admin recovery): %v", err)
	}
	mfaAt := h.Now()
	adminActor := service.Actor{
		UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: adminVerified.Tokens.SessionID, MFAVerified: true, MFAVerifiedAt: &mfaAt,
	}

	playerID := h.SeedDirectUser(t, "swp-player@example.org", "PlayerPass!2026", "Player", domain.RolePlayer, domain.AccountStatusActive, false)
	playerLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "swp-player@example.org", Password: "PlayerPass!2026"})
	if err != nil {
		t.Fatalf("Login(player): %v", err)
	}
	playerActor := service.Actor{UserID: playerID, Role: domain.RolePlayer, SessionID: playerLogin.Tokens.SessionID}

	rectOut, err := h.GdprService.RequestRectificationReview(ctx, service.RequestRectificationReviewInput{
		Actor: playerActor, ContestedField: "display_name", Statement: "Name spelling review", RequestInterimRestriction: false,
	})
	if err != nil {
		t.Fatalf("RequestRectificationReview: %v", err)
	}
	if _, extErr := h.GdprService.AdminExtendGdprDeadline(ctx, service.AdminExtendGdprDeadlineInput{
		Actor: adminActor, RequestID: rectOut.Request.ID, ExtendedDueAt: h.Now().Add(45 * 24 * time.Hour), Rationale: "Additional validation required",
	}); extErr != nil {
		t.Fatalf("AdminExtendGdprDeadline: %v", extErr)
	}
	if _, getErr := h.GdprService.GetGdprRequest(ctx, service.GetGdprRequestInput{
		Actor: playerActor, RequestID: rectOut.Request.ID,
	}); getErr != nil {
		t.Fatalf("GetGdprRequest: %v", getErr)
	}
	if _, listErr := h.GdprService.ListGdprRequests(ctx, service.ListGdprRequestsInput{
		Actor: playerActor, Limit: 10,
	}); listErr != nil {
		t.Fatalf("ListGdprRequests: %v", listErr)
	}

	if _, banErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: playerID, Reason: "Testing banned DSR fulfillment",
	}); banErr != nil {
		t.Fatalf("BanUser: %v", banErr)
	}
	if _, dsrErr := h.GdprService.AdminFulfillBannedUserDsr(ctx, service.AdminFulfillBannedUserDsrInput{
		Actor: adminActor, TargetUserID: playerID, RequestType: domain.GdprRequestTypeAccessExport,
		VerificationReference: "CASE-2026-991", Rationale: "Verified offline identity",
	}); dsrErr != nil {
		t.Fatalf("AdminFulfillBannedUserDsr: %v", dsrErr)
	}

	// Verify custom DryRunCounter + lock-held branch safely skips sweep.
	busySweeper, err := service.NewGdprSweeper(service.GdprSweeperDeps{
		Config:      h.Config.GDPR,
		ReadDB:      nil,
		Transactor:  h.Store,
		GdprService: h.GdprService,
		Gdpr:        busyLockStore{GdprStore: h.Store},
		Sessions:    h.Store,
		Tokens:      h.Store,
		Groups:      h.Store,
		Governance:  h.Store,
		SLAMetrics:  h.SLAMetrics,
	})
	if err != nil {
		t.Fatalf("NewGdprSweeper(busy): %v", err)
	}
	busyRep, err := busySweeper.RunOnce(ctx)
	if err != nil || busyRep.AdvisoryLockAcquired {
		t.Fatalf("expected AdvisoryLockAcquired=false on busy lock, got (%+v, %v)", busyRep, err)
	}
	_ = uuid.Nil
}

type busyLockStore struct {
	service.GdprStore
}

func (b busyLockStore) WithSweepAdvisoryLock(context.Context, int64, func(context.Context) error) (bool, error) {
	return false, nil
}

func (b busyLockStore) CountPendingSweepCandidates(_ context.Context, _ repository.DBTX, _ repository.GdprSweepCutoffs) (repository.GdprSweepCandidateCounts, error) {
	return repository.GdprSweepCandidateCounts{}, nil
}
