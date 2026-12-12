# OpenAI Package

[![Go Reference](https://pkg.go.dev/badge/github.com/unkn0wncode/openai.svg)](https://pkg.go.dev/github.com/unkn0wncode/openai)
[![Go Report Card](https://goreportcard.com/badge/github.com/unkn0wncode/openai)](https://goreportcard.com/report/github.com/unkn0wncode/openai)
[![CI](https://github.com/unkn0wncode/openai/actions/workflows/check-models.yml/badge.svg)](https://github.com/unkn0wncode/openai/actions/workflows/check-models.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Latest Release](https://img.shields.io/github/v/release/unkn0wncode/openai)](https://github.com/unkn0wncode/openai/releases/latest)

`github.com/unkn0wncode/openai` is a Golang package that wraps the functionality of multiple OpenAI APIs.

## The OpenAI Client

All APIs are accessed via the `Client` struct:

```go
package main

import (
	"os"
	"github.com/unkn0wncode/openai"
)

func main() {
	client := openai.NewClient(os.Getenv("OPENAI_API_KEY"))

	// Use the client to access the APIs
}
```

A `Client` containing only a token is at its minimal working state and is ready for use.

You can create multiple clients with different configurations and use them independently. Clients are thread-safe.

### Client Config

The `Client` can be further configured by accessing `Client.Config()`:

```go
config := client.Config()
config.HTTPClient.Client.Timeout = 90 * time.Second
config.Log = slog.New(slog.NewJSONHandler(os.Stdout, nil))
```

The following settings are available in `Client.Config()`:
- `BaseAPI` is the base URL for the OpenAI API.
- `Token` is the API key to make requests with.
- `HTTPClient` is the HTTP client used to make API requests. It is a wrapper around `http.Client`.
- `WebSocketDialer` is the `gorilla/websocket` dialer used for WebSocket connections. If nil, one is derived from `HTTPClient` settings when needed.
- `Log` is the logger (based on `log/slog` package).

The `Client.Config().HTTPClient` contains a `LogTripper` that you can enable for debugging:

```go
client.Config().EnableLogTripper()
```

When enabled, the `LogTripper` will log HTTP request and response dumps with the `Debug` level. SSE responses log headers only, so event delivery is not delayed by reading the stream body. Dumps are skipped when the logger suppresses Debug output.

`LogTripper` is a wrapper around a standard `http.RoundTripper` in `client.Config().HTTPClient.Client.Transport`. You can freely replace it with your own `http.RoundTripper` implementation losing this logging functionality, and then the `EnableLogTripper()` will return an error if you try to call it.

`HTTPClient` has additional fields with settings:
- `RequestAttempts` is the number of attempts to make the request, default is 3 (one initial attempt and two retries).
- `RetryInterval` is the interval to wait before each retry, default is 3 seconds.
- `AutoLogTripper` enables request/response dumps for subsequent requests after a transport error or non-2xx response, and disables them after a successful response. It applies to ordinary `Do` calls and retry attempts, and defaults to false.

`WithRetry` retries failed requests and non-200 responses according to these settings. Ordinary `Do` calls do not retry.

### Client Tools

Tools, such as functions, can be managed per-client via `Client.Tools()`:

```go
toolRegistry := client.Tools()
toolRegistry.CreateFunction(tools.FunctionCall{...})
toolRegistry.RegisterTool(tools.Tool{...})
```

Functions/tools that you add to the client need to be added to the request by name via the `Functions`/`Tools` field when you want to supply them to the AI:

```go
req := client.Responses.NewRequest()
req.Tools = []string{"function_name"}
```

Mind that the same tool/function can be used across multiple APIs, as long as you use the same `Client` instance.

## Resources shared across APIs

- `openai/models` package contains data for available models across all APIs. You can still use a model ID literal if it is not listed. When a request omits its model, the API-specific default is used. `models.Data` contains token prices and limits. Each entry's `Cost(usage)` estimates Standard token charges, including cached input, cache writes, and long-context rates; it returns an error when pricing is unavailable. Use `ForTier` to select other published service-tier rates.
- `openai/roles` package contains constants for roles that can be used in messages. Some models may be sensitive to the choice between the older "system" and the newer "developer" roles.
- `openai/tools` package contains types for tools/functions that can be used in requests in multiple APIs. You declare a tool/function, add it to the client, and then list its name in the `Functions`/`Tools` field of a request.
- `openai/content/input` and `openai/content/output` packages contain all types that can be sent to the API or received from it. Some types can be used for both input and output, such are placed in the output package. Note that there are types that are present in both packages and have the same name, but their implementations differ slightly.

# Use of APIs

The APIs are stored in the `Client` under interfaces defined as `<api_name>.Service` and accessible as `Client.<API_name>`. For example, `Client.Chat` or `Client.Moderation`.

Because they are interfaces, you can create wrappers around them, replace them with mocks, or even make your own implementations.

The `<api_name>` packages also contain API-specific types exposed for your use, most importantly the `Request` types. Where applicable, an `<api_name>.Content` interface is defined listing all types that can be used as content in the API.

Currently implemented APIs:
- Responses
- Chat (Legacy)
- Moderation
- Embeddings
- Decisions
- Completions (Legacy)

Not implemented:
- Audio
- Files
- Realtime
- Batch
- Vector Stores
- Fine-tuning
- Evals
- Administration

The most recently introduced API and most recommended for general use is `Client.Responses`.

## Responses API

Here's a minimal example of using the `Responses` API:

```go
resp, _ := client.Responses.Send(&responses.Request{Input: "Hello, world!"})
fmt.Println(resp.JoinedTexts())
```

The `client.Responses` exposes the following methods:
- `Send` sends a given request to the API and returns response data focusing on outputs. It may run a sequence of requests if the response contains tool calls that can be handled automatically (by using tools and sending tool outputs to API) and then will return all outputs at once, except for already handled tool calls.
- `Stream` sends a given request to the API and returns a stream of events. It can be used to read the response as it's being generated. See the Streaming section for details.
- `WebSocket` opens a WebSocket connection for streaming responses repeatedly over a single connection. See the [WebSocket](#websocket) section for details.
- `Poll` polls a background response by ID until completion, failure, or context cancellation.
- `CountInputTokens` calls the API's input counter without generating a response. It resolves registered tools and counts supported text, image, file, and conversation inputs. Prompt templates and context management must be expanded before counting because the count endpoint does not accept those parameters.
- `NewRequest` creates a new empty request. It is only a shorthand to make the type `responses.Request` more easily discoverable. You can use the request type directly.
- `NewMessage` creates a new empty message. It is only a shorthand to make the type `output.Message` more easily discoverable. You can use the message type directly.
- `CreateConversation` creates a persistent conversation container where you can manage context items and reuse it in Responses requests.
- `Conversation` fetches a full conversation object by ID. It can be further used to manage the conversation.

`Send` and `Poll` return the response and an error if the response status is `incomplete`, `failed`, or `cancelled`. First check that `resp` is not `nil`. Then you can check `resp.Status`, partial output, or usage. You do not need to compare error messages to process the status. An incomplete response does not start local tool execution automatically. `Poll` continues while the response status is `queued` or `in_progress`. If the response is cancelled or a later fetch fails, `Poll` returns the latest response that it received, if available. Cost estimation errors are stored separately in `resp.CostError`.

Other exposed types/functions in the `responses` package:
- `Content` is an interface listing all types that can be used as content in the Responses API.
- `Request` is the request body. It has a few additional fields:
  - `IntermediateMessageHandler` is a function that can be set to handle `output.Message`s received alongside other outputs, like tool calls, that otherwise are returned in the response but can be handled sooner with this handler.
  - `ReturnToolCalls` is a flag that can be set to not execute tool calls automatically but return them as outputs instead.
- A few more types for request fields.
- `Response` wraps the API response and exposes the following:
  - `Response.ID` field contains the response ID that can be used to chain requests.
  - `Response.Model`, `ServiceTier`, and `Status` describe the final API response. Its `Usage` contains token counts, or is nil when usage is unavailable.
  - `Response.Calls` preserves individual API responses with their original outputs and billing evidence. `TotalUsage()` sums their known counters; never price this sum as one request because context thresholds and tiers apply to each call separately.
  - `Response.EstimatedCost` and `CostError` contain the estimate and its limitations. Each entry in `Calls` has its own values. Cost errors are separate from execution errors returned by `Send`.
  - `Response.<ContentType>()` methods extract outputs of a specific type. `Texts()` returns the root assistant's final answer text, excluding commentary and subagent messages.
  - `Response.Outputs` contains all received outputs as `[]output.Any`. `Any` contains parsed `type` field and raw data.
  - `Response.ParsedOutputs` contains all received outputs fully parsed in an `[]any` slice. The `.Parse()` method for populating it is called automatically before the response is returned so you don't need to call it.
- `ForceToolChoice` function is a helper that fills the `ToolChoice` field of the request, allowing you to enforce the use of a specific tool.
- `ForceFunction` is a further simplified function for enforcing the use of a specific function tool.

There are a few concepts in the Responses API that may need further explanation:
- Input/output types, such as in `responses.Request.Input` and `output.Message.Content` fields.
- `responses.Request.PreviousResponseID` field that can be filled with `responses.Response.ID` for chaining requests with automatically managed context.
- `responses.Request.ContextManagement` field for automatic server-side compaction.
- `responses.Request.Instructions` field that replaces system messages previously used in the Chat API.
- Prompt caching through `responses.Request.PromptCacheOptions`, `PromptCacheKey`, and the separate `PromptCacheRetention` policy on earlier models.
- Our additional fields in the `responses.Request` type, such as `responses.Request.IntermediateMessageHandler`.

### Inputs

The Responses API can work with nearly everything in the `input` and `output` packages, and that's overwhelming so we'll show a few basic use cases with increasing complexity.

The most basic input is just a string:

```go
&responses.Request{Input: "Hello, world!"}
```

Otherwise, you need to provide a slice of some elements. It can be a slice of same-typed elements, like `[]output.Message`, which can in turn contain a string or a slice of elements in its `Content` field:

```go
&responses.Request{
  Input: []output.Message{
    {Role: roles.User, Content: "hi"},
    {Role: roles.User, Content: []input.InputImage{{ImageURL: "https://example.com/hi.gif"}}},
  },
}
```

You can also send mixed type input elements as an `[]any` slice:

```go
&responses.Request{
  Input: []any{
    output.Message{Role: roles.User, Content: "hi"},
    input.ItemReference{ID: "abc_123"},
  },
}
```

The `output.Message` is also what you receive from the API, so you can reuse it directly from response outputs.

According to the docs, the following types are allowed in `responses.Request.Input`:
- `string`
- a slice of elements of the following types (mixed):
  - `output.Message`, with its `Content` being one of the following:
    - `string`
    - a slice of elements of the following types (mixed):
      - `input.InputText`
      - `input.InputImage`
      - `input.ImageBytes` and `input.Base64Image` send image data as a base64 data URL
      - `input.InputFile`
      - `output.OutputText`
      - `output.Refusal`
  - `output.FileSearchCall`
  - `output.ComputerCall`
  - `output.ComputerCallOutput`
  - `output.WebSearchCall`
  - `output.FunctionCall`
  - `output.FunctionCallOutput`
  - `output.CustomToolCall`
  - `output.CustomToolCallOutput`
  - `output.Reasoning`
  - `output.Compaction`
  - `output.MCPListTools`
  - `output.MCPApprovalRequest`
  - `output.MCPApprovalResponse`
  - `output.MCPCall`
  - `output.LocalShellCall`
  - `output.LocalShellCallOutput`
  - `output.ApplyPatchCall`
  - `output.ApplyPatchCallOutput`
  - `output.ShellCall`
  - `output.ShellCallOutput`
  - `output.CodeInterpreterCall`, with its `Results` being a slice of the following types (mixed):
    - `output.CodeInterpreterResultText`
    - `output.CodeInterpreterResultFile`
  - `input.ItemReference`

This may be overwhelming, but you can keep it simple by sending only strings and messages in most cases.

### Outputs

Possible output types in the `responses.Response.ParsedOutputs` slice are:
- `output.Message`, with its `Content` being a slice of the following types (mixed):
  - `output.OutputText`
  - `output.Refusal`
- `output.FileSearchCall`
- `output.FunctionCall`
- `output.CustomToolCall`
- `output.WebSearchCall`
- `output.ComputerCall`
- `output.Reasoning`
- `output.Compaction`
- `output.MCPListTools`
- `output.MCPApprovalRequest`
- `output.MCPApprovalResponse`
- `output.MCPCall`
- `output.LocalShellCall`
- `output.LocalShellCallOutput`
- `output.ApplyPatchCall`
- `output.ApplyPatchCallOutput`
- `output.ShellCall`
- `output.ShellCallOutput`
- `output.CodeInterpreterCall`, with its `Results` being a slice of the following types (mixed):
  - `output.CodeInterpreterResultText`
  - `output.CodeInterpreterResultFile`

You can simply iterate over the outputs and type-assert each, but also there are helper methods to extract outputs of specific types:
- `Response.Texts() []string` returns text from the root assistant's final-answer messages. It accepts messages with no agent or phase metadata for ordinary responses, and excludes commentary and subagent messages.
- `Response.JoinedTexts() string` joins `Texts()` with newlines.
- `Response.FirstText() string` returns the first item from `Texts()`, or an empty string if there are none.
- `Response.LastText() string` returns the last item from `Texts()`, or an empty string if there are none.
- `Response.FunctionCalls() []output.FunctionCall` returns all function calls from the response's top level.
- `Response.CustomToolCalls() []output.CustomToolCall` returns all custom tool calls from the response's top level.
- `Response.Refusals() []string` returns refusal text from the same root assistant final-answer messages as `Texts()`.
- `Response.ReasoningSummaries() []string` returns summaries from reasoning items attributed to the root agent or carrying no agent metadata.
- `Response.JoinedReasoningSummaries() string` joins `ReasoningSummaries()` with newlines.
- `Response.Reasonings() []output.Reasoning` returns reasoning items from every agent, preserving their `Agent` metadata.

The filtering applies only to helper results. Use `Outputs` and `ParsedOutputs` to inspect response items with their original attribution, or `Response.Calls` for original per-call outputs, including intermediate messages consumed by `IntermediateMessageHandler`. A response containing only commentary has no answer text.

`FunctionCalls`, `CustomToolCalls`, `ShellCalls`, `ApplyPatchCalls` and `MCPApprovalRequests` include every agent's calls and approvals, preserving attribution so applications can handle pending work. Cost estimates and `TotalUsage()` also account for all agents' work.

### Chaining requests with PreviousResponseID

Unlike in the Chat API, where requests are stateless and must contain whole context, the Responses API saves the state of the conversation (unless you set `responses.Request.Store` to `false`) and returns a `responses.Response.ID` that you can use to send only new inputs in the next request. Trimming of older context is done automatically and IDs that you get are usable for 30 days.

It's still possible to use the API in a stateless way by sending all inputs every time and not using the `PreviousResponseID` field.

IDs also allow you to continue a conversation from any previous response:

```
User: is it normal for my pet to meow?
Assistant: Is your pet a cat? (ID_1)
PreviousResponseID=ID_1 User: yes it's a cat
Assistant: It's normal for cats to meow. (ID_2)

PreviousResponseID=ID_1 User: my pet is a dog
Assistant: It's not normal for dogs to meow. (ID_3)
```

### Server-side compaction

You can enable automatic server-side compaction with `responses.Request.ContextManagement`.
Include a `responses.ContextConfig`, where:
- `Type` has only one supported value as of now: `"compaction"` (filled automatically if left empty). It allows to pass other values in case if more options are added in the future.
- `CompactThreshold` is the token threshold that triggers automatic compaction (minimum `1000`).

```go
req := &responses.Request{
  Model: models.Default,
  Input: "Long context here...",
  ContextManagement: []responses.ContextConfig{
    {CompactThreshold: 200_000}, // Type defaults to "compaction"
  },
}
resp, _ := client.Responses.Send(req)
```

When compaction triggers, the API returns an `output.Compaction` item containing opaque `EncryptedContent`.
You can drop previous input items before compaction and only include new ones, starting with the compaction item.
Or, if you're chaining with `PreviousResponseID`, just continue sending only new user inputs.

### Persistent Conversations

Conversations let you store context items (messages, tool calls, references, etc.) and reuse them across requests instead of chaining with `PreviousResponseID`:

```go
conv, _ := client.Responses.CreateConversation(
  map[string]string{"topic": "cookbook"},
  output.Message{
    Role: "user",
    Content: []any{input.InputText{Text: "Remember that I like pineapples."}},
  },
)

conv.AppendItems(&responses.ConversationItemsInclude{
  MessageOutputTextLogprobs: true,
}, output.Message{Role: "user", Content: "I also like strawberries."})

resp, _ := client.Responses.Send(&responses.Request{
  Model:        models.Default,
  Input:        "Write me a salad recipe.",
  Conversation: conv.ID,
})
fmt.Println(resp.JoinedTexts())
```

A conversation object provides methods for managing the conversation:
- `AppendItems` appends new items to the conversation.
- `ListItems` lists items in the conversation.
- `Item` retrieves a single item from the conversation by ID.
- `DeleteItem` removes a single item from the conversation by ID.
- `Update` updates the metadata of the conversation.
- `Delete` removes the conversation from the API.

### Instructions

Because the conversation context is managed automatically, it is possible for "system" messages to be trimmed out. This is why prompting in Responses API is done via a separate field: `responses.Request.Instructions`. This field is supposed to be supplied with each request and can be easily changed between requests within the same conversation if you want the model to change its behavior.

### Cost controls and tool workflows

`Request.PromptCacheOptions` controls implicit/explicit caching, cache TTL (`"30m"` or `"12h"`) and comparisons with earlier responses; `input.PromptCacheBreakpoint.TTL` overrides the TTL for one breakpoint. `Usage.InputTokensDetails.CacheWriteTokensDetails` splits cache writes by lifetime, and cost estimates price 12-hour writes at 2.5x the input rate. `PromptCacheDiagnostics` explains reuse; use the ordinary `Usage` counters for billing. `ReasoningConfig` supports execution mode, reasoning context, effort and summaries. A `configuration_update` input item changes effort on supported models while preserving the original cached prefix. See the [cache and reasoning example](examples/responses/prompt_cache/main.go).

On GPT-6.3 Astra, [persistent reasoning](https://developers.openai.com/api/docs/guides/persistent-reasoning) is an alternative to fixed `ReasoningConfig.Effort`. Leave `Effort` unset, set `ReasoningConfig.Experimental.Persistent.Deadline` to `"24h"`, and register and include the hosted `clock` tool. Use `output.ReasoningDeadline` to read the cutoff. To renew it after a tool call, append an `input.ConfigurationUpdate` after the tool result and repeat the original reasoning settings and tools. See the [persistent reasoning example](examples/responses/persistent_reasoning/main.go).

Register `programmatic_tool_calling` before including it in `Request.Tools`, and set `AllowedCallers` on eligible functions. `Send` preserves program caller IDs, continues to the final root message, and replays opaque output state when `Store` is false. Pending approvals and application-managed tool actions return control. See the [programmatic example](examples/responses/tools/programmatic/main.go).

Async function/custom calls are returned for application-owned execution, even if a handler is registered. Keep the original call ID and return its result against the latest response ID; the SDK does not start background jobs. See the [async example](examples/responses/tools/async/main.go).

`Request.MultiAgent` enables hosted collaboration and the corresponding beta header for HTTP/SSE. Use `resp.JoinedTexts()` to display the root assistant's final answer. Its filtering leaves the response items available in `Outputs` and `ParsedOutputs` with their `Agent` metadata; `Calls` retains the original per-call outputs, including handled intermediate messages. See the [multi-agent example](examples/responses/multi_agent/main.go).

The Responses image-generation tool supports model, quality, size and format options. Generated data is available through `output.ImageGenerationCall` in `ParsedOutputs`; call its `Data()` method to decode the image bytes. Image billing remains incomplete when the response has no image-model usage counters. See the [image-generation example](examples/responses/tools/image_generation/main.go).

### Cost estimates

All token rates in the model catalogs are USD per million tokens. Cost methods return USD.

For a Standard token estimate, look up the model returned by the API:

```go
pricing, ok := models.Data[resp.Model]
if !ok {
    return fmt.Errorf("no pricing found for model %q", resp.Model)
}
amount, costErr := pricing.Cost(resp.Usage)
```

`Cost` treats the supplied input as one context and excludes hosted tools and regional charges. Use `EstimateCost` below when Pro or multi-agent execution may aggregate usage across contexts. `pricing.ForTier(resp.ServiceTier)` selects the actual tier before calculating. Both `fast` and `priority` select Fast prices. Missing pricing or usage produces an error, while a known free model or zero-token usage can legitimately cost zero.

Use the request-aware estimator for an executed Responses request:

```go
amount, costErr := req.EstimateCost(resp)
if costErr != nil {
    fmt.Printf("Known subtotal: $%.9f; incomplete estimate: %v\n", amount, costErr)
} else {
    fmt.Printf("Estimated cost: $%.9f\n", amount)
}
for _, call := range resp.Calls {
    // if tools cause intermediate requests you may want separate estimates for each request
    fmt.Printf("%s: $%.9f; %v\n", call.ID, call.EstimatedCost, call.CostError)
}
```

The estimator uses each API call's returned model and service tier, rather than the requested tier. This matters when Fast is downgraded to Standard. It records individual estimation errors and returns their `errors.Join` aggregate; `Send` returns execution errors separately. An execution error may accompany a partial response containing already-observed usage. `BillingIncomplete` records a sent request whose billing evidence was not observed. Pending responses also produce an incomplete estimate. When aggregate Pro or multi-agent input exceeds a long-context pricing threshold, the estimate remains incomplete because the underlying context sizes are unavailable.

Known search and file-search call fees are included. Container sessions, file-search storage, and tool charges not exposed by the response remain unpriced. When free or fixed-block search-content billing cannot be separated from reported input, the subtotal includes supported output and call charges and reports the input as unpriced. Regional token uplift is applied for eligible models on the documented US, EU, Australia, Canada, Japan, India, Singapore, South Korea, UK, and UAE endpoints; custom endpoints leave the region unknown. Regional storage availability does not imply regional inference. These estimates use public list prices, excluding account-specific discounts or credits. See the [API pricing documentation](https://developers.openai.com/api/docs/pricing) and [regional endpoint documentation](https://developers.openai.com/api/docs/guides/your-data).

Before generation, you can count the input and compare explicit usage assumptions:

```go
inputTokens, err := client.Responses.CountInputTokens(ctx, req)
if err != nil {
    return err
}
scenario := req.Clone()
scenario.ServiceTier = responses.ServiceTierFlex
assumedUsage := &responses.Usage{
    InputTokens: inputTokens,
    OutputTokens: 1000,
}
amount, costErr := scenario.PreviewCost(assumedUsage)
```

This scenario assumes 1,000 generated tokens and no cache reads or writes. Adjust the usage details to compare cache reuse or writes, and recount inputs when changing models or request content. `PreviewCost` makes no network calls and estimates tokens for a single request; hosted tools, regional charges, and subsequent tool-follow-up requests are excluded. It requires an explicit tier because `auto` depends on project settings. `MaxOutputTokens` can be used as an output scenario, but is not a prediction or a bound on a whole tool loop. [Input token counting](https://developers.openai.com/api/docs/guides/token-counting) includes non-visible structure; output usage includes reasoning and other non-visible generated tokens.

### Streaming

Use `client.Responses.Stream(ctx, req)` to get a stream of `any` events. The SDK sets `stream=true` in the request body and does not mutate the original request.

In normal flow, you'll get a sequence of events with types from the `responses/streaming` package. Transport, decoding, and protocol error events stop iteration and are available through `stream.Err()`; `stream.Seq()` yields them as a final `(nil, err)` pair. Response status events such as `response.failed` are still delivered as events, and `io.EOF` is ignored.

Some event types have fields than may contain multiple different types of data. Such fields are left as `json.RawMessage` and mostly can be parsed further using types from the `output` package, but this is not done automatically.

Completed, incomplete, and failed SSE and WebSocket response events carry usage when provided. Non-streaming responses, terminal polling results, and terminal streams log estimates at `Debug` level, using the actual model and service tier. Logs distinguish complete estimates, known subtotals, and unavailable estimates. For a manual Standard token estimate, use a checked `models.Data[event.Response.Model]` lookup and pass `event.Response.Usage` to its `Cost` method. This excludes hosted tools and regional charges.

### WebSocket
According to OpenAI, responses with 20+ tool calls can be up to 40% faster over WebSocket.

`client.Responses.WebSocket` opens a WebSocket connection that you can send multiple requests over without a new HTTP connection for each:

```go
ws, _ := client.Responses.WebSocket(context.Background())
defer ws.Close()

stream, _ := ws.Send(ctx, &responses.Request{
	Model: models.Default,
	Input: "Hello!",
})

for stream.Next() {
	if delta, ok := stream.Event().(streaming.ResponseOutputTextDelta); ok {
		fmt.Print(delta.Delta)
	}
}

if err := stream.Err(); err != nil {
	panic(err)
}
```

The `WSConn` interface exposes:
- `Send` queues a `response.create` event and returns an iterator, including automatic steering continuations. Later requests wait for earlier iterators to complete or close; deferred write failures are returned by the iterator.
- `Steer` sends new user input for a response. Continue reading its iterator to receive acknowledgement and automatic continuation events.
- `Inject` submits function outputs to an active Multi-agent response. Consume all acknowledgements; a failed injection can return input to use in an explicit continuation.
- `Warmup` sends a request with `generate=false`, returning a response ID for use as `PreviousResponseID` in a subsequent `Send`.
- `Close` closes the WebSocket connection.

`Send` returns the same `StreamIterator` and event types as the SSE-based `Stream` method. The context passed to `WebSocket` is only used for the initial dial.

For Multi-agent WebSockets, call `client.Responses.WebSocket(ctx, responses.MultiAgentBeta)`. The [steering example](examples/responses/ws_steering/main.go) shows how to keep reading the original stream through its automatic continuation. Responses WebSockets are separate from the Realtime and GPT-Live APIs.

A few usage notes:
- Use `stream.Seq()` if you want to range over events. It cleans up the request stream when the loop exits.
- If you use `Next`/`Event` and stop early, call `stream.Close()`.
- For WebSocket streams, read each stream returned by `ws.Send` to the end, or call `stream.Close()` when you stop early. Leaving a stream unread can prevent later responses on the same WebSocket connection from being delivered.
- Keep the `ws` open while you want to reuse the connection. Call `ws.Close()` when you're done with it.

## Chat API (Legacy)

The Chat API service accessible through `Client.Chat` exposes the following methods:
- `Send` sends a given request to the API and returns response as a string. It can make a sequence of requests if the response contains tool calls that can be handled automatically (by using tools and sending tool outputs to API). Only the last response is returned.
- `NewRequest` creates a new empty request. It is only a shorthand to make the type `chat.Request` more easily discoverable. You can use the request type directly.
- `NewMessage` creates a new empty message. It is only a shorthand to make the type `chat.Message` more easily discoverable. You can use the message type directly.

Because the Chat API does not have such a multitude of types, the `Send` method is simplified down to returning just a string.

Other exposed types/functions in the `chat` package:
- `Request` is the request body. It has an additional field:
  - `ReturnFunctionCalls` is a flag that can be set to not execute tool calls automatically but return them instead. Returned function calls will be encoded in the response string as a JSON array.
- `Message` is the message body, which is used in the `Request.Messages` field.
- A few more types for request and message fields.

The use example:

```go
resp, _ := client.Chat.Send(&chat.Request{
  Messages: []chat.Message{
    {Role: roles.User, Content: "hi"},
  },
})
fmt.Println(resp)
```

## Moderation API

The Moderation API service accessible through `Client.Moderation` provides a method to create a builder for content checks:
- `NewModerationBuilder` creates a new moderation request builder.

The `Builder` provides methods to queue inputs, configure detection thresholds, and execute the request:
- `AddText` adds text for moderation.
- `AddImage` adds an image URL for moderation.
- `SetMinConfidence` sets a confidence threshold in percent.
- `Clear` clears all queued inputs.
- `Execute` sends the request and returns results. New inputs can be added after that to reuse the builder.

The `Result` type includes the following fields and methods:
- `Input` contains the original input content.
- `Flagged` indicates whether the content was flagged.
- `Categories` contains categories that were triggered.
- `CategoryScores` contains confidence scores per category.
- `CategoryAppliedInputTypes` contains input types that triggered each category.
- `WithConfidence(minPercent)` filters out low-confidence categories and adjusts `Flagged` accordingly.

Example:

```go
builder := client.Moderation.NewModerationBuilder()
builder.SetMinConfidence(50).
       AddText("Hello, world").
       AddImage("https://example.com/image.png")

results, _ := builder.Execute()

for _, res := range results {
    fmt.Printf("Input: %q | Flagged: %v | Scores: %v\n",
        res.Input, res.Flagged, res.CategoryScores)
}
```

## Embeddings API

The Embeddings API service accessible through `Client.Embedding` provides methods to generate vector representations:
- `One` computes a vector for a single input.
- `Array` computes vectors for multiple inputs.
- `Dimensions` returns the number of dimensions used (default is 256).
- `SetDimensions` configures the embedding dimensions.

The `Vector` type offers methods:
- `AngleDiff` computes cosine similarity between two vectors.
- `Distance` computes Euclidean distance between two vectors.

Example:

```go
vec, _ := client.Embedding.One("Hello, world!")
fmt.Printf("Vector length: %d\n", len(vec))
```

## Decisions API

The Decisions API service accessible through `Client.Decisions` evaluates typed questions against shared input:
- `Send` sends the request and returns a `Decision` with one `Answer` per question, in question order.

`Request.Input` is an ordered conversation using a subset of Responses item types. When replaying a Responses conversation, keep only the supported items below and omit reasoning and built-in tool items such as `web_search_call`:
- `output.Message` from the user holds `input.InputText`, `input.InputImage` (URL only), `input.ImageBytes`, `input.Base64Image` and `decisions.JSON` parts. Parts within a message are joined without separators, while separate messages stay distinguishable to the model.
- `output.Message` from the developer or system holds text only; from the assistant, `output.OutputText` and `output.Refusal` parts.
- `output.FunctionCall` and `output.CustomToolCall` record tool calls; `output.FunctionCallOutput` and `output.CustomToolCallOutput` return a string or text and image parts and must follow the call with the same `CallID`.

The API rejects other combinations. `input.InputImage.ImageURL` takes a publicly accessible HTTP or HTTPS URL. `JSON.Data` takes any value that marshals to an object or an array of objects and passes it as structured data. `TextInput(text)` builds an input from a string as a single user message. The model defaults to `models.DefaultDecision`. A request takes 1–400 questions. `Send` logs a warning when a `Base64Image` data URL declares a type other than the detected one.

Shared input is prompt-cached: by default the cached prefix ends with the input, and questions are never part of it. `PromptCacheKey` partitions cache reuse. To choose the boundary, set `PromptCacheBreakpoint` on text or image parts outside assistant messages, and `PromptCacheOptions.Mode` to `"explicit"` to use only those breakpoints.

Question types are `predicate` (`Answer.Probability`), `choice` (`Answer.Choice` with a string or bool value) and `score` (`Answer.Score` over ordered levels). Choice and score answers also include `Confidence` and `Probabilities`. A question may be declined with an answer of type `refusal`. `Question.InstructionParts` give a question its own text and images, such as a candidate image to compare against a shared reference; `Instructions`, when set, are sent as the leading text part.

The `Decision` type offers methods:
- `Answer(name)` returns the answer to the named question.
- `EstimateCost` estimates the charge in USD from `models.DecisionData`. Only input tokens are charged, with cache reads and writes at the model's prompt caching rates; regional processing and long-context rates apply.

Example:

```go
decision, _ := client.Decisions.Send(ctx, &decisions.Request{
    Input: decisions.TextInput("I was charged twice for my order."),
    Questions: []decisions.Question{{
        Type:         decisions.QuestionTypeChoice,
        Name:         "department",
        Instructions: "Which department should handle this complaint?",
        Choices: []decisions.Choice{
            {Value: "billing", Description: "Payments, invoices, and refunds."},
            {Value: "other", Description: "Requests outside these categories."},
        },
    }},
})
department, _ := decision.Answer("department")
fmt.Println(department.Choice, department.Confidence)
```

See the [basic example](examples/decisions/basic/main.go) for all three question types and the [swatch comparison example](examples/decisions/compare_images/main.go) for how to share a reference image across questions while attaching a candidate image to just one question.

## Completions API (Legacy)

The Completions API service accessible through `Client.Completion` provides a legacy completion endpoint:
- `Send` executes the request and returns a completion string.
- `NewRequest` creates a new empty request. It is only a shorthand to make the type `completion.Request` more easily discoverable. You can use the request type directly.

Mind that the Completions API is legacy and it's recommended to use newer APIs.

Other exposed types in the `completion` package:
- `Request` is the request body for the Completions API.

Example:

```go
req := completion.Request{
    Model:     models.GPTInstruct,
    Prompt:    "Once upon a time",
    MaxTokens: 100,
}
text, _ := client.Completion.Send(req)
fmt.Println(text)
```
