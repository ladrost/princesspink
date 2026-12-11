// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// UserDataExportContextRequest supplies non-PII user identity and trace
// correlation metadata to a federated [UserDataExportCollector] when
// assembling a GDPR Art. 15 / Art. 20 personal data export (ADR-0025 §3.3).
type UserDataExportContextRequest struct {
	// UserID is the permanent UUIDv7 of the authenticated data subject.
	UserID uuid.UserID

	// Role is the data subject's current platform role (for example, SCIENTIST
	// exports may include stats-aggregator export audit history while PLAYER
	// and GAME_MASTER exports include character, chat, and gamification data).
	Role domain.Role

	// CorrelationID links federated mTLS RPC collection across microservices.
	CorrelationID uuid.CorrelationID
}

// UserDataExportSection carries one bounded context's sanitized UTF-8 JSON
// personal data section for inclusion inside princesspink.gdpr.export.v1.
//
// Collectors must strictly exclude credentials, secret hashes, and third-party
// personal data (GDPR Art. 15(4) and Art. 20(4)).
type UserDataExportSection struct {
	// ContextName is the canonical bounded-context identifier (for example,
	// "character-registry", "chat-service", "gamification-service", or
	// "stats-aggregator").
	ContextName string

	// Payload holds the deterministic UTF-8 JSON object for ContextName.
	// Leave empty when the user has no personal data in ContextName.
	Payload json.RawMessage
}

// UserDataExportCollector is the focused consumer-side Go interface decoupling
// [GdprService] from Phase 2 (character-registry, chat-service) and Phase 4
// (gamification-service, stats-aggregator) microservices when assembling
// federated GDPR Art. 15 / Art. 20 portable JSON exports (ADR-0025 §3.3).
//
// In Phase 1, user-admin natively collects the authoritative user_admin
// context and evaluates any registered collectors via bounded parallel fan-out.
// Phase 2 and Phase 4 register gRPC client adapters in cmd/user-admin without
// modifying GdprService business logic.
type UserDataExportCollector interface {
	// ContextName returns the canonical bounded-context key emitted in
	// included_contexts and the federated export's contexts map.
	ContextName() string

	// CollectUserData fetches the data subject's sanitized JSON section from
	// the remote bounded context, strictly excluding secrets and third-party PII.
	CollectUserData(ctx context.Context, req UserDataExportContextRequest) (UserDataExportSection, error)
}
