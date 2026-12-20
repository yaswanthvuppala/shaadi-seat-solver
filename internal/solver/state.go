package solver

import (
	"math"
	"sort"

	"shaadi-seating-solver/internal/domain"
)

type conflictNeighbor struct {
	other  int
	weight float64
	hard   bool
}

type keepNeighbor struct {
	other  int
	weight float64
	hard   bool
}

type compiledGuest struct {
	id                 string
	name               string
	groupIdx           int // -1 if ungrouped
	requiresWheelchair bool
	avoidDraught       bool
	draughtWeight      float64
	preferredZone      domain.TableZone
	zoneWeight         float64
	pinTableIdx        int // -1 if unpinned
	pinHard            bool
	pinWeight          float64
	prevTableIdx       int // -1 if newly added or previously unseated
	isNewRSVP          bool
	conflicts          []conflictNeighbor
	keepEdges          []keepNeighbor
}

type compiledGroup struct {
	id             string
	name           string
	size           int
	minTables      int
	splitWeight    float64
	cohesionScale  float64 // familyCohesionPenalty * priority / float64(max(1, size-1))
	splitBase      float64 // familySplitPenalty * priority
	strictTogether bool
	members        []int
}

type compiledTable struct {
	id                   string
	label                string
	capacity             int
	zone                 domain.TableZone
	wheelchairAccessible bool
	nearDoorOrDraught    bool
}

type compiledProblem struct {
	guests        []compiledGuest
	groups        []compiledGroup
	tables        []compiledTable
	weights       domain.PenaltyConfig
	mode          domain.SolveMode
	baseVersion   int
	guestIndex    map[string]int
	tableIndex    map[string]int
	groupIndex    map[string]int
	constraints          []domain.Constraint // active constraints kept for human-readable audit
	hardBlocks           [][]int             // connected components of hard keep_together / strict family guests
	infeasibilityReasons []string
	maxTableCap          int
	hasWheelchair        bool
}

// solverState maintains all O(1) incremental counters for fast Simulated Annealing.
type solverState struct {
	prob *compiledProblem

	assign         []int   // guestIdx -> tableIdx (-1 if unseated)
	tableOcc       []int   // tableIdx -> seated guest count
	tableRoster    [][]int // tableIdx -> slice of seated guest indices (for O(1) swap partner lookup)
	posInTable     []int   // guestIdx -> index within tableRoster[assign[g]]
	groupTableCnt  []int   // flattened [groupIdx * numTables + tableIdx]
	groupTables    []int   // groupIdx -> number of distinct tables with >= 1 member
	groupSumSq     []int64 // groupIdx -> sum over t of (count[g][t])^2
	hardOverflow   int     // total excess seats across all tables
	hardWheelchair int     // wheelchair guests seated at non-accessible tables
	hardConflicts  int     // must-separate pairs seated together
	hardPins       int     // hard pin violations
	hardKeep       int     // hard keep_together violations
	movedCount     int     // previously seated guests moved away from prevTableIdx

	hardPenalty float64
	softPenalty float64
}

func compileProblem(
	plan domain.SeatingPlan,
	prevAssignments map[string]string,
	mode domain.SolveMode,
	weights domain.PenaltyConfig,
) *compiledProblem {
	weights = weights.WithDefaults()
	settings := plan.EffectiveSettings()

	prob := &compiledProblem{
		weights:    weights,
		mode:       mode,
		guestIndex: make(map[string]int, len(plan.Guests)),
		tableIndex: make(map[string]int, len(plan.Tables)),
		groupIndex: make(map[string]int, len(plan.Groups)),
	}

	// Deterministic table ordering so solver results are clean and reproducible with a fixed seed.
	tables := append([]domain.Table(nil), plan.Tables...)
	sort.SliceStable(tables, func(i, j int) bool {
		if tables[i].SortOrder != tables[j].SortOrder {
			return tables[i].SortOrder < tables[j].SortOrder
		}
		return tables[i].ID < tables[j].ID
	})

	prob.tables = make([]compiledTable, len(tables))
	for i, t := range tables {
		zone := domain.NormalizeZone(string(t.Zone))
		if zone == "" {
			zone = domain.ZoneStandard
		}
		prob.tables[i] = compiledTable{
			id:                   t.ID,
			label:                nonEmpty(t.Label, t.ID),
			capacity:             t.Capacity,
			zone:                 zone,
			wheelchairAccessible: t.WheelchairAccessible,
			nearDoorOrDraught:    t.HasDraught(),
		}
		prob.tableIndex[t.ID] = i
		if t.Capacity > prob.maxTableCap {
			prob.maxTableCap = t.Capacity
		}
		if t.WheelchairAccessible {
			prob.hasWheelchair = true
		}
	}
	if prob.maxTableCap <= 0 {
		prob.maxTableCap = 1
	}

	// Register explicit groups plus any implicit GroupIDs referenced by guests.
	groupMeta := make(map[string]domain.Group, len(plan.Groups))
	for _, grp := range plan.Groups {
		groupMeta[grp.ID] = grp
	}
	for _, g := range plan.Guests {
		if g.GroupID != "" {
			if _, ok := groupMeta[g.GroupID]; !ok {
				groupMeta[g.GroupID] = domain.Group{ID: g.GroupID, Name: g.GroupID, Priority: 1}
			}
		}
	}
	groupIDs := make([]string, 0, len(groupMeta))
	for id := range groupMeta {
		groupIDs = append(groupIDs, id)
	}
	sort.Strings(groupIDs)

	prob.groups = make([]compiledGroup, len(groupIDs))
	for i, id := range groupIDs {
		meta := groupMeta[id]
		prio := float64(meta.Priority)
		if prio < 1 {
			prio = 1
		}
		prob.groups[i] = compiledGroup{
			id:             id,
			name:           nonEmpty(meta.Name, id),
			splitBase:      weights.FamilySplitPenalty * prio,
			splitWeight:    prio,
			strictTogether: meta.StrictTogether || settings.FamilyGroupingMode == domain.FamilyGroupingStrict,
		}
		prob.groupIndex[id] = i
	}

	prob.guests = make([]compiledGuest, len(plan.Guests))
	for i, g := range plan.Guests {
		prob.guestIndex[g.ID] = i
		grpIdx := -1
		if g.GroupID != "" {
			if idx, ok := prob.groupIndex[g.GroupID]; ok {
				grpIdx = idx
				prob.groups[idx].size++
				prob.groups[idx].members = append(prob.groups[idx].members, i)
			}
		}

		pinIdx := -1
		if g.PinnedTableID != "" {
			if tidx, ok := prob.tableIndex[g.PinnedTableID]; ok {
				pinIdx = tidx
			}
		}

		prevIdx := -1
		if prevAssignments != nil {
			if prevTableID, seated := prevAssignments[g.ID]; seated {
				if tidx, ok := prob.tableIndex[prevTableID]; ok {
					prevIdx = tidx
				}
			}
		}

		avoidDraught := g.AvoidDraught || (g.IsEffectiveSenior() && settings.SeniorAvoidDraught)
		draughtW := 0.0
		if avoidDraught {
			draughtW = weights.SeniorDraughtPenalty
		}
		prefZone := domain.NormalizeZone(string(g.PreferredZone))
		zoneW := 0.0
		if prefZone != "" {
			zoneW = weights.ZonePreferencePenalty
		}
		pinW := 0.0
		if pinIdx >= 0 {
			pinW = weights.PinViolation
		}

		prob.guests[i] = compiledGuest{
			id:                 g.ID,
			name:               g.Name,
			groupIdx:           grpIdx,
			requiresWheelchair: g.RequiresWheelchair,
			avoidDraught:       avoidDraught,
			draughtWeight:      draughtW,
			preferredZone:      prefZone,
			zoneWeight:         zoneW,
			pinTableIdx:        pinIdx,
			pinHard:            pinIdx >= 0,
			pinWeight:          pinW,
			prevTableIdx:       prevIdx,
			isNewRSVP:          g.IsNewRSVP || (mode == domain.SolveModeMinimalDisruption && prevIdx < 0),
		}
	}

	// Finalize group scale constants once sizes are known.
	for i := range prob.groups {
		sz := prob.groups[i].size
		if sz > 1 {
			prob.groups[i].minTables = (sz + prob.maxTableCap - 1) / prob.maxTableCap
			if prob.groups[i].minTables < 1 {
				prob.groups[i].minTables = 1
			}
			prob.groups[i].cohesionScale = weights.FamilyCohesionPenalty * prob.groups[i].splitWeight / float64(sz-1)
		} else {
			prob.groups[i].minTables = sz
		}
	}

	// Track hard keep-together connected components for atomic placement & block moves.
	parent := make([]int, len(prob.guests))
	for i := range parent {
		parent[i] = i
	}
	var findRoot func(int) int
	findRoot = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	unionIdx := func(a, b int) {
		ra, rb := findRoot(a), findRoot(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}

	pairKey := func(u, v int) int64 {
		if u > v {
			u, v = v, u
		}
		return int64(u)*int64(len(prob.guests)+1) + int64(v)
	}
	seenHardSep := make(map[int64]bool)
	seenHardKeep := make(map[int64]bool)
	addHardSep := func(u, v int, w float64) {
		k := pairKey(u, v)
		if seenHardSep[k] {
			return
		}
		seenHardSep[k] = true
		prob.guests[u].conflicts = append(prob.guests[u].conflicts, conflictNeighbor{other: v, weight: w, hard: true})
		prob.guests[v].conflicts = append(prob.guests[v].conflicts, conflictNeighbor{other: u, weight: w, hard: true})
	}
	addKeepEdge := func(u, v int, w float64, hard bool) {
		if hard {
			k := pairKey(u, v)
			if seenHardKeep[k] {
				return
			}
			seenHardKeep[k] = true
			unionIdx(u, v)
		}
		prob.guests[u].keepEdges = append(prob.guests[u].keepEdges, keepNeighbor{other: v, weight: w, hard: hard})
		prob.guests[v].keepEdges = append(prob.guests[v].keepEdges, keepNeighbor{other: u, weight: w, hard: hard})
	}

	// Compile strict family groups as hard keep-together chains.
	for i := range prob.groups {
		grp := &prob.groups[i]
		if grp.strictTogether && len(grp.members) >= 2 {
			w := weights.KeepTogetherHardWeight
			for m := 1; m < len(grp.members); m++ {
				addKeepEdge(grp.members[m-1], grp.members[m], w, true)
			}
		}
	}

	// Compile active constraints.
	for _, c := range plan.Constraints {
		if !c.Active {
			continue
		}
		prob.constraints = append(prob.constraints, c)

		switch c.Type {
		case domain.ConstraintMustSeparate:
			if len(c.GuestIDs) != 2 {
				continue
			}
			u, okU := prob.guestIndex[c.GuestIDs[0]]
			v, okV := prob.guestIndex[c.GuestIDs[1]]
			if !okU || !okV || u == v {
				continue
			}
			hard := c.Severity != domain.SeveritySoft
			if hard {
				addHardSep(u, v, weights.MustSeparateViolation)
			} else {
				w := positiveOr(c.Weight, weights.FamilySplitPenalty*2)
				prob.guests[u].conflicts = append(prob.guests[u].conflicts, conflictNeighbor{other: v, weight: w, hard: false})
				prob.guests[v].conflicts = append(prob.guests[v].conflicts, conflictNeighbor{other: u, weight: w, hard: false})
			}

		case domain.ConstraintKeepTogether:
			if len(c.GuestIDs) < 2 {
				continue
			}
			hard := c.Severity == domain.SeverityHard
			w := positiveOr(c.Weight, weights.KeepTogetherPenalty)
			if hard {
				w = positiveOr(c.Weight, weights.KeepTogetherHardWeight)
			}
			indices := make([]int, 0, len(c.GuestIDs))
			seenLocal := make(map[int]struct{}, len(c.GuestIDs))
			for _, gid := range c.GuestIDs {
				if idx, ok := prob.guestIndex[gid]; ok {
					if _, dup := seenLocal[idx]; !dup {
						seenLocal[idx] = struct{}{}
						indices = append(indices, idx)
					}
				}
			}
			if hard {
				// Chain edges keep hard components minimal & avoid quadratic penalty inflation.
				for m := 1; m < len(indices); m++ {
					addKeepEdge(indices[m-1], indices[m], w, true)
				}
			} else {
				scale := w
				if len(indices) > 2 {
					scale = w / float64(len(indices)-1)
				}
				for a := 0; a < len(indices); a++ {
					for b := a + 1; b < len(indices); b++ {
						addKeepEdge(indices[a], indices[b], scale, false)
					}
				}
			}

		case domain.ConstraintPinTable:
			tidx, okT := prob.tableIndex[c.TableID]
			if !okT {
				continue
			}
			hard := c.Severity != domain.SeveritySoft
			w := positiveOr(c.Weight, weights.PinViolation)
			if !hard && c.Weight <= 0 {
				w = weights.ZonePreferencePenalty * 2
			}
			for _, gid := range c.GuestIDs {
				if gidx, ok := prob.guestIndex[gid]; ok {
					if prob.guests[gidx].pinTableIdx >= 0 && prob.guests[gidx].pinHard && !hard {
						continue
					}
					prob.guests[gidx].pinTableIdx = tidx
					prob.guests[gidx].pinHard = hard
					prob.guests[gidx].pinWeight = w
				}
			}

		case domain.ConstraintAvoidDraught:
			w := positiveOr(c.Weight, weights.SeniorDraughtPenalty)
			for _, gid := range c.GuestIDs {
				if gidx, ok := prob.guestIndex[gid]; ok {
					prob.guests[gidx].avoidDraught = true
					prob.guests[gidx].draughtWeight = math.Max(prob.guests[gidx].draughtWeight, w)
				}
			}

		case domain.ConstraintPreferZone:
			normZone := domain.NormalizeZone(string(c.Zone))
			if normZone == "" {
				continue
			}
			w := positiveOr(c.Weight, weights.ZonePreferencePenalty)
			for _, gid := range c.GuestIDs {
				if gidx, ok := prob.guestIndex[gid]; ok {
					prob.guests[gidx].preferredZone = normZone
					prob.guests[gidx].zoneWeight = math.Max(prob.guests[gidx].zoneWeight, w)
				}
			}
		}
	}

	// Also compile guest-level mustSitWith / mustSeparateFrom arrays when Solve is called directly
	// without prior SyncGuestRelationConstraints.
	for i, g := range plan.Guests {
		for _, otherID := range g.MustSitWith {
			if j, ok := prob.guestIndex[otherID]; ok && i != j {
				addKeepEdge(i, j, weights.KeepTogetherHardWeight, true)
			}
		}
		for _, otherID := range g.MustSeparateFrom {
			if j, ok := prob.guestIndex[otherID]; ok && i != j {
				addHardSep(i, j, weights.MustSeparateViolation)
			}
		}
	}

	// Materialize multi-guest hard keep-together blocks in deterministic order.
	blockMap := make(map[int][]int)
	for g := range prob.guests {
		r := findRoot(g)
		blockMap[r] = append(blockMap[r], g)
	}
	roots := make([]int, 0, len(blockMap))
	for r, members := range blockMap {
		if len(members) >= 2 {
			roots = append(roots, r)
		}
	}
	sort.Ints(roots)
	for _, r := range roots {
		prob.hardBlocks = append(prob.hardBlocks, blockMap[r])
	}

	// Capture static infeasibility reasons from domain validator so solver outputs always explain impossibilities.
	report := domain.AnalyzePlan(plan)
	for _, issue := range report.Errors {
		prob.infeasibilityReasons = append(prob.infeasibilityReasons, issue.Message)
	}

	return prob
}

func newSolverState(prob *compiledProblem) *solverState {
	nGuests := len(prob.guests)
	nTables := len(prob.tables)
	nGroups := len(prob.groups)

	assign := make([]int, nGuests)
	posInTable := make([]int, nGuests)
	for i := range assign {
		assign[i] = -1
		posInTable[i] = -1
	}

	return &solverState{
		prob:          prob,
		assign:        assign,
		tableOcc:      make([]int, nTables),
		tableRoster:   make([][]int, nTables),
		posInTable:    posInTable,
		groupTableCnt: make([]int, nGroups*nTables),
		groupTables:   make([]int, nGroups),
		groupSumSq:    make([]int64, nGroups),
	}
}

func (s *solverState) hardViolationCount() int {
	return s.hardOverflow + s.hardWheelchair + s.hardConflicts + s.hardPins + s.hardKeep
}

func (s *solverState) totalScore() float64 {
	return s.hardPenalty + s.softPenalty
}

func nonEmpty(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func positiveOr(v, fallback float64) float64 {
	if v > 0 {
		return v
	}
	return fallback
}
