// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"errors"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
)

func TestTransferEnumsAndLineageHelpers(t *testing.T) {
	t.Parallel()

	for _, tt := range []TransferType{TransferTypeGift, TransferTypeRequest} {
		if !tt.Valid() {
			t.Fatalf("expected valid TransferType %q", tt)
		}
	}
	if TransferType("BAD").Valid() {
		t.Fatal("expected invalid TransferType rejected")
	}

	for _, sc := range []TransferScope{TransferScopeInGroup, TransferScopeOutsideGroup} {
		if !sc.Valid() {
			t.Fatalf("expected valid TransferScope %q", sc)
		}
	}
	if TransferScope("BAD").Valid() {
		t.Fatal("expected invalid TransferScope rejected")
	}

	for _, st := range []TransferStatus{
		TransferStatusPending, TransferStatusCompleted, TransferStatusReverted,
		TransferStatusDeclined, TransferStatusCancelled, TransferStatusExpired,
	} {
		if !st.Valid() {
			t.Fatalf("expected valid TransferStatus %q", st)
		}
	}
	if TransferStatus("UNKNOWN").Valid() {
		t.Fatal("expected invalid TransferStatus rejected")
	}

	for _, cr := range []TransferCancellationReason{
		TransferCancelInitiatorWithdrawn, TransferCancelGroupEnded,
		TransferCancelContextChanged, TransferCancelUserInactive,
		TransferCancelGMReversalSuperseded,
	} {
		if !cr.valid() {
			t.Fatalf("expected valid cancellation reason %q", cr)
		}
	}
	if TransferCancellationReason("OTHER").valid() {
		t.Fatal("expected invalid cancellation reason rejected")
	}

	anc, desc, nodes, err := NormalizeLineageBounds(0, 0, 0)
	if err != nil || anc != defaultLineageDepth || desc != defaultLineageDepth || nodes != defaultLineageMaxNodes {
		t.Fatalf("unexpected default lineage bounds (%d,%d,%d) err=%v", anc, desc, nodes, err)
	}
	anc, desc, nodes, err = NormalizeLineageBounds(25, 19, 999)
	if err != nil || anc != MaxLineageDepth || desc != MaxLineageDepth || nodes != maxLineageMaxNodes {
		t.Fatalf("unexpected clamped lineage bounds (%d,%d,%d) err=%v", anc, desc, nodes, err)
	}
	if _, _, _, negErr := NormalizeLineageBounds(-1, 2, 10); !errors.Is(negErr, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for negative depth, got %v", negErr)
	}

	dob := SimDate{Year: 1995, Month: 4, Day: 12}
	fBool := false
	tBool := true
	if isLineageChildVisible(LifecycleConceived, CreationSourceConception, nil, &fBool, DiscoveryModeRealisticFog) {
		t.Fatal("subclinical CONCEIVED child must be hidden under REALISTIC_FOG")
	}
	if !isLineageChildVisible(LifecycleConceived, CreationSourceConception, nil, &fBool, DiscoveryModeClinicalTransparent) {
		t.Fatal("CONCEIVED child should be visible under CLINICAL_TRANSPARENT")
	}
	if isLineageChildVisible(LifecycleDeceased, CreationSourceConception, nil, &fBool, DiscoveryModeRealisticFog) {
		t.Fatal("unrecognized pre-implantation loss must be hidden under REALISTIC_FOG")
	}
	if !isLineageChildVisible(LifecycleGestating, CreationSourceConception, nil, &tBool, DiscoveryModeRealisticFog) {
		t.Fatal("clinically recognized gestating pregnancy must be visible under REALISTIC_FOG")
	}
	if !isLineageChildVisible(LifecycleAlive, CreationSourceSystemSeed, &dob, nil, DiscoveryModeRealisticFog) {
		t.Fatal("founder character must be visible under REALISTIC_FOG")
	}

	viewerID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	otherID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	charOwned, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	charOther, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	dod := SimDate{Year: 2070, Month: 1, Day: 2}

	ownedNode := ProjectLineageNodeForViewer(viewerID, LineageCharacterRecord{
		ID:                   charOwned,
		OwnerUserID:          &viewerID,
		Name:                 "Alice",
		DateOfBirth:          &dob,
		DateOfDeath:          &dod,
		Gender:               GenderFemale,
		BloodType:            BloodTypeAPos,
		LifecycleState:       LifecycleDeceased,
		LifeSimulationStatus: LifeSimulationStatusCompleted,
		GenerationDepth:      2,
		DirectChildrenCount:  3,
	}, false)
	if ownedNode.Owned == nil || ownedNode.Redacted != nil || !ownedNode.Owned.IsReplayImmutable || ownedNode.Owned.SheetPath != "/sheets/"+charOwned.String() {
		t.Fatalf("unexpected owned projection: %+v", ownedNode)
	}

	redactedNode := ProjectLineageNodeForViewer(viewerID, LineageCharacterRecord{
		ID:                   charOther,
		OwnerUserID:          &otherID,
		Name:                 "Bob",
		DateOfBirth:          &dob,
		DateOfDeath:          &dod,
		Gender:               GenderMale,
		BloodType:            BloodTypeONeg,
		LifecycleState:       LifecycleDeceased,
		LifeSimulationStatus: LifeSimulationStatusCompleted,
		GenerationDepth:      5,
		DirectChildrenCount:  9,
	}, false)
	if redactedNode.Owned != nil || redactedNode.Redacted == nil {
		t.Fatalf("expected non-owned character strictly redacted, got %+v", redactedNode)
	}
	if redactedNode.Redacted.ID != charOther || redactedNode.Redacted.Name != "Bob" || *redactedNode.Redacted.DateOfBirth != dob {
		t.Fatalf("unexpected 3-field redacted projection: %+v", redactedNode.Redacted)
	}

	groupNode := ProjectLineageNodeForViewer(viewerID, LineageCharacterRecord{
		ID:            charOther,
		OwnerUserID:   &otherID,
		Name:          "GroupNPC",
		DateOfBirth:   &dob,
		InTargetGroup: true,
	}, true)
	if groupNode.Owned == nil {
		t.Fatal("expected InTargetGroup node visible in groupScoped supervisory view")
	}
}
