package domain

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	reAvoidDraught = regexp.MustCompile(`(?i)\b(avoid\s+draught|no\s+draught|avoid\s+draft|no\s+draft|away\s+from\s+(?:the\s+)?(?:door|entrance|exit|draught|draft|window|ac|air\s+conditioning)|draft[-\s]?free|draught[-\s]?free|draughty|drafty|cold\s+air|breeze|chilly|near\s+(?:the\s+)?(?:door|entrance|exit)\s*(?:no|avoid))\b`)
	reWheelchair   = regexp.MustCompile(`(?i)\b(wheelchair|wheel\s*chair|mobility\s+scooter|accessible\s+table|step[-\s]?free|ramp\s+access|needs\s+(?:a\s+)?ramp|no\s+stairs|ground\s+level)\b`)
	rePreferWarm   = regexp.MustCompile(`(?i)\b(prefer(?:s|red)?\s+warm|warm\s+zone|warm\s+table|near\s+(?:the\s+)?heater|warmer\s+area|warm\s+seating|cozy\s+table|cozy\s+area)\b`)
	rePreferVIP    = regexp.MustCompile(`(?i)\b(prefer(?:s|red)?\s+vip|vip\s+zone|vip\s+table|vip\s+seating|head\s+table|front\s+row)\b`)
	rePreferQuiet  = regexp.MustCompile(`(?i)\b(quiet\s+area|quiet\s+corner|quiet\s+table|neutral\s+zone|prefer(?:s|red)?\s+neutral)\b`)
	reSitWith      = regexp.MustCompile(`(?i)\b(must\s+sit\s+with|always\s+sit\s+with|strictly\s+sit\s+with|keep\s+(?:together\s+)?with|seat\s+with|sit\s+with|together\s+with|prefer(?:s)?\s+(?:to\s+)?sit\s+with|would\s+like\s+to\s+sit\s+with|please\s+sit\s+with)\s+([a-z][a-z\s.,&'-]{1,80})`)
	reSeparateFrom = regexp.MustCompile(`(?i)\b(must\s+separate\s+from|separate\s+from|cannot\s+sit\s+with|can't\s+sit\s+with|never\s+seat\s+with|do\s+not\s+seat\s+with|don't\s+seat\s+with|keep\s+apart\s+from|away\s+from|avoid\s+sitting\s+with|not\s+with)\s+([a-z][a-z\s.,&'-]{1,80})`)
	rePinTable     = regexp.MustCompile(`(?i)\b(pin\s+to|assign\s+to|seat\s+at|place\s+at|must\s+be\s+at)\s+(?:table\s+)?([a-z0-9][a-z0-9\s·._-]{0,36})`)
	reHardCue      = regexp.MustCompile(`(?i)\b(must|strictly|always|cannot|can't|never|required)\b`)
	reSoftCue      = regexp.MustCompile(`(?i)\b(prefer|prefers|preferred|ideally|if\s+possible|would\s+like|please)\b`)
)

// NoteInterpretationResult bundles suggested structured constraints and honest status entries.
type NoteInterpretationResult struct {
	Entries              []InterpretedNote `json:"entries"`
	SuggestedConstraints []Constraint      `json:"suggestedConstraints"`
	WheelchairGuestIDs   []string          `json:"wheelchairGuestIds,omitempty"`
	Provider             string            `json:"provider,omitempty"`       // "deterministic" | "bedrock"
	FallbackReason       string            `json:"fallbackReason,omitempty"` // populated if Bedrock fell back
}

// InterpretNotes parses free-text notes across guests into structured seating rule suggestions.
// Unsupported phrases are explicitly flagged as "unsupported" so the app never silently drops notes
// or falsely claims unsupported text was applied.
func InterpretNotes(plan SeatingPlan) NoteInterpretationResult {
	res := NoteInterpretationResult{
		Entries:              []InterpretedNote{},
		SuggestedConstraints: []Constraint{},
		Provider:             "deterministic",
	}

	guestNameIdx := buildUniqueGuestLookup(plan.Guests)
	groupLookup := buildUniqueGroupLookup(plan.Groups, plan.Guests)
	tableNameIdx := buildUniqueTableLookup(plan.Tables)
	existingSig := buildExistingConstraintSignatures(plan.Constraints)
	noteSeq := 0
	cstSeq := 0

	addSuggested := func(nid, guestID, guestName, clause string, c Constraint, summary string) {
		sig := constraintSignature(c)
		if existingSig[sig] {
			res.Entries = append(res.Entries, InterpretedNote{
				ID:         nid,
				GuestID:    guestID,
				GuestName:  guestName,
				SourceText: clause,
				Status:     "already_applied",
				Summary:    fmt.Sprintf("Already enforced: %s", summary),
			})
			return
		}
		cstSeq++
		c.ID = fmt.Sprintf("note_cst_%d", cstSeq)
		res.SuggestedConstraints = append(res.SuggestedConstraints, c)
		res.Entries = append(res.Entries, InterpretedNote{
			ID:           nid,
			GuestID:      guestID,
			GuestName:    guestName,
			SourceText:   clause,
			Status:       "suggested",
			Summary:      summary,
			ConstraintID: c.ID,
		})
	}

	for _, g := range plan.Guests {
		raw := strings.TrimSpace(g.Notes)
		if raw == "" {
			continue
		}
		ackSet := make(map[string]bool, len(g.AcknowledgedNotes))
		for _, a := range g.AcknowledgedNotes {
			ackSet[strings.ToLower(strings.TrimSpace(a))] = true
		}

		for _, clause := range splitNoteClauses(raw) {
			clause = strings.TrimSpace(clause)
			if clause == "" {
				continue
			}
			noteSeq++
			nid := fmt.Sprintf("note_%d", noteSeq)
			if ackSet[strings.ToLower(clause)] {
				res.Entries = append(res.Entries, InterpretedNote{
					ID:         nid,
					GuestID:    g.ID,
					GuestName:  g.Name,
					SourceText: clause,
					Status:     "acknowledged",
					Summary:    "Marked informational only — not enforced by solver.",
				})
				continue
			}

			matched := false

			if reWheelchair.MatchString(clause) {
				matched = true
				if g.RequiresWheelchair {
					res.Entries = append(res.Entries, InterpretedNote{
						ID:         nid + "_wc",
						GuestID:    g.ID,
						GuestName:  g.Name,
						SourceText: clause,
						Status:     "already_applied",
						Summary:    fmt.Sprintf("Already enforced: %s requires a wheelchair-accessible table.", g.Name),
					})
				} else {
					res.WheelchairGuestIDs = append(res.WheelchairGuestIDs, g.ID)
					res.Entries = append(res.Entries, InterpretedNote{
						ID:         nid + "_wc",
						GuestID:    g.ID,
						GuestName:  g.Name,
						SourceText: clause,
						Status:     "suggested",
						Summary:    fmt.Sprintf("Mark %s as requiring wheelchair-accessible table (hard rule)", g.Name),
					})
				}
			}

			if reAvoidDraught.MatchString(clause) {
				matched = true
				addSuggested(
					nid+"_d", g.ID, g.Name, clause,
					Constraint{
						Type:     ConstraintAvoidDraught,
						Severity: SeveritySoft,
						GuestIDs: []string{g.ID},
						Reason:   fmt.Sprintf("From note: %q", clause),
						Source:   "note",
						Active:   true,
					},
					fmt.Sprintf("Prefer draught-free table away from doors for %s (soft)", g.Name),
				)
			}

			if rePreferWarm.MatchString(clause) {
				matched = true
				addSuggested(
					nid+"_w", g.ID, g.Name, clause,
					Constraint{
						Type:     ConstraintPreferZone,
						Severity: SeveritySoft,
						GuestIDs: []string{g.ID},
						Zone:     ZoneWarm,
						Reason:   fmt.Sprintf("From note: %q", clause),
						Source:   "note",
						Active:   true,
					},
					fmt.Sprintf("Prefer Warm Zone table for %s (soft)", g.Name),
				)
			}

			if rePreferVIP.MatchString(clause) {
				matched = true
				addSuggested(
					nid+"_v", g.ID, g.Name, clause,
					Constraint{
						Type:     ConstraintPreferZone,
						Severity: SeveritySoft,
						GuestIDs: []string{g.ID},
						Zone:     ZoneVIP,
						Reason:   fmt.Sprintf("From note: %q", clause),
						Source:   "note",
						Active:   true,
					},
					fmt.Sprintf("Prefer VIP Zone table for %s (soft)", g.Name),
				)
			}

			if rePreferQuiet.MatchString(clause) {
				matched = true
				addSuggested(
					nid+"_n", g.ID, g.Name, clause,
					Constraint{
						Type:     ConstraintPreferZone,
						Severity: SeveritySoft,
						GuestIDs: []string{g.ID},
						Zone:     ZoneNeutral,
						Reason:   fmt.Sprintf("From note: %q", clause),
						Source:   "note",
						Active:   true,
					},
					fmt.Sprintf("Prefer Neutral/quiet table for %s (soft)", g.Name),
				)
			}

			if m := reSeparateFrom.FindStringSubmatch(clause); len(m) == 3 {
				targets := splitTargetNames(cleanTargetPhrase(m[2]))
				nonEnv := make([]string, 0, len(targets))
				for _, t := range targets {
					if !isEnvironmentalPhrase(t) {
						nonEnv = append(nonEnv, t)
					}
				}
				if len(nonEnv) > 0 {
					matched = true
					sev := SeverityHard
					sevLabel := "hard rule"
					if reSoftCue.MatchString(m[1]) && !reHardCue.MatchString(m[1]) {
						sev = SeveritySoft
						sevLabel = "soft preference"
					}
					for idx, targetRaw := range nonEnv {
						target, reason := resolveUniqueGuest(targetRaw, g.ID, guestNameIdx)
						if target == nil {
							res.Entries = append(res.Entries, InterpretedNote{
								ID:         fmt.Sprintf("%s_sep_%d", nid, idx),
								GuestID:    g.ID,
								GuestName:  g.Name,
								SourceText: clause,
								Status:     "unsupported",
								Summary:    reason,
							})
							continue
						}
						addSuggested(
							fmt.Sprintf("%s_sep_%d", nid, idx), g.ID, g.Name, clause,
							Constraint{
								Type:     ConstraintMustSeparate,
								Severity: sev,
								GuestIDs: []string{g.ID, target.ID},
								Reason:   fmt.Sprintf("From note: %q", clause),
								Source:   "note",
								Active:   true,
							},
							fmt.Sprintf("Separate %s from %s (%s)", g.Name, target.Name, sevLabel),
						)
					}
				}
			}

			if m := reSitWith.FindStringSubmatch(clause); len(m) == 3 && !reSeparateFrom.MatchString(clause) {
				matched = true
				rawTarget := cleanTargetPhrase(m[2])
				sev := SeveritySoft
				sevLabel := "soft preference"
				if reHardCue.MatchString(m[1]) {
					sev = SeverityHard
					sevLabel = "hard rule"
				}

				// First check for unique family/group match (e.g. "sit with the Sharma family").
				if memberIDs, grpName, ok := resolveUniqueGroupMembers(rawTarget, g.ID, groupLookup); ok && len(memberIDs) >= 2 {
					addSuggested(
						nid+"_grp", g.ID, g.Name, clause,
						Constraint{
							Type:     ConstraintKeepTogether,
							Severity: sev,
							GuestIDs: memberIDs,
							Reason:   fmt.Sprintf("From note: %q", clause),
							Source:   "note",
							Active:   true,
						},
						fmt.Sprintf("Keep %s with %s (%s)", g.Name, grpName, sevLabel),
					)
				} else {
					targets := splitTargetNames(rawTarget)
					resolvedIDs := []string{g.ID}
					resolvedNames := []string{g.Name}
					seen := map[string]bool{g.ID: true}
					for idx, tRaw := range targets {
						target, reason := resolveUniqueGuest(tRaw, g.ID, guestNameIdx)
						if target == nil {
							res.Entries = append(res.Entries, InterpretedNote{
								ID:         fmt.Sprintf("%s_tog_u_%d", nid, idx),
								GuestID:    g.ID,
								GuestName:  g.Name,
								SourceText: clause,
								Status:     "unsupported",
								Summary:    reason,
							})
							continue
						}
						if !seen[target.ID] {
							seen[target.ID] = true
							resolvedIDs = append(resolvedIDs, target.ID)
							resolvedNames = append(resolvedNames, target.Name)
						}
					}
					if len(resolvedIDs) >= 2 {
						addSuggested(
							nid+"_tog", g.ID, g.Name, clause,
							Constraint{
								Type:     ConstraintKeepTogether,
								Severity: sev,
								GuestIDs: resolvedIDs,
								Reason:   fmt.Sprintf("From note: %q", clause),
								Source:   "note",
								Active:   true,
							},
							fmt.Sprintf("Keep together: %s (%s)", strings.Join(resolvedNames, ", "), sevLabel),
						)
					}
				}
			}

			if !matched {
				if m := rePinTable.FindStringSubmatch(clause); len(m) == 3 {
					targetRaw := cleanTargetPhrase(m[2])
					if tbl, ok := tableNameIdx[strings.ToLower(targetRaw)]; ok {
						matched = true
						addSuggested(
							nid+"_pin", g.ID, g.Name, clause,
							Constraint{
								Type:     ConstraintPinTable,
								Severity: SeverityHard,
								GuestIDs: []string{g.ID},
								TableID:  tbl.ID,
								Reason:   fmt.Sprintf("From note: %q", clause),
								Source:   "note",
								Active:   true,
							},
							fmt.Sprintf("Pin %s to %s (hard rule)", g.Name, tbl.Label),
						)
					}
				}
			}

			if !matched {
				res.Entries = append(res.Entries, InterpretedNote{
					ID:         nid,
					GuestID:    g.ID,
					GuestName:  g.Name,
					SourceText: clause,
					Status:     "unsupported",
					Summary:    "Unsupported free-text instruction — not applied automatically. Use Seating Rules to convert it or mark informational only.",
				})
			}
		}
	}

	return res
}

func splitNoteClauses(raw string) []string {
	repl := strings.NewReplacer("\n", ";", ".", ";", "|", ";")
	parts := strings.Split(repl.Replace(raw), ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func cleanTargetPhrase(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, ".,;!?")
	for _, stop := range []string{" please", " asap", " strictly", " always", " if possible"} {
		if strings.HasSuffix(strings.ToLower(s), stop) {
			s = strings.TrimSpace(s[:len(s)-len(stop)])
		}
	}
	return s
}

func splitTargetNames(raw string) []string {
	norm := strings.ReplaceAll(raw, "&", ",")
	norm = regexp.MustCompile(`(?i)\s+and\s+`).ReplaceAllString(norm, ",")
	parts := strings.Split(norm, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		s = regexp.MustCompile(`(?i)^the\s+`).ReplaceAllString(s, "")
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isEnvironmentalPhrase(target string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	for _, prefix := range []string{"the door", "door", "entrance", "the entrance", "exit", "the exit", "draught", "draft", "the window", "window", "ac", "the ac", "air conditioning", "speaker", "loud"} {
		if lower == prefix || strings.HasPrefix(lower, prefix+" ") {
			return true
		}
	}
	return false
}

type guestLookup struct {
	full  map[string][]Guest
	first map[string][]Guest
}

func buildUniqueGuestLookup(guests []Guest) guestLookup {
	l := guestLookup{
		full:  make(map[string][]Guest, len(guests)),
		first: make(map[string][]Guest, len(guests)),
	}
	for _, g := range guests {
		key := strings.ToLower(strings.TrimSpace(g.Name))
		if key != "" {
			l.full[key] = append(l.full[key], g)
		}
		parts := strings.Fields(key)
		if len(parts) > 0 {
			l.first[parts[0]] = append(l.first[parts[0]], g)
		}
	}
	return l
}

func resolveUniqueGuest(raw, selfID string, lookup guestLookup) (*Guest, string) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return nil, "Could not identify target guest name in note."
	}
	filterSelf := func(list []Guest) []Guest {
		out := make([]Guest, 0, len(list))
		for _, g := range list {
			if g.ID != selfID {
				out = append(out, g)
			}
		}
		return out
	}
	if matches := filterSelf(lookup.full[key]); len(matches) == 1 {
		cp := matches[0]
		return &cp, ""
	} else if len(matches) > 1 {
		return nil, fmt.Sprintf("Multiple guests match %q — please add this rule manually in Seating Rules.", raw)
	}
	if matches := filterSelf(lookup.first[key]); len(matches) == 1 {
		cp := matches[0]
		return &cp, ""
	} else if len(matches) > 1 {
		return nil, fmt.Sprintf("Multiple guests share first name %q — use full name or add manually in Seating Rules.", raw)
	}
	return nil, fmt.Sprintf("No registered guest named %q found — instruction was not applied.", raw)
}

type groupEntry struct {
	group     Group
	memberIDs []string
}

func buildUniqueGroupLookup(groups []Group, guests []Guest) map[string]groupEntry {
	membersByGrp := make(map[string][]string)
	for _, g := range guests {
		if g.GroupID != "" {
			membersByGrp[g.GroupID] = append(membersByGrp[g.GroupID], g.ID)
		}
	}
	counts := make(map[string]int)
	rawMap := make(map[string]groupEntry)
	for _, grp := range groups {
		name := strings.ToLower(strings.TrimSpace(grp.Name))
		if name == "" {
			continue
		}
		entry := groupEntry{group: grp, memberIDs: membersByGrp[grp.ID]}
		counts[name]++
		rawMap[name] = entry
		trimmed := strings.TrimSpace(strings.TrimSuffix(name, "family"))
		if trimmed != "" && trimmed != name {
			counts[trimmed]++
			rawMap[trimmed] = entry
		}
	}
	out := make(map[string]groupEntry)
	for k, v := range rawMap {
		if counts[k] == 1 {
			out[k] = v
		}
	}
	return out
}

func resolveUniqueGroupMembers(raw, selfID string, lookup map[string]groupEntry) ([]string, string, bool) {
	cleaned := strings.ToLower(strings.TrimSpace(regexp.MustCompile(`(?i)^the\s+`).ReplaceAllString(raw, "")))
	entry, ok := lookup[cleaned]
	if !ok {
		return nil, "", false
	}
	seen := map[string]bool{selfID: true}
	out := []string{selfID}
	for _, mid := range entry.memberIDs {
		if !seen[mid] {
			seen[mid] = true
			out = append(out, mid)
		}
	}
	return out, entry.group.Name, true
}

func buildUniqueTableLookup(tables []Table) map[string]Table {
	counts := make(map[string]int, len(tables)*2)
	byKey := make(map[string]Table, len(tables)*2)
	for _, t := range tables {
		for _, raw := range []string{t.Label, t.ID} {
			key := strings.ToLower(strings.TrimSpace(raw))
			if key == "" {
				continue
			}
			counts[key]++
			byKey[key] = t
			if strings.HasPrefix(key, "table ") {
				short := strings.TrimSpace(strings.TrimPrefix(key, "table "))
				if short != "" {
					counts[short]++
					byKey[short] = t
				}
			}
		}
	}
	out := make(map[string]Table)
	for k, t := range byKey {
		if counts[k] == 1 {
			out[k] = t
		}
	}
	return out
}

func buildExistingConstraintSignatures(constraints []Constraint) map[string]bool {
	out := make(map[string]bool, len(constraints))
	for _, c := range constraints {
		if !c.Active {
			continue
		}
		out[constraintSignature(c)] = true
	}
	return out
}

func constraintSignature(c Constraint) string {
	ids := append([]string(nil), c.GuestIDs...)
	sort.Strings(ids)
	return fmt.Sprintf("%s|%s|%s|%s", c.Type, strings.Join(ids, ","), c.TableID, NormalizeZone(string(c.Zone)))
}
