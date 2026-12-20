package solver

import (
	"fmt"
	"sort"
	"strings"

	"shaadi-seating-solver/internal/domain"
)

type moveDelta struct {
	hardDelta float64
	softDelta float64
}

func (d moveDelta) total() float64 {
	return d.hardDelta + d.softDelta
}

// overflowPenalty computes the table over-capacity penalty.
// Uses a large linear term per excess seat plus a small quadratic term so unavoidable
// overflow (when total guests > total seats) spreads evenly rather than piling on one table.
func overflowPenalty(occ, cap int, weight float64) float64 {
	if occ <= cap {
		return 0
	}
	over := float64(occ - cap)
	return weight * (over + 0.1*over*(over-1.0)*0.5)
}

func groupSplitPenalty(tablesUsed int, grp *compiledGroup) float64 {
	if grp.size <= 1 || tablesUsed <= grp.minTables {
		return 0
	}
	return grp.splitBase * float64(tablesUsed-grp.minTables)
}

// evalGreedyPlacementDelta estimates the incremental cost of placing an unseated guest g at toTable.
// Used during Phase 1 (Greedy Initial Placement) while some guests still have assign[x] == -1.
func (s *solverState) evalGreedyPlacementDelta(g, toTable int) float64 {
	prob := s.prob
	guest := &prob.guests[g]
	tbl := &prob.tables[toTable]
	w := prob.weights

	score := 0.0

	// 1. Hard: Table capacity overflow
	occ := s.tableOcc[toTable]
	score += overflowPenalty(occ+1, tbl.capacity, w.CapacityOverflow) -
		overflowPenalty(occ, tbl.capacity, w.CapacityOverflow)

	// 2. Hard: Wheelchair accessibility
	if guest.requiresWheelchair && !tbl.wheelchairAccessible {
		score += w.WheelchairMismatch
	}

	// 3. Hard/Soft: Must-separate conflicts with already-seated guests
	for _, edge := range guest.conflicts {
		if s.assign[edge.other] == toTable {
			score += edge.weight
		}
	}

	// 4. Pin preference/invariant
	if guest.pinTableIdx >= 0 && toTable != guest.pinTableIdx {
		score += guest.pinWeight
	}

	// 5. Soft: Family / group cohesion & split minimization
	if guest.groupIdx >= 0 {
		grp := &prob.groups[guest.groupIdx]
		if grp.size > 1 {
			idx := guest.groupIdx*len(prob.tables) + toTable
			c := s.groupTableCnt[idx]
			tu := s.groupTables[guest.groupIdx]
			newTu := tu
			if c == 0 {
				newTu++
			}
			// Prefer tables already holding family members (delta sumSq = 2*c + 1).
			score += groupSplitPenalty(newTu, grp) - groupSplitPenalty(tu, grp)
			score -= grp.cohesionScale * float64(2*c+1)
		}
	}

	// 6. Soft/Hard: Custom keep_together edges with already-seated companions
	for _, edge := range guest.keepEdges {
		otherTable := s.assign[edge.other]
		if otherTable >= 0 {
			if otherTable == toTable {
				score -= edge.weight
			} else {
				score += edge.weight
			}
		}
	}

	// 7. Soft: Keep seniors/flagged guests away from door/draught tables
	if guest.avoidDraught && tbl.nearDoorOrDraught {
		score += guest.draughtWeight
	}

	// 8. Soft: Preferred VIP / Warm zone
	if guest.preferredZone != "" && !domain.ZonesMatch(tbl.zone, guest.preferredZone) {
		score += guest.zoneWeight
	}

	// 9. Minimal disruption stability penalty (relevant if a previously seated guest was unseated)
	if prob.mode == domain.SolveModeMinimalDisruption && guest.prevTableIdx >= 0 && toTable != guest.prevTableIdx {
		score += w.MoveDisruptionPenalty
	}

	return score
}

// evalMoveDelta computes the exact O(1) cost delta of moving already-seated guest g
// from s.assign[g] to toTable without mutating state.
func (s *solverState) evalMoveDelta(g, toTable int) moveDelta {
	fromTable := s.assign[g]
	if fromTable == toTable || fromTable < 0 || toTable < 0 {
		return moveDelta{}
	}

	prob := s.prob
	guest := &prob.guests[g]
	fromTbl := &prob.tables[fromTable]
	toTbl := &prob.tables[toTable]
	w := prob.weights

	var d moveDelta

	// 1. Capacity overflow delta across source and destination tables
	fromOcc := s.tableOcc[fromTable]
	toOcc := s.tableOcc[toTable]
	d.hardDelta += overflowPenalty(fromOcc-1, fromTbl.capacity, w.CapacityOverflow) -
		overflowPenalty(fromOcc, fromTbl.capacity, w.CapacityOverflow)
	d.hardDelta += overflowPenalty(toOcc+1, toTbl.capacity, w.CapacityOverflow) -
		overflowPenalty(toOcc, toTbl.capacity, w.CapacityOverflow)

	// 2. Wheelchair accessibility delta
	if guest.requiresWheelchair {
		if !fromTbl.wheelchairAccessible {
			d.hardDelta -= w.WheelchairMismatch
		}
		if !toTbl.wheelchairAccessible {
			d.hardDelta += w.WheelchairMismatch
		}
	}

	// 3. Must-separate conflict delta
	for _, edge := range guest.conflicts {
		ot := s.assign[edge.other]
		if ot == fromTable {
			if edge.hard {
				d.hardDelta -= edge.weight
			} else {
				d.softDelta -= edge.weight
			}
		} else if ot == toTable {
			if edge.hard {
				d.hardDelta += edge.weight
			} else {
				d.softDelta += edge.weight
			}
		}
	}

	// 4. Pin table delta
	if guest.pinTableIdx >= 0 {
		wasViolated := fromTable != guest.pinTableIdx
		nowViolated := toTable != guest.pinTableIdx
		if wasViolated != nowViolated {
			delta := guest.pinWeight
			if !nowViolated {
				delta = -delta
			}
			if guest.pinHard {
				d.hardDelta += delta
			} else {
				d.softDelta += delta
			}
		}
	}

	// 5. Family / Group cohesion delta (O(1) using group table counts and sum of squares)
	if guest.groupIdx >= 0 {
		grp := &prob.groups[guest.groupIdx]
		if grp.size > 1 {
			nTables := len(prob.tables)
			c1 := s.groupTableCnt[guest.groupIdx*nTables+fromTable]
			c2 := s.groupTableCnt[guest.groupIdx*nTables+toTable]
			tu := s.groupTables[guest.groupIdx]
			newTu := tu
			if c1 == 1 {
				newTu--
			}
			if c2 == 0 {
				newTu++
			}
			d.softDelta += groupSplitPenalty(newTu, grp) - groupSplitPenalty(tu, grp)
			// sumSq changes by (c1-1)^2 - c1^2 + (c2+1)^2 - c2^2 = 2*(c2 - c1 + 1)
			deltaSumSq := 2 * (c2 - c1 + 1)
			d.softDelta -= grp.cohesionScale * float64(deltaSumSq)
		}
	}

	// 6. Custom keep_together edges delta
	for _, edge := range guest.keepEdges {
		ot := s.assign[edge.other]
		if ot == fromTable {
			// Was together, now separated
			if edge.hard {
				d.hardDelta += edge.weight
			} else {
				d.softDelta += edge.weight
			}
		} else if ot == toTable {
			// Was separated, now reunited
			if edge.hard {
				d.hardDelta -= edge.weight
			} else {
				d.softDelta -= edge.weight
			}
		}
	}

	// 7. Senior / avoid-draught delta
	if guest.avoidDraught {
		if fromTbl.nearDoorOrDraught != toTbl.nearDoorOrDraught {
			if toTbl.nearDoorOrDraught {
				d.softDelta += guest.draughtWeight
			} else {
				d.softDelta -= guest.draughtWeight
			}
		}
	}

	// 8. Preferred zone delta
	if guest.preferredZone != "" {
		wasMiss := !domain.ZonesMatch(fromTbl.zone, guest.preferredZone)
		nowMiss := !domain.ZonesMatch(toTbl.zone, guest.preferredZone)
		if wasMiss != nowMiss {
			if nowMiss {
				d.softDelta += guest.zoneWeight
			} else {
				d.softDelta -= guest.zoneWeight
			}
		}
	}

	// 9. Minimal disruption stability penalty delta:
	// Previously seated guests pay MoveDisruptionPenalty whenever seated away from prevTableIdx.
	// Newly added RSVPs (prevTableIdx == -1) incur 0 disruption penalty so they search freely.
	if prob.mode == domain.SolveModeMinimalDisruption && guest.prevTableIdx >= 0 {
		wasMoved := fromTable != guest.prevTableIdx
		nowMoved := toTable != guest.prevTableIdx
		if wasMoved != nowMoved {
			if nowMoved {
				d.softDelta += w.MoveDisruptionPenalty
			} else {
				d.softDelta -= w.MoveDisruptionPenalty
			}
		}
	}

	return d
}

// applyMove moves guest g from its current table (or -1 during placement) to toTable
// and updates all incremental counters and scores in O(1) time.
func (s *solverState) applyMove(g, toTable int) {
	fromTable := s.assign[g]
	if fromTable == toTable || toTable < 0 {
		return
	}

	prob := s.prob
	guest := &prob.guests[g]
	toTbl := &prob.tables[toTable]
	w := prob.weights
	nTables := len(prob.tables)

	var fromTbl *compiledTable
	if fromTable >= 0 {
		fromTbl = &prob.tables[fromTable]
	}

	// 1. Capacity overflow
	if fromTable >= 0 {
		occ := s.tableOcc[fromTable]
		s.hardPenalty += overflowPenalty(occ-1, fromTbl.capacity, w.CapacityOverflow) -
			overflowPenalty(occ, fromTbl.capacity, w.CapacityOverflow)
		if occ > fromTbl.capacity {
			s.hardOverflow--
		}
		s.tableOcc[fromTable] = occ - 1
	}
	toOcc := s.tableOcc[toTable]
	s.hardPenalty += overflowPenalty(toOcc+1, toTbl.capacity, w.CapacityOverflow) -
		overflowPenalty(toOcc, toTbl.capacity, w.CapacityOverflow)
	if toOcc >= toTbl.capacity {
		s.hardOverflow++
	}
	s.tableOcc[toTable] = toOcc + 1

	// 2. Wheelchair accessibility
	if guest.requiresWheelchair {
		if fromTbl != nil && !fromTbl.wheelchairAccessible {
			s.hardPenalty -= w.WheelchairMismatch
			s.hardWheelchair--
		}
		if !toTbl.wheelchairAccessible {
			s.hardPenalty += w.WheelchairMismatch
			s.hardWheelchair++
		}
	}

	// 3. Must-separate conflicts
	for _, edge := range guest.conflicts {
		ot := s.assign[edge.other]
		if fromTable >= 0 && ot == fromTable {
			if edge.hard {
				s.hardPenalty -= edge.weight
				s.hardConflicts--
			} else {
				s.softPenalty -= edge.weight
			}
		}
		if ot == toTable {
			if edge.hard {
				s.hardPenalty += edge.weight
				s.hardConflicts++
			} else {
				s.softPenalty += edge.weight
			}
		}
	}

	// 4. Pin table
	if guest.pinTableIdx >= 0 {
		if fromTable >= 0 && fromTable != guest.pinTableIdx {
			if guest.pinHard {
				s.hardPenalty -= guest.pinWeight
				s.hardPins--
			} else {
				s.softPenalty -= guest.pinWeight
			}
		}
		if toTable != guest.pinTableIdx {
			if guest.pinHard {
				s.hardPenalty += guest.pinWeight
				s.hardPins++
			} else {
				s.softPenalty += guest.pinWeight
			}
		}
	}

	// 5. Family / Group counts
	if guest.groupIdx >= 0 {
		grp := &prob.groups[guest.groupIdx]
		if fromTable >= 0 {
			idx1 := guest.groupIdx*nTables + fromTable
			c1 := s.groupTableCnt[idx1]
			s.groupTableCnt[idx1] = c1 - 1
			s.groupSumSq[guest.groupIdx] += int64(1 - 2*c1)
			if c1 == 1 {
				oldTu := s.groupTables[guest.groupIdx]
				s.groupTables[guest.groupIdx] = oldTu - 1
				s.softPenalty += groupSplitPenalty(oldTu-1, grp) - groupSplitPenalty(oldTu, grp)
			}
			if grp.size > 1 {
				s.softPenalty -= grp.cohesionScale * float64(1-2*c1)
			}
		}
		idx2 := guest.groupIdx*nTables + toTable
		c2 := s.groupTableCnt[idx2]
		s.groupTableCnt[idx2] = c2 + 1
		s.groupSumSq[guest.groupIdx] += int64(2*c2 + 1)
		if c2 == 0 {
			oldTu := s.groupTables[guest.groupIdx]
			s.groupTables[guest.groupIdx] = oldTu + 1
			s.softPenalty += groupSplitPenalty(oldTu+1, grp) - groupSplitPenalty(oldTu, grp)
		}
		if grp.size > 1 {
			s.softPenalty -= grp.cohesionScale * float64(2*c2+1)
		}
	}

	// 6. Custom keep_together edges
	for _, edge := range guest.keepEdges {
		ot := s.assign[edge.other]
		if ot < 0 {
			continue
		}
		if fromTable >= 0 && ot == fromTable {
			// Separating previously co-seated pair
			if edge.hard {
				s.hardPenalty += edge.weight
				s.hardKeep++
			} else {
				s.softPenalty += edge.weight
			}
		} else if ot == toTable {
			// Reuniting previously separated pair
			if edge.hard {
				s.hardPenalty -= edge.weight
				s.hardKeep--
			} else {
				s.softPenalty -= edge.weight
			}
		}
	}

	// 7. Avoid draught / senior
	if guest.avoidDraught {
		if fromTbl != nil && fromTbl.nearDoorOrDraught {
			s.softPenalty -= guest.draughtWeight
		}
		if toTbl.nearDoorOrDraught {
			s.softPenalty += guest.draughtWeight
		}
	}

	// 8. Zone preference
	if guest.preferredZone != "" {
		if fromTbl != nil && !domain.ZonesMatch(fromTbl.zone, guest.preferredZone) {
			s.softPenalty -= guest.zoneWeight
		}
		if !domain.ZonesMatch(toTbl.zone, guest.preferredZone) {
			s.softPenalty += guest.zoneWeight
		}
	}

	// 9. Minimal disruption move counter
	if prob.mode == domain.SolveModeMinimalDisruption && guest.prevTableIdx >= 0 {
		if fromTable >= 0 && fromTable != guest.prevTableIdx {
			s.softPenalty -= w.MoveDisruptionPenalty
			s.movedCount--
		}
		if toTable != guest.prevTableIdx {
			s.softPenalty += w.MoveDisruptionPenalty
			s.movedCount++
		}
	}

	if fromTable >= 0 {
		roster := s.tableRoster[fromTable]
		pos := s.posInTable[g]
		lastIdx := len(roster) - 1
		if pos >= 0 && pos <= lastIdx {
			if pos != lastIdx {
				moved := roster[lastIdx]
				roster[pos] = moved
				s.posInTable[moved] = pos
			}
			s.tableRoster[fromTable] = roster[:lastIdx]
		}
	}
	s.posInTable[g] = len(s.tableRoster[toTable])
	s.tableRoster[toTable] = append(s.tableRoster[toTable], g)
	s.assign[g] = toTable
}

// recomputeExactScore resets all derived counters and evaluates the full assignment from scratch.
// Called after Phase 1 Greedy Placement so Phase 2 Simulated Annealing starts with zero floating-point drift.
func (s *solverState) recomputeExactScore() {
	prob := s.prob
	nTables := len(prob.tables)
	nGroups := len(prob.groups)
	w := prob.weights

	clear(s.tableOcc)
	clear(s.groupTableCnt)
	clear(s.groupTables)
	clear(s.groupSumSq)
	for t := range s.tableRoster {
		s.tableRoster[t] = s.tableRoster[t][:0]
	}
	for g := range s.posInTable {
		s.posInTable[g] = -1
	}

	s.hardOverflow = 0
	s.hardWheelchair = 0
	s.hardConflicts = 0
	s.hardPins = 0
	s.hardKeep = 0
	s.movedCount = 0
	s.hardPenalty = 0
	s.softPenalty = 0

	for g, t := range s.assign {
		if t < 0 {
			continue
		}
		guest := &prob.guests[g]
		tbl := &prob.tables[t]
		s.tableOcc[t]++
		s.posInTable[g] = len(s.tableRoster[t])
		s.tableRoster[t] = append(s.tableRoster[t], g)

		if guest.requiresWheelchair && !tbl.wheelchairAccessible {
			s.hardWheelchair++
			s.hardPenalty += w.WheelchairMismatch
		}
		if guest.pinTableIdx >= 0 && t != guest.pinTableIdx {
			if guest.pinHard {
				s.hardPins++
				s.hardPenalty += guest.pinWeight
			} else {
				s.softPenalty += guest.pinWeight
			}
		}
		if guest.avoidDraught && tbl.nearDoorOrDraught {
			s.softPenalty += guest.draughtWeight
		}
		if guest.preferredZone != "" && !domain.ZonesMatch(tbl.zone, guest.preferredZone) {
			s.softPenalty += guest.zoneWeight
		}
		if prob.mode == domain.SolveModeMinimalDisruption && guest.prevTableIdx >= 0 && t != guest.prevTableIdx {
			s.movedCount++
			s.softPenalty += w.MoveDisruptionPenalty
		}
		if guest.groupIdx >= 0 {
			idx := guest.groupIdx*nTables + t
			if s.groupTableCnt[idx] == 0 {
				s.groupTables[guest.groupIdx]++
			}
			s.groupTableCnt[idx]++
		}

		// Undirected edges counted once where g < edge.other.
		for _, edge := range guest.conflicts {
			if g < edge.other && s.assign[edge.other] == t {
				if edge.hard {
					s.hardConflicts++
					s.hardPenalty += edge.weight
				} else {
					s.softPenalty += edge.weight
				}
			}
		}
		for _, edge := range guest.keepEdges {
			if g < edge.other && s.assign[edge.other] >= 0 && s.assign[edge.other] != t {
				if edge.hard {
					s.hardKeep++
					s.hardPenalty += edge.weight
				} else {
					s.softPenalty += edge.weight
				}
			}
		}
	}

	for t, occ := range s.tableOcc {
		cap := prob.tables[t].capacity
		if occ > cap {
			s.hardOverflow += occ - cap
			s.hardPenalty += overflowPenalty(occ, cap, w.CapacityOverflow)
		}
	}

	for grpIdx := 0; grpIdx < nGroups; grpIdx++ {
		grp := &prob.groups[grpIdx]
		if grp.size <= 1 {
			continue
		}
		var sumSq int64
		for t := 0; t < nTables; t++ {
			c := int64(s.groupTableCnt[grpIdx*nTables+t])
			sumSq += c * c
		}
		s.groupSumSq[grpIdx] = sumSq
		s.softPenalty += groupSplitPenalty(s.groupTables[grpIdx], grp)
		s.softPenalty += grp.cohesionScale * float64(int64(grp.size)*int64(grp.size)-sumSq)
	}
}

// buildAudit generates human-readable Violation reports, DisruptionReport, and SolverMetrics.
func (s *solverState) buildAudit(
	elapsedMs int64,
	iterations int64,
	timedOut bool,
	baseVersion int,
) (domain.SolverMetrics, []domain.Violation, *domain.DisruptionReport) {
	s.recomputeExactScore()

	prob := s.prob
	nTables := len(prob.tables)
	w := prob.weights

	var violations []domain.Violation
	seatsCapacity := 0
	seatsUsed := 0

	// 1. Capacity overflow violations
	for t, tbl := range prob.tables {
		seatsCapacity += tbl.capacity
		occ := s.tableOcc[t]
		seatsUsed += occ
		if occ > tbl.capacity {
			violations = append(violations, domain.Violation{
				Code:     "CAPACITY_EXCEEDED",
				Severity: domain.SeverityHard,
				TableID:  tbl.id,
				Penalty:  overflowPenalty(occ, tbl.capacity, w.CapacityOverflow),
				Message:  fmt.Sprintf("Table %q is over capacity (%d/%d seats)", tbl.label, occ, tbl.capacity),
			})
		}
	}

	// 2. Per-guest checks: wheelchair, draught, zone, pin
	for g, guest := range prob.guests {
		t := s.assign[g]
		if t < 0 {
			violations = append(violations, domain.Violation{
				Code:     "GUEST_UNSEATED",
				Severity: domain.SeverityHard,
				GuestIDs: []string{guest.id},
				Penalty:  w.CapacityOverflow,
				Message:  fmt.Sprintf("Guest %q could not be assigned to any table", guest.name),
			})
			continue
		}
		tbl := &prob.tables[t]

		if guest.requiresWheelchair && !tbl.wheelchairAccessible {
			violations = append(violations, domain.Violation{
				Code:     "WHEELCHAIR_MISMATCH",
				Severity: domain.SeverityHard,
				TableID:  tbl.id,
				GuestIDs: []string{guest.id},
				Penalty:  w.WheelchairMismatch,
				Message:  fmt.Sprintf("Wheelchair guest %q seated at non-accessible table %q", guest.name, tbl.label),
			})
		}

		if guest.pinTableIdx >= 0 && t != guest.pinTableIdx {
			sev := domain.SeveritySoft
			if guest.pinHard {
				sev = domain.SeverityHard
			}
			targetLbl := prob.tables[guest.pinTableIdx].label
			violations = append(violations, domain.Violation{
				Code:     "PIN_VIOLATION",
				Severity: sev,
				TableID:  tbl.id,
				GuestIDs: []string{guest.id},
				Penalty:  guest.pinWeight,
				Message:  fmt.Sprintf("Pinned guest %q moved from %q to %q", guest.name, targetLbl, tbl.label),
			})
		}

		if guest.avoidDraught && tbl.nearDoorOrDraught {
			violations = append(violations, domain.Violation{
				Code:     "SENIOR_NEAR_DOOR",
				Severity: domain.SeveritySoft,
				TableID:  tbl.id,
				GuestIDs: []string{guest.id},
				Penalty:  guest.draughtWeight,
				Message:  fmt.Sprintf("Senior/draught-sensitive guest %q seated at door/draught table %q", guest.name, tbl.label),
			})
		}

		if guest.preferredZone != "" && !domain.ZonesMatch(tbl.zone, guest.preferredZone) {
			violations = append(violations, domain.Violation{
				Code:     "ZONE_PREFERENCE_UNMET",
				Severity: domain.SeveritySoft,
				TableID:  tbl.id,
				GuestIDs: []string{guest.id},
				Penalty:  guest.zoneWeight,
				Message:  fmt.Sprintf("Guest %q preferred %q zone, seated in %q zone at %q", guest.name, guest.preferredZone, tbl.zone, tbl.label),
			})
		}
	}

	// 3. Explicit active constraint audit (must_separate & keep_together)
	for _, c := range prob.constraints {
		switch c.Type {
		case domain.ConstraintMustSeparate:
			if len(c.GuestIDs) != 2 {
				continue
			}
			u, okU := prob.guestIndex[c.GuestIDs[0]]
			v, okV := prob.guestIndex[c.GuestIDs[1]]
			if !okU || !okV || s.assign[u] < 0 || s.assign[u] != s.assign[v] {
				continue
			}
			tbl := &prob.tables[s.assign[u]]
			sev := domain.SeverityHard
			pen := w.MustSeparateViolation
			if c.Severity == domain.SeveritySoft {
				sev = domain.SeveritySoft
				pen = positiveOr(c.Weight, w.FamilySplitPenalty*2)
			}
			reasonSuffix := ""
			if c.Reason != "" {
				reasonSuffix = fmt.Sprintf(" (%s)", c.Reason)
			}
			violations = append(violations, domain.Violation{
				Code:         "MUST_SEPARATE_CONFLICT",
				Severity:     sev,
				TableID:      tbl.id,
				GuestIDs:     append([]string(nil), c.GuestIDs...),
				ConstraintID: c.ID,
				Penalty:      pen,
				Message: fmt.Sprintf("Conflict pair %q and %q are both seated at %q%s",
					prob.guests[u].name, prob.guests[v].name, tbl.label, reasonSuffix),
			})

		case domain.ConstraintKeepTogether:
			tablesSet := make(map[int]string)
			for _, gid := range c.GuestIDs {
				if idx, ok := prob.guestIndex[gid]; ok && s.assign[idx] >= 0 {
					t := s.assign[idx]
					tablesSet[t] = prob.tables[t].label
				}
			}
			if len(tablesSet) > 1 {
				sev := domain.SeveritySoft
				pen := positiveOr(c.Weight, w.KeepTogetherPenalty)
				if c.Severity == domain.SeverityHard {
					sev = domain.SeverityHard
					pen = positiveOr(c.Weight, w.KeepTogetherHardWeight)
				}
				labels := make([]string, 0, len(tablesSet))
				for _, lbl := range tablesSet {
					labels = append(labels, lbl)
				}
				sort.Strings(labels)
				violations = append(violations, domain.Violation{
					Code:         "KEEP_TOGETHER_SPLIT",
					Severity:     sev,
					GuestIDs:     append([]string(nil), c.GuestIDs...),
					ConstraintID: c.ID,
					Penalty:      pen,
					Message:      fmt.Sprintf("Keep-together group (%d guests) split across tables: %s", len(c.GuestIDs), strings.Join(labels, ", ")),
				})
			}
		}
	}

	// 4. Family / Group cohesion report
	familiesTotal := 0
	familiesTogether := 0
	for grpIdx := range prob.groups {
		grp := &prob.groups[grpIdx]
		if grp.size <= 1 {
			continue
		}
		familiesTotal++
		tu := s.groupTables[grpIdx]
		if tu <= grp.minTables {
			familiesTogether++
		}
		if tu > 1 {
			var tableLabels []string
			for t := 0; t < nTables; t++ {
				cnt := s.groupTableCnt[grpIdx*nTables+t]
				if cnt > 0 {
					tableLabels = append(tableLabels, fmt.Sprintf("%s (%d)", prob.tables[t].label, cnt))
				}
			}
			splitPen := groupSplitPenalty(tu, grp)
			cohesionPen := grp.cohesionScale * float64(int64(grp.size)*int64(grp.size)-s.groupSumSq[grpIdx])
			sev := domain.SeveritySoft
			code := "FAMILY_SPLIT"
			if grp.strictTogether && tu > 1 {
				sev = domain.SeverityHard
				code = "FAMILY_STRICT_SPLIT"
				violations = append(violations, domain.Violation{
					Code:     code,
					Severity: sev,
					GroupID:  grp.id,
					Penalty:  w.KeepTogetherHardWeight,
					Message: fmt.Sprintf("Strict family/group %q (%d guests) could not stay at one table: %s",
						grp.name, grp.size, strings.Join(tableLabels, ", ")),
				})
				continue
			}
			if tu <= grp.minTables {
				// Group is larger than max table capacity and already uses minimum possible tables.
				code = "FAMILY_MULTI_TABLE_CAPACITY"
			}
			if tu > grp.minTables {
				violations = append(violations, domain.Violation{
					Code:     code,
					Severity: sev,
					GroupID:  grp.id,
					Penalty:  splitPen + cohesionPen,
					Message: fmt.Sprintf("Family/group %q (%d guests) split across %d tables: %s",
						grp.name, grp.size, tu, strings.Join(tableLabels, ", ")),
				})
			}
		}
	}

	// 5. Minimal disruption tracking
	var disruption *domain.DisruptionReport
	newlySeated := 0
	prevSeated := 0
	movedCount := 0
	var movedGuests []domain.GuestMove

	for g, guest := range prob.guests {
		t := s.assign[g]
		if guest.prevTableIdx >= 0 {
			prevSeated++
			if t >= 0 && t != guest.prevTableIdx {
				movedCount++
				movedGuests = append(movedGuests, domain.GuestMove{
					GuestID:     guest.id,
					GuestName:   guest.name,
					FromTableID: prob.tables[guest.prevTableIdx].id,
					ToTableID:   prob.tables[t].id,
					Reason:      fmt.Sprintf("Relocated from %s to %s to preserve feasibility", prob.tables[guest.prevTableIdx].label, prob.tables[t].label),
				})
			}
		} else if t >= 0 {
			newlySeated++
		}
	}

	if prob.mode == domain.SolveModeMinimalDisruption || prevSeated > 0 {
		churn := 0.0
		if prevSeated > 0 {
			churn = float64(movedCount) * 100.0 / float64(prevSeated)
		}
		disruption = &domain.DisruptionReport{
			BaseVersion:     baseVersion,
			PreviousSeated:  prevSeated,
			MovedCount:      movedCount,
			NewlyAddedCount: newlySeated,
			ChurnPercent:    churn,
			MovedGuests:     movedGuests,
		}
	}

	hardCount := 0
	softCount := 0
	for _, v := range violations {
		if v.Severity == domain.SeverityHard {
			hardCount++
		} else {
			softCount++
		}
	}

	// Sort violations: hard conflicts first, then descending penalty.
	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].Severity != violations[j].Severity {
			return violations[i].Severity == domain.SeverityHard
		}
		if violations[i].Penalty != violations[j].Penalty {
			return violations[i].Penalty > violations[j].Penalty
		}
		return violations[i].Code < violations[j].Code
	})

	metrics := domain.SolverMetrics{
		TotalPenalty:       s.totalScore(),
		HardPenalty:        s.hardPenalty,
		SoftPenalty:        s.softPenalty,
		HardViolationCount: hardCount,
		SoftRelaxedCount:   softCount,
		Feasible:           hardCount == 0,
		ExecutionTimeMs:    elapsedMs,
		DisruptionCount:    movedCount,
		NewlySeatedCount:   newlySeated,
		FamiliesTogether:   familiesTogether,
		FamiliesTotal:      familiesTotal,
		SeatsUsed:          seatsUsed,
		SeatsCapacity:      seatsCapacity,
		Iterations:         iterations,
		TimedOut:           timedOut,
	}

	return metrics, violations, disruption
}
