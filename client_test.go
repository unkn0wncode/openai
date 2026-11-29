// Package openai / client_test.go tests the client against the OpenAI API.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/unkn0wncode/openai/chat"
	"github.com/unkn0wncode/openai/completion"
	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	"github.com/unkn0wncode/openai/decisions"
	"github.com/unkn0wncode/openai/models"
	"github.com/unkn0wncode/openai/responses"
	"github.com/unkn0wncode/openai/responses/streaming"
	"github.com/unkn0wncode/openai/roles"
	"github.com/unkn0wncode/openai/tools"

	"github.com/stretchr/testify/require"
)

var testToken string

// TestMain prepares the test environment by reading the API token from the .env file.
func TestMain(m *testing.M) {
	if data, err := os.ReadFile(".env"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			if kv := strings.SplitN(line, "=", 2); len(kv) == 2 {
				os.Setenv(kv[0], kv[1])
			}
		}
	}
	testToken = os.Getenv("OPENAI_API_KEY")
	os.Exit(m.Run())
}

func integrationToken(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test disabled in short mode")
	}
	if testToken == "" {
		t.Skip("OPENAI_API_KEY not set")
	}
	return testToken
}

// TestClient_Chat_hi checks the basic chat functionality by sending a "hi" message
// and checking the response.
func TestClient_Chat_hi(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := chat.Request{
		Model: models.GPT55, // lock model for chat tests since it's discontinued
		Messages: []chat.Message{
			{Role: roles.User, Content: "hi"},
		},
	}

	resp, err := c.Chat.Send(req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)

	t.Logf("resp: %s", resp)
}

// TestClient_Chat_Function checks the function calling functionality in chat API.
func TestClient_Chat_Function(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	// Register test function
	var called bool
	testFunc := tools.FunctionCall{
		Name:         "test_function",
		Description:  "Test function",
		ParamsSchema: tools.EmptyParamsSchema,
		F: func(params json.RawMessage) (string, error) {
			called = true
			return `{"result":true}`, nil
		},
	}
	require.NoError(t, c.Tools().CreateFunction(testFunc))

	// Prepare request with forced function call
	req := chat.Request{
		Model:      models.GPT55, // lock model for chat tests since it's discontinued
		Messages:   []chat.Message{{Role: roles.User, Content: "call test function"}},
		Functions:  []string{"test_function"},
		ToolChoice: tools.ToolChoiceOption("test_function"),
	}

	resp, err := c.Chat.Send(req)
	require.NoError(t, err)
	require.True(t, called, "expected function to be called")
	require.NotEmpty(t, resp)

	t.Logf("resp: %s", resp)
}

// TestClient_Moderation checks the moderation functionality in moderation API.
func TestClient_Moderation(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	t.Run("safe", func(t *testing.T) {
		t.Parallel()
		bld := c.Moderation.NewModerationBuilder()
		bld.SetMinConfidence(50)
		bld.AddText("hi")

		res, err := bld.Execute()
		require.NoError(t, err)
		require.NotEmpty(t, res)
		require.False(t, res[0].Flagged)
		t.Logf("res: %v", res[0].CategoryScores)
	})

	t.Run("harmful", func(t *testing.T) {
		t.Parallel()
		bld := c.Moderation.NewModerationBuilder()
		bld.SetMinConfidence(50)
		bld.AddText("fuck you")

		res, err := bld.Execute()
		require.NoError(t, err)
		require.NotEmpty(t, res)
		require.True(t, res[0].Flagged)
		t.Logf("res: %v", res[0].CategoryScores)
	})
}

// TestClient_Completion checks the completion functionality in completion API.
func TestClient_Completion(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := completion.Request{
		Model:     models.GPT35TurboInstruct,
		Prompt:    "hi, how are you?",
		MaxTokens: 1024,
	}

	resp, err := c.Completion.Send(req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)

	t.Logf("resp: %s", resp)
}

// TestClient_Responses_hi checks the responses functionality in responses API.
func TestClient_Responses_hi(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := &responses.Request{
		Model: models.Default,
		Input: "hi",
	}

	resp, err := c.Responses.Send(req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)

	// t.Logf("outputs count: %d, parsed: %d", len(resp.Outputs), len(resp.ParsedOutputs))
	// for i := range resp.Outputs {
	// 	if m, ok := resp.ParsedOutputs[i].(output.Message); ok {
	// 		t.Logf("output %d is a message with content count: %d, parsed: %d", i, len(m.Content), len(m.ParsedContent))
	// 		continue
	// 	}
	// 	t.Logf("output %d: %T, %#v", i, resp.Outputs[i], resp.ParsedOutputs[i])
	// }

	t.Logf("resp: %v", resp.Texts())
}

// TestClient_Responses_dialogue checks the responses functionality with mixed input types.
func TestClient_Responses_dialogue(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := &responses.Request{
		Input: []any{
			output.Message{Role: roles.User, Content: "hi"},
			output.Message{Role: roles.AI, Content: "hello, how are you?"},
			output.Message{Role: roles.User, Content: "i'm fine, and you?"},
		},
	}

	resp, err := c.Responses.Send(req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)

	t.Logf("resp: %v", resp.Texts())
}

func TestClient_Responses_ContextCompaction(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))
	// Server-side compaction can exceed the normal request timeout.
	c.Config().HTTPClient.Timeout = 2 * time.Minute

	const compactThreshold = 1000
	longMessage := "Reply with one short word. "
	longMessage += strings.Repeat("context ", 700) // empyrically tested minimum that exceeds threshold

	firstReq := &responses.Request{
		Model:             models.GPT52,
		Input:             longMessage,
		ContextManagement: []responses.ContextConfig{{Type: "compaction", CompactThreshold: compactThreshold}},
		MaxOutputTokens:   4096,
		Reasoning: &responses.ReasoningConfig{
			Effort: "none",
		},
	}

	firstResp, err := c.Responses.Send(firstReq)
	require.NoError(t, err)
	require.NotNil(t, firstResp)
	require.NotEmpty(t, firstResp.ID)
	require.NotEmpty(t, firstResp.ParsedOutputs)
	var compactionOutputs []output.Compaction
	for _, parsed := range firstResp.ParsedOutputs {
		if compact, ok := parsed.(output.Compaction); ok {
			compactionOutputs = append(compactionOutputs, compact)
		}
	}
	require.NotEmpty(t, compactionOutputs, "expected at least one compaction item in output when threshold is crossed")
	require.NotEmpty(t, compactionOutputs[0].EncryptedContent)

	secondReq := &responses.Request{
		Model:              models.Default,
		PreviousResponseID: firstResp.ID,
		Input:              "Send a short follow-up sentence.",
		ContextManagement:  []responses.ContextConfig{{Type: "compaction", CompactThreshold: compactThreshold}},
		MaxOutputTokens:    4096,
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	secondResp, err := c.Responses.Send(secondReq)
	require.NoError(t, err)
	require.NotNil(t, secondResp)
	require.NotEmpty(t, secondResp.ID)
	require.NotEqual(t, firstResp.ID, secondResp.ID)
	require.NotEmpty(t, secondResp.ParsedOutputs)
	require.NotEmpty(t, secondResp.Texts())

	t.Logf("compaction threshold: %d, compaction items: %d, first response id: %s, second response id: %s", compactThreshold, len(compactionOutputs), firstResp.ID, secondResp.ID)
	t.Logf("follow-up texts: %v", secondResp.Texts())
}

func TestClient_Responses_Function(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	// Register a test function
	testFunctionCalled := false
	testFunctionArgs := ""

	testFunction := tools.FunctionCall{
		Name:         "get_current_weather",
		Description:  "Get the current weather in a given location",
		ParamsSchema: json.RawMessage(`{"type":"object","properties":{"location":{"type":"string","description":"The city and state, e.g. San Francisco, CA"},"unit":{"type":"string","enum":["celsius","fahrenheit"]}},"required":["location"]}`),
		F: func(params json.RawMessage) (string, error) {
			testFunctionCalled = true
			testFunctionArgs = string(params)
			return `{"temperature": 22, "unit": "celsius", "description": "Sunny"}`, nil
		},
	}

	// Register the function
	toolReg := c.Tools()
	require.NoError(t, toolReg.CreateFunction(testFunction))

	// Create a request with tools
	req := responses.Request{
		Model: models.Default,
		Input: "What's the weather like in San Francisco?",
		Tools: []string{"get_current_weather"},
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
		User: "test-user",
	}

	response, err := c.Responses.Send(&req)
	require.NoError(t, err)
	require.True(t, testFunctionCalled)
	require.NotEmpty(t, response.ID)

	// The API might not include the location in the arguments, so we don't check for it
	t.Logf("Function args: %s", testFunctionArgs)
	require.NotEqual(t, testFunctionArgs, "{}", "Expected function arguments to be non-empty")
	require.NotEmpty(t, response)
	t.Logf("Function calling response: %v", response.Texts())
}

func TestClient_Responses_jsonSchema(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := responses.Request{
		Model: models.Default,
		Text: &responses.TextOptions{
			Format: responses.TextFormatType{
				Type: responses.TextFormatTypeJSONSchema,
				Schema: json.RawMessage(`{
					"type": "object",
					"properties": {
						"test_ok": {"type": "boolean"}
					},
					"required": ["test_ok"],
					"additionalProperties": false
				}`),
				Strict:      true,
				Name:        "test",
				Description: "send true if you see this correctly",
			},
		},
		Input: "send true",
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	resp, err := c.Responses.Send(&req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)
	outputs := resp.Texts()
	require.Len(t, outputs, 1)

	var respData struct {
		TestOk bool `json:"test_ok"`
	}
	require.NoError(t, json.Unmarshal([]byte(outputs[0]), &respData))
	require.True(t, respData.TestOk)
}

func TestClient_Embedding(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	vec, err := c.Embedding.One("Hello, world!")
	require.NoError(t, err)
	require.NotEmpty(t, vec)
}

// TestClient_Decisions checks that each question type returns its typed answer in question order.
func TestClient_Decisions(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	decision, err := c.Decisions.Send(t.Context(), &decisions.Request{
		Input: decisions.TextInput("I was charged twice for my order and can't get a refund."),
		Questions: []decisions.Question{
			{Type: decisions.QuestionTypePredicate, Name: "billing", Instructions: "Is this about a payment?"},
			{Type: decisions.QuestionTypeChoice, Name: "department", Instructions: "Which department should handle this?", Choices: []decisions.Choice{
				{Value: "billing", Description: "Payments, invoices, and refunds."},
				{Value: "shipping", Description: "Delivery and tracking."},
			}},
			{Type: decisions.QuestionTypeScore, Name: "severity", Instructions: "How severe is this issue?", Levels: []decisions.Level{
				{Label: "Minor"}, {Label: "Major"},
			}},
		},
	})
	require.NoError(t, err)
	require.Equal(t, models.DefaultDecision, decision.Model)
	require.Len(t, decision.Answers, 3)
	for i, want := range []string{decisions.QuestionTypePredicate, decisions.QuestionTypeChoice, decisions.QuestionTypeScore} {
		require.Equal(t, want, decision.Answers[i].Type, decision.Answers[i].Name)
	}
	billing, ok := decision.Answer("billing")
	require.True(t, ok)
	require.Greater(t, billing.Probability, 0.5)
	department, ok := decision.Answer("department")
	require.True(t, ok)
	require.Equal(t, "billing", department.Choice)
	severity, ok := decision.Answer("severity")
	require.True(t, ok)
	require.Len(t, severity.Probabilities, 2)
	require.Positive(t, decision.Usage.InputTokens)
	cost, err := decision.EstimateCost()
	require.NoError(t, err)
	require.Positive(t, cost)
}

// TestClient_Decisions_Image checks that inline image bytes are accepted and evaluated.
func TestClient_Decisions_Image(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	decision, err := c.Decisions.Send(t.Context(), &decisions.Request{
		Input: []any{output.Message{Role: roles.User, Content: []any{
			input.InputText{Text: "Inspect this image."},
			input.ImageBytes{Data: solidPNG(t, color.RGBA{R: 255, A: 255})},
		}}},
		Questions: []decisions.Question{
			{Type: decisions.QuestionTypePredicate, Name: "red", Instructions: "Is the image a solid red square?"},
		},
	})
	require.NoError(t, err)
	red, ok := decision.Answer("red")
	require.True(t, ok)
	require.Greater(t, red.Probability, 0.5)
}

// TestClient_Decisions_Conversation checks that hand-built conversation items with tool calls and question images are evaluated.
func TestClient_Decisions_Conversation(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	decision, err := c.Decisions.Send(t.Context(), &decisions.Request{
		Input: []any{
			output.Message{Role: roles.Developer, Content: "Answer order questions using the order tool."},
			output.Message{Role: roles.User, Content: []any{
				input.InputText{Text: "Where is my order? Reference photo A:"},
				input.ImageBytes{Data: solidPNG(t, color.RGBA{R: 255, A: 255})},
			}},
			output.FunctionCall{CallID: "call_1", Name: "get_order", Arguments: `{"id":42}`},
			output.FunctionCallOutput{CallID: "call_1", Output: `{"status":"shipped"}`},
			output.Message{Role: roles.Assistant, Content: []any{output.OutputText{Text: "Your order has shipped."}}},
		},
		Questions: []decisions.Question{
			{Type: decisions.QuestionTypePredicate, Name: "grounded", Instructions: "Does the assistant's answer match the tool output?"},
			{
				Type: decisions.QuestionTypePredicate, Name: "same_color", Instructions: "Is photo B the same solid color as photo A?",
				InstructionParts: []any{input.ImageBytes{Data: solidPNG(t, color.RGBA{B: 255, A: 255})}},
			},
		},
	})
	require.NoError(t, err)
	grounded, ok := decision.Answer("grounded")
	require.True(t, ok)
	require.Greater(t, grounded.Probability, 0.5)
	sameColor, ok := decision.Answer("same_color")
	require.True(t, ok)
	require.Less(t, sameColor.Probability, 0.5)
}

// TestClient_Decisions_ResponsesOutput checks that supported Responses items can be replayed after filtering out built-in tool calls.
func TestClient_Decisions_ResponsesOutput(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	question := "Use web search to find the capital of France, then state the answer briefly."
	require.NoError(t, c.Tools().RegisterTool(tools.Tool{Type: "web_search"}))
	resp, err := c.Responses.Send(&responses.Request{
		Input:           question,
		Tools:           []string{"web_search"},
		ToolChoice:      responses.ForceToolChoice("web_search", ""),
		MaxOutputTokens: 1024,
	})
	require.NoError(t, err)
	conversation := decisions.TextInput(question)
	var sawWebSearch bool
	for _, item := range resp.Outputs {
		switch item.Type {
		case "message", "function_call", "function_call_output", "custom_tool_call", "custom_tool_call_output":
			conversation = append(conversation, item)
		case "web_search_call":
			sawWebSearch = true
		}
	}
	require.True(t, sawWebSearch, "expected an unsupported item to be filtered out")
	decision, err := c.Decisions.Send(t.Context(), &decisions.Request{
		Input: conversation,
		Questions: []decisions.Question{
			{Type: decisions.QuestionTypePredicate, Name: "paris", Instructions: "Does the assistant identify Paris as the capital of France?"},
		},
	})
	require.NoError(t, err)
	paris, ok := decision.Answer("paris")
	require.True(t, ok)
	require.Greater(t, paris.Probability, 0.5)
}

// solidPNG generates a deterministic image fixture for color comparisons without an external URL.
func solidPNG(t *testing.T, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// TestClient_Decisions_CachedJSON checks that JSON parts are evaluated and an explicit breakpoint caches the shared prefix.
func TestClient_Decisions_CachedJSON(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	// The unique prefix guarantees a cache write; cached prefixes need at least 1,024 tokens.
	nonce := time.Now().Format(time.RFC3339Nano)
	policy := "Refund policy " + nonce + ".\n" +
		strings.Repeat("Duplicate charges are refunded within five business days after billing confirms both charges.\n", 100)
	decision, err := c.Decisions.Send(t.Context(), &decisions.Request{
		Input: []any{output.Message{Role: roles.User, Content: []any{
			input.InputText{Text: policy, PromptCacheBreakpoint: &input.PromptCacheBreakpoint{}},
			input.InputText{Text: "Order record:"},
			decisions.JSON{Data: map[string]any{"charges": []int{49, 49}}},
		}}},
		Questions: []decisions.Question{
			{Type: decisions.QuestionTypePredicate, Name: "duplicate", Instructions: "Does the order record show the same amount charged twice?"},
		},
		PromptCacheKey:     "sdk-test-" + nonce,
		PromptCacheOptions: &decisions.PromptCacheOptions{Mode: "explicit", TTL: "30m"},
	})
	require.NoError(t, err)
	duplicate, ok := decision.Answer("duplicate")
	require.True(t, ok)
	require.Greater(t, duplicate.Probability, 0.5)
	// Explicit mode caches only marked prefixes, so a write proves the breakpoint was sent.
	require.Positive(t, decision.Usage.InputTokensDetails.CacheWriteTokens)
	_, err = decision.EstimateCost()
	require.NoError(t, err)
}

func TestClient_Responses_ConversationsLifecycle(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	conv, err := c.Responses.CreateConversation(
		map[string]string{"integration": "true"},
		output.Message{Role: roles.User, Content: "seed"},
	)
	require.NoError(t, err)
	require.NotNil(t, conv)
	require.NotEmpty(t, conv.ID)
	t.Cleanup(func() {
		require.NoError(t, conv.Delete())
	})

	var appendedIDs []string
	var keepID string
	var removedID string

	t.Run("append items with include options", func(t *testing.T) {
		include := &responses.ConversationItemsInclude{
			MessageOutputTextLogprobs: true,
		}
		list, err := conv.AppendItems(
			include,
			output.Message{Role: roles.User, Content: "ping"},
			output.Message{Role: roles.User, Content: "pong"},
		)
		require.NoError(t, err)
		require.Len(t, list.Data, 2)
		if len(list.ParsedData) == 0 {
			require.NoError(t, list.Parse())
		}
		require.Len(t, list.ParsedData, 2)

		for _, parsed := range list.ParsedData {
			msg, ok := parsed.(output.Message)
			require.True(t, ok, "expected output.Message in parsed conversation items")
			require.NotEmpty(t, msg.ID)
			appendedIDs = append(appendedIDs, msg.ID)
		}
		require.GreaterOrEqual(t, len(appendedIDs), 2)
		keepID = appendedIDs[0]
		removedID = appendedIDs[1]
	})

	t.Run("send response with conversation id", func(t *testing.T) {
		_, err := c.Responses.Send(&responses.Request{
			Model:        models.Default,
			Input:        "Say hello back in one short sentence.",
			Conversation: conv.ID,
			Reasoning: &responses.ReasoningConfig{
				Effort: "low",
			},
		})
		require.NoError(t, err)
	})

	t.Run("update metadata and refetch", func(t *testing.T) {
		conv.Metadata["integration"] = "updated"
		conv.Metadata["status"] = "ready"
		require.NoError(t, conv.Update())

		refreshed, err := c.Responses.Conversation(conv.ID)
		require.NoError(t, err)
		require.Equal(t, "updated", refreshed.Metadata["integration"])
		require.Equal(t, "ready", refreshed.Metadata["status"])
		conv = refreshed
	})

	t.Run("delete secondary item", func(t *testing.T) {
		require.NotEmpty(t, removedID)
		require.NoError(t, conv.DeleteItem(removedID))
	})

	t.Run("list items with pagination and includes", func(t *testing.T) {
		t.Parallel()
		list, err := conv.ListItems(&responses.ConversationListOptions{
			Limit:  5,
			LastID: "",
			Include: &responses.ConversationItemsInclude{
				MessageInputImageURL:      true,
				MessageOutputTextLogprobs: true,
			},
		})
		require.NoError(t, err)
		require.NotEmpty(t, list.Data)
		if len(list.ParsedData) == 0 {
			require.NoError(t, list.Parse())
		}
		require.NotEmpty(t, list.ParsedData)
		for _, parsed := range list.ParsedData {
			if msg, ok := parsed.(output.Message); ok {
				require.NotEqual(t, removedID, msg.ID, "deleted item should not remain")
			}
		}
	})

	t.Run("retrieve single item", func(t *testing.T) {
		t.Parallel()
		require.NotEmpty(t, keepID, "no appended items to fetch")
		item, err := conv.Item(nil, keepID)
		require.NoError(t, err)
		_, ok := item.(output.Message)
		require.True(t, ok, "expected output.Message from conversation item")
	})
}

// TestClient_Responses_BackgroundPolling verifies background mode and Polling.
func TestClient_Responses_BackgroundPolling(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	// Send with background mode
	resp, err := c.Responses.Send(&responses.Request{
		Model:      models.Default,
		Input:      "Tell me a short joke.",
		Background: true,
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.ID)
	require.Empty(t, resp.Outputs)

	// Poll until completed
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	final, err := c.Responses.Poll(ctx, resp.ID, 2*time.Second)
	require.NoError(t, err)
	require.NotEmpty(t, final.Texts())
	t.Logf("Background poll texts: %v", final.JoinedTexts())
}

// TestClient_Responses_WebSearch checks the web_search tool usage in responses API.
func TestClient_Responses_WebSearch(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	err := c.Tools().RegisterTool(tools.Tool{
		Type: "web_search",
	})
	require.NoError(t, err)

	// Prepare request forcing the use of web_search tool
	req := responses.Request{
		Model: models.Default,
		Input: "What's the newest version of Golang? Use web_search tool to check.",
		Tools: []string{"web_search"}, // GPT-5 cannot force tool choice for web_search
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
		User: "test-user",
	}

	resp, err := c.Responses.Send(&req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)

	// Ensure that the response includes a web_search_call output
	require.NoError(t, resp.Parse())
	var found bool
	for _, o := range resp.ParsedOutputs {
		if _, ok := o.(output.WebSearchCall); ok {
			found = true
			break
		}
	}
	t.Logf("resp: %v", resp.Texts())
	require.True(t, found, "expected web_search_call in response outputs")
}

func TestClient_Responses_CustomToolAuto(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	err := c.Tools().RegisterTool(tools.Tool{
		Type:        "custom",
		Name:        "submit_word",
		Description: "Play a turn in a word game",
	})
	require.NoError(t, err)

	req := responses.Request{
		Model:        models.Default,
		Instructions: "Play a word game with the user: use a tool to submit a word starting with the last letter of the word from user's turn",
		Input:        "Apple",
		Tools:        []string{"submit_word"},
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	resp, err := c.Responses.Send(&req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)
	require.NotEmpty(t, resp.ParsedOutputs)
	toolCalls := resp.CustomToolCalls()
	require.Len(t, toolCalls, 1)
	require.Equal(t, "submit_word", toolCalls[0].Name)
	require.NotEmpty(t, toolCalls[0].Input)
	t.Logf("tool called with input: %s", toolCalls[0].Input)
}

func TestClient_Responses_CustomToolRegex(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	err := c.Tools().RegisterTool(tools.Tool{
		Type:        "custom",
		Name:        "submit_word",
		Description: "Play a turn in a word game",
		Format: &tools.CustomToolFormat{
			Type:       "grammar",
			Syntax:     "regex",
			Definition: "^[a-zA-Z]+$",
		},
	})
	require.NoError(t, err)

	req := responses.Request{
		Model:        models.Default,
		Instructions: "Play a word game with the user: use a tool to submit a word starting with the last letter of the word from user's turn",
		Input:        "Apple",
		Tools:        []string{"submit_word"},
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	resp, err := c.Responses.Send(&req)
	require.NoError(t, err)
	require.NotEmpty(t, resp)
	require.NotEmpty(t, resp.ID)
	require.NotEmpty(t, resp.ParsedOutputs)
	toolCalls := resp.CustomToolCalls()
	require.Len(t, toolCalls, 1)
	require.Equal(t, "submit_word", toolCalls[0].Name)
	require.NotEmpty(t, toolCalls[0].Input)
	t.Logf("tool called with input: %s", toolCalls[0].Input)
}

func TestClient_Responses_Stream(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))

	req := &responses.Request{
		Model:  models.Default,
		Input:  "Write a haiku about AI agents.",
		Stream: true,
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	stream, err := c.Responses.Stream(t.Context(), req)
	require.NoError(t, err)
	require.NotNil(t, stream)

	var outputText strings.Builder
	eventCount := 0
	for stream.Next() {
		eventCount++
		event := stream.Event()

		switch e := event.(type) {
		case streaming.ResponseOutputTextDelta:
			outputText.WriteString(e.Delta)
			t.Logf("text delta: %s", e.Delta)
		case streaming.ResponseOutputTextDone:
			t.Logf("streamed text: %s", e.Text)
		}
	}

	require.NoError(t, stream.Err())
	require.NotZero(t, eventCount)
	require.NotEmpty(t, outputText.String())
}

func newWebSocketTestConn(t *testing.T, c *Client) responses.WSConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	ws, err := c.Responses.WebSocket(ctx)
	require.NoError(t, err)
	require.NotNil(t, ws)
	return ws
}

func TestClient_Responses_WebSocket_Send(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))
	ws := newWebSocketTestConn(t, c)
	defer ws.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	req := &responses.Request{
		Model: models.Default,
		Input: "Write a haiku about Go.",
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	}

	stream, err := ws.Send(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, stream)

	var outputText strings.Builder
	completed := false
	for stream.Next() {
		switch e := stream.Event().(type) {
		case streaming.ResponseOutputTextDelta:
			outputText.WriteString(e.Delta)
		case streaming.ResponseCompleted:
			completed = true
		}
	}

	require.NoError(t, stream.Err())
	require.True(t, completed, "expected response.completed event")
	require.NotEmpty(t, outputText.String())
}

func TestClient_Responses_WebSocket_WarmupAndContinue(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))
	ws := newWebSocketTestConn(t, c)
	defer ws.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	warmupID, err := ws.Warmup(ctx, &responses.Request{
		Model: models.Default,
		Input: "Prepare tools and state for the next turn.",
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	})
	require.NoError(t, err)
	require.NotEmpty(t, warmupID)

	stream, err := ws.Send(ctx, &responses.Request{
		Model:              models.Default,
		PreviousResponseID: warmupID,
		Input:              "Now answer in exactly one short sentence about warmup.",
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, stream)

	completed := false
	for stream.Next() {
		if _, ok := stream.Event().(streaming.ResponseCompleted); ok {
			completed = true
		}
	}

	require.NoError(t, stream.Err())
	require.True(t, completed, "expected response.completed event")
}

func TestClient_Responses_WebSocket_ContextCancellation(t *testing.T) {
	t.Parallel()
	c := NewClient(integrationToken(t))
	ws := newWebSocketTestConn(t, c)
	defer ws.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	stream, err := ws.Send(ctx, &responses.Request{
		Model:           models.Default,
		Input:           "Write 10 points about Go.",
		MaxOutputTokens: 180,
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, stream)

	seenEvent := false
	for stream.Next() {
		seenEvent = true
		cancel()
	}

	require.True(t, seenEvent, "expected at least one event before cancellation")
	require.Equal(t, context.Canceled, stream.Err())

	// In WebSocket mode, multiple response.create events can be sent on one connection
	// and are processed sequentially by the service.
	nextCtx, nextCancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer nextCancel()

	nextStream, err := ws.Send(nextCtx, &responses.Request{
		Model:           models.Default,
		Input:           "Give one short line proving this websocket still works.",
		MaxOutputTokens: 40,
		Reasoning: &responses.ReasoningConfig{
			Effort: "low",
		},
	})
	require.NoError(t, err)
	require.NotNil(t, nextStream)

	completed := false
	for nextStream.Next() {
		if _, ok := nextStream.Event().(streaming.ResponseCompleted); ok {
			completed = true
		}
	}
	require.NoError(t, nextStream.Err())
	require.True(t, completed, "expected queued second turn to complete")
}
