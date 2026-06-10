# 03 Codex Responses Provider

## Purpose and scope

Focus v1 will implement its first model provider in `internal/provider` as a Codex Responses-over-SSE client. The provider will use Codex ChatGPT-subscription OAuth credentials from `internal/auth`; API-key fallback will remain deferred (Captured Pi notes 7-13, 25). v1 will be SSE-only, and WebSocket transport will remain deferred (Captured Pi notes 26-30).

The protocol reference is Pi `@earendil-works/pi-ai` version `0.78.1`, which exports `./openai-codex-responses` (`../pi/packages/ai/package.json:1-38`).

## Provider boundary / interface responsibilities

`internal/provider` should expose a small streaming interface for the agent core. The Codex implementation will be responsible for:

- accepting a usable OAuth access token and `accountId` from `internal/auth`, or deriving `accountId` from the access-token JWT claim at `https://api.openai.com/auth` when necessary (`../pi/packages/ai/src/providers/openai-codex-responses.ts:51-58`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1414-1424`);
- translating Focus conversation turns, tool calls, and tool results into OpenAI Responses input items (`../pi/packages/ai/src/providers/openai-responses-shared.ts:90-260`);
- issuing one authenticated streaming SSE request to Codex Responses (`../pi/packages/ai/src/providers/openai-codex-responses.ts:315-320`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:520-526`);
- parsing SSE events and mapping them into provider stream events consumed by the agent loop (`../pi/packages/ai/src/providers/openai-codex-responses.ts:539-550`, `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-555`).

The provider should not own OAuth login, token refresh storage, terminal UI rendering, or tool side effects; those belong to `internal/auth`, `internal/tui`, and `internal/tools` respectively, per the package boundaries in `docs/design/01-architecture.md`.

## Endpoint and auth inputs

The v1 Codex Responses endpoint will be:

| Item | Value | Evidence |
| --- | --- | --- |
| HTTP method | `POST` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:315-320` |
| Default base URL | `https://chatgpt.com/backend-api` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:51-58` |
| Resolved path | `/codex/responses` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:520-526` |
| Default endpoint | `POST https://chatgpt.com/backend-api/codex/responses` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:51-58`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:315-320`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:520-526` |

The auth input contract will be `{ accessToken, accountId }`. If `accountId` is not already stored by `internal/auth`, the provider may derive it from the JWT claim path `https://api.openai.com/auth` and field `chatgpt_account_id` (`../pi/packages/ai/src/providers/openai-codex-responses.ts:51-58`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1414-1424`).

## SSE request headers

Every SSE request will send the full header set below. Header names and values are protocol-significant and should not be silently omitted.

| Header | Value | Required? | Evidence |
| --- | --- | --- | --- |
| `Authorization` | `Bearer <access token>` | yes | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1434-1450` |
| `chatgpt-account-id` | `<accountId>` | yes | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1434-1450` |
| `originator` | `pi` | yes | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1434-1450` |
| `User-Agent` | Pi-style user agent, e.g. `pi (<os> <release>; <arch>)` or `pi (browser)` | yes | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1434-1450` |
| `OpenAI-Beta` | `responses=experimental` | yes for SSE | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1452-1469` |
| `accept` | `text/event-stream` | yes for SSE | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1452-1469` |
| `content-type` | `application/json` | yes for SSE | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1452-1469` |
| `session-id` | Focus session/request id | optional, only when a session id exists | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1452-1469` |
| `x-client-request-id` | same session id | optional, only when a session id exists | `../pi/packages/ai/src/providers/openai-codex-responses.ts:1452-1469` |

## Request body shape and traps

The request body will be JSON and will include the fields below for normal streaming turns.

| Field | v1 behavior | Evidence |
| --- | --- | --- |
| `model` | selected Codex Responses model id | `../pi/packages/ai/src/providers/openai-codex-responses.ts:83-99`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `store` | always `false` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1315-1317` |
| `stream` | always `true` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `instructions` | Focus system prompt, with a fallback helpful-assistant instruction | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `input` | converted Responses input items | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451`, `../pi/packages/ai/src/providers/openai-responses-shared.ts:90-260` |
| `include` | `['reasoning.encrypted_content']` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `prompt_cache_key` | clamped session id/cache key | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `tool_choice` | `auto` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `parallel_tool_calls` | `true` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |
| `tools` | optional function-tool schemas when tools are present | `../pi/packages/ai/src/providers/openai-codex-responses.ts:461-463`, `../pi/packages/ai/src/providers/openai-responses-shared.ts:272-280` |
| `temperature` | optional passthrough when configured | `../pi/packages/ai/src/providers/openai-codex-responses.ts:453-459` |
| `service_tier` | optional passthrough when configured | `../pi/packages/ai/src/providers/openai-codex-responses.ts:453-459` |
| `reasoning` | optional `{ effort, summary }` when reasoning is configured | `../pi/packages/ai/src/providers/openai-codex-responses.ts:465-478` |
| `text.verbosity` | configured verbosity, defaulting to `low` | `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451` |

Two traps are mandatory design constraints:

1. `store:false` is required. Codex rejects `store:true` with “Store must be set to false” (`../pi/packages/ai/src/providers/openai-codex-responses.ts:1315-1317`).
2. The system prompt must go in top-level `instructions`, not into `input` messages. Pi builds `instructions` from `context.systemPrompt` and calls message conversion with `includeSystemPrompt:false` (`../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451`, especially `../pi/packages/ai/src/providers/openai-codex-responses.ts:436-438`).

A design-level body sketch:

```json
{
  "store": false,
  "stream": true,
  "instructions": "<system prompt>",
  "input": ["<Responses items>"],
  "include": ["reasoning.encrypted_content"],
  "tool_choice": "auto",
  "parallel_tool_calls": true
}
```

## Input, message, and tool conversion

Focus should convert prior transcript state into Responses input items rather than sending Chat Completions-style `messages`.

- User text should become `role:user` content items of type `input_text`; user images, if supported later, should become `input_image` data URLs (`../pi/packages/ai/src/providers/openai-responses-shared.ts:90-160`).
- Assistant reasoning, text, and tool calls should round-trip as Responses reasoning items, output messages, and `function_call` items with normalized call/item ids (`../pi/packages/ai/src/providers/openai-responses-shared.ts:160-220`).
- Tool results should become `function_call_output` items keyed by the original call id (`../pi/packages/ai/src/providers/openai-responses-shared.ts:221-260`).
- Focus tool schemas should become Responses function tools with `type:function`, `name`, `description`, `parameters`, and strictness behavior matching the provider conversion (`../pi/packages/ai/src/providers/openai-responses-shared.ts:272-280`).

## SSE parsing and event normalization

The provider will parse the HTTP response body as Server-Sent Events. Parsing rules will be:

1. Read `response.body` incrementally with cancellation support (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).
2. Accumulate text into a buffer and split complete SSE chunks on a blank line (`\n\n`) (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).
3. Within each chunk, keep lines starting with `data:`, trim the `data:` prefix, join multiple data lines with `\n`, and trim the result (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).
4. Ignore empty data payloads and `[DONE]` sentinels (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).
5. JSON-parse all other data payloads; invalid JSON should be treated as a protocol error (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).
6. On abort, cancel the reader and return a request-aborted error; cleanup should remove abort listeners, cancel the reader, and release the lock (`../pi/packages/ai/src/providers/openai-codex-responses.ts:624-681`).

After parsing, Codex event normalization will:

- throw provider API errors for `error` events (`../pi/packages/ai/src/providers/openai-codex-responses.ts:581-613`);
- throw provider API errors for `response.failed` events (`../pi/packages/ai/src/providers/openai-codex-responses.ts:581-613`);
- normalize `response.done`, `response.completed`, and `response.incomplete` into `response.completed`, normalize response status, yield it, and end the stream (`../pi/packages/ai/src/providers/openai-codex-responses.ts:581-613`).

## Event-to-agent message mapping

Focus agent messages should be built from normalized Responses stream events using these mappings:

| Event family | Focus stream/message effect | Evidence |
| --- | --- | --- |
| `response.created` | record `response.id` on the assistant message | `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-325` |
| `response.output_item.added` with reasoning | start a thinking block and emit `thinking_start` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-325` |
| `response.output_item.added` with message | start a text block and emit `text_start` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-325` |
| `response.output_item.added` with function call | start a tool-call block and emit `toolcall_start` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-325` |
| reasoning summary/text deltas | append thinking text and emit `thinking_delta` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:331-394` |
| output/refusal text deltas | append text and emit `text_delta` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:331-394` |
| function-call argument deltas/done | incrementally parse arguments and emit `toolcall_delta` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:413-490` |
| `response.output_item.done` for reasoning/text/function call | finalize the current block and emit `thinking_end`, `text_end`, or `toolcall_end` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:413-490` |
| `response.completed` | store usage, cost-adjust if needed, map stop reason, and convert final stop to `toolUse` if tool calls are present | `../pi/packages/ai/src/providers/openai-responses-shared.ts:492-520` |
| `error` / `response.failed` | raise provider error | `../pi/packages/ai/src/providers/openai-responses-shared.ts:521-531` |
| response status | map `completed` to `stop`, `incomplete` to `length`, `failed`/`cancelled` to `error`, and queued/in-progress to `stop` | `../pi/packages/ai/src/providers/openai-responses-shared.ts:536-555` |

The provider should surface enough structured events for `internal/agent` to continue the loop when stop reason is `toolUse`, display streamed text/thinking, and persist response ids and usage in session history.

## Error handling and usage limits

Focus should distinguish retryable transport/server errors from terminal usage-limit errors.

- Terminal usage-limit/rate-limit text includes `GoUsageLimitError`, `FreeUsageLimitError`, monthly usage-limit text, balance/quota/billing text, and should not be retried when paired with status `429` (`../pi/packages/ai/src/providers/openai-codex-responses.ts:106-120`).
- Retryable statuses should include `429`, `500`, `502`, `503`, and `504`, unless the `429` is a terminal usage-limit error (`../pi/packages/ai/src/providers/openai-codex-responses.ts:106-120`).
- `retry-after-ms` and `retry-after` headers should be parsed for retry delay; `retry-after` may be seconds or an HTTP date (`../pi/packages/ai/src/providers/openai-codex-responses.ts:122-147`).
- On final attempt or non-retryable response, the provider should parse the error body and raise a friendly or raw error message (`../pi/packages/ai/src/providers/openai-codex-responses.ts:337-357`).
- JSON error bodies whose code/type matches `usage_limit_reached`, `usage_not_included`, or `rate_limit_exceeded`, or whose HTTP status is `429`, should become a friendly message of the form “You have hit your ChatGPT usage limit...” with optional plan and reset timing (`../pi/packages/ai/src/providers/openai-codex-responses.ts:1383-1408`).

The agent/UI should treat usage-limit errors as terminal provider failures for the current turn, not as tool failures.

## WebSocket explicitly deferred

Focus v1 will be SSE-only. Although Pi can select WebSocket when transport is not `sse` and can fall back to SSE (`../pi/packages/ai/src/providers/openai-codex-responses.ts:244-250`), builds WebSocket-specific headers with `OpenAI-Beta: responses_websockets=2026-02-06` (`../pi/packages/ai/src/providers/openai-codex-responses.ts:1472-1488`), and implements WebSocket streaming/cached continuation (`../pi/packages/ai/src/providers/openai-codex-responses.ts:1295-1367`), Focus v1 will not implement that transport (Captured Pi notes 26-30).

The provider API may leave room for a future transport option, but v1 behavior should always use the SSE request path and SSE header set documented above.

## Evidence Footer

- Package/version/export evidence: `../pi/packages/ai/package.json:1-38`.
- Codex endpoint/config evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:51-58`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:315-320`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:520-526`.
- Request-body evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:83-99`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:431-478`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1315-1317`.
- Header/account evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:1414-1469`.
- SSE/event evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:539-681`, `../pi/packages/ai/src/providers/openai-responses-shared.ts:287-555`.
- Message/tool conversion evidence: `../pi/packages/ai/src/providers/openai-responses-shared.ts:90-280`.
- Error/usage-limit evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:106-147`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:337-357`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1383-1408`.
- WebSocket deferral evidence: `../pi/packages/ai/src/providers/openai-codex-responses.ts:244-250`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1295-1367`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:1472-1488`, plus Captured Pi notes 26-30.
- Project-scope decisions: Captured Pi notes 1-3, 7-13, 25-30.

## Open Questions / Deferred

- Confirm the exact Focus provider interface type names during implementation.
- Decide whether `accountId` derivation belongs exclusively in `internal/auth` or may be duplicated as a provider fallback.
- Deferred: WebSocket transport, API-key fallback, second provider/auth mechanism, and TypeScript extensibility compatibility.
