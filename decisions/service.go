// Package decisions / service.go contains the service layer for OpenAI Decisions API.
package decisions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/unkn0wncode/openai/content/input"
	"github.com/unkn0wncode/openai/content/output"
	openai "github.com/unkn0wncode/openai/internal"
	"github.com/unkn0wncode/openai/models"
	"github.com/unkn0wncode/openai/roles"
)

// Question types. Answers use the type of their question, or AnswerTypeRefusal.
const (
	QuestionTypePredicate = "predicate" // probability that a condition is true
	QuestionTypeChoice    = "choice"    // one value from a fixed set
	QuestionTypeScore     = "score"     // probability-weighted average of ordered level indices

	AnswerTypeRefusal = "refusal" // the question was declined
)

// Service is the service layer interface for OpenAI Decisions API.
type Service interface {
	// Send evaluates questions against shared input. Answers are returned in question order.
	Send(ctx context.Context, req *Request) (*Decision, error)
}

// Request is the request body for the Decisions API.
//
// Input is shared for all questions: an ordered conversation of output.Message (user, developer,
// system, or assistant), output.FunctionCall, output.FunctionCallOutput, output.CustomToolCall, and
// output.CustomToolCallOutput items. When replaying a Responses API conversation, keep only those
// item types with supported content; omit reasoning and built-in tool items such as web_search_call.
// User message content takes input.InputText, input.InputImage (URL only), input.ImageBytes, input.Base64Image,
// and JSON parts; developer and system messages take text only; tool outputs take text and images.
// https://developers.openai.com/api/docs/guides/decisions#evaluate-a-conversation
type Request struct {
	// Required
	Model     string     `json:"model"`
	Input     []any      `json:"input"`
	Questions []Question `json:"questions"` // 1–400

	// Optional
	PromptCacheKey     string              `json:"prompt_cache_key,omitempty"` // Partitions cache reuse
	PromptCacheOptions *PromptCacheOptions `json:"prompt_cache_options,omitempty"`
	SafetyIdentifier   string              `json:"safety_identifier,omitempty"` // Stable unique identifier for end user, preferably anonymized
}

// PromptCacheOptions controls cache breakpoints in the shared input.
// Questions are never part of the cached prefix.
// https://developers.openai.com/api/docs/guides/decisions#reuse-shared-input-with-prompt-caching
type PromptCacheOptions struct {
	Mode string `json:"mode,omitempty"` // "implicit" (default, breakpoint at the end of input) or "explicit" (marked parts only)
	TTL  string `json:"ttl,omitempty"`  // minimum cache lifetime, "30m" by default
}

// TextInput converts a plain string into a valid Request.Input representation.
func TextInput(text string) []any {
	return []any{output.Message{Role: roles.User, Content: text}}
}

// JSON is structured data given to the model as is, in a user message. Data must marshal to an object
// or an array of objects; keys inside it, such as "role" or "image_url", are ordinary data.
type JSON struct {
	Data any
}

// MarshalJSON marshals the data as an "input_json" part.
func (j JSON) MarshalJSON() ([]byte, error) {
	return openai.Marshal(struct {
		Type string `json:"type"`
		Data any    `json:"data"`
	}{Type: "input_json", Data: j.Data})
}

// Question is one question to evaluate against the request input.
type Question struct {
	Type         string   `json:"type"`           // "predicate", "choice", or "score"
	Name         string   `json:"name,omitempty"` // echoed in the answer
	Instructions string   `json:"-"`
	Choices      []Choice `json:"choices,omitempty"` // "choice" only
	Levels       []Level  `json:"levels,omitempty"`  // "score" only, ordered from lowest to highest

	// InstructionParts give the question its own text and image parts without cache breakpoints,
	// such as an image to compare against the shared input. Instructions, when set, are sent as
	// the leading text part. Question content is never cached.
	// https://developers.openai.com/api/docs/guides/decisions#include-images-in-question-instructions
	InstructionParts []any `json:"-"`
}

// MarshalJSON marshals instructions as a string, or as a content array when InstructionParts are set.
func (q Question) MarshalJSON() ([]byte, error) {
	var instructions any = q.Instructions
	if q.InstructionParts != nil {
		parts := q.InstructionParts
		if q.Instructions != "" {
			parts = append([]any{input.InputText{Text: q.Instructions}}, parts...)
		}
		instructions = parts
	}
	type alias Question
	return openai.Marshal(struct {
		alias
		Instructions any `json:"instructions"`
	}{alias: alias(q), Instructions: instructions})
}

// UnmarshalJSON decodes string instructions into Instructions and array instructions into
// InstructionParts. Array elements are kept as json.RawMessage to preserve their wire fields.
func (q *Question) UnmarshalJSON(data []byte) error {
	type alias Question
	wire := struct {
		alias
		Instructions json.RawMessage `json:"instructions"`
	}{alias: alias(*q)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	switch {
	case len(wire.Instructions) == 0 || string(wire.Instructions) == "null":
	case wire.Instructions[0] == '[':
		var parts []json.RawMessage
		if err := json.Unmarshal(wire.Instructions, &parts); err != nil {
			return fmt.Errorf("failed to decode question instruction parts: %w", err)
		}
		wire.alias.Instructions = ""
		wire.InstructionParts = make([]any, len(parts))
		for i, part := range parts {
			wire.InstructionParts[i] = part
		}
	default:
		if err := json.Unmarshal(wire.Instructions, &wire.alias.Instructions); err != nil {
			return fmt.Errorf("failed to decode question instructions: %w", err)
		}
		wire.InstructionParts = nil
	}
	*q = Question(wire.alias)
	return nil
}

// Choice is one option of a "choice" question.
type Choice struct {
	Value       any    `json:"value"` // string or bool; "true" and true are distinct values
	Description string `json:"description,omitempty"`
}

// Level is one ordered level of a "score" question.
type Level struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Decision is the response body of the Decisions API.
type Decision struct {
	Model   string        `json:"model"`
	Answers []Answer      `json:"answers"`
	Usage   *models.Usage `json:"usage"`

	// ProcessingRegion is the region recorded from the API endpoint. "global"
	// means the global endpoint; an empty value means the routing is unknown.
	ProcessingRegion string `json:"-"`
}

// Answer returns the answer to the question with the given name.
// Unnamed questions can share an empty name, so their answers are only available by position in Answers.
func (d *Decision) Answer(name string) (Answer, bool) {
	if name == "" {
		return Answer{}, false
	}
	for _, answer := range d.Answers {
		if answer.Name == name {
			return answer, true
		}
	}
	return Answer{}, false
}

// EstimateCost estimates the charge in USD from the model, usage, and processing region.
// A non-nil error means the amount is only the known subtotal.
func (d *Decision) EstimateCost() (float64, error) {
	pricing, ok := models.DecisionData[d.Model]
	if !ok {
		return 0, fmt.Errorf("no Decisions pricing found for model %q", d.Model)
	}
	cost, costErr := pricing.Cost(d.Usage)
	cost, regionErr := pricing.RegionalCost(cost, d.ProcessingRegion)
	return cost, errors.Join(costErr, regionErr)
}

// Answer is the result of one question.
type Answer struct {
	Type          string        `json:"type"`          // "predicate", "choice", "score", or "refusal"
	Name          string        `json:"name"`          // empty for unnamed questions
	Probability   float64       `json:"probability"`   // "predicate" only
	Choice        any           `json:"choice"`        // "choice" only: the selected string or bool value
	Score         float64       `json:"score"`         // "score" only: may fall between levels
	Confidence    float64       `json:"confidence"`    // "choice" and "score"
	Probabilities []Probability `json:"probabilities"` // "choice" and "score"
}

// Probability is the probability of one choice or score level.
type Probability struct {
	Value       any     `json:"value"`           // string or bool for "choice"; level index as float64 for "score"
	Label       string  `json:"label,omitempty"` // "score" only
	Probability float64 `json:"probability"`
}
