package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"shaadi-seating-solver/internal/domain"
)

const (
	// DefaultModelID targets Amazon Nova Micro via APAC cross-region inference profile for ap-south-1.
	DefaultModelID = "apac.amazon.nova-micro-v1:0"
	// MaxOutputTokens is ALWAYS set explicitly to prevent reserving max model quota (ThrottlingException).
	MaxOutputTokens int32 = 512
	defaultTimeout        = 12 * time.Second
)

// ConverseAPI is the minimal Bedrock Runtime subset needed for note interpretation.
type ConverseAPI interface {
	Converse(ctx context.Context, params *bedrockruntime.ConverseInput, optFns ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

// Interpreter parses free-text guest notes into structured rule suggestions.
type Interpreter interface {
	Interpret(ctx context.Context, plan domain.SeatingPlan) domain.NoteInterpretationResult
}

// DeterministicInterpreter uses local rule patterns with zero external calls.
type DeterministicInterpreter struct{}

func (DeterministicInterpreter) Interpret(_ context.Context, plan domain.SeatingPlan) domain.NoteInterpretationResult {
	return domain.InterpretNotes(plan)
}

// BedrockInterpreter invokes Amazon Bedrock's Converse API with strict post-validation and honest fallback.
type BedrockInterpreter struct {
	client  ConverseAPI
	modelID string
	timeout time.Duration
}

// NewBedrockInterpreter constructs a Bedrock Converse interpreter.
func NewBedrockInterpreter(client ConverseAPI, modelID string) *BedrockInterpreter {
	if strings.TrimSpace(modelID) == "" {
		modelID = DefaultModelID
	}
	return &BedrockInterpreter{
		client:  client,
		modelID: modelID,
		timeout: defaultTimeout,
	}
}

type llmOutput struct {
	Rules []struct {
		SourceGuestID string   `json:"sourceGuestId"`
		SourceText    string   `json:"sourceText"`
		Status        string   `json:"status"` // "suggested" | "unsupported"
		Type          string   `json:"type"`
		Severity      string   `json:"severity"`
		GuestIDs      []string `json:"guestIds"`
		TableID       string   `json:"tableId"`
		Zone          string   `json:"zone"`
		Summary       string   `json:"summary"`
	} `json:"rules"`
	WheelchairGuestIDs []string `json:"wheelchairGuestIds"`
}

// Interpret invokes Bedrock Converse API; on any API/schema error it falls back cleanly to the
// deterministic Go parser and reports fallbackReason so the UI never hides what actually ran.
func (b *BedrockInterpreter) Interpret(ctx context.Context, plan domain.SeatingPlan) domain.NoteInterpretationResult {
	hasNotes := false
	for _, g := range plan.Guests {
		if strings.TrimSpace(g.Notes) != "" {
			hasNotes = true
			break
		}
	}
	if !hasNotes {
		return domain.NoteInterpretationResult{
			Entries:              []domain.InterpretedNote{},
			SuggestedConstraints: []domain.Constraint{},
			Provider:             "bedrock",
		}
	}

	callCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()

	prompt := buildPrompt(plan)
	sysText := `You extract wedding seating rules strictly as JSON from free-text guest notes.
Return ONLY a JSON object with keys "rules" (array) and "wheelchairGuestIds" (array of guest IDs).
Each rule item has: sourceGuestId, sourceText, status ("suggested" or "unsupported"), type ("must_separate" | "keep_together" | "pin_table" | "avoid_draught" | "prefer_zone" | ""), severity ("hard" or "soft"), guestIds (array of valid guest IDs only), tableId (valid table ID or ""), zone ("warm" | "vip" | "neutral" | ""), summary (short honest sentence).
Never invent guest IDs or table IDs. If an instruction is dietary, ambiguous, or unrelated to seating constraints, mark status="unsupported".`

	out, err := b.client.Converse(callCtx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(b.modelID),
		System: []brtypes.SystemContentBlock{
			&brtypes.SystemContentBlockMemberText{Value: sysText},
		},
		Messages: []brtypes.Message{
			{
				Role: brtypes.ConversationRoleUser,
				Content: []brtypes.ContentBlock{
					&brtypes.ContentBlockMemberText{Value: prompt},
				},
			},
		},
		InferenceConfig: &brtypes.InferenceConfiguration{
			MaxTokens:   aws.Int32(MaxOutputTokens),
			Temperature: aws.Float32(0),
		},
	})
	if err != nil {
		fb := domain.InterpretNotes(plan)
		fb.Provider = "deterministic"
		fb.FallbackReason = fmt.Sprintf("Bedrock unavailable (%v) — used local deterministic parser.", err)
		return fb
	}

	rawText := extractConverseText(out)
	jsonText := extractJSONObject(rawText)
	var parsed llmOutput
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		fb := domain.InterpretNotes(plan)
		fb.Provider = "deterministic"
		fb.FallbackReason = "Bedrock returned non-JSON output — used local deterministic parser."
		return fb
	}

	return validateLLMOutput(plan, parsed)
}

func buildPrompt(plan domain.SeatingPlan) string {
	type guestInfo struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Notes string `json:"notes,omitempty"`
	}
	type tableInfo struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Zone  string `json:"zone"`
	}
	type groupInfo struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	payload := struct {
		Guests []guestInfo `json:"guests"`
		Groups []groupInfo `json:"groups"`
		Tables []tableInfo `json:"tables"`
	}{}
	for _, g := range plan.Guests {
		payload.Guests = append(payload.Guests, guestInfo{ID: g.ID, Name: g.Name, Notes: g.Notes})
	}
	for _, grp := range plan.Groups {
		payload.Groups = append(payload.Groups, groupInfo{ID: grp.ID, Name: grp.Name})
	}
	for _, t := range plan.Tables {
		payload.Tables = append(payload.Tables, tableInfo{ID: t.ID, Label: t.Label, Zone: string(t.Zone)})
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func extractConverseText(out *bedrockruntime.ConverseOutput) string {
	if out == nil || out.Output == nil {
		return ""
	}
	msg, ok := out.Output.(*brtypes.ConverseOutputMemberMessage)
	if !ok {
		return ""
	}
	var sb strings.Builder
	for _, blk := range msg.Value.Content {
		if t, ok := blk.(*brtypes.ContentBlockMemberText); ok {
			sb.WriteString(t.Value)
		}
	}
	return sb.String()
}

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "{"); idx >= 0 {
		if end := strings.LastIndex(s, "}"); end > idx {
			return s[idx : end+1]
		}
	}
	return s
}

// validateLLMOutput treats every Bedrock field as untrusted input and validates IDs/enums strictly.
func validateLLMOutput(plan domain.SeatingPlan, parsed llmOutput) domain.NoteInterpretationResult {
	res := domain.NoteInterpretationResult{
		Entries:              []domain.InterpretedNote{},
		SuggestedConstraints: []domain.Constraint{},
		Provider:             "bedrock",
	}

	guestByID := make(map[string]domain.Guest, len(plan.Guests))
	guestIDSet := make(map[string]struct{}, len(plan.Guests))
	for _, g := range plan.Guests {
		guestByID[g.ID] = g
		guestIDSet[g.ID] = struct{}{}
	}
	tableIDSet := make(map[string]struct{}, len(plan.Tables))
	for _, t := range plan.Tables {
		tableIDSet[t.ID] = struct{}{}
	}

	seenWC := make(map[string]bool)
	for _, gid := range parsed.WheelchairGuestIDs {
		if _, ok := guestIDSet[gid]; ok && !seenWC[gid] {
			seenWC[gid] = true
			if !guestByID[gid].RequiresWheelchair {
				res.WheelchairGuestIDs = append(res.WheelchairGuestIDs, gid)
			}
		}
	}

	cstSeq := 0
	for i, r := range parsed.Rules {
		nid := fmt.Sprintf("br_note_%d", i+1)
		g := guestByID[r.SourceGuestID]
		// Honor explicit user acknowledgments even when Bedrock runs.
		if isAcknowledged(g, r.SourceText) {
			res.Entries = append(res.Entries, domain.InterpretedNote{
				ID:         nid,
				GuestID:    g.ID,
				GuestName:  g.Name,
				SourceText: r.SourceText,
				Status:     "acknowledged",
				Summary:    "Marked informational only — not enforced by solver.",
			})
			continue
		}

		if r.Status != "suggested" {
			res.Entries = append(res.Entries, domain.InterpretedNote{
				ID:         nid,
				GuestID:    g.ID,
				GuestName:  g.Name,
				SourceText: r.SourceText,
				Status:     "unsupported",
				Summary:    nonEmpty(r.Summary, "Unsupported instruction — not enforced by solver."),
			})
			continue
		}

		sev := domain.Severity(r.Severity)
		if sev != domain.SeverityHard && sev != domain.SeveritySoft {
			sev = domain.SeveritySoft
		}
		c := domain.Constraint{
			ID:       "tmp",
			Type:     domain.ConstraintType(r.Type),
			Severity: sev,
			GuestIDs: r.GuestIDs,
			TableID:  r.TableID,
			Zone:     domain.NormalizeZone(r.Zone),
			Reason:   fmt.Sprintf("From note (Bedrock): %q", r.SourceText),
			Source:   "note",
			Active:   true,
		}
		if err := domain.ValidateConstraint(c, guestIDSet, tableIDSet); err != nil {
			res.Entries = append(res.Entries, domain.InterpretedNote{
				ID:         nid,
				GuestID:    g.ID,
				GuestName:  g.Name,
				SourceText: r.SourceText,
				Status:     "unsupported",
				Summary:    fmt.Sprintf("Bedrock suggestion rejected by validator (%s) — please review manually.", err.Error()),
			})
			continue
		}

		cstSeq++
		c.ID = fmt.Sprintf("br_cst_%d", cstSeq)
		res.SuggestedConstraints = append(res.SuggestedConstraints, c)
		res.Entries = append(res.Entries, domain.InterpretedNote{
			ID:           nid,
			GuestID:      g.ID,
			GuestName:    g.Name,
			SourceText:   r.SourceText,
			Status:       "suggested",
			Summary:      nonEmpty(r.Summary, string(c.Type)),
			ConstraintID: c.ID,
		})
	}
	return res
}

func isAcknowledged(g domain.Guest, text string) bool {
	key := strings.ToLower(strings.TrimSpace(text))
	if key == "" {
		return false
	}
	for _, a := range g.AcknowledgedNotes {
		if strings.ToLower(strings.TrimSpace(a)) == key {
			return true
		}
	}
	return false
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
