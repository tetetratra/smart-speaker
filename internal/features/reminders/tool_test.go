package reminders

import (
	"context"
	"github.com/tetetratra/smart-speaker/internal/types"
	"testing"
)

func TestRemindTier(t *testing.T) {
	for _, tc := range []struct {
		value   any
		want    types.BrainTier
		invalid bool
	}{{nil, "", false}, {"low", types.BrainTierLow, false}, {"medium", types.BrainTierMedium, false}, {"high", types.BrainTierHigh, false}, {"other", "", true}, {"", "", true}, {3, "", true}} {
		calls := 0
		tool := Tool{Deliver: func(ctx context.Context, input types.ConversationInput) error {
			calls++
			if tier := types.DeliveryBrainTier(ctx); tier != tc.want || !input.ModelShouldRespond || !input.RetainTitleOnly {
				t.Fatal(tier, input)
			}
			return nil
		}}
		_, err := tool.Run(t.Context(), map[string]any{"text": "fixture", "tier": tc.value})
		if tc.invalid {
			if err == nil || calls != 0 {
				t.Fatal(err, calls)
			}
		} else if err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}
