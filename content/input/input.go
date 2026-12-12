// Package input provides types that can be used as input when sending messages.
// Only types that can be used as input but not as output are included.
// Types that can be used as both input and output are in the output package.
package input

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	openai "github.com/unkn0wncode/openai/internal"
)

// Any is a partial representation of a content object with only the "type" field unmarshaled.
// It can be used to find a correct type and further unmarshal the raw content.
type Any struct {
	Type string `json:"type"`
	raw  json.RawMessage
}

// UnmarshalJSON implements the json.Unmarshaler interface.
// It extracts only the "type" field, then saves the raw JSON for later.
func (a *Any) UnmarshalJSON(data []byte) error {
	// Extract only the "type" field, then save raw JSON for later.
	var tmp struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	a.Type = tmp.Type
	a.raw = data
	return nil
}

// UnmarshalToTarget unmarshals the content into a given target.
func (a *Any) UnmarshalToTarget(target any) error {
	return json.Unmarshal(a.raw, target)
}

// Unmarshal unmarshals the full content into a type specified in the "type" field.
func (a *Any) Unmarshal() (any, error) {
	switch a.Type {
	case "text":
		return unmarshalToType[Text](a)
	case "input_text":
		return unmarshalToType[InputText](a)
	case "image_url":
		return unmarshalToType[ImageURL](a)
	case "input_image":
		return unmarshalToType[InputImage](a)
	case "input_file":
		return unmarshalToType[InputFile](a)
	case "item_reference":
		return unmarshalToType[ItemReference](a)
	case "configuration_update":
		return unmarshalToType[ConfigurationUpdate](a)
	default:
		return nil, fmt.Errorf("unsupported content type: %s", a.Type)
	}
}

// unmarshalToType is a generic function that unmarshals Any into a given type.
func unmarshalToType[T any](a interface{ UnmarshalToTarget(any) error }) (T, error) {
	var t T
	if err := a.UnmarshalToTarget(&t); err != nil {
		return t, err
	}
	return t, nil
}

// MarshalJSON implements the json.Marshaler interface.
// It just returns the saved raw content.
func (a Any) MarshalJSON() ([]byte, error) {
	return a.raw, nil
}

// String implements the fmt.Stringer interface.
// Returns the raw content as a string.
func (a Any) String() string {
	return string(a.raw)
}

// Text is a string content.
type Text struct {
	Type string `json:"type"` // "text"
	Text string `json:"text"`
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "text", discarding any prior value.
func (t Text) MarshalJSON() ([]byte, error) {
	t.Type = "text"
	type alias Text
	return openai.Marshal(alias(t))
}

// String implements the fmt.Stringer interface.
// Returns the text content.
func (t Text) String() string {
	return t.Text
}

// PromptCacheBreakpoint marks the end of a cacheable prompt prefix (gpt-5.6+ models).
// The prefix covers the marked block and everything before it.
type PromptCacheBreakpoint struct {
	Mode string `json:"mode"`          // only "explicit" is valid
	TTL  string `json:"ttl,omitempty"` // "30m" or "12h"; overrides the request TTL for this breakpoint
}

// MarshalJSON implements the json.Marshaler interface.
// Empty mode is filled with "explicit".
func (b PromptCacheBreakpoint) MarshalJSON() ([]byte, error) {
	if b.Mode == "" {
		b.Mode = "explicit"
	}
	type alias PromptCacheBreakpoint
	return openai.Marshal(alias(b))
}

// InputText is a text content.
type InputText struct {
	Type string `json:"type"` // "input_text"
	Text string `json:"text"`

	PromptCacheBreakpoint *PromptCacheBreakpoint `json:"prompt_cache_breakpoint,omitempty"` // optional
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "input_text", discarding any prior value.
func (i InputText) MarshalJSON() ([]byte, error) {
	i.Type = "input_text"
	type alias InputText
	return openai.Marshal(alias(i))
}

// String implements the fmt.Stringer interface.
// Returns the text content.
func (i InputText) String() string {
	return i.Text
}

// ImageURL is an image referenced by a URL or as base64 encoded data.
type ImageURL struct {
	Type  string `json:"type"` // "image_url"
	Image struct {
		URL    string `json:"url"`              // required
		Detail string `json:"detail,omitempty"` // optional; "auto", "high", "low"
	} `json:"image_url"`
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "image_url", discarding any prior value.
func (i ImageURL) MarshalJSON() ([]byte, error) {
	i.Type = "image_url"
	type alias ImageURL
	return openai.Marshal(alias(i))
}

// String implements the fmt.Stringer interface.
// Returns the image URL content.
func (i ImageURL) String() string {
	return i.Image.URL
}

// InputImage is an image given to the model.
type InputImage struct {
	Type                  string                 `json:"type"`             // "input_image"
	Detail                string                 `json:"detail,omitempty"` // "auto", "high", "low", or "original"; model-dependent
	ImageURL              string                 `json:"image_url,omitempty"`
	FileID                string                 `json:"file_id,omitempty"`
	PromptCacheBreakpoint *PromptCacheBreakpoint `json:"prompt_cache_breakpoint,omitempty"`
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "input_image", discarding any prior value.
func (i InputImage) MarshalJSON() ([]byte, error) {
	i.Type = "input_image"
	type alias InputImage
	return openai.Marshal(alias(i))
}

// ImageBytes embeds raw picture bytes in the request.
// Data is sent as an "input_image" base64 data URL with its detected image type.
type ImageBytes struct {
	Data                  []byte
	Detail                string // "auto", "high", "low", or "original"; model-dependent
	PromptCacheBreakpoint *PromptCacheBreakpoint
}

// MarshalJSON marshals the image as an "input_image" part with a base64 data URL.
func (i ImageBytes) MarshalJSON() ([]byte, error) {
	return Base64Image{
		Data:                  base64.StdEncoding.EncodeToString(i.Data),
		Detail:                i.Detail,
		PromptCacheBreakpoint: i.PromptCacheBreakpoint,
	}.MarshalJSON()
}

// Base64Image takes an image already encoded as standard base64, optionally as a data URL.
// A data URL's declared type is replaced with the detected type, but its base64 payload is preserved.
// Use unwrapped base64 for API requests; the Decisions API rejects payloads with line breaks.
type Base64Image struct {
	Data                  string
	Detail                string // "auto", "high", "low", or "original"; model-dependent
	PromptCacheBreakpoint *PromptCacheBreakpoint
}

// MarshalJSON marshals the image as an "input_image" part with a base64 data URL.
func (i Base64Image) MarshalJSON() ([]byte, error) {
	_, payload, detected, err := i.parse()
	if err != nil {
		return nil, err
	}
	return openai.Marshal(InputImage{
		ImageURL:              "data:" + detected + ";base64," + payload,
		Detail:                i.Detail,
		PromptCacheBreakpoint: i.PromptCacheBreakpoint,
	})
}

// MediaTypes returns the type declared by a data URL, empty for plain base64,
// and the type detected from the data, which is the one sent.
func (i Base64Image) MediaTypes() (declared, detected string, err error) {
	declared, _, detected, err = i.parse()
	return declared, detected, err
}

// parse splits off a data URL header and detects the image type from the base64 payload.
func (i Base64Image) parse() (declared, payload, detected string, err error) {
	payload = i.Data
	// Base64 has no commas, so only a data URL has a header to cut.
	if header, rest, ok := strings.Cut(payload, ","); ok {
		if mediaType, ok := strings.CutPrefix(header, "data:"); ok {
			declared, _, _ = strings.Cut(mediaType, ";")
			payload = rest
		}
	}
	// Limit the decoded prefix, not the encoded text: the decoder skips CR/LF without changing the payload we send.
	decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))
	prefix, err := io.ReadAll(io.LimitReader(decoder, 512))
	if err != nil {
		return "", "", "", fmt.Errorf("failed to decode base64 image: %w", err)
	}
	detected = http.DetectContentType(prefix)
	if !strings.HasPrefix(detected, "image/") {
		return "", "", "", fmt.Errorf("image data has non-image content type %q", detected)
	}
	return declared, payload, detected, nil
}

// InputFile is a file given to the model.
type InputFile struct {
	Type                  string                 `json:"type"` // "input_file"
	FileData              string                 `json:"file_data,omitempty"`
	FileName              string                 `json:"filename,omitempty"`
	FileID                string                 `json:"file_id,omitempty"`
	FileURL               string                 `json:"file_url,omitempty"`
	PromptCacheBreakpoint *PromptCacheBreakpoint `json:"prompt_cache_breakpoint,omitempty"`
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "input_file", discarding any prior value.
func (i InputFile) MarshalJSON() ([]byte, error) {
	i.Type = "input_file"
	type alias InputFile
	return openai.Marshal(alias(i))
}

// ItemReference describes a reference to an item by ID.
type ItemReference struct {
	Type string `json:"type"` // "item_reference"
	ID   string `json:"id"`
}

// MarshalJSON implements the json.Marshaler interface.
// It fills in the "type" field with "item_reference", discarding any prior value.
func (i ItemReference) MarshalJSON() ([]byte, error) {
	i.Type = "item_reference"
	type alias ItemReference
	return openai.Marshal(alias(i))
}

// ConfigurationUpdate changes reasoning effort or renews a persistent reasoning deadline.
// Append a deadline renewal after the tool result in the same continuation input.
type ConfigurationUpdate struct {
	Type      string           `json:"type"` // "configuration_update"
	ID        string           `json:"id,omitempty"`
	Reasoning *ReasoningUpdate `json:"reasoning,omitempty"`
}

// ReasoningUpdate contains the reasoning settings supported by configuration updates.
type ReasoningUpdate struct {
	Effort       string                 `json:"effort,omitempty"`
	Experimental *ReasoningExperimental `json:"experimental,omitempty"`
}

// ReasoningExperimental contains beta reasoning settings shared by requests and configuration updates.
type ReasoningExperimental struct {
	Persistent *PersistentReasoning `json:"persistent,omitempty"`
}

// PersistentReasoning lets the model work toward a goal until the deadline.
// https://developers.openai.com/api/docs/guides/persistent-reasoning
type PersistentReasoning struct {
	Deadline string `json:"deadline"` // "24h" is the only supported value
}

// MarshalJSON fills the type field with "configuration_update".
func (c ConfigurationUpdate) MarshalJSON() ([]byte, error) {
	c.Type = "configuration_update"
	type alias ConfigurationUpdate
	return openai.Marshal(alias(c))
}
