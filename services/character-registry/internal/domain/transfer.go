// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	defaultLineageDepth = 4

	// MaxLineageDepth enforces the hard Concept §2.12 cap on pedigree hops per RPC.
	MaxLineageDepth = 10

	defaultLineageMaxNodes = 250
	maxLineageMaxNodes     = 250

	// DefaultTransferExpiryDuration is the real-world UTC 7-day offer lifetime (Concept §2.11.2).
	DefaultTransferExpiryDuration = 7 * 24 * time.Hour

	// MaxTransferProlongations limits initiator +7d extensions to 3 (max 28d total).
	MaxTransferProlongations = 3
)

// TransferType distinguishes owner-initiated gifts from recipient-initiated requests.
type TransferType string

const (
	// TransferTypeGift indicates the owning Player initiated the transfer offer.
	TransferTypeGift TransferType = "GIFT"
	// TransferTypeRequest indicates a prospective recipient Player requested the character.
	TransferTypeRequest TransferType = "REQUEST"
)

// Valid reports whether t is a supported [TransferType].
func (t TransferType) Valid() bool {
	return t == TransferTypeGift || t == TransferTypeRequest
}

// TransferScope distinguishes transfers inside a non-ARCHIVED Group from off-group transfers.
type TransferScope string

const (
	// TransferScopeInGroup indicates character lives inside non-ARCHIVED Group G.
	TransferScopeInGroup TransferScope = "IN_GROUP"
	// TransferScopeOutsideGroup indicates character is not inside any active Group.
	TransferScopeOutsideGroup TransferScope = "OUTSIDE_GROUP"
)

// Valid reports whether s is a supported [TransferScope].
func (s TransferScope) Valid() bool {
	return s == TransferScopeInGroup || s == TransferScopeOutsideGroup
}

// TransferStatus tracks the asynchronous lifecycle of a character_transfers row.
type TransferStatus string

const (
	// TransferStatusPending indicates an open offer awaiting counterparty acceptance.
	TransferStatusPending TransferStatus = "PENDING"
	// TransferStatusCompleted indicates dual acceptance succeeded and ownership transferred.
	TransferStatusCompleted TransferStatus = "COMPLETED"
	// TransferStatusReverted indicates managing GM of Group G reverted an IN_GROUP transfer.
	TransferStatusReverted TransferStatus = "REVERTED"
	// TransferStatusDeclined indicates the counterparty explicitly declined the offer.
	TransferStatusDeclined TransferStatus = "DECLINED"
	// TransferStatusCancelled indicates initiator withdrawal or stale-context/inactivity closure.
	TransferStatusCancelled TransferStatus = "CANCELLED" //nolint:misspell // PostgreSQL CHECK constraint and Protobuf enum use double-L CANCELLED spelling.
	// TransferStatusExpired indicates the real-world UTC wall-clock passed expires_at.
	TransferStatusExpired TransferStatus = "EXPIRED"
)

// Valid reports whether s is a recognized [TransferStatus].
func (s TransferStatus) Valid() bool {
	switch s {
	case TransferStatusPending, TransferStatusCompleted, TransferStatusReverted,
		TransferStatusDeclined, TransferStatusCancelled, TransferStatusExpired:
		return true
	default:
		return false
	}
}

// TransferCancellationReason classifies why a PENDING transfer transitioned to CANCELED.
type TransferCancellationReason string

const (
	// TransferCancelInitiatorWithdrawn indicates initiator withdrew the open offer.
	TransferCancelInitiatorWithdrawn TransferCancellationReason = "INITIATOR_WITHDRAWN"
	// TransferCancelGroupEnded indicates Group G archived while the IN_GROUP offer was open.
	TransferCancelGroupEnded TransferCancellationReason = "GROUP_ENDED"
	// TransferCancelContextChanged indicates Group participation or ownership changed before acceptance.
	TransferCancelContextChanged TransferCancellationReason = "CONTEXT_CHANGED"
	// TransferCancelUserInactive indicates a party became banned, restricted, or erased.
	TransferCancelUserInactive TransferCancellationReason = "USER_INACTIVE"
	// TransferCancelGMReversalSuperseded indicates an administrative reversal superseded pending state.
	TransferCancelGMReversalSuperseded TransferCancellationReason = "GM_REVERSAL_SUPERSEDED"
)

func (r TransferCancellationReason) valid() bool {
	switch r {
	case TransferCancelInitiatorWithdrawn, TransferCancelGroupEnded,
		TransferCancelContextChanged, TransferCancelUserInactive,
		TransferCancelGMReversalSuperseded:
		return true
	default:
		return false
	}
}

// TransferFilterScope selects which transfers to list in ListTransfers.
type TransferFilterScope string

const (
	// TransferFilterInbox lists open/historical transfers addressed to actor as counterparty.
	TransferFilterInbox TransferFilterScope = "INBOX"
	// TransferFilterOutbox lists transfers initiated by actor.
	TransferFilterOutbox TransferFilterScope = "OUTBOX"
	// TransferFilterAllUser lists all transfers involving actor as from_user_id or to_user_id.
	TransferFilterAllUser TransferFilterScope = "ALL_USER"
	// TransferFilterGroupGM lists all IN_GROUP transfers inside group_id for its managing GM.
	TransferFilterGroupGM TransferFilterScope = "GROUP_GM"
)

// CharacterTransfer represents a canonical character_registry.character_transfers record.
type CharacterTransfer struct {
	ExpiresAt          time.Time
	CreatedAt          time.Time
	ID                 uuid.UUID
	CharacterID        uuid.UUID
	FromUserID         uuid.UUID
	ToUserID           uuid.UUID
	InitiatorUserID    uuid.UUID
	CharacterName      string
	TransferType       TransferType
	TransferScope      TransferScope
	Status             TransferStatus
	CancellationReason TransferCancellationReason
	ReversionReason    string
	Note               string
	ServiceVersion     string
	GroupID            *uuid.UUID
	FromUserAcceptedAt *time.Time
	ToUserAcceptedAt   *time.Time
	LastProlongedAt    *time.Time
	CompletedAt        *time.Time
	IrreversibleAt     *time.Time
	RevertedByGMID     *uuid.UUID
	RevertedAt         *time.Time
	ProlongationCount  int32
	IsReversible       bool
}

// SealGroupTransfersResult reports how many IN_GROUP transfers were sealed or
// canceled when Group G transitioned to ARCHIVED.
type SealGroupTransfersResult struct {
	SealedTransferCount   int32
	CancelledPendingCount int32
}

// ParentRole identifies biological maternal or paternal edges in character_parents.
type ParentRole string

const (
	// ParentRoleMother identifies the biological female parent edge.
	ParentRoleMother ParentRole = "MOTHER"
	// ParentRoleFather identifies the biological male parent edge.
	ParentRoleFather ParentRole = "FATHER"
)

// LineageBranchDirection selects upward ancestor or downward descendant expansion.
type LineageBranchDirection string

const (
	// LineageDirectionAncestors expands upward parentage.
	LineageDirectionAncestors LineageBranchDirection = "ANCESTORS"
	// LineageDirectionDescendants expands downward offspring.
	LineageDirectionDescendants LineageBranchDirection = "DESCENDANTS"
)

// OwnedLineageNode carries rich clickable metadata strictly when
// character.owner_user_id == viewer_user_id (or authorized Group G supervisory view).
type OwnedLineageNode struct {
	ID                   uuid.UUID
	Name                 string
	DateOfBirth          *SimDate
	DateOfDeath          *SimDate
	Gender               Gender
	BloodType            BloodType
	LifecycleState       LifecycleState
	LifeSimulationStatus LifeSimulationStatus
	GenerationDepth      int32
	DirectChildrenCount  int32
	TwinCohortID         *uuid.UUID
	OriginGroupID        *uuid.UUID
	IsReplayImmutable    bool
	SheetPath            string
	LineagePath          string
	PortraitPath         string
}

// RedactedLineageNode structurally limits non-owned relative references to
// strictly three fields (ID, Name, DateOfBirth) per Concept §2.12.2.
type RedactedLineageNode struct {
	ID          uuid.UUID
	Name        string
	DateOfBirth *SimDate
}

// LineageNode carries mutually exclusive owned vs. 3-field redacted projection.
type LineageNode struct {
	Owned    *OwnedLineageNode
	Redacted *RedactedLineageNode
}

// LineageEdge represents a directed biological parent-to-child edge in the
// deduplicated pedigree DAG.
type LineageEdge struct {
	ParentID         uuid.UUID
	ChildID          uuid.UUID
	Role             ParentRole
	IsTwinCohortEdge bool
}

// ChildWithCoparent pairs a biological child with its co-parent reference,
// each strictly projected via [LineageNode] ownership/redaction rules.
type ChildWithCoparent struct {
	Child        LineageNode
	Coparent     *LineageNode
	TwinCohortID *uuid.UUID
}

// LineageTreeResult holds the bounded deduplicated DAG output for GetCharacterLineageTree.
type LineageTreeResult struct {
	FocalNode          OwnedLineageNode
	Nodes              []LineageNode
	Edges              []LineageEdge
	HasMoreAncestors   bool
	HasMoreDescendants bool
	GenerationDepth    int32
}

// GroupLineageTreeResult holds the bounded Group-scoped DAG output for GetGroupLineageTree.
type GroupLineageTreeResult struct {
	GroupID uuid.UUID
	Nodes   []LineageNode
	Edges   []LineageEdge
	HasMore bool
}

// ExpandLineageBranchResult holds newly expanded redacted-safe nodes and edges.
type ExpandLineageBranchResult struct {
	Nodes   []LineageNode
	Edges   []LineageEdge
	HasMore bool
}

// LineageCharacterRecord captures repository character fields prior to
// authoritative viewer-scoped projection into [LineageNode].
type LineageCharacterRecord struct {
	ID                   uuid.UUID
	OwnerUserID          *uuid.UUID
	OriginGroupID        *uuid.UUID
	Name                 string
	DateOfBirth          *SimDate
	DateOfDeath          *SimDate
	Gender               Gender
	BloodType            BloodType
	LifecycleState       LifecycleState
	LifeSimulationStatus LifeSimulationStatus
	GenerationDepth      int32
	DirectChildrenCount  int32
	TwinCohortID         *uuid.UUID
	InTargetGroup        bool
}

// NormalizeLineageBounds validates and server-clamps requested lineage depths
// (<= 10) and node budgets (<= 250) per Concept §2.12.1.
func NormalizeLineageBounds(ancestorDepth, descendantDepth, maxNodes int) (ancDepth, descDepth, nodeCap int, err error) {
	if ancestorDepth < 0 || descendantDepth < 0 || maxNodes < 0 {
		return 0, 0, 0, fmt.Errorf("%w: lineage depths and max_nodes must be >= 0", ErrInvalidArgument)
	}
	ancDepth = ancestorDepth
	if ancDepth == 0 {
		ancDepth = defaultLineageDepth
	}
	if ancDepth > MaxLineageDepth {
		ancDepth = MaxLineageDepth
	}

	descDepth = descendantDepth
	if descDepth == 0 {
		descDepth = defaultLineageDepth
	}
	if descDepth > MaxLineageDepth {
		descDepth = MaxLineageDepth
	}

	nodeCap = maxNodes
	if nodeCap == 0 {
		nodeCap = defaultLineageMaxNodes
	}
	if nodeCap > maxLineageMaxNodes {
		nodeCap = maxLineageMaxNodes
	}
	return ancDepth, descDepth, nodeCap, nil
}

func isLineageChildVisible(
	lifecycle LifecycleState,
	source CreationSource,
	dob *SimDate,
	pregClinicallyRecognized *bool,
	mode DiscoveryMode,
) bool {
	if mode == DiscoveryModeClinicalTransparent {
		return true
	}
	if lifecycle == LifecycleConceived {
		return false
	}
	if source != CreationSourceConception {
		return true
	}
	if pregClinicallyRecognized != nil {
		return *pregClinicallyRecognized
	}
	return dob != nil || lifecycle == LifecycleGestating
}

// ProjectLineageNodeForViewer authoritatively projects rec into an
// [OwnedLineageNode] strictly when owned by viewerUserID (or participating in
// an authorized Group supervisory view when groupScoped is true) and otherwise
// strips every attribute except (ID, Name, DateOfBirth) inside
// [RedactedLineageNode].
func ProjectLineageNodeForViewer(viewerUserID uuid.UUID, rec LineageCharacterRecord, groupScoped bool) LineageNode {
	owned := rec.OwnerUserID != nil && *rec.OwnerUserID == viewerUserID
	if owned || (groupScoped && rec.InTargetGroup) {
		idStr := rec.ID.String()
		return LineageNode{
			Owned: &OwnedLineageNode{
				ID:                   rec.ID,
				Name:                 rec.Name,
				DateOfBirth:          rec.DateOfBirth,
				DateOfDeath:          rec.DateOfDeath,
				Gender:               rec.Gender,
				BloodType:            rec.BloodType,
				LifecycleState:       rec.LifecycleState,
				LifeSimulationStatus: rec.LifeSimulationStatus,
				GenerationDepth:      rec.GenerationDepth,
				DirectChildrenCount:  rec.DirectChildrenCount,
				TwinCohortID:         rec.TwinCohortID,
				OriginGroupID:        rec.OriginGroupID,
				IsReplayImmutable:    rec.LifeSimulationStatus == LifeSimulationStatusCompleted,
				SheetPath:            "/sheets/" + idStr,
				LineagePath:          "/sheets/" + idStr + "/lineage",
				PortraitPath:         "/portraits/" + idStr,
			},
		}
	}
	return LineageNode{
		Redacted: &RedactedLineageNode{
			ID:          rec.ID,
			Name:        rec.Name,
			DateOfBirth: rec.DateOfBirth,
		},
	}
}
