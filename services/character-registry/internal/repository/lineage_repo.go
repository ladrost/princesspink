// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

// GetCharacterLineageTreeParams configures bounded DAG lineage traversal for an
// owned focal character (Concept §2.12).
type GetCharacterLineageTreeParams struct {
	ViewerUserID     uuid.UUID
	FocalCharacterID uuid.UUID
	AncestorDepth    int
	DescendantDepth  int
	IncludeSiblings  bool
	MaxNodes         int
	DiscoveryMode    domain.DiscoveryMode
}

// GetGroupLineageTreeParams configures a managing GM's bounded supervisory
// lineage traversal scoped to GroupID.
type GetGroupLineageTreeParams struct {
	ViewerUserID     uuid.UUID
	GroupID          uuid.UUID
	FocalCharacterID *uuid.UUID
	MaxDepth         int
	MaxNodes         int
}

// ExpandLineageBranchParams configures progressive ancestor or descendant
// expansion from an owned frontier node within focal_character_id's tree.
type ExpandLineageBranchParams struct {
	ViewerUserID      uuid.UUID
	FocalCharacterID  uuid.UUID
	AnchorCharacterID uuid.UUID
	Direction         domain.LineageBranchDirection
	AdditionalDepth   int
	MaxNodes          int
	DiscoveryMode     domain.DiscoveryMode
}

// ListCharacterChildrenParams configures cursor-paginated direct child and
// co-parent queries for an owned parent character.
type ListCharacterChildrenParams struct {
	ViewerUserID      uuid.UUID
	ParentCharacterID uuid.UUID
	DiscoveryMode     domain.DiscoveryMode
	Cursor            string
	PageSize          int
}

type depthHit struct {
	id       uuid.UUID
	minDepth int
}

type rawLineageMeta struct {
	id             uuid.UUID
	ownerUserID    *uuid.UUID
	originGroupID  *uuid.UUID
	nameEnc        []byte
	gender         domain.Gender
	bloodType      domain.BloodType
	lifecycleState domain.LifecycleState
	lifeSimStatus  domain.LifeSimulationStatus
	dob            *domain.SimDate
	dod            *domain.SimDate
	twinCohortID   *uuid.UUID
	inTargetGroup  bool
}

// GetCharacterLineageTree executes bounded PostgreSQL 19+ WITH RECURSIVE ... CYCLE
// upward ancestor, downward visible descendant (+ 1-hop co-parent), and optional
// 1-hop sibling traversal centered on an owned focal character, projecting every
// non-owned relative strictly into 3-field RedactedLineageNode (Concept §2.12).
func (r *RegistryRepo) GetCharacterLineageTree(
	ctx context.Context,
	p GetCharacterLineageTreeParams,
) (domain.LineageTreeResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.LineageTreeResult{}, err
	}

	var out domain.LineageTreeResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		focalIdent, err := r.loadCharacterIdentityTx(txCtx, tx, p.FocalCharacterID, false)
		if err != nil {
			return err
		}
		if focalIdent.OwnerUserID == nil || *focalIdent.OwnerUserID != p.ViewerUserID {
			return fmt.Errorf("%w: caller does not own focal character %s", domain.ErrPermissionDenied, p.FocalCharacterID)
		}

		ancHits, err := queryAncestorsWithCycle(txCtx, tx, p.FocalCharacterID, p.AncestorDepth+1)
		if err != nil {
			return err
		}
		descHits, err := queryVisibleDescendantsWithCycle(txCtx, tx, p.FocalCharacterID, p.DescendantDepth+1, p.DiscoveryMode)
		if err != nil {
			return err
		}

		var siblingIDs []uuid.UUID
		if p.IncludeSiblings {
			siblingIDs, err = queryVisibleSiblings(txCtx, tx, p.FocalCharacterID, p.DiscoveryMode)
			if err != nil {
				return err
			}
		}

		relativesBudget := max(0, p.MaxNodes-1)
		sel := selectLineageRelatives(ancHits, descHits, siblingIDs, p.AncestorDepth, p.DescendantDepth, relativesBudget)

		if len(sel.descendantIDs) > 0 {
			coParents, cpErr := queryImmediateCoparents(txCtx, tx, p.FocalCharacterID, sel.descendantIDs)
			if cpErr != nil {
				return cpErr
			}
			for _, cpID := range coParents {
				if len(sel.included) >= relativesBudget {
					break
				}
				sel.addRelative(cpID)
			}
		}

		allIDs := make([]uuid.UUID, 0, 1+len(sel.included))
		allIDs = append(allIDs, p.FocalCharacterID)
		allIDs = append(allIDs, sel.ordered...)

		records, err := r.loadAndProjectLineageRecords(txCtx, tx, allIDs, p.ViewerUserID, nil, p.DiscoveryMode, false)
		if err != nil {
			return err
		}
		focalNode := records[p.FocalCharacterID]
		if focalNode.Owned == nil {
			return fmt.Errorf("%w: focal character %s ownership lost during projection", domain.ErrPermissionDenied, p.FocalCharacterID)
		}

		nodes := make([]domain.LineageNode, 0, len(sel.ordered))
		for _, rid := range sel.ordered {
			if n, ok := records[rid]; ok {
				nodes = append(nodes, n)
			}
		}
		edges, err := queryLineageEdgesAmong(txCtx, tx, allIDs, p.DiscoveryMode)
		if err != nil {
			return err
		}

		out = domain.LineageTreeResult{
			FocalNode:          *focalNode.Owned,
			Nodes:              nodes,
			Edges:              edges,
			HasMoreAncestors:   sel.hasMoreAncestors,
			HasMoreDescendants: sel.hasMoreDescendants,
			GenerationDepth:    focalNode.Owned.GenerationDepth,
		}
		return nil
	})
	return out, err
}

// ExpandLineageBranch progressively loads deeper ancestors or descendants from
// an owned anchor character within focal_character_id's pedigree (<= 10 total depth).
func (r *RegistryRepo) ExpandLineageBranch(
	ctx context.Context,
	p ExpandLineageBranchParams,
) (domain.ExpandLineageBranchResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.ExpandLineageBranchResult{}, err
	}

	var out domain.ExpandLineageBranchResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		focalIdent, err := r.loadCharacterIdentityTx(txCtx, tx, p.FocalCharacterID, false)
		if err != nil {
			return err
		}
		if focalIdent.OwnerUserID == nil || *focalIdent.OwnerUserID != p.ViewerUserID {
			return fmt.Errorf("%w: caller does not own focal character %s", domain.ErrPermissionDenied, p.FocalCharacterID)
		}
		anchorIdent, err := r.loadCharacterIdentityTx(txCtx, tx, p.AnchorCharacterID, false)
		if err != nil {
			return err
		}
		if anchorIdent.OwnerUserID == nil || *anchorIdent.OwnerUserID != p.ViewerUserID {
			return fmt.Errorf("%w: caller does not own anchor character %s", domain.ErrPermissionDenied, p.AnchorCharacterID)
		}

		anchorDistance, err := resolveAnchorDistance(txCtx, tx, p.FocalCharacterID, p.AnchorCharacterID, p.Direction, p.DiscoveryMode)
		if err != nil {
			return err
		}
		remaining := max(0, domain.MaxLineageDepth-anchorDistance)
		effectiveDepth := min(p.AdditionalDepth, remaining)
		if effectiveDepth <= 0 {
			return nil
		}

		var hits []depthHit
		switch p.Direction {
		case domain.LineageDirectionAncestors:
			hits, err = queryAncestorsWithCycle(txCtx, tx, p.AnchorCharacterID, effectiveDepth+1)
		case domain.LineageDirectionDescendants:
			hits, err = queryVisibleDescendantsWithCycle(txCtx, tx, p.AnchorCharacterID, effectiveDepth+1, p.DiscoveryMode)
		default:
			return fmt.Errorf("%w: invalid lineage branch direction %q", domain.ErrInvalidArgument, p.Direction)
		}
		if err != nil {
			return err
		}

		var (
			includedSet   = make(map[uuid.UUID]struct{})
			ordered       []uuid.UUID
			descendantIDs []uuid.UUID
			hasMore       bool
		)
		for _, h := range hits {
			if h.minDepth > effectiveDepth {
				if anchorDistance+effectiveDepth < domain.MaxLineageDepth {
					hasMore = true
				}
				continue
			}
			if len(ordered) >= p.MaxNodes {
				hasMore = true
				break
			}
			includedSet[h.id] = struct{}{}
			ordered = append(ordered, h.id)
			if p.Direction == domain.LineageDirectionDescendants {
				descendantIDs = append(descendantIDs, h.id)
			}
		}

		if p.Direction == domain.LineageDirectionDescendants && len(descendantIDs) > 0 {
			coParents, cpErr := queryImmediateCoparents(txCtx, tx, p.AnchorCharacterID, descendantIDs)
			if cpErr != nil {
				return cpErr
			}
			for _, cpID := range coParents {
				if len(ordered) >= p.MaxNodes {
					break
				}
				if _, exists := includedSet[cpID]; !exists && cpID != p.AnchorCharacterID {
					includedSet[cpID] = struct{}{}
					ordered = append(ordered, cpID)
				}
			}
		}

		if len(ordered) == 0 {
			out = domain.ExpandLineageBranchResult{HasMore: hasMore}
			return nil
		}

		records, err := r.loadAndProjectLineageRecords(txCtx, tx, ordered, p.ViewerUserID, nil, p.DiscoveryMode, false)
		if err != nil {
			return err
		}
		nodes := make([]domain.LineageNode, 0, len(ordered))
		for _, id := range ordered {
			if n, ok := records[id]; ok {
				nodes = append(nodes, n)
			}
		}

		edgeVertices := make([]uuid.UUID, 0, 1+len(ordered))
		edgeVertices = append(edgeVertices, p.AnchorCharacterID)
		edgeVertices = append(edgeVertices, ordered...)
		edges, err := queryLineageEdgesAmong(txCtx, tx, edgeVertices, p.DiscoveryMode)
		if err != nil {
			return err
		}

		out = domain.ExpandLineageBranchResult{
			Nodes:   nodes,
			Edges:   edges,
			HasMore: hasMore,
		}
		return nil
	})
	return out, err
}

// GetGroupLineageTree returns a managing GM's bounded Group-scoped lineage DAG,
// strictly redacting external non-Group non-owned relatives to 3-field
// RedactedLineageNode (Concept §2.12.4).
func (r *RegistryRepo) GetGroupLineageTree(
	ctx context.Context,
	p GetGroupLineageTreeParams,
) (domain.GroupLineageTreeResult, error) {
	if err := r.ensureReady(); err != nil {
		return domain.GroupLineageTreeResult{}, err
	}

	var out domain.GroupLineageTreeResult
	err := withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var (
			selectedIDs []uuid.UUID
			hasMore     bool
		)
		if p.FocalCharacterID != nil {
			focalID := *p.FocalCharacterID
			focalIdent, err := r.loadCharacterIdentityTx(txCtx, tx, focalID, false)
			if err != nil {
				return err
			}
			inGroup, err := isCharacterInGroup(txCtx, tx, p.GroupID, focalID, focalIdent.OriginGroupID)
			if err != nil {
				return err
			}
			isGMOwned := focalIdent.OwnerUserID != nil && *focalIdent.OwnerUserID == p.ViewerUserID
			if !inGroup && !isGMOwned {
				return fmt.Errorf("%w: focal character %s does not belong to group %s", domain.ErrPermissionDenied, focalID, p.GroupID)
			}

			ancHits, err := queryAncestorsWithCycle(txCtx, tx, focalID, p.MaxDepth+1)
			if err != nil {
				return err
			}
			descHits, err := queryVisibleDescendantsWithCycle(txCtx, tx, focalID, p.MaxDepth+1, domain.DiscoveryModeClinicalTransparent)
			if err != nil {
				return err
			}
			sel := selectLineageRelatives(ancHits, descHits, nil, p.MaxDepth, p.MaxDepth, max(0, p.MaxNodes-1))
			if len(sel.descendantIDs) > 0 {
				coParents, cpErr := queryImmediateCoparents(txCtx, tx, focalID, sel.descendantIDs)
				if cpErr != nil {
					return cpErr
				}
				for _, cpID := range coParents {
					if len(sel.included) >= max(0, p.MaxNodes-1) {
						break
					}
					sel.addRelative(cpID)
				}
			}
			selectedIDs = append(selectedIDs, focalID)
			selectedIDs = append(selectedIDs, sel.ordered...)
			hasMore = sel.hasMoreAncestors || sel.hasMoreDescendants
		} else {
			groupSeeds, seedMore, err := queryGroupSeedCharacters(txCtx, tx, p.GroupID, p.MaxNodes)
			if err != nil {
				return err
			}
			hasMore = seedMore
			seen := make(map[uuid.UUID]struct{}, len(groupSeeds))
			for _, id := range groupSeeds {
				seen[id] = struct{}{}
				selectedIDs = append(selectedIDs, id)
			}
			if len(groupSeeds) > 0 && len(selectedIDs) < p.MaxNodes {
				// Include immediate biological parents of Group characters (redacted if external).
				rows, pErr := tx.Query(txCtx, `
					SELECT DISTINCT cp.parent_character_id
					FROM character_registry.character_parents cp
					WHERE cp.child_character_id = ANY($1)
					ORDER BY cp.parent_character_id ASC
				`, groupSeeds)
				if pErr != nil {
					return fmt.Errorf("query immediate parents for group lineage: %w", mapPGError(pErr))
				}
				for rows.Next() {
					var pid uuid.UUID
					if scanErr := rows.Scan(&pid); scanErr != nil {
						rows.Close()
						return fmt.Errorf("scan immediate group parent: %w", scanErr)
					}
					if _, ok := seen[pid]; !ok {
						if len(selectedIDs) >= p.MaxNodes {
							hasMore = true
							break
						}
						seen[pid] = struct{}{}
						selectedIDs = append(selectedIDs, pid)
					}
				}
				if rErr := rows.Err(); rErr != nil {
					rows.Close()
					return rErr
				}
				rows.Close()
			}
		}

		records, err := r.loadAndProjectLineageRecords(txCtx, tx, selectedIDs, p.ViewerUserID, &p.GroupID, domain.DiscoveryModeClinicalTransparent, true)
		if err != nil {
			return err
		}
		nodes := make([]domain.LineageNode, 0, len(selectedIDs))
		for _, id := range selectedIDs {
			if n, ok := records[id]; ok {
				nodes = append(nodes, n)
			}
		}
		edges, err := queryLineageEdgesAmong(txCtx, tx, selectedIDs, domain.DiscoveryModeClinicalTransparent)
		if err != nil {
			return err
		}

		out = domain.GroupLineageTreeResult{
			GroupID: p.GroupID,
			Nodes:   nodes,
			Edges:   edges,
			HasMore: hasMore,
		}
		return nil
	})
	return out, err
}

// ListCharacterChildren lists cursor-paginated direct biological children and
// immediate co-parents for an owned parent character under discovery_mode.
func (r *RegistryRepo) ListCharacterChildren(
	ctx context.Context,
	p ListCharacterChildrenParams,
) ([]domain.ChildWithCoparent, string, bool, error) {
	cursorUUID, normalizedSize, err := r.preparePagination(p.Cursor, p.PageSize)
	if err != nil {
		return nil, "", false, err
	}

	var (
		items      []domain.ChildWithCoparent
		nextCursor string
		hasMore    bool
	)

	err = withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		parentIdent, idErr := r.loadCharacterIdentityTx(txCtx, tx, p.ParentCharacterID, false)
		if idErr != nil {
			return idErr
		}
		if parentIdent.OwnerUserID == nil || *parentIdent.OwnerUserID != p.ViewerUserID {
			return fmt.Errorf("%w: caller does not own parent character %s", domain.ErrPermissionDenied, p.ParentCharacterID)
		}

		const childListSQL = `
			SELECT c.id, p.gestation_cohort_id
			FROM character_registry.character_parents cp
			JOIN character_registry.characters c ON c.id = cp.child_character_id
			LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
			WHERE cp.parent_character_id = $1
			  AND ($2::uuid IS NULL OR c.id > $2)
			  AND (
				$3 = 'CLINICAL_TRANSPARENT'
				OR (
					c.lifecycle_state <> 'CONCEIVED'
					AND (
						c.creation_source <> 'CONCEPTION'
						OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
					)
				)
			  )
			ORDER BY c.id ASC
			LIMIT $4
		`
		rows, qErr := tx.Query(txCtx, childListSQL, p.ParentCharacterID, cursorUUID, string(p.DiscoveryMode), normalizedSize+1)
		if qErr != nil {
			return fmt.Errorf("list character children: %w", mapPGError(qErr))
		}
		type childRow struct {
			id     uuid.UUID
			cohort *uuid.UUID
		}
		var pageRows []childRow
		for rows.Next() {
			var cr childRow
			if scanErr := rows.Scan(&cr.id, &cr.cohort); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan child row: %w", scanErr)
			}
			pageRows = append(pageRows, cr)
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()

		if len(pageRows) > normalizedSize {
			hasMore = true
			pageRows = pageRows[:normalizedSize]
		}
		if len(pageRows) == 0 {
			return nil
		}
		if hasMore {
			nextCursor = pageRows[len(pageRows)-1].id.String()
		}

		childIDs := make([]uuid.UUID, 0, len(pageRows))
		for _, cr := range pageRows {
			childIDs = append(childIDs, cr.id)
		}

		coParentMap, cpErr := queryCoparentMap(txCtx, tx, p.ParentCharacterID, childIDs)
		if cpErr != nil {
			return cpErr
		}

		fetchSet := make(map[uuid.UUID]struct{}, len(childIDs)*2)
		fetchIDs := make([]uuid.UUID, 0, len(childIDs)*2)
		for _, cid := range childIDs {
			fetchSet[cid] = struct{}{}
			fetchIDs = append(fetchIDs, cid)
			if cpID, ok := coParentMap[cid]; ok {
				if _, seen := fetchSet[cpID]; !seen {
					fetchSet[cpID] = struct{}{}
					fetchIDs = append(fetchIDs, cpID)
				}
			}
		}

		records, recErr := r.loadAndProjectLineageRecords(txCtx, tx, fetchIDs, p.ViewerUserID, nil, p.DiscoveryMode, false)
		if recErr != nil {
			return recErr
		}

		items = make([]domain.ChildWithCoparent, 0, len(pageRows))
		for _, cr := range pageRows {
			childNode, ok := records[cr.id]
			if !ok {
				continue
			}
			var cpNode *domain.LineageNode
			if cpID, hasCP := coParentMap[cr.id]; hasCP {
				if projected, cpOK := records[cpID]; cpOK {
					cpCopy := projected
					cpNode = &cpCopy
				}
			}
			items = append(items, domain.ChildWithCoparent{
				Child:        childNode,
				Coparent:     cpNode,
				TwinCohortID: cr.cohort,
			})
		}
		return nil
	})
	return items, nextCursor, hasMore, err
}

// ListPlayerLineageRoots returns cursor-paginated owned characters whose
// biological parents are not owned by ownerUserID, anchoring dynasty views on
// /sheets/lineage.
func (r *RegistryRepo) ListPlayerLineageRoots(
	ctx context.Context,
	ownerUserID uuid.UUID,
	cursor string,
	pageSize int,
) ([]domain.OwnedLineageNode, string, bool, error) {
	cursorUUID, normalizedSize, err := r.preparePagination(cursor, pageSize)
	if err != nil {
		return nil, "", false, err
	}

	var (
		roots      []domain.OwnedLineageNode
		nextCursor string
		hasMore    bool
	)

	err = withTx(ctx, r.pool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		const rootsSQL = `
			SELECT c.id
			FROM character_registry.characters c
			WHERE c.owner_user_id = $1
			  AND ($2::uuid IS NULL OR c.id > $2)
			  AND NOT EXISTS (
				SELECT 1
				FROM character_registry.character_parents cp
				JOIN character_registry.characters p ON p.id = cp.parent_character_id
				WHERE cp.child_character_id = c.id
				  AND p.owner_user_id = $1
			  )
			ORDER BY c.id ASC
			LIMIT $3
		`
		rows, qErr := tx.Query(txCtx, rootsSQL, ownerUserID, cursorUUID, normalizedSize+1)
		if qErr != nil {
			return fmt.Errorf("list player lineage roots: %w", mapPGError(qErr))
		}
		var rootIDs []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if scanErr := rows.Scan(&id); scanErr != nil {
				rows.Close()
				return fmt.Errorf("scan lineage root id: %w", scanErr)
			}
			rootIDs = append(rootIDs, id)
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()

		if len(rootIDs) > normalizedSize {
			hasMore = true
			rootIDs = rootIDs[:normalizedSize]
		}
		if len(rootIDs) == 0 {
			return nil
		}
		if hasMore {
			nextCursor = rootIDs[len(rootIDs)-1].String()
		}

		records, recErr := r.loadAndProjectLineageRecords(txCtx, tx, rootIDs, ownerUserID, nil, domain.DiscoveryModeRealisticFog, false)
		if recErr != nil {
			return recErr
		}
		roots = make([]domain.OwnedLineageNode, 0, len(rootIDs))
		for _, id := range rootIDs {
			if n, ok := records[id]; ok && n.Owned != nil {
				roots = append(roots, *n.Owned)
			}
		}
		return nil
	})
	return roots, nextCursor, hasMore, err
}

func queryAncestorsWithCycle(ctx context.Context, db DBTX, rootID uuid.UUID, maxHops int) ([]depthHit, error) {
	if maxHops <= 0 {
		return nil, nil
	}
	const ancSQL = `
		WITH RECURSIVE anc (node_id, depth) AS (
			SELECT cp.parent_character_id, 1
			FROM character_registry.character_parents cp
			WHERE cp.child_character_id = $1
			  AND $2 >= 1
			UNION ALL
			SELECT cp.parent_character_id, a.depth + 1
			FROM anc a
			JOIN character_registry.character_parents cp ON cp.child_character_id = a.node_id
			WHERE a.depth < $2
		) CYCLE node_id SET is_cycle USING path
		SELECT node_id, MIN(depth)::int AS min_depth
		FROM anc
		WHERE NOT is_cycle
		  AND node_id <> $1
		GROUP BY node_id
		ORDER BY min_depth ASC, node_id ASC
	`
	rows, err := db.Query(ctx, ancSQL, rootID, maxHops)
	if err != nil {
		return nil, fmt.Errorf("query pedigree ancestors: %w", mapPGError(err))
	}
	defer rows.Close()
	return collectDepthHits(rows)
}

func queryVisibleDescendantsWithCycle(
	ctx context.Context,
	db DBTX,
	rootID uuid.UUID,
	maxHops int,
	mode domain.DiscoveryMode,
) ([]depthHit, error) {
	if maxHops <= 0 {
		return nil, nil
	}
	const descSQL = `
		WITH RECURSIVE desc_tree (node_id, depth) AS (
			SELECT cp.child_character_id, 1
			FROM character_registry.character_parents cp
			JOIN character_registry.characters c ON c.id = cp.child_character_id
			LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
			WHERE cp.parent_character_id = $1
			  AND $2 >= 1
			  AND (
				$3 = 'CLINICAL_TRANSPARENT'
				OR (
					c.lifecycle_state <> 'CONCEIVED'
					AND (
						c.creation_source <> 'CONCEPTION'
						OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
					)
				)
			  )
			UNION ALL
			SELECT cp.child_character_id, d.depth + 1
			FROM desc_tree d
			JOIN character_registry.character_parents cp ON cp.parent_character_id = d.node_id
			JOIN character_registry.characters c ON c.id = cp.child_character_id
			LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
			WHERE d.depth < $2
			  AND (
				$3 = 'CLINICAL_TRANSPARENT'
				OR (
					c.lifecycle_state <> 'CONCEIVED'
					AND (
						c.creation_source <> 'CONCEPTION'
						OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
					)
				)
			  )
		) CYCLE node_id SET is_cycle USING path
		SELECT node_id, MIN(depth)::int AS min_depth
		FROM desc_tree
		WHERE NOT is_cycle
		  AND node_id <> $1
		GROUP BY node_id
		ORDER BY min_depth ASC, node_id ASC
	`
	rows, err := db.Query(ctx, descSQL, rootID, maxHops, string(mode))
	if err != nil {
		return nil, fmt.Errorf("query pedigree descendants: %w", mapPGError(err))
	}
	defer rows.Close()
	return collectDepthHits(rows)
}

func collectDepthHits(rows pgx.Rows) ([]depthHit, error) {
	var hits []depthHit
	for rows.Next() {
		var h depthHit
		if err := rows.Scan(&h.id, &h.minDepth); err != nil {
			return nil, fmt.Errorf("scan pedigree depth hit: %w", err)
		}
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pedigree depth hits: %w", err)
	}
	return hits, nil
}

func queryVisibleSiblings(
	ctx context.Context,
	db DBTX,
	focalID uuid.UUID,
	mode domain.DiscoveryMode,
) ([]uuid.UUID, error) {
	const sibSQL = `
		SELECT DISTINCT cp2.child_character_id
		FROM character_registry.character_parents cp1
		JOIN character_registry.character_parents cp2
		  ON cp2.parent_character_id = cp1.parent_character_id
		JOIN character_registry.characters c ON c.id = cp2.child_character_id
		LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
		WHERE cp1.child_character_id = $1
		  AND cp2.child_character_id <> $1
		  AND (
			$2 = 'CLINICAL_TRANSPARENT'
			OR (
				c.lifecycle_state <> 'CONCEIVED'
				AND (
					c.creation_source <> 'CONCEPTION'
					OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
				)
			)
		  )
		ORDER BY cp2.child_character_id ASC
	`
	rows, err := db.Query(ctx, sibSQL, focalID, string(mode))
	if err != nil {
		return nil, fmt.Errorf("query visible siblings: %w", mapPGError(err))
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, fmt.Errorf("scan sibling id: %w", scanErr)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func queryImmediateCoparents(
	ctx context.Context,
	db DBTX,
	focalOrAnchorID uuid.UUID,
	descendantIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	if len(descendantIDs) == 0 {
		return nil, nil
	}
	const cpSQL = `
		SELECT DISTINCT cp.parent_character_id
		FROM character_registry.character_parents cp
		WHERE cp.child_character_id = ANY($1)
		  AND cp.parent_character_id <> $2
		ORDER BY cp.parent_character_id ASC
	`
	rows, err := db.Query(ctx, cpSQL, descendantIDs, focalOrAnchorID)
	if err != nil {
		return nil, fmt.Errorf("query immediate co-parents: %w", mapPGError(err))
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, fmt.Errorf("scan co-parent id: %w", scanErr)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func queryCoparentMap(
	ctx context.Context,
	db DBTX,
	knownParentID uuid.UUID,
	childIDs []uuid.UUID,
) (map[uuid.UUID]uuid.UUID, error) {
	out := make(map[uuid.UUID]uuid.UUID, len(childIDs))
	if len(childIDs) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		SELECT child_character_id, parent_character_id
		FROM character_registry.character_parents
		WHERE child_character_id = ANY($1)
		  AND parent_character_id <> $2
	`, childIDs, knownParentID)
	if err != nil {
		return nil, fmt.Errorf("query child co-parents: %w", mapPGError(err))
	}
	defer rows.Close()

	for rows.Next() {
		var cid, pid uuid.UUID
		if scanErr := rows.Scan(&cid, &pid); scanErr != nil {
			return nil, fmt.Errorf("scan child co-parent: %w", scanErr)
		}
		out[cid] = pid
	}
	return out, rows.Err()
}

type selectedRelatives struct {
	included           map[uuid.UUID]struct{}
	ordered            []uuid.UUID
	descendantIDs      []uuid.UUID
	hasMoreAncestors   bool
	hasMoreDescendants bool
}

func (s *selectedRelatives) addRelative(id uuid.UUID) {
	if _, exists := s.included[id]; exists {
		return
	}
	s.included[id] = struct{}{}
	s.ordered = append(s.ordered, id)
}

func selectLineageRelatives(
	ancHits []depthHit,
	descHits []depthHit,
	siblingIDs []uuid.UUID,
	ancDepth int,
	descDepth int,
	budget int,
) *selectedRelatives {
	sel := &selectedRelatives{
		included: make(map[uuid.UUID]struct{}),
	}

	ancByDepth := make(map[int][]uuid.UUID)
	for _, h := range ancHits {
		if h.minDepth > ancDepth {
			sel.hasMoreAncestors = true
			continue
		}
		ancByDepth[h.minDepth] = append(ancByDepth[h.minDepth], h.id)
	}

	descByDepth := make(map[int][]uuid.UUID)
	for _, h := range descHits {
		if h.minDepth > descDepth {
			sel.hasMoreDescendants = true
			continue
		}
		descByDepth[h.minDepth] = append(descByDepth[h.minDepth], h.id)
	}

	maxLayer := max(ancDepth, descDepth)
	for d := 1; d <= maxLayer; d++ {
		if d <= ancDepth {
			for _, id := range ancByDepth[d] {
				if _, exists := sel.included[id]; exists {
					continue
				}
				if len(sel.included) >= budget {
					sel.hasMoreAncestors = true
					break
				}
				sel.addRelative(id)
			}
		}
		if d == 1 {
			for _, sid := range siblingIDs {
				if len(sel.included) >= budget {
					break
				}
				sel.addRelative(sid)
			}
		}
		if d <= descDepth {
			for _, id := range descByDepth[d] {
				if _, exists := sel.included[id]; exists {
					continue
				}
				if len(sel.included) >= budget {
					sel.hasMoreDescendants = true
					break
				}
				sel.addRelative(id)
				sel.descendantIDs = append(sel.descendantIDs, id)
			}
		}
	}
	return sel
}

func resolveAnchorDistance(
	ctx context.Context,
	db DBTX,
	focalID, anchorID uuid.UUID,
	dir domain.LineageBranchDirection,
	mode domain.DiscoveryMode,
) (int, error) {
	if focalID == anchorID {
		return 0, nil
	}
	var (
		hits []depthHit
		err  error
	)
	switch dir {
	case domain.LineageDirectionAncestors:
		hits, err = queryAncestorsWithCycle(ctx, db, focalID, domain.MaxLineageDepth)
	case domain.LineageDirectionDescendants:
		hits, err = queryVisibleDescendantsWithCycle(ctx, db, focalID, domain.MaxLineageDepth, mode)
	default:
		return 0, fmt.Errorf("%w: invalid lineage branch direction %q", domain.ErrInvalidArgument, dir)
	}
	if err != nil {
		return 0, err
	}
	for _, h := range hits {
		if h.id == anchorID {
			return h.minDepth, nil
		}
	}
	return 0, fmt.Errorf("%w: anchor character %s is not reachable along %s from focal character %s", domain.ErrFailedPrecondition, anchorID, dir, focalID)
}

func isCharacterInGroup(ctx context.Context, db DBTX, groupID, charID uuid.UUID, originGroupID *uuid.UUID) (bool, error) {
	if originGroupID != nil && *originGroupID == groupID {
		return true, nil
	}
	var exists bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM character_registry.group_character_participations
			WHERE group_id = $1 AND character_id = $2
		)
	`, groupID, charID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check group lineage participation: %w", mapPGError(err))
	}
	return exists, nil
}

func queryGroupSeedCharacters(ctx context.Context, db DBTX, groupID uuid.UUID, limit int) ([]uuid.UUID, bool, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT c.id
		FROM character_registry.characters c
		LEFT JOIN character_registry.group_character_participations gp
		  ON gp.character_id = c.id AND gp.group_id = $1
		WHERE c.origin_group_id = $1 OR gp.group_id = $1
		ORDER BY c.id ASC
		LIMIT $2
	`, groupID, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("query group lineage seeds: %w", mapPGError(err))
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, false, fmt.Errorf("scan group lineage seed: %w", scanErr)
		}
		ids = append(ids, id)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, false, rErr
	}
	hasMore := false
	if len(ids) > limit {
		hasMore = true
		ids = ids[:limit]
	}
	return ids, hasMore, nil
}

func (r *RegistryRepo) loadAndProjectLineageRecords(
	ctx context.Context,
	tx pgx.Tx,
	ids []uuid.UUID,
	viewerUserID uuid.UUID,
	groupID *uuid.UUID,
	mode domain.DiscoveryMode,
	groupScoped bool,
) (map[uuid.UUID]domain.LineageNode, error) {
	out := make(map[uuid.UUID]domain.LineageNode, len(ids))
	if len(ids) == 0 {
		return out, nil
	}

	const metaSQL = `
		SELECT c.id, c.owner_user_id, c.origin_group_id, c.name_enc, c.gender,
		       c.blood_type, c.lifecycle_state, c.life_simulation_status,
		       c.date_of_birth, c.date_of_death, p.gestation_cohort_id,
		       CASE
		           WHEN $2::uuid IS NOT NULL AND (
		               c.origin_group_id = $2
		               OR EXISTS (
		                   SELECT 1 FROM character_registry.group_character_participations gp
		                   WHERE gp.group_id = $2 AND gp.character_id = c.id
		               )
		           ) THEN true
		           ELSE false
		       END AS in_target_group
		FROM character_registry.characters c
		LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
		WHERE c.id = ANY($1)
	`
	rows, err := tx.Query(ctx, metaSQL, ids, groupID)
	if err != nil {
		return nil, fmt.Errorf("load lineage character metadata: %w", mapPGError(err))
	}

	metas := make([]rawLineageMeta, 0, len(ids))
	var privilegedIDs []uuid.UUID
	for rows.Next() {
		var (
			m          rawLineageMeta
			g, b, l, s string
			dobT, dodT *time.Time
		)
		if scanErr := rows.Scan(
			&m.id, &m.ownerUserID, &m.originGroupID, &m.nameEnc, &g,
			&b, &l, &s, &dobT, &dodT, &m.twinCohortID, &m.inTargetGroup,
		); scanErr != nil {
			rows.Close()
			return nil, fmt.Errorf("scan lineage metadata: %w", scanErr)
		}
		m.gender = domain.Gender(g)
		m.bloodType = domain.BloodType(b)
		m.lifecycleState = domain.LifecycleState(l)
		m.lifeSimStatus = domain.LifeSimulationStatus(s)
		if dobT != nil {
			d := domain.SimDateFromTimeUTC(*dobT)
			m.dob = &d
		}
		if dodT != nil {
			d := domain.SimDateFromTimeUTC(*dodT)
			m.dod = &d
		}
		if (m.ownerUserID != nil && *m.ownerUserID == viewerUserID) || (groupScoped && m.inTargetGroup) {
			privilegedIDs = append(privilegedIDs, m.id)
		}
		metas = append(metas, m)
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return nil, rErr
	}
	rows.Close()

	depths := make(map[uuid.UUID]int32, len(privilegedIDs))
	childCounts := make(map[uuid.UUID]int32, len(privilegedIDs))
	if len(privilegedIDs) > 0 {
		var dErr error
		depths, dErr = queryGenerationDepths(ctx, tx, privilegedIDs)
		if dErr != nil {
			return nil, dErr
		}
		childCounts, dErr = queryDirectChildrenCounts(ctx, tx, privilegedIDs, mode)
		if dErr != nil {
			return nil, dErr
		}
	}

	for _, m := range metas {
		var name string
		if len(m.nameEnc) > 0 {
			plain, decErr := r.keyRing.Open(ctx, crypto.ColumnAAD(schemaName, "characters", "name_enc", m.id.String()), m.nameEnc)
			if decErr != nil {
				return nil, fmt.Errorf("decrypt lineage character name %s: %w", m.id, decErr)
			}
			name = string(plain)
		}
		rec := domain.LineageCharacterRecord{
			ID:                   m.id,
			OwnerUserID:          m.ownerUserID,
			OriginGroupID:        m.originGroupID,
			Name:                 name,
			DateOfBirth:          m.dob,
			DateOfDeath:          m.dod,
			Gender:               m.gender,
			BloodType:            m.bloodType,
			LifecycleState:       m.lifecycleState,
			LifeSimulationStatus: m.lifeSimStatus,
			GenerationDepth:      depths[m.id],
			DirectChildrenCount:  childCounts[m.id],
			TwinCohortID:         m.twinCohortID,
			InTargetGroup:        m.inTargetGroup,
		}
		out[m.id] = domain.ProjectLineageNodeForViewer(viewerUserID, rec, groupScoped)
	}
	return out, nil
}

func queryGenerationDepths(ctx context.Context, db DBTX, ids []uuid.UUID) (map[uuid.UUID]int32, error) {
	out := make(map[uuid.UUID]int32, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	const depthSQL = `
		WITH RECURSIVE up_lineage (seed_id, node_id, hops) AS (
			SELECT c.id, c.id, 0
			FROM character_registry.characters c
			WHERE c.id = ANY($1)
			UNION ALL
			SELECT u.seed_id, cp.parent_character_id, u.hops + 1
			FROM up_lineage u
			JOIN character_registry.character_parents cp ON cp.child_character_id = u.node_id
			WHERE u.hops < 64
		) CYCLE seed_id, node_id SET is_cycle USING path
		SELECT seed_id, COALESCE(MAX(hops), 0)::int
		FROM up_lineage
		WHERE NOT is_cycle
		GROUP BY seed_id
	`
	rows, err := db.Query(ctx, depthSQL, ids)
	if err != nil {
		return nil, fmt.Errorf("query generation depths: %w", mapPGError(err))
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id    uuid.UUID
			depth int32
		)
		if scanErr := rows.Scan(&id, &depth); scanErr != nil {
			return nil, fmt.Errorf("scan generation depth: %w", scanErr)
		}
		out[id] = depth
	}
	return out, rows.Err()
}

func queryDirectChildrenCounts(
	ctx context.Context,
	db DBTX,
	parentIDs []uuid.UUID,
	mode domain.DiscoveryMode,
) (map[uuid.UUID]int32, error) {
	out := make(map[uuid.UUID]int32, len(parentIDs))
	if len(parentIDs) == 0 {
		return out, nil
	}
	const countSQL = `
		SELECT cp.parent_character_id, COUNT(*)::int
		FROM character_registry.character_parents cp
		JOIN character_registry.characters c ON c.id = cp.child_character_id
		LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
		WHERE cp.parent_character_id = ANY($1)
		  AND (
			$2 = 'CLINICAL_TRANSPARENT'
			OR (
				c.lifecycle_state <> 'CONCEIVED'
				AND (
					c.creation_source <> 'CONCEPTION'
					OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
				)
			)
		  )
		GROUP BY cp.parent_character_id
	`
	rows, err := db.Query(ctx, countSQL, parentIDs, string(mode))
	if err != nil {
		return nil, fmt.Errorf("query direct children counts: %w", mapPGError(err))
	}
	defer rows.Close()

	for rows.Next() {
		var (
			pid uuid.UUID
			cnt int32
		)
		if scanErr := rows.Scan(&pid, &cnt); scanErr != nil {
			return nil, fmt.Errorf("scan direct children count: %w", scanErr)
		}
		out[pid] = cnt
	}
	return out, rows.Err()
}

func queryLineageEdgesAmong(
	ctx context.Context,
	db DBTX,
	vertexIDs []uuid.UUID,
	mode domain.DiscoveryMode,
) ([]domain.LineageEdge, error) {
	if len(vertexIDs) == 0 {
		return nil, nil
	}
	const edgesSQL = `
		SELECT cp.parent_character_id, cp.child_character_id, cp.parent_role,
		       (p.gestation_cohort_id IS NOT NULL) AS is_twin_cohort
		FROM character_registry.character_parents cp
		JOIN character_registry.characters c ON c.id = cp.child_character_id
		LEFT JOIN character_registry.pregnancies p ON p.child_character_id = c.id
		WHERE cp.parent_character_id = ANY($1)
		  AND cp.child_character_id = ANY($1)
		  AND (
			$2 = 'CLINICAL_TRANSPARENT'
			OR (
				c.lifecycle_state <> 'CONCEIVED'
				AND (
					c.creation_source <> 'CONCEPTION'
					OR COALESCE(p.is_clinically_recognized, c.date_of_birth IS NOT NULL OR c.lifecycle_state = 'GESTATING') = true
				)
			)
		  )
		ORDER BY cp.child_character_id ASC, cp.parent_role ASC
	`
	rows, err := db.Query(ctx, edgesSQL, vertexIDs, string(mode))
	if err != nil {
		return nil, fmt.Errorf("query lineage edges: %w", mapPGError(err))
	}
	defer rows.Close()

	var edges []domain.LineageEdge
	for rows.Next() {
		var (
			pid, cid uuid.UUID
			role     string
			isTwin   bool
		)
		if scanErr := rows.Scan(&pid, &cid, &role, &isTwin); scanErr != nil {
			return nil, fmt.Errorf("scan lineage edge: %w", scanErr)
		}
		edges = append(edges, domain.LineageEdge{
			ParentID:         pid,
			ChildID:          cid,
			Role:             domain.ParentRole(role),
			IsTwinCohortEdge: isTwin,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(edges, func(a, b domain.LineageEdge) int {
		if c := cmp.Compare(a.ChildID.String(), b.ChildID.String()); c != 0 {
			return c
		}
		return cmp.Compare(a.Role, b.Role)
	})
	return edges, nil
}
