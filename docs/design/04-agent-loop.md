# 04 Agent Loop

## Purpose and scope

Focus v1 will implement `internal/agent` as a headless multi-turn coding loop. The loop will accept user turns, stream assistant output from the provider, route model-requested tool calls, append tool results, and repeat until the turn reaches a terminal state.

The agent loop will be UI-independent. It should not import Bubble Tea, know terminal rendering details, or construct Codex HTTP headers, endpoints, or protocol-specific request bodies. It will depend on provider, tool-registry, session-store, clock/ID, and cancellation abstractions so it can be tested without a real UI, network, shell, or filesystem. The TUI will submit user input, observe stream/status events, and request cancellation through this boundary.

Focus is a Go coding agent inspired by Pi, not a 1:1 TypeScript port. v1 will include the multi-turn loop, `read`, `write`, `edit`, and `bash` tools, persisted branching sessions, a Bubble Tea TUI adapter, Codex OAuth, and an SSE-only Codex Responses provider. Print/JSON, RPC, SDK, WebSocket, API-key fallback, compaction, and TypeScript extensibility surfaces will remain deferred.

## Package boundary and dependencies

`internal/agent` will own turn orchestration and normalized transcript state. It should depend on interfaces with these responsibilities:

- **Provider stream**: send a normalized conversation, tool schemas, system prompt, and request options; return normalized streaming events, usage, stop reason, and errors.
- **Tool registry**: expose tool definitions/schemas and dispatch tool calls by name through a common interface.
- **Session store**: append user, assistant, tool-result, and metadata nodes to a branch and load transcript context for a branch.
- **System-prompt source**: resolve the effective system prompt from built-in, project, and user sources.
- **Event sink**: publish headless turn events for any frontend or test harness.

The agent should not own OAuth. It will request provider calls through the provider interface; `internal/provider` and `internal/auth` will handle credential refresh and Codex-specific request details. The agent should not execute tools with name-specific code except through the registry; exact tool schemas will be defined by the tools design.

## Message and content model

The agent will maintain a provider-neutral transcript model. Session storage may use a different on-disk schema, but it should preserve these semantics when appending and loading branch history.

### Message envelope

Each message-like node should include:

| Field | Purpose |
| --- | --- |
| `id` | Focus-stable message/node id. |
| `parentId` | Previous node id on the active branch, supporting branching sessions. |
| `turnId` | Groups user, assistant, and tool-result nodes created by one user turn and its continuations. |
| `role` | `user`, `assistant`, or `toolResult`; `system` may exist as prompt metadata but should not be sent as a normal provider input message for Codex (`../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:436-438`). |
| `createdAt` | Timestamp for ordering and audit. |
| `content` | Ordered content parts. |
| `provider` | Optional provider/model/response ids needed for continuation and diagnostics. |
| `usage` | Optional token/cost/usage metadata on completed assistant turns. |
| `stopReason` | Optional normalized stop reason on assistant turns. |
| `status` | `streaming`, `complete`, `error`, or `aborted` as appropriate. |

### Roles

- **`user`** will represent submitted user text and optional future attachments.
- **`assistant`** will represent streamed model thinking summaries, text, and tool calls.
- **`toolResult`** will represent output from a dispatched tool call and will reference the original tool-call id.
- **`system`** will be treated as resolved prompt context, not as a normal conversation role for the Codex Responses provider. Other future providers may map it differently through provider conversion.

### Content parts

Content should be ordered because a provider may interleave thinking, text, and tool calls.

| Part | Fields | Notes |
| --- | --- | --- |
| `text` | `text` | Assistant/user visible natural language. |
| `thinking` | `text`, optional provider encrypted/opaque fields | Reasoning summaries or thinking events surfaced by the provider. UI display policy may redact or collapse it. |
| `toolCall` | `callId`, `name`, `arguments`, `status` | Assistant request for a registered tool. Arguments should remain structured JSON after provider parsing succeeds. |
| `toolResult` | `callId`, `name`, `content`, `isError`, optional metadata | Result fed back to the provider. Large output truncation policy will belong to tools/session design. |
| `image` | source/metadata | Optional/deferred for v1 unless provider and UI support are added. |

Normalized assistant stop reasons will include at least `stop`, `toolUse`, `length`, `error`, and `aborted`. Provider status mapping will follow the provider design: completed responses become `stop`, incomplete responses become `length`, failed/cancelled responses become `error`, and a final `stop` with tool calls present becomes `toolUse` (`../pi/packages/ai/src/providers/openai-responses-shared.ts:492-555`).

## Provider and tool interfaces

At design level, the provider-facing request will contain:

- active branch transcript, excluding protocol-specific system message construction;
- effective system prompt string;
- available tool schemas from the registry;
- model and reasoning/text options from configuration;
- cancellation context;
- session/request identifiers for provider diagnostics and cache keys.

The provider will emit normalized stream events such as assistant-message start, thinking/text deltas, tool-call start/delta/end, final response metadata, usage, and errors. The agent will assemble those events into one assistant message and publish headless events to observers.

The tool registry will expose definitions and dispatch by name. A design shape is:

```text
registry.Definitions() -> []ToolDefinition
registry.Run(ctx, call{name,args}) -> ToolResult
```

Exact schemas for `read`, `write`, `edit`, and `bash` will be defined separately. The agent will validate that a requested tool exists, pass the parsed arguments to the registry, and record either a normal result or an error result. Unknown tools should become tool-result errors that are fed back to the model, not direct process crashes.

## System prompt sourcing

The agent will resolve a single effective system prompt before each provider call. The provider will receive that prompt through its provider interface and will decide how to map it to the protocol. For Codex Responses, the provider will send it as top-level `instructions`, not as an input message (`../pi/packages/ai/src/providers/openai-codex-responses.ts:431-451`, `../pi/packages/ai/src/providers/openai-codex-responses.ts:436-438`).

System-prompt sourcing should support, in priority/order to be finalized:

1. a built-in Focus default coding-agent prompt;
2. project/worktree override or append content;
3. user/global override or append content;
4. optional runtime additions from configuration or launch context.

The design intent will mirror Pi's ability to replace or append prompts from files while keeping exact Focus file names and merge rules deferred. Prompt resolution should be deterministic and observable in diagnostics without exposing secrets unnecessarily.

## Turn state machine

The loop state machine will be provider/tool/UI independent:

```text
Idle -> AppendUser -> SendProvider -> StreamAssistant
  -> ToolDispatch -> AppendToolResults -> SendProvider
StreamAssistant -> Complete | Length | Error | Aborted
ToolDispatch -> Error | Aborted
Complete -> Idle
Length/Error/Aborted -> AwaitUser
```

State meanings:

- **Idle**: no active turn; ready for a user turn or branch resume.
- **AppendUser**: append the user message to the session branch.
- **SendProvider**: load branch context, resolve prompt, gather tool definitions, and start one streaming provider request.
- **StreamAssistant**: assemble assistant content from provider events, publish stream events, and persist according to session policy.
- **ToolDispatch**: execute all finalized tool calls requested by the assistant through the registry.
- **AppendToolResults**: append tool-result nodes to the session branch.
- **Complete**: provider stopped with no pending tool calls.
- **Length**: provider hit length/incomplete; surface to user and stop automatic continuation unless a future policy enables continuing.
- **Error**: provider, tool orchestration, persistence, or validation error that cannot continue automatically.
- **Aborted**: caller cancelled the current turn; provider stream and tools should be cancelled.
- **AwaitUser**: terminal user-visible state that waits for new input, retry, branch action, or TUI-specific handling.

## Multi-turn loop flow

For one submitted user turn, the loop will follow this core cycle: **send -> stream assistant + tool calls -> dispatch tools -> feed results -> repeat until stop**.

1. create a `turnId` and append the user message to the active session branch;
2. resolve the effective system prompt and load branch transcript context;
3. request one provider stream with the transcript and registry tool definitions;
4. assemble and emit assistant deltas while the provider streams;
5. finalize the assistant message with usage, provider ids, and normalized stop reason;
6. if stop reason is `toolUse`, dispatch the requested tool calls;
7. append one tool-result message per completed/failed tool call;
8. reload or extend context with the new tool results;
9. repeat provider streaming until a terminal stop, length, error, or abort condition is reached.

Tool calls may be requested in parallel by the provider. The agent should preserve deterministic transcript ordering when appending results, for example by the order tool calls appeared in the assistant message, regardless of actual completion order.

## Tool-call routing and results

A tool call will be routable only after the provider has finalized its name, call id, and JSON arguments. Routing will use the registry by tool name. The agent will not switch on concrete tool names for behavior except for generic policy checks shared by all tools.

Tool-result messages should include:

- original `callId`;
- tool `name`;
- success/error flag;
- textual or structured result content safe to feed back to the provider;
- optional metadata such as duration, exit status, bytes read/written, or truncation indicators.

Tool execution errors should usually be fed back as `toolResult` content with `isError=true` so the model can recover. Orchestration failures, registry failures, cancellation, or session persistence failures may instead terminate the turn as `error` or `aborted`.

## Persistence and session interactions

The agent will append messages and tool results through a session-store abstraction. It should not know final JSONL file formats, but it should preserve enough information for session history, branching, replay, and provider continuation:

- user message node appended before provider call;
- assistant node containing streamed content, tool calls, response ids, usage, stop reason, and status;
- tool-result nodes linked to call ids and parent branch nodes;
- active branch head updates after each append;
- error/abort metadata according to session policy.

Branching sessions are in scope for v1, while compaction is deferred. The session design will finalize whether partial assistant content is appended incrementally, buffered until completion, or persisted with an aborted marker when cancellation occurs.

## Cancellation and abort semantics

Every active turn will run under a cancellation context supplied by the caller or agent controller. Abort for the current turn will:

1. cancel the provider stream if `SendProvider` or `StreamAssistant` is active;
2. cancel all in-flight tool executions if `ToolDispatch` is active;
3. stop automatic continuation and transition to `Aborted`;
4. publish a headless abort event to observers;
5. persist or mark partial assistant/tool state according to session-store policy.

Focus v1 only needs cancellation/abort semantics for the current active turn. Queued steering or follow-up message policy may be handled by the TUI or deferred. Abort should be cooperative: providers and tools should observe context cancellation promptly, release resources, and return an aborted/cancelled result rather than continuing hidden work.

## Stop, continue, and error conditions

The loop will continue automatically only when all of these are true:

- the provider returned `toolUse` or an equivalent stop-with-tool-calls condition;
- all requested tool calls were routed and corresponding tool-result messages were appended;
- the turn context has not been cancelled;
- no terminal provider/session/orchestration error occurred;
- configured maximum turn/tool safety limits, if any, have not been exceeded.

The loop will stop successfully when the provider returns `stop` and the assistant message has no pending tool calls. It will stop user-visibly on `length`, `error`, or `aborted`. Usage-limit/provider errors will be terminal provider failures for the current turn, not tool failures. Tool errors may be non-terminal when captured as tool-result messages and fed back to the model.

## Headless testing boundary

The agent loop should be unit tested with fake providers, fake tools, fake sessions, and deterministic IDs/clocks. Tests should cover:

- `stop` with no tool calls;
- `toolUse` followed by tool results and a second provider call;
- multiple/parallel tool calls with deterministic append order;
- unknown tool routed as a tool-result error;
- provider `length`, provider error, and usage-limit error;
- cancellation during provider streaming;
- cancellation during tool execution;
- branch/session append failures.

These tests should not require Bubble Tea, Codex OAuth, real SSE, real filesystem reads/writes, or real shell commands.

## Evidence Footer

- Architecture boundary and package layout: `docs/design/01-architecture.md`, including `internal/agent` as a headless multi-turn loop depending on provider/tools/session interfaces and not concrete UI.
- Provider event and stop-reason mapping: `docs/design/03-provider-codex-responses.md`, including thinking/text/tool-call streaming events, `toolUse` conversion when tool calls are present, and completed/incomplete/failed/cancelled status mapping.
- System prompt protocol rule: `docs/design/03-provider-codex-responses.md`, which requires the agent to supply prompt context while the Codex provider maps it to top-level `instructions`.
- Auth boundary: `docs/design/02-auth-codex-oauth.md`, which places OAuth login/refresh ownership in `internal/auth`, not in the agent loop.
- Pi package separation evidence: `../pi/packages/coding-agent/package.json:4` and `../pi/packages/coding-agent/package.json:43-45`, showing a coding-agent CLI wired from separate agent-core, AI, and TUI packages.
- Pi mode evidence: `../pi/packages/coding-agent/README.md:24`, showing interactive, print/JSON, RPC, and SDK modes; Focus defers non-TUI modes but will keep the loop UI-independent.
- Pi tool evidence: `../pi/packages/coding-agent/README.md:96`, showing read/write/edit/bash tools.
- Pi abort/queued-message evidence: `../pi/packages/coding-agent/README.md:223-225`, showing queued steering/follow-up messages and Escape abort; Focus v1 will define current-turn abort and defer queued-message policy.
- Pi session evidence: `../pi/packages/coding-agent/README.md:236`, showing JSONL tree sessions with `id`/`parentId`; Focus session schema will be finalized separately.
- Pi system-prompt evidence: `../pi/packages/coding-agent/README.md:324-326`, showing replace/append prompt sourcing from files; Focus will define exact filenames later.
- Captured Pi decisions: Focus is a Go rewrite inspired by Pi, excludes TypeScript extensibility surfaces in v1, includes multi-turn loop/tools/sessions/TUI, uses Codex OAuth plus SSE-only provider, supports branching sessions, and defers compaction.

## Open Questions / Deferred

- Confirm exact Go interface/type names for provider, tool registry, session store, and event sink during implementation.
- Confirm exact system-prompt file names, precedence, and append-vs-replace merge rules.
- Confirm session-store policy for partial assistant content on provider cancellation.
- Define maximum automatic tool/provider continuation limits, if any.
- Deferred: queued steering/follow-up handling, print/JSON mode, RPC mode, SDK mode, WebSocket provider transport, API-key fallback, session compaction, image content, and TypeScript extensibility compatibility.
