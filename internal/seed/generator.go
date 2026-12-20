package seed

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"shaadi-seating-solver/internal/domain"
)

// Config controls dynamic generation of a realistic wedding dataset at any scale.
type Config struct {
	PlanID        string
	Name          string
	GuestCount    int
	TableCapacity int
	Seed          uint64
}

var familyLastNames = []string{
	"Sharma", "Kapoor", "Mehta", "Patel", "Iyer", "Malhotra",
	"Verma", "Nair", "Rao", "Desai", "Chopra", "Bhatia",
	"Kulkarni", "Joshi", "Singhania", "Banerjee", "Agarwal", "Reddy",
	"Chatterjee", "Khanna", "Menon", "Saxena", "Bansal", "Tiwari",
}

var firstNames = []string{
	"Aarav", "Ananya", "Vivaan", "Diya", "Aditya", "Isha",
	"Rohan", "Kavya", "Arjun", "Meera", "Kabir", "Neha",
	"Siddharth", "Priya", "Vikram", "Riya", "Karan", "Pooja",
	"Nikhil", "Shreya", "Dev", "Tara", "Raj", "Sonia",
	"Dadi", "Nana", "Bua", "Chacha", "Masi", "Mama",
}

var tableThemes = []string{
	"Lotus", "Marigold", "Jasmine", "Saffron", "Peacock", "Diya",
	"Mehndi", "Sangeet", "Mandap", "Baraat", "Rosewood", "Sandalwood",
	"Emerald", "Ruby", "Kundan", "Zari", "Champa", "Banyan",
}

var groupPalette = []string{
	"#E11D48", "#D97706", "#059669", "#2563EB",
	"#7C3AED", "#DB2777", "#0891B2", "#65A30D",
}

// Generate builds a complete, solvable SeatingPlan scaled dynamically to GuestCount and TableCapacity.
func Generate(cfg Config) domain.SeatingPlan {
	if cfg.GuestCount < 1 {
		cfg.GuestCount = 1
	}
	if cfg.TableCapacity < 2 {
		cfg.TableCapacity = 8
	}
	if cfg.Name == "" {
		cfg.Name = fmt.Sprintf("Shaadi Reception (%d Guests)", cfg.GuestCount)
	}

	seedVal := cfg.Seed
	if seedVal == 0 {
		seedVal = uint64(time.Now().UnixNano())
	}
	rng := rand.New(rand.NewPCG(seedVal, seedVal^0x517cc1b727220a95))

	nGuests := cfg.GuestCount
	capPerTable := cfg.TableCapacity

	// Provide ~10% seat slack so realistic multi-size families pack naturally without deadlocks.
	targetSeats := int(math.Ceil(float64(nGuests) * 1.10))
	nTables := (targetSeats + capPerTable - 1) / capPerTable
	if nTables < 1 {
		nTables = 1
	}
	if nGuests >= 8 && nTables < 2 {
		nTables = 2
	}

	// Calculate accessibility & draught table quotas proportionally so generated instances are feasible.
	wheelchairTargetGuests := nGuests / 20 // ~5%
	if nGuests >= 15 && wheelchairTargetGuests == 0 {
		wheelchairTargetGuests = 1
	}
	neededWheelchairTables := (wheelchairTargetGuests+capPerTable-1)/capPerTable + 1
	if neededWheelchairTables > nTables {
		neededWheelchairTables = nTables
	}
	minAccessibleTables := max(neededWheelchairTables, int(math.Ceil(float64(nTables)*0.20)))
	if minAccessibleTables > nTables {
		minAccessibleTables = nTables
	}

	draughtTablesTarget := int(math.Floor(float64(nTables) * 0.20))
	if draughtTablesTarget >= nTables {
		draughtTablesTarget = max(0, nTables-1)
	}

	vipTablesTarget := max(1, int(math.Round(float64(nTables)*0.15)))
	warmTablesTarget := max(0, int(math.Round(float64(nTables)*0.20)))
	danceTablesTarget := max(0, int(math.Round(float64(nTables)*0.15)))

	tables := make([]domain.Table, nTables)
	for i := 0; i < nTables; i++ {
		zone := domain.ZoneStandard
		switch {
		case i < vipTablesTarget:
			zone = domain.ZoneVIP
		case i < vipTablesTarget+warmTablesTarget:
			zone = domain.ZoneWarm
		case i < vipTablesTarget+warmTablesTarget+danceTablesTarget:
			zone = domain.ZoneDanceFloor
		}

		// Keep VIP and warm tables away from doors/draughts; place door/draught tables at the tail.
		nearDoor := i >= nTables-draughtTablesTarget && zone != domain.ZoneVIP && zone != domain.ZoneWarm
		wheelchairOK := i < minAccessibleTables

		theme := tableThemes[i%len(tableThemes)]
		if nTables > len(tableThemes) {
			theme = fmt.Sprintf("%s %d", theme, (i/len(tableThemes))+1)
		}

		tables[i] = domain.Table{
			ID:                   fmt.Sprintf("tbl_%03d", i+1),
			Label:                fmt.Sprintf("Table %02d · %s", i+1, theme),
			Capacity:             capPerTable,
			Zone:                 zone,
			WheelchairAccessible: wheelchairOK,
			NearDoorOrDraught:    nearDoor,
			SortOrder:            i + 1,
		}
	}

	// Partition guests dynamically into realistic families and friend groups.
	var groups []domain.Group
	guests := make([]domain.Guest, 0, nGuests)
	remaining := nGuests
	groupSeq := 0
	guestSeq := 0

	sides := []string{"bride", "groom", "mutual"}
	maxFamSize := min(7, capPerTable)
	if maxFamSize < 2 {
		maxFamSize = 2
	}

	vipGuestQuota := vipTablesTarget * capPerTable * 3 / 4
	warmGuestQuota := warmTablesTarget * capPerTable * 3 / 4
	wheelchairAssigned := 0
	seniorQuota := max(0, (nTables-draughtTablesTarget)*capPerTable/3)
	seniorAssigned := 0
	vipAssigned := 0
	warmAssigned := 0

	for remaining > 0 {
		// ~12% solo friends/colleagues, otherwise families of 2..maxFamSize
		famSize := 1
		if remaining >= 2 && rng.IntN(100) >= 12 {
			famSize = 2 + rng.IntN(maxFamSize-1)
		}
		if famSize > remaining {
			famSize = remaining
		}

		groupSeq++
		lastName := familyLastNames[(groupSeq-1)%len(familyLastNames)]
		famTitle := fmt.Sprintf("%s Family", lastName)
		if groupSeq > len(familyLastNames) {
			famTitle = fmt.Sprintf("%s Family #%d", lastName, (groupSeq-1)/len(familyLastNames)+1)
		}
		if famSize == 1 {
			famTitle = fmt.Sprintf("%s (Solo Guest)", lastName)
		}

		grpID := ""
		if famSize >= 2 {
			grpID = fmt.Sprintf("grp_%04d", groupSeq)
			groups = append(groups, domain.Group{
				ID:       grpID,
				Name:     famTitle,
				Side:     sides[groupSeq%len(sides)],
				Priority: 1,
				Color:    groupPalette[(groupSeq-1)%len(groupPalette)],
			})
		}

		// Family-wide preferred zone occasionally shared by an entire household
		var familyZone domain.TableZone
		rollZone := rng.IntN(100)
		if rollZone < 10 && vipAssigned+famSize <= vipGuestQuota {
			familyZone = domain.ZoneVIP
			vipAssigned += famSize
		} else if rollZone >= 10 && rollZone < 22 && warmAssigned+famSize <= warmGuestQuota {
			familyZone = domain.ZoneWarm
			warmAssigned += famSize
		}

		for m := 0; m < famSize; m++ {
			guestSeq++
			first := firstNames[(guestSeq+m*3)%len(firstNames)]
			fullName := fmt.Sprintf("%s %s", first, lastName)
			if guestSeq > len(firstNames)*len(familyLastNames) {
				fullName = fmt.Sprintf("%s %s #%d", first, lastName, guestSeq)
			}

			isWC := false
			if wheelchairAssigned < wheelchairTargetGuests && rng.IntN(100) < 8 {
				isWC = true
				wheelchairAssigned++
			}

			isSenior := false
			if seniorAssigned < seniorQuota && rng.IntN(100) < 12 {
				isSenior = true
				seniorAssigned++
			}

			guests = append(guests, domain.Guest{
				ID:                 fmt.Sprintf("gst_%04d", guestSeq),
				Name:               fullName,
				GroupID:            grpID,
				RequiresWheelchair: isWC,
				IsSenior:           isSenior,
				PreferredZone:      familyZone,
			})
		}

		remaining -= famSize
	}

	// Top up wheelchair count if RNG came up short on smaller datasets.
	for i := 0; i < len(guests) && wheelchairAssigned < wheelchairTargetGuests; i += max(1, len(guests)/max(1, wheelchairTargetGuests)) {
		if !guests[i].RequiresWheelchair {
			guests[i].RequiresWheelchair = true
			wheelchairAssigned++
		}
	}

	// Generate "must_separate" conflict pairs across different families.
	var constraints []domain.Constraint
	if nTables >= 2 && nGuests >= 10 {
		numConflicts := max(1, nGuests/40)
		conflictReasons := []string{
			"Family feud — keep at separate tables",
			"Ex-partners — keep apart",
			"Business rivalry — avoid seating together",
			"Political debate risk — separate tables",
		}
		usedPairs := make(map[string]struct{})
		attempts := 0
		for len(constraints) < numConflicts && attempts < numConflicts*10 {
			attempts++
			a := rng.IntN(nGuests)
			b := rng.IntN(nGuests)
			if a == b {
				continue
			}
			if guests[a].GroupID != "" && guests[a].GroupID == guests[b].GroupID {
				continue
			}
			if a > b {
				a, b = b, a
			}
			key := fmt.Sprintf("%d:%d", a, b)
			if _, dup := usedPairs[key]; dup {
				continue
			}
			usedPairs[key] = struct{}{}
			idx := len(constraints) + 1
			constraints = append(constraints, domain.Constraint{
				ID:       fmt.Sprintf("cst_%04d", idx),
				Type:     domain.ConstraintMustSeparate,
				Severity: domain.SeverityHard,
				GuestIDs: []string{guests[a].ID, guests[b].ID},
				Reason:   conflictReasons[(idx-1)%len(conflictReasons)],
				Active:   true,
			})
		}
	}

	now := time.Now().UTC()
	return domain.SeatingPlan{
		ID:            cfg.PlanID,
		Name:          cfg.Name,
		Version:       1,
		Guests:        guests,
		Groups:        groups,
		Tables:        tables,
		Constraints:   constraints,
		PenaltyConfig: domain.DefaultPenaltyConfig(),
		Assignments:   map[string]string{},
		TableGuests:   map[string][]string{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}
