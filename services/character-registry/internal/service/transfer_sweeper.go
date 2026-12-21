// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

// TransferExpirySweeper runs a lightweight periodic while-awake sweep
// complementing mandatory per-RPC lazy expiration for overdue PENDING offers
// (Concept §2.11.2, ADR-0018).
type TransferExpirySweeper struct {
	store          RegistryStore
	outbox         OutboxNotifier
	clock          Clock
	cfg            svccfg.TransferPolicyConfig
	serviceVersion string
	logger         *slog.Logger

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewTransferExpirySweeper constructs a [TransferExpirySweeper].
func NewTransferExpirySweeper(
	store RegistryStore,
	outbox OutboxNotifier,
	cfg svccfg.TransferPolicyConfig,
	serviceVersion string,
	logger *slog.Logger,
) (*TransferExpirySweeper, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: registry store is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate transfer policy config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if serviceVersion == "" {
		serviceVersion = "0.1.0"
	}
	return &TransferExpirySweeper{
		store:          store,
		outbox:         outbox,
		clock:          systemClock{},
		cfg:            cfg,
		serviceVersion: serviceVersion,
		logger:         logger,
	}, nil
}

// Start launches the background while-awake expiry sweeper loop.
func (s *TransferExpirySweeper) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return fmt.Errorf("%w: transfer expiry sweeper already running", domain.ErrFailedPrecondition)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done

	go s.loop(runCtx, done)
	return nil
}

// Shutdown stops the background sweeper and waits until any in-flight batch
// returns or shutdownCtx expires.
func (s *TransferExpirySweeper) Shutdown(shutdownCtx context.Context) error {
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.cancel = nil
	s.done = nil
	s.mu.Unlock()

	if cancel == nil || done == nil {
		return nil
	}
	cancel()
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}
	select {
	case <-done:
		return nil
	case <-shutdownCtx.Done():
		return fmt.Errorf("wait for transfer expiry sweeper stop: %w", shutdownCtx.Err())
	}
}

func (s *TransferExpirySweeper) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(s.cfg.SweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *TransferExpirySweeper) runOnce(ctx context.Context) {
	now := s.clock.Now().UTC()
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		return
	}
	sweepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	count, err := s.store.ExpireOverdueTransfers(sweepCtx, now, s.cfg.SweepBatchSize, s.serviceVersion, func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
		return buildTransferClosedOutboxEvent(sweepCtx, t, now, corrID, s.serviceVersion)
	})
	if err != nil {
		s.logger.WarnContext(sweepCtx, "transfer expiry sweep failed", slog.String("error", err.Error()))
		return
	}
	if count > 0 {
		if s.outbox != nil {
			s.outbox.Notify()
		}
		s.logger.InfoContext(sweepCtx, "swept overdue PENDING character transfers to EXPIRED", slog.Int("expired_count", count))
	}
}
