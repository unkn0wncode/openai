// Package decisions / service_test.go tests Decisions input encoding and cost estimates.
package decisions

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	"github.com/unkn0wncode/openai/models"
	"github.com/unkn0wncode/openai/roles"
)

// TestInputMarshal checks the shapes of shared conversation items as Decisions accepts them:
// JSON parts in user messages, tool outputs with parts, and hand-built calls without empty "id" and "status",
// which the API rejects.
func TestInputMarshal(t *testing.T) {
	b, err := json.Marshal(append(TextInput("Where is my order?"),
		output.Message{Role: roles.User, Content: []any{
			input.InputText{Text: "Order record:"},
			JSON{Data: map[string]any{"role": "assistant", "charges": []int{49, 49}}},
		}},
		output.FunctionCall{CallID: "call_1", Name: "get_order", Arguments: `{"id":1}`},
		output.FunctionCallOutput{CallID: "call_1", Output: []any{input.InputText{Text: "shipped"}, input.InputImage{ImageURL: "https://example.com/label.png"}}},
		output.CustomToolCall{CallID: "call_2", Name: "sql", Input: "SELECT 1"},
		output.CustomToolCallOutput{CallID: "call_2", Output: "1"},
	))
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"type": "message", "role": "user", "content": "Where is my order?"},
		{"type": "message", "role": "user", "content": [
			{"type": "input_text", "text": "Order record:"},
			{"type": "input_json", "data": {"role": "assistant", "charges": [49, 49]}}
		]},
		{"type": "function_call", "call_id": "call_1", "name": "get_order", "arguments": "{\"id\":1}"},
		{"type": "function_call_output", "call_id": "call_1", "output": [
			{"type": "input_text", "text": "shipped"},
			{"type": "input_image", "image_url": "https://example.com/label.png"}
		]},
		{"type": "custom_tool_call", "call_id": "call_2", "name": "sql", "input": "SELECT 1"},
		{"type": "custom_tool_call_output", "call_id": "call_2", "output": "1"}
	]`, string(b))
}

// TestQuestionMarshal checks that instructions are a string unless parts are set, leading the parts otherwise.
func TestQuestionMarshal(t *testing.T) {
	b, err := json.Marshal([]Question{
		{Type: QuestionTypePredicate, Name: "plain", Instructions: "Is it red?"},
		{Type: QuestionTypePredicate, Name: "led", Instructions: "Is B a variant of A?", InstructionParts: []any{input.InputImage{ImageURL: "https://example.com/b.png"}}},
		{Type: QuestionTypeScore, InstructionParts: []any{input.InputText{Text: "Rate B."}}, Levels: []Level{{Label: "Low"}, {Label: "High"}}},
	})
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"type": "predicate", "name": "plain", "instructions": "Is it red?"},
		{"type": "predicate", "name": "led", "instructions": [
			{"type": "input_text", "text": "Is B a variant of A?"},
			{"type": "input_image", "image_url": "https://example.com/b.png"}
		]},
		{"type": "score", "instructions": [{"type": "input_text", "text": "Rate B."}], "levels": [{"label": "Low"}, {"label": "High"}]}
	]`, string(b))
}

// TestQuestionInstructionsRoundTrip checks that decoding replaces stale instructions and preserves their JSON form.
func TestQuestionInstructionsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, wire, instructions string
		parts                    int
	}{
		{"string", `{"type":"choice","name":"color","instructions":"Is it red?","choices":[{"value":true},{"value":false}]}`, "Is it red?", 0},
		{"parts", `{"type":"score","instructions":[{"type":"input_text","text":"Rate the image."},{"type":"input_image","image_url":"https://example.com/b.png"}],"levels":[{"label":"Low"},{"label":"High"}]}`, "", 2},
		{"empty parts", `{"type":"predicate","instructions":[]}`, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := Question{Instructions: "stale", InstructionParts: []any{input.InputText{Text: "stale"}}}
			require.NoError(t, json.Unmarshal([]byte(tc.wire), &q))
			require.Equal(t, tc.instructions, q.Instructions)
			require.Len(t, q.InstructionParts, tc.parts)
			b, err := json.Marshal(q)
			require.NoError(t, err)
			require.JSONEq(t, tc.wire, string(b))
		})
	}
}

// TestDecisionEstimateCost checks that only input is charged, with cache tokens at the cache rates.
func TestDecisionEstimateCost(t *testing.T) {
	usage := func(input, cached, cacheWrite, output int) *models.Usage {
		u := &models.Usage{InputTokens: input, OutputTokens: output}
		u.InputTokensDetails.CachedTokens = cached
		u.InputTokensDetails.CacheWriteTokens = cacheWrite
		return u
	}
	for _, tc := range []struct {
		name, model, region string
		usage               *models.Usage
		want                float64
		wantErr             string
	}{
		{"cache rates, output free", models.GPT6Luna, "global", usage(100_000, 40_000, 10_000, 50), 0.00665, ""},
		{"long context cache rates", models.GPT6Luna, "global", usage(300_000, 200_000, 50_000, 0), 0.0265, ""},
		{"regional uplift", models.GPT6Luna, "eu", usage(100_000, 0, 0, 0), 0.011, ""},
		{"long context", models.GPT6Luna, "global", usage(300_000, 0, 0, 0), 0.06, ""},
		{"unknown region", models.GPT6Luna, "", usage(100_000, 0, 0, 0), 0.01, "region"},
		{"no usage", models.GPT6Luna, "global", nil, 0, "usage unavailable"},
		{"unknown model", models.GPT6Sol, "global", usage(100_000, 0, 0, 0), 0, "no Decisions pricing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Decision{Model: tc.model, Usage: tc.usage, ProcessingRegion: tc.region}
			cost, err := d.EstimateCost()
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
			require.InDelta(t, tc.want, cost, 1e-12)
		})
	}
}
