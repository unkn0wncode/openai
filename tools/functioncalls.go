// Package tools / functioncalls.go handles function calls, or tools, in chat API.
// Allows external packages to register functions that AI can request to be executed.
package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Registry holds user-defined tools that AI can request to use.
type Registry struct {
	mu            sync.RWMutex
	FunctionCalls map[string]FunctionCall
	Tools         map[string]Tool
}

var (
	// ErrDoNotRespond is to be returned by an AI function when it has completed its work
	// and wishes to prevent the AI from any further actions.
	ErrDoNotRespond = errors.New("function call indicated that further communication with AI is not needed")

	// TextDoNotRespond is a string that can be returned by a function to AI to indicate
	// that further communication is not needed for this function.
	TextDoNotRespond = "Function was executed successfully and requested to end this line of interaction. Do not respond further in this regard."
)

// EmptyParamsSchema is a minimal schema for function calls
// with no parameters that API would accept.
var EmptyParamsSchema = []byte(`{"type":"object","properties":{}}`)

// FunctionCall reperesents a function that AI can request to be executed.
// Name, Description, and ParamsSchema are required.
// If F is not provided, calls to this function will be returned instead of being executed.
// Name must be unique.
// Description will be used by AI to understand what the function does.
// ParamsSchema must countain a valid JSON schema object for the params that F will accept.
// F can return any string but for any complex data an encoded JSON object is preferred.
// CallLimit is the maximum number of times the function can be used at once
// before non-function response is forced (0 is unlimited).
type FunctionCall struct {
	// required

	Name         string          `json:"name"` // ^[a-zA-Z0-9_-]{1,64}$
	Description  string          `json:"description"`
	ParamsSchema json.RawMessage `json:"parameters"`

	// optional

	// forces AI to follow JSON schema strictly, false by default
	// additional limitations for schema apply if set to true:
	// https://platform.openai.com/docs/guides/structured-outputs/supported-schemas
	Strict bool `json:"strict,omitempty"`
	// Async lets the model continue before the application returns the result.
	Async bool `json:"async,omitempty"`
	// AllowedCallers selects "direct", "programmatic", or both invocation contexts.
	AllowedCallers []string `json:"allowed_callers,omitempty"`
	// OutputSchema describes JSON encoded in the function's output string.
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`

	// the function to be executed, if nil then the function call will be returned
	// instead of being executed
	F func(params json.RawMessage) (string, error) `json:"-"`

	// the function will be used no more than this number of times at once
	// and then non-function response is forced
	CallLimit int `json:"-"` // default 0, unlimited
}

// CreateFunction creates a function that can be added to AI request to be run as needed.
// To allow AI to call a function in a particular request, add the function name
// to the request's "functions" field.
func (r *Registry) CreateFunction(fc FunctionCall) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if fc.Name == "" || fc.ParamsSchema == nil || fc.Description == "" {
		return fmt.Errorf("function '%s' is missing required field(s)", fc.Name)
	}

	if _, ok := r.FunctionCalls[fc.Name]; ok {
		return fmt.Errorf("function '%s' is already registered, names must be unique", fc.Name)
	}

	r.FunctionCalls[fc.Name] = fc
	return nil
}

// DeleteFunction deletes a function from the registry.
func (r *Registry) DeleteFunction(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.FunctionCalls[name]; !ok {
		return fmt.Errorf("function '%s' is not found in registry", name)
	}

	delete(r.FunctionCalls, name)
	return nil
}

// CountFunctions returns the number of registered functions.
func (r *Registry) CountFunctions() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return len(r.FunctionCalls)
}

// GetFunction returns a registered function by its name.
// Returns false if the function is not registered.
func (r *Registry) GetFunction(name string) (FunctionCall, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	fc, ok := r.FunctionCalls[name]
	return fc, ok
}

// ToolChoiceOption represents a choice of tool to be forced for use by AI.
type ToolChoiceOption string

// MarshalJSON implements json.Marshaler.
func (tco ToolChoiceOption) MarshalJSON() ([]byte, error) {
	switch tco {
	case "none", "auto":
		return json.Marshal(string(tco))
	default:
		return json.Marshal(struct {
			Type     string          `json:"type"`
			Function json.RawMessage `json:"function"`
		}{
			Type:     "function",
			Function: json.RawMessage(fmt.Sprintf(`{"name": "%s"}`, tco)),
		})
	}
}

// Tool represents a tool that can be used by the model.
type Tool struct {
	// Type of tool: "function", "file_search", "web_search" (and preview), "computer_use_preview",
	// "mcp", "local_shell", "code_interpreter", "shell", "apply_patch", "custom",
	// "image_generation", "programmatic_tool_calling"
	Type string `json:"type"`

	// fields for functions

	// Name of the tool
	Name string `json:"name,omitempty"`
	// Description of the tool
	Description string `json:"description,omitempty"`
	// Parameters schema
	Parameters json.RawMessage `json:"parameters,omitempty"`
	// Whether to enforce strict schema validation
	Strict bool `json:"strict,omitempty"`
	// Async applies to client-owned function and custom tools.
	Async bool `json:"async,omitempty"`
	// AllowedCallers selects "direct", "programmatic", or both for eligible tools.
	AllowedCallers []string `json:"allowed_callers,omitempty"`
	// OutputSchema describes JSON encoded in a function's output string.
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	// Underlying FunctionCall (not sent to API)
	Function FunctionCall `json:"-"`

	// fields for custom tools

	// Custom tool execution handler. If nil, calls will be returned instead of executed.
	Custom func(input string) (string, error) `json:"-"`

	// Optional input format constraints for custom tools. Follows API schema.
	// Use type "text" for unconstrained text, or type "grammar" with Syntax and Definition.
	Format *CustomToolFormat `json:"format,omitempty"`

	// fields for file_search

	// Vector store IDs for file_search type
	VectorStoreIDs []string `json:"vector_store_ids,omitempty"`
	// Max number of results for file_search type
	MaxNumResults int `json:"max_num_results,omitempty"`
	// Filters for the tool.
	//   - For file_search, see documentation:
	//     https://platform.openai.com/docs/guides/tools-file-search#metadata-filtering
	//     https://platform.openai.com/docs/guides/retrieval#attribute-filtering
	//   - For web_search, use WebSearchFilters to limit results to specific domains.
	Filters any `json:"filters,omitempty"`

	// fields for computer_use_preview

	// Display dimensions for computer_use_preview type
	DisplayWidth  int `json:"display_width,omitempty"`
	DisplayHeight int `json:"display_height,omitempty"`
	// Environment for computer_use_preview (string) type ot shell (object, see docs) type
	Environment any `json:"environment,omitempty"`

	// fields for mcp

	// A label for this MCP server, used to identify it in tool calls.
	ServerLabel string `json:"server_label,omitempty"`
	// The URL for the MCP server.
	ServerURL string `json:"server_url,omitempty"`
	// Optional HTTP headers to send to the MCP server. Use for authentication or other purposes.
	Headers map[string]string `json:"headers,omitempty"`
	// List of allowed tool names.
	// TODO: it also can be a filter object but it's functionally same as just []string. Add if it allows something more in future.
	AllowedTools []string `json:"allowed_tools,omitempty"`
	// Specify which of the MCP server's tools require approval. Defaults to always.
	// Either "always", or "never", or MCPApprovalList.
	RequireApproval any `json:"require_approval,omitempty"`

	// High level guidance for the amount of context window space to use for the search.
	// One of low, medium, or high. medium is the default.
	SearchContextSize string `json:"search_context_size,omitempty"`

	// User location object
	UserLocation *UserLocation `json:"user_location,omitempty"`

	// Controls how much web search result content the tool can return.
	// One of "default" or "unlimited". Only valid for the "web_search" tool with
	// GPT-5+ reasoning models.
	ReturnTokenBudget string `json:"return_token_budget,omitempty"`

	// Controls whether the web search tool fetches live content or uses only
	// cached/indexed results. Default is true (live access). Set to false for
	// offline/cache-only mode.
	ExternalWebAccess *bool `json:"external_web_access,omitempty"`

	// fields for code_interpreter

	// The code interpreter container. Can be a container ID or an object that specifies uploaded
	// file IDs to make available to your code:
	//  {"type": "auto", "file_ids": []string}
	// Note that the field itself is required but the list of IDs is optional:
	//  {"type": "auto"}
	Container any `json:"container,omitempty"`

	// fields for image_generation
	Model             string               `json:"model,omitempty"`
	Action            string               `json:"action,omitempty"`             // "auto", "generate", or "edit"
	Quality           string               `json:"quality,omitempty"`            // "auto", "low", "medium", "high", "xhigh", or "max"; model-dependent
	Size              string               `json:"size,omitempty"`               // "auto" or a supported WIDTHxHEIGHT
	Background        string               `json:"background,omitempty"`         // "auto", "opaque", or "transparent"
	OutputFormat      string               `json:"output_format,omitempty"`      // "png", "webp", or "jpeg"
	OutputCompression *int                 `json:"output_compression,omitempty"` // pointer permits explicit zero
	PartialImages     int                  `json:"partial_images,omitempty"`
	InputFidelity     string               `json:"input_fidelity,omitempty"` // "low" or "high"
	InputImageMask    *ImageGenerationMask `json:"input_image_mask,omitempty"`
	Moderation        string               `json:"moderation,omitempty"` // "auto" or "low"
}

// ImageGenerationMask identifies the mask used for image editing.
type ImageGenerationMask struct {
	FileID   string `json:"file_id,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// CustomToolFormat represents the `format` object for custom tools.
// When Type is "grammar", Syntax must be "lark" or "regex" and Definition must be set.
type CustomToolFormat struct {
	Type       string `json:"type"`
	Syntax     string `json:"syntax,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// WebSearchFilters limits web_search results to specific domains.
// Up to 100 entries each. Format domains without http/https prefix
// (e.g. "openai.com" - subdomains are included).
type WebSearchFilters struct {
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

// UserLocation represents a user's location.
type UserLocation struct {
	// Always `approximate`
	Type string `json:"type"`
	// Free text input for the city of the user, e.g. "San Francisco"
	City string `json:"city,omitempty"`
	// The two-letter ISO country code, e.g. "US"
	Country string `json:"country,omitempty"`
	// Free text input for the region of the user, e.g. "California"
	Region string `json:"region,omitempty"`
	// The timezone of the user, e.g. "America/Los_Angeles"
	Timezone string `json:"timezone,omitempty"`
}

// MCPApprovalList is a list of MCP tool approval rules.
// It is marshalled as required by the API but filled in a simplified way.
type MCPApprovalList struct {
	Always []string `json:"always,omitempty"`
	Never  []string `json:"never,omitempty"`
}

// MarshalJSON implements json.Marshaler.
// Marshals "always" and "never" lists as objects with "tool_names" field.
func (al MCPApprovalList) MarshalJSON() ([]byte, error) {
	alias := struct {
		Always map[string][]string `json:"always,omitempty"`
		Never  map[string][]string `json:"never,omitempty"`
	}{}

	if len(al.Always) > 0 {
		alias.Always = map[string][]string{"tool_names": al.Always}
	}
	if len(al.Never) > 0 {
		alias.Never = map[string][]string{"tool_names": al.Never}
	}

	return json.Marshal(alias)
}

// RegisterTool registers a tool that can be used by the model.
// To allow the model to use a tool in a particular request,
// add its name to the request's "tools" field. MCP servers use ServerLabel as
// their registry name; "mcp" selects all registered MCP servers.
func (r *Registry) RegisterTool(tool Tool) error {
	// Validate the tool based on its type
	switch tool.Type {
	case "function":
		// Function tools require name, description, and parameters
		if tool.Function.Name == "" || tool.Function.ParamsSchema == nil || tool.Function.Description == "" {
			return fmt.Errorf("tool function '%s' is missing required field(s)", tool.Name)
		}

		// Set the Name field to match the Function.Name if not already set
		if tool.Name == "" {
			tool.Name = tool.Function.Name
		}

		fc := FunctionCall{
			Name:           tool.Name,
			Description:    tool.Description,
			ParamsSchema:   tool.Parameters,
			Strict:         tool.Strict,
			Async:          tool.Async,
			AllowedCallers: tool.AllowedCallers,
			OutputSchema:   tool.OutputSchema,
			F:              tool.Function.F,
			CallLimit:      tool.Function.CallLimit,
		}

		return r.CreateFunction(fc)

	case "custom":
		// Custom tools require name; description is optional per API
		if tool.Name == "" {
			return fmt.Errorf("custom tool name is required")
		}
		// Validate format when provided
		if tool.Format != nil {
			switch tool.Format.Type {
			case "", "text":
				// ok
			case "grammar":
				if tool.Format.Syntax != "regex" && tool.Format.Syntax != "lark" {
					return fmt.Errorf("custom tool '%s' format.syntax must be 'regex' or 'lark'", tool.Name)
				}
				if tool.Format.Definition == "" {
					return fmt.Errorf("custom tool '%s' format.definition is required for grammar type", tool.Name)
				}
			default:
				return fmt.Errorf("custom tool '%s' format.type must be 'text' or 'grammar'", tool.Name)
			}
		}
	case "file_search":
		// File search tools require vector_store_ids
		if len(tool.VectorStoreIDs) == 0 {
			return fmt.Errorf("file_search tool '%s' requires vector_store_ids", tool.Name)
		}

	case "web_search", "web_search_preview":
		// Web search doesn't require additional fields

	case "computer_use_preview":
		// Computer use preview can have display dimensions and environment
		// No specific validation required

	case "shell", "apply_patch", "image_generation", "programmatic_tool_calling", "mcp", "local_shell", "code_interpreter", "clock":
		// These tools have no required registration fields beyond their type.

	default:
		return fmt.Errorf("unsupported tool type: %s", tool.Type)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Check for duplicate tool names
	name := tool.Name
	if tool.Type == "mcp" {
		name = tool.ServerLabel
	}
	if name == "" {
		name = tool.Type
	}
	if _, ok := r.Tools[name]; ok {
		return fmt.Errorf("tool '%s' is already registered, names must be unique", name)
	}

	r.Tools[name] = tool

	return nil
}

// DeleteTool deletes a tool from the registry.
func (r *Registry) DeleteTool(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.Tools[name]; !ok {
		return fmt.Errorf("tool '%s' is not found in registry", name)
	}

	delete(r.Tools, name)
	return nil
}

// CountTools returns the number of registered tools.
func (r *Registry) CountTools() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return len(r.Tools)
}

// GetTool returns a registered tool by its name.
func (r *Registry) GetTool(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	tool, ok := r.Tools[name]
	return tool, ok
}

// GetToolsByType returns registered tools of the given type in registry-name order.
func (r *Registry) GetToolsByType(toolType string) []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var names []string
	for name, tool := range r.Tools {
		if tool.Type == toolType {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var result []Tool
	for _, name := range names {
		result = append(result, r.Tools[name])
	}
	return result
}
