package indecisions

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	"github.com/unkn0wncode/openai/decisions"
	openai "github.com/unkn0wncode/openai/internal"
	"github.com/unkn0wncode/openai/roles"
)

// roundTripperFunc adapts a function into a transport so tests can inspect requests without network access.
type roundTripperFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper using the test's request handler.
func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// TestSendWarnsOnMislabeledImages checks that pointer and typed collection inputs warn and send the detected type.
func TestSendWarnsOnMislabeledImages(t *testing.T) {
	const gif = "R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"
	image := input.Base64Image{Data: "data:image/png;base64," + gif}
	for _, tc := range []struct {
		name  string
		items []any
		parts []any
	}{
		{name: "message pointer and typed slice", items: []any{&output.Message{Role: roles.User, Content: []input.Base64Image{image}}}},
		{name: "function output pointer and image pointer", items: []any{&output.FunctionCallOutput{CallID: "call_1", Output: []any{&image}}}},
		{name: "custom output pointer and typed array", items: []any{&output.CustomToolCallOutput{CallID: "call_2", Output: [1]*input.Base64Image{&image}}}},
		{name: "question image pointer", parts: []any{&image}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			var sent []byte
			config := openai.NewConfig("test")
			config.Log = slog.New(slog.NewTextHandler(&logs, nil))
			config.HTTPClient.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				var err error
				sent, err = io.ReadAll(r.Body)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`))}, err
			})
			_, err := NewClient(config).Send(t.Context(), &decisions.Request{
				Input:     tc.items,
				Questions: []decisions.Question{{Type: decisions.QuestionTypePredicate, Instructions: "Is this a GIF?", InstructionParts: tc.parts}},
			})
			require.NoError(t, err)
			require.Contains(t, string(sent), "data:image/gif;base64,"+gif)
			require.Equal(t, 1, strings.Count(logs.String(), "Decision image data URL declares type"))
		})
	}
}
