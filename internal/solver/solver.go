package solver

import (
	"context"
	"math"
	"math/rand/v2"
	"sort"
	"time"

	"shaadi-seating-solver/internal/domain"
)

const (
	defaultTimeBudget = 2000 * time.Millisecond
	maxTimeBudget     = 30 * time.Second
)

// SolveOptions configures solver execution, penalty weights, and determinism.
type SolveOptions struct {
	Mode            domain.SolveMode
	BaseVersion     int
	TimeBudget      time.Duration
	Weights         *domain.PenaltyConfig
	PrevAssignments map[string]string // Optional baseline assignments for minimal disruption
	Seed            uint64            // Optional deterministic PRNG seed (0 = random)
	ProgressFn      func(percent int) // Optional progress callback for async jobs
}

// SolveResult packages the optimized seating assignments alongside audit reports and metrics.
type SolveResult struct {
	Assignments          map[string]string
	TableGuests          map[string][]string
	Metrics              domain.SolverMetrics
	Violations           []domain.Violation
	Disruption           *domain.DisruptionReport
	InfeasibilityReasons []string
}

// ResolveMinimalDisruption re-solves an existing SeatingPlan after new RSVPs (or modified guest flags)
// arrive, applying a stability penalty to every previously seated guest who changes tables so
// table moves are kept to an absolute minimum while strictly enforcing hard constraints.
func ResolveMinimalDisruption(
	ctx context.Context,
	currentPlan domain.SeatingPlan,
	newRSVPs []domain.Guest,
	opts ...SolveOptions,
) (SolveResult, error) {
	merged := currentPlan.Clone()

	// Snapshot prior seat assignments before merging new RSVPs.
	prevAssignments := make(map[string]string, len(merged.Assignments))
	for gid, tid := range merged.Assignments {
		prevAssignments[gid] = tid
	}

	existingIdx := make(map[string]int, len(merged.Guests))
	for i, g := range merged.Guests {
		existingIdx[g.ID] = i
	}

	for _, rsvp := range newRSVPs {
		if idx, exists := existingIdx[rsvp.ID]; exists {
			// Update attributes of an existing guest (e.g. late wheelchair request) while
			// preserving their prior assignment in prevAssignments.
			merged.Guests[idx] = rsvp
		} else {
			rsvp.IsNewRSVP = true
			merged.Guests = append(merged.Guests, rsvp)
			existingIdx[rsvp.ID] = len(merged.Guests) - 1
		}
	}

	var opt SolveOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	opt.Mode = domain.SolveModeMinimalDisruption
	opt.PrevAssignments = prevAssignments
	if opt.BaseVersion == 0 {
		opt.BaseVersion = merged.Version
	}

	return Solve(ctx, merged, opt)
}

// Solve executes the two-phase seating solver:
//   Phase 1: Greedy constraint-aware initial placement (preserving prior seats in minimal-disruption mode).
//   Phase 2: Simulated Annealing + local polish within a strict context.WithTimeout budget.
func Solve(ctx context.Context, plan domain.SeatingPlan, opts SolveOptions) (SolveResult, error) {
	start := time.Now()

	budget := opts.TimeBudget
	if budget <= 0 {
		budget = defaultTimeBudget
	}
	if budget > maxTimeBudget {
		budget = maxTimeBudget
	}

	// Enforce a strict deadline even if caller passed context.Background().
	solveCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	mode := opts.Mode
	if mode == "" {
		mode = domain.SolveModeInitial
	}

	weights := plan.PenaltyConfig.WithDefaults()
	if opts.Weights != nil {
		weights = opts.Weights.WithDefaults()
	}

	prevAssign := opts.PrevAssignments
	if mode == domain.SolveModeMinimalDisruption && prevAssign == nil {
		prevAssign = plan.Assignments
	}

	prob := compileProblem(plan, prevAssign, mode, weights)
	prob.baseVersion = opts.BaseVersion

	// Edge cases: 0 guests or 0 tables.
	if len(prob.guests) == 0 || len(prob.tables) == 0 {
		state := newSolverState(prob)
		metrics, violations, disruption := state.buildAudit(time.Since(start).Milliseconds(), 0, false, opts.BaseVersion)
		return SolveResult{
			Assignments:          map[string]string{},
			TableGuests:          buildEmptyTableGuests(prob),
			Metrics:              metrics,
			Violations:           violations,
			Disruption:           disruption,
			InfeasibilityReasons: append([]string(nil), prob.infeasibilityReasons...),
		}, nil
	}

	if opts.ProgressFn != nil {
		opts.ProgressFn(10)
	}

	// --- Phase 1: Greedy Initial Placement ---
	state := newSolverState(prob)
	greedyInitialPlacement(state)
	state.recomputeExactScore()

	if opts.ProgressFn != nil {
		opts.ProgressFn(25)
	}

	// --- Phase 2: Simulated Annealing + Local Search Repair ---
	rng := newPRNG(opts.Seed)
	bestAssign := append([]int(nil), state.assign...)
	bestHard := state.hardViolationCount()
	bestScore := state.totalScore()
	var iterations int64
	timedOut := false

	if len(prob.tables) > 1 && !(bestHard == 0 && bestScore == 0) {
		iterations, timedOut = runSimulatedAnnealing(
			solveCtx,
			state,
			rng,
			start,
			budget,
			&bestAssign,
			&bestHard,
			&bestScore,
			opts.ProgressFn,
		)
	}

	// Restore best assignment discovered across the entire search.
	copy(state.assign, bestAssign)
	state.recomputeExactScore()

	// Final deterministic hill-climb polish (if time remains) to remove any residual soft slack.
	if solveCtx.Err() == nil && len(prob.tables) > 1 && !(state.hardViolationCount() == 0 && state.totalScore() == 0) {
		polishIters := runGreedyPolish(solveCtx, state, rng)
		iterations += polishIters
	}

	elapsedMs := time.Since(start).Milliseconds()
	if opts.ProgressFn != nil {
		opts.ProgressFn(100)
	}

	metrics, violations, disruption := state.buildAudit(elapsedMs, iterations, timedOut, opts.BaseVersion)
	assignments, tableGuests := exportAssignments(prob, state.assign)

	var infeasible []string
	if !metrics.Feasible {
		seen := make(map[string]struct{})
		for _, r := range prob.infeasibilityReasons {
			if _, ok := seen[r]; !ok {
				seen[r] = struct{}{}
				infeasible = append(infeasible, r)
			}
		}
		for _, v := range violations {
			if v.Severity == domain.SeverityHard {
				if _, ok := seen[v.Message]; !ok {
					seen[v.Message] = struct{}{}
					infeasible = append(infeasible, v.Message)
				}
			}
		}
	}

	return SolveResult{
		Assignments:          assignments,
		TableGuests:          tableGuests,
		Metrics:              metrics,
		Violations:           violations,
		Disruption:           disruption,
		InfeasibilityReasons: infeasible,
	}, nil
}

// greedyInitialPlacement seats guests in descending constraint difficulty:
//   1) In minimal-disruption mode, keep all previously seated guests at their old tables.
//   2) Place pinned guests, then wheelchair guests, then families (largest first), then remaining guests.
func greedyInitialPlacement(s *solverState) {
	prob := s.prob
	nGuests := len(prob.guests)
	nTables := len(prob.tables)

	// Step 1: Restore prior seats in minimal-disruption mode.
	if prob.mode == domain.SolveModeMinimalDisruption {
		for g, guest := range prob.guests {
			if guest.prevTableIdx >= 0 && guest.prevTableIdx < nTables {
				s.applyMove(g, guest.prevTableIdx)
			}
		}
	}

	// Step 1b: Atomically seat multi-guest hard keep-together blocks (strict families & must-sit-with)
	// before individual guests so they never get split across tables when a feasible table exists.
	if len(prob.hardBlocks) > 0 {
		blocks := append([][]int(nil), prob.hardBlocks...)
		sort.SliceStable(blocks, func(i, j int) bool {
			return len(blocks[i]) > len(blocks[j])
		})
		for _, block := range blocks {
			allUnseated := true
			anyWC := false
			pinTarget := -1
			for _, g := range block {
				if s.assign[g] >= 0 {
					allUnseated = false
					break
				}
				if prob.guests[g].requiresWheelchair {
					anyWC = true
				}
				if prob.guests[g].pinTableIdx >= 0 && pinTarget < 0 {
					pinTarget = prob.guests[g].pinTableIdx
				}
			}
			if !allUnseated {
				continue
			}

			bestTable := 0
			bestScore := math.Inf(1)
			for t := 0; t < nTables; t++ {
				tbl := &prob.tables[t]
				freeSeats := tbl.capacity - s.tableOcc[t]
				score := 0.0

				if len(block) > freeSeats {
					score += overflowPenalty(s.tableOcc[t]+len(block), tbl.capacity, prob.weights.CapacityOverflow) -
						overflowPenalty(s.tableOcc[t], tbl.capacity, prob.weights.CapacityOverflow)
				}
				if anyWC && !tbl.wheelchairAccessible {
					score += prob.weights.WheelchairMismatch * float64(len(block))
				}
				for _, g := range block {
					guest := &prob.guests[g]
					if guest.pinTableIdx >= 0 && t != guest.pinTableIdx {
						score += guest.pinWeight
					}
					for _, edge := range guest.conflicts {
						if s.assign[edge.other] == t {
							score += edge.weight
						}
					}
					if guest.avoidDraught && tbl.nearDoorOrDraught {
						score += guest.draughtWeight
					}
					if guest.preferredZone != "" && !domain.ZonesMatch(tbl.zone, guest.preferredZone) {
						score += guest.zoneWeight
					}
				}
				if !anyWC && tbl.wheelchairAccessible && prob.hasWheelchair {
					score += 0.5
				}
				if pinTarget >= 0 && t == pinTarget {
					score -= 1.0
				}
				score -= float64(freeSeats) * 0.01

				if score < bestScore {
					bestScore = score
					bestTable = t
				}
			}

			for _, g := range block {
				s.applyMove(g, bestTable)
			}
		}
	}

	// Track remaining unseated members per group for lookahead table sizing.
	remainingInGroup := make([]int, len(prob.groups))
	for g, guest := range prob.guests {
		if s.assign[g] < 0 && guest.groupIdx >= 0 {
			remainingInGroup[guest.groupIdx]++
		}
	}

	// Step 2: Order remaining unseated guests by priority.
	unseated := make([]int, 0, nGuests)
	for g := 0; g < nGuests; g++ {
		if s.assign[g] < 0 {
			unseated = append(unseated, g)
		}
	}

	sort.SliceStable(unseated, func(i, j int) bool {
		gi, gj := &prob.guests[unseated[i]], &prob.guests[unseated[j]]

		// 1. Pinned guests first so their seats are reserved immediately.
		pi, pj := gi.pinTableIdx >= 0, gj.pinTableIdx >= 0
		if pi != pj {
			return pi
		}
		// 2. Wheelchair guests next so accessible tables aren't crowded by non-wheelchair guests.
		if gi.requiresWheelchair != gj.requiresWheelchair {
			return gi.requiresWheelchair
		}
		// 3. Larger families first so groups claim contiguous tables before fragmentation.
		si, sj := 0, 0
		if gi.groupIdx >= 0 {
			si = prob.groups[gi.groupIdx].size
		}
		if gj.groupIdx >= 0 {
			sj = prob.groups[gj.groupIdx].size
		}
		if si != sj {
			return si > sj
		}
		// Keep members of the same group contiguous in the placement order.
		if gi.groupIdx != gj.groupIdx {
			return gi.groupIdx > gj.groupIdx
		}
		// 4. Guests with explicit separation conflicts or draught/zone constraints.
		if len(gi.conflicts) != len(gj.conflicts) {
			return len(gi.conflicts) > len(gj.conflicts)
		}
		if gi.avoidDraught != gj.avoidDraught {
			return gi.avoidDraught
		}
		return (gi.preferredZone != "") && (gj.preferredZone == "")
	})

	// Step 3: Place each unseated guest at the lowest-delta-penalty table.
	for _, g := range unseated {
		guest := &prob.guests[g]
		bestTable := 0
		bestScore := math.Inf(1)

		remGroupSeats := 1
		if guest.groupIdx >= 0 {
			remGroupSeats = remainingInGroup[guest.groupIdx]
		}

		for t := 0; t < nTables; t++ {
			score := s.evalGreedyPlacementDelta(g, t)
			tbl := &prob.tables[t]
			freeSeats := tbl.capacity - s.tableOcc[t]

			// Gentle lookahead tie-breakers (kept tiny so they never override real penalties):
			// - Prefer tables that can fit the remaining family block without splitting.
			if guest.groupIdx >= 0 && remGroupSeats > 1 && s.groupTableCnt[guest.groupIdx*nTables+t] == 0 {
				if freeSeats >= remGroupSeats {
					score -= 2.0
				}
			}
			// - Save wheelchair-accessible tables for wheelchair guests when a non-wheelchair guest has equal alternatives.
			if !guest.requiresWheelchair && tbl.wheelchairAccessible && prob.hasWheelchair {
				score += 0.5
			}
			// - Save low-draught tables for seniors when non-seniors have equal alternatives.
			if !guest.avoidDraught && !tbl.nearDoorOrDraught {
				score += 0.1
			}
			// - Slight preference for emptier tables when scores tie to preserve slack for late arrivals.
			score -= float64(freeSeats) * 0.01

			if score < bestScore {
				bestScore = score
				bestTable = t
			}
		}

		s.applyMove(g, bestTable)
		if guest.groupIdx >= 0 {
			remainingInGroup[guest.groupIdx]--
		}
	}
}

func runSimulatedAnnealing(
	ctx context.Context,
	s *solverState,
	rng *rand.Rand,
	startTime time.Time,
	budget time.Duration,
	bestAssign *[]int,
	bestHard *int,
	bestScore *float64,
	progressFn func(int),
) (int64, bool) {
	prob := s.prob
	nGuests := len(prob.guests)

	// Reserve last ~10% (min 20ms, max 150ms) for deterministic greedy polish.
	polishReserve := budget / 10
	if polishReserve < 20*time.Millisecond {
		polishReserve = 20 * time.Millisecond
	}
	if polishReserve > 150*time.Millisecond {
		polishReserve = 150 * time.Millisecond
	}
	annealBudget := budget - polishReserve
	if annealBudget < 20*time.Millisecond {
		annealBudget = budget
	}

	// For smaller inputs, cap iterations so 20-50 guest events converge cleanly in a few milliseconds
	// without needlessly spinning until the full budget expires.
	maxIters := int64(0)
	if nGuests <= 120 {
		maxIters = int64(max(40000, nGuests*1800))
	}

	startTemp := 350.0
	if *bestHard > 0 {
		startTemp = 650.0
	}
	endTemp := 0.5
	logRatio := math.Log(endTemp / startTemp)

	hotGuests := collectHotGuests(s)
	lastProgress := 25
	var iter int64
	var stagnant int64
	timedOut := false
	frac := 0.0
	temp := startTemp

	for {
		iter++

		// Periodically check context deadline, update cooling temperature, and refresh hot guests.
		if iter&255 == 0 {
			if ctx.Err() != nil {
				timedOut = true
				break
			}
			elapsed := time.Since(startTime)
			if elapsed >= annealBudget {
				break
			}
			frac = float64(elapsed) / float64(annealBudget)
			if maxIters > 0 {
				iterFrac := float64(iter) / float64(maxIters)
				if iterFrac > frac {
					frac = iterFrac
				}
				if iter >= maxIters {
					break
				}
			}
			if frac > 1.0 {
				frac = 1.0
			}
			temp = startTemp * math.Exp(logRatio*frac)

			if progressFn != nil {
				pct := 25 + int(frac*65.0)
				if pct > lastProgress && pct <= 90 {
					lastProgress = pct
					progressFn(pct)
				}
			}
		}

		if iter&2047 == 0 {
			hotGuests = collectHotGuests(s)
		}

		// Early exit if perfect 0-penalty feasible seating achieved, or small instance converged.
		if *bestHard == 0 && *bestScore <= 1e-6 {
			break
		}
		if maxIters > 0 && *bestHard == 0 && stagnant > int64(max(25000, nGuests*500)) && frac > 0.25 {
			break
		}

		// Pick first guest: 50% guided toward guests with active violations/tension, 50% uniform.
		// Occasionally move an entire hard keep-together block atomically so strict groups can relocate together.
		if len(prob.hardBlocks) > 0 && rng.IntN(100) < 15 {
			block := prob.hardBlocks[rng.IntN(len(prob.hardBlocks))]
			t2 := rng.IntN(len(prob.tables))
			prevTables := make([]int, len(block))
			anyChange := false
			for i, g := range block {
				prevTables[i] = s.assign[g]
				if prevTables[i] != t2 {
					anyChange = true
				}
			}
			if !anyChange {
				stagnant++
				continue
			}
			beforeTotal := s.totalScore()
			for _, g := range block {
				if s.assign[g] != t2 {
					s.applyMove(g, t2)
				}
			}
			delta := s.totalScore() - beforeTotal
			if acceptMove(delta, temp, rng) {
				if updateBest(s, bestAssign, bestHard, bestScore) {
					stagnant = 0
				} else {
					stagnant++
				}
			} else {
				for i, g := range block {
					if s.assign[g] != prevTables[i] {
						s.applyMove(g, prevTables[i])
					}
				}
				stagnant++
			}
			continue
		}

		var g1 int
		if len(hotGuests) > 0 && rng.IntN(2) == 0 {
			g1 = hotGuests[rng.IntN(len(hotGuests))]
		} else {
			g1 = rng.IntN(nGuests)
		}
		t1 := s.assign[g1]

		// 35% single-guest move (essential to fix capacity overflow and pack free seats),
		// 65% two-guest swap (essential to trade seats across full tables without overflowing).
		if rng.IntN(100) < 35 {
			t2 := pickTargetTable(s, g1, t1, rng)
			if t2 == t1 {
				stagnant++
				continue
			}

			delta := s.evalMoveDelta(g1, t2).total()
			if acceptMove(delta, temp, rng) {
				s.applyMove(g1, t2)
				if updateBest(s, bestAssign, bestHard, bestScore) {
					stagnant = 0
				} else {
					stagnant++
				}
			} else {
				stagnant++
			}
		} else {
			g2 := pickSwapPartner(s, g1, t1, rng)
			t2 := s.assign[g2]
			if g2 == g1 || t2 == t1 {
				stagnant++
				continue
			}

			// Compose swap as two atomic O(1) moves so interactions (same family, mutual conflict)
			// are handled with exact mathematical fidelity; roll back in reverse if rejected.
			beforeTotal := s.totalScore()
			s.applyMove(g1, t2)
			s.applyMove(g2, t1)
			delta := s.totalScore() - beforeTotal

			if acceptMove(delta, temp, rng) {
				if updateBest(s, bestAssign, bestHard, bestScore) {
					stagnant = 0
				} else {
					stagnant++
				}
			} else {
				s.applyMove(g2, t2)
				s.applyMove(g1, t1)
				stagnant++
			}
		}
	}

	return iter, timedOut
}

// runGreedyPolish runs a quick T=0 hill-climbing pass starting from the best solution found
// to capture any remaining strictly improving moves or swaps.
func runGreedyPolish(ctx context.Context, s *solverState, rng *rand.Rand) int64 {
	prob := s.prob
	nGuests := len(prob.guests)
	nTables := len(prob.tables)
	var evals int64

	// Cap polish probes so large 1500+ guest instances stay strictly inside time budget.
	maxPasses := 2
	if nGuests > 600 {
		maxPasses = 1
	}

	for pass := 0; pass < maxPasses; pass++ {
		improved := false
		hot := collectHotGuests(s)
		if len(hot) == 0 {
			break
		}

		for idx, g := range hot {
			if idx&63 == 0 && ctx.Err() != nil {
				return evals
			}
			curTable := s.assign[g]
			bestTarget := curTable
			bestDelta := -1e-6

			// Evaluate all tables if small, or random sample of tables if huge.
			if nTables <= 40 {
				for t := 0; t < nTables; t++ {
					if t == curTable {
						continue
					}
					evals++
					d := s.evalMoveDelta(g, t).total()
					if d < bestDelta {
						bestDelta = d
						bestTarget = t
					}
				}
			} else {
				for probe := 0; probe < 24; probe++ {
					t := rng.IntN(nTables)
					if t == curTable {
						continue
					}
					evals++
					d := s.evalMoveDelta(g, t).total()
					if d < bestDelta {
						bestDelta = d
						bestTarget = t
					}
				}
			}

			if bestTarget != curTable {
				s.applyMove(g, bestTarget)
				improved = true
				continue
			}

			// Try a quick batch of swap probes: target family tables first, then random guests.
			swapped := false
			if prob.guests[g].groupIdx >= 0 {
				members := prob.groups[prob.guests[g].groupIdx].members
				for _, mate := range members {
					t2 := s.assign[mate]
					if t2 < 0 || t2 == curTable {
						continue
					}
					for _, g2 := range s.tableRoster[t2] {
						if prob.guests[g2].groupIdx == prob.guests[g].groupIdx {
							continue
						}
						evals++
						beforeHard := s.hardViolationCount()
						beforeTotal := s.totalScore()
						s.applyMove(g, t2)
						s.applyMove(g2, curTable)
						afterHard := s.hardViolationCount()
						afterTotal := s.totalScore()

						if afterHard < beforeHard || (afterHard == beforeHard && afterTotal < beforeTotal-1e-6) {
							improved = true
							swapped = true
							break
						}
						s.applyMove(g2, t2)
						s.applyMove(g, curTable)
					}
					if swapped {
						break
					}
				}
			}
			if swapped {
				continue
			}

			swapProbes := min(24, nGuests-1)
			for p := 0; p < swapProbes; p++ {
				if p&15 == 0 && ctx.Err() != nil {
					return evals
				}
				g2 := rng.IntN(nGuests)
				t2 := s.assign[g2]
				if g2 == g || t2 == curTable {
					continue
				}
				evals++
				beforeHard := s.hardViolationCount()
				beforeTotal := s.totalScore()
				s.applyMove(g, t2)
				s.applyMove(g2, curTable)
				afterHard := s.hardViolationCount()
				afterTotal := s.totalScore()

				if afterHard < beforeHard || (afterHard == beforeHard && afterTotal < beforeTotal-1e-6) {
					improved = true
					break
				}
				// Roll back swap.
				s.applyMove(g2, t2)
				s.applyMove(g, curTable)
			}
		}

		// Also try relocating each hard keep-together block as a single atomic unit.
		if len(prob.hardBlocks) > 0 {
			for _, block := range prob.hardBlocks {
				if ctx.Err() != nil {
					return evals
				}
				prevTables := make([]int, len(block))
				for i, g := range block {
					prevTables[i] = s.assign[g]
				}
				beforeHard := s.hardViolationCount()
				beforeTotal := s.totalScore()
				bestT := -1
				bestH := beforeHard
				bestTot := beforeTotal - 1e-6

				for t := 0; t < nTables; t++ {
					allSame := true
					for _, pt := range prevTables {
						if pt != t {
							allSame = false
							break
						}
					}
					if allSame {
						continue
					}
					evals++
					for _, g := range block {
						if s.assign[g] != t {
							s.applyMove(g, t)
						}
					}
					afterH := s.hardViolationCount()
					afterTot := s.totalScore()
					if afterH < bestH || (afterH == bestH && afterTot < bestTot) {
						bestH = afterH
						bestTot = afterTot
						bestT = t
					}
					for i, g := range block {
						if s.assign[g] != prevTables[i] {
							s.applyMove(g, prevTables[i])
						}
					}
				}
				if bestT >= 0 {
					for _, g := range block {
						if s.assign[g] != bestT {
							s.applyMove(g, bestT)
						}
					}
					improved = true
				}
			}
		}

		if !improved {
			break
		}
	}

	return evals
}

func collectHotGuests(s *solverState) []int {
	prob := s.prob
	var hot []int
	for g, guest := range prob.guests {
		t := s.assign[g]
		if t < 0 {
			hot = append(hot, g)
			continue
		}
		tbl := &prob.tables[t]
		if s.tableOcc[t] > tbl.capacity ||
			(guest.requiresWheelchair && !tbl.wheelchairAccessible) ||
			(guest.pinTableIdx >= 0 && t != guest.pinTableIdx) ||
			(guest.avoidDraught && tbl.nearDoorOrDraught) ||
			(guest.preferredZone != "" && !domain.ZonesMatch(tbl.zone, guest.preferredZone)) {
			hot = append(hot, g)
			continue
		}
		if guest.groupIdx >= 0 {
			grp := &prob.groups[guest.groupIdx]
			if grp.size > 1 && s.groupTables[guest.groupIdx] > grp.minTables {
				hot = append(hot, g)
				continue
			}
		}
		isHotEdge := false
		for _, edge := range guest.conflicts {
			if s.assign[edge.other] == t {
				isHotEdge = true
				break
			}
		}
		if !isHotEdge {
			for _, edge := range guest.keepEdges {
				if s.assign[edge.other] != t {
					isHotEdge = true
					break
				}
			}
		}
		if isHotEdge {
			hot = append(hot, g)
		}
	}
	return hot
}

func pickTargetTable(s *solverState, g, curTable int, rng *rand.Rand) int {
	prob := s.prob
	nTables := len(prob.tables)
	guest := &prob.guests[g]

	// 40% smart target selection (family table or pinned table), 60% uniform random.
	if rng.IntN(10) < 4 {
		if guest.pinTableIdx >= 0 && guest.pinTableIdx != curTable {
			return guest.pinTableIdx
		}
		if guest.groupIdx >= 0 {
			members := prob.groups[guest.groupIdx].members
			if len(members) > 1 {
				mate := members[rng.IntN(len(members))]
				mateTable := s.assign[mate]
				if mateTable >= 0 && mateTable != curTable {
					return mateTable
				}
			}
		}
	}
	return rng.IntN(nTables)
}

func pickSwapPartner(s *solverState, g1, t1 int, rng *rand.Rand) int {
	prob := s.prob
	nGuests := len(prob.guests)
	guest := &prob.guests[g1]

	// 40% of the time for grouped guests, pull a direct O(1) swap partner from a family member's table.
	if guest.groupIdx >= 0 && rng.IntN(10) < 4 {
		members := prob.groups[guest.groupIdx].members
		if len(members) > 1 {
			mate := members[rng.IntN(len(members))]
			targetTable := s.assign[mate]
			if targetTable >= 0 && targetTable != t1 {
				roster := s.tableRoster[targetTable]
				if len(roster) > 0 {
					return roster[rng.IntN(len(roster))]
				}
			}
		}
	}

	return rng.IntN(nGuests)
}

func acceptMove(delta, temp float64, rng *rand.Rand) bool {
	if delta <= 0 {
		return true
	}
	if temp <= 1e-9 {
		return false
	}
	return rng.Float64() < math.Exp(-delta/temp)
}

func updateBest(s *solverState, bestAssign *[]int, bestHard *int, bestScore *float64) bool {
	curHard := s.hardViolationCount()
	curScore := s.totalScore()

	if curHard < *bestHard || (curHard == *bestHard && curScore < *bestScore-1e-6) {
		*bestHard = curHard
		*bestScore = curScore
		copy(*bestAssign, s.assign)
		return true
	}
	return false
}

func newPRNG(seed uint64) *rand.Rand {
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}

func exportAssignments(prob *compiledProblem, assign []int) (map[string]string, map[string][]string) {
	assignments := make(map[string]string, len(prob.guests))
	tableGuests := buildEmptyTableGuests(prob)

	for g, t := range assign {
		if t >= 0 && t < len(prob.tables) {
			gid := prob.guests[g].id
			tid := prob.tables[t].id
			assignments[gid] = tid
			tableGuests[tid] = append(tableGuests[tid], gid)
		}
	}
	return assignments, tableGuests
}

func buildEmptyTableGuests(prob *compiledProblem) map[string][]string {
	out := make(map[string][]string, len(prob.tables))
	for _, tbl := range prob.tables {
		out[tbl.id] = []string{}
	}
	return out
}
