package notes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"shaadi-seating-solver/internal/domain"
)

type fakeConverse struct {
	gotInput *bedrockruntime.ConverseInput
	outText  string
	err      error
}

func (f *fakeConverse) Converse(_ context.Context, in *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	f.gotInput = in
	if f.err != nil {
		return nil, f.err
	}
	return &bedrockruntime.ConverseOutput{
		Output: &brtypes.ConverseOutputMemberMessage{
			Value: brtypes.Message{
				Role: brtypes.ConversationRoleAssistant,
				Content: []brtypes.ContentBlock{
					&brtypes.ContentBlockMemberText{Value: f.outText},
				},
			},
		},
	}, nil
}

func TestBedrockInterpreterValidatesOutputAndSetsMaxTokens(t *testing.T) {
	fc := &fakeConverse{
		outText: `{
			"rules": [
				{"sourceGuestId":"g1","sourceText":"keep away from g2","status":"suggested","type":"must_separate","severity":"hard","guestIds":["g1","g2"],"summary":"Separate Ramesh and Vikram"},
				{"sourceGuestId":"g1","sourceText":"sit with ghost","status":"suggested","type":"keep_together","severity":"hard","guestIds":["g1","fake_id"],"summary":"Hallucinated ID"},
				{"sourceGuestId":"g1","sourceText":"vegan meal","status":"unsupported","summary":"Dietary preference only"}
			],
			"wheelchairGuestIds": ["g1", "fake_id"]
		}`,
	}
	interp := NewBedrockInterpreter(fc, "apac.amazon.nova-micro-v1:0")
	plan := domain.SeatingPlan{
		Name: "Bedrock Test",
		Guests: []domain.Guest{
			{ID: "g1", Name: "Ramesh", Notes: "keep away from g2; sit with ghost; vegan meal"},
			{ID: "g2", Name: "Vikram"},
		},
		Tables: []domain.Table{{ID: "t1", Label: "Table A", Capacity: 4}},
	}

	res := interp.Interpret(context.Background(), plan)
	if res.Provider != "bedrock" {
		t.Fatalf("expected provider=bedrock, got %q", res.Provider)
	}
	if fc.gotInput.InferenceConfig == nil || fc.gotInput.InferenceConfig.MaxTokens == nil || *fc.gotInput.InferenceConfig.MaxTokens != MaxOutputTokens {
		t.Fatalf("expected explicit maxTokens=%d in Converse request", MaxOutputTokens)
	}
	if len(res.SuggestedConstraints) != 1 || res.SuggestedConstraints[0].Type != domain.ConstraintMustSeparate {
		t.Fatalf("expected exactly 1 valid suggested rule, got %+v", res.SuggestedConstraints)
	}
	if len(res.WheelchairGuestIDs) != 1 || res.WheelchairGuestIDs[0] != "g1" {
		t.Fatalf("expected hallucinated wheelchair ID stripped, got %+v", res.WheelchairGuestIDs)
	}
	rejected := false
	for _, e := range res.Entries {
		if e.Status == "unsupported" && strings.Contains(e.Summary, "rejected by validator") {
			rejected = true
		}
	}
	if !rejected {
		t.Fatalf("expected hallucinated rule downgraded to unsupported, got %+v", res.Entries)
	}
}

func TestBedrockInterpreterFallsBackHonestlyOnError(t *testing.T) {
	fc := &fakeConverse{err: errors.New("AccessDeniedException")}
	interp := NewBedrockInterpreter(fc, "")
	plan := domain.SeatingPlan{
		Name:   "Fallback Test",
		Guests: []domain.Guest{{ID: "g1", Name: "Ramesh", Notes: "Avoid draught"}},
		Tables: []domain.Table{{ID: "t1", Label: "Table A", Capacity: 4}},
	}

	res := interp.Interpret(context.Background(), plan)
	if res.Provider != "deterministic" || !strings.Contains(res.FallbackReason, "AccessDeniedException") {
		t.Fatalf("expected honest deterministic fallback, got %+v", res)
	}
	if len(res.SuggestedConstraints) != 1 {
		t.Fatalf("expected deterministic parser to still extract avoid_draught, got %+v", res.SuggestedConstraints)
	}
}
