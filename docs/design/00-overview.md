# 00 Overview

## Vision

focus will be a Go coding agent inspired by pi's coding-agent. pi will serve as the architectural reference for interaction model, agent shape, and implementation priorities, but focus will not be a 1:1 clone. *(Captured Pi notes 1-3.)* The design goal for v1 is a small, native Go agent that can authenticate to the first provider, stream model responses, run a multi-turn coding loop with core tools, persist branchable work sessions, and expose the workflow through a basic terminal UI.

These documents are forward-looking design notes. They describe what focus should become; they do not claim that the described behavior is already implemented.

## Design Set

- [README.md](README.md) — index for this documentation set.
- [01-architecture.md](01-architecture.md) — architecture, module boundaries, and on-disk layout.
- [02-auth-codex-oauth.md](02-auth-codex-oauth.md) — Codex OAuth/PKCE login and token refresh.
- [03-provider-codex-responses.md](03-provider-codex-responses.md) — Codex Responses-over-SSE provider.
- [04-agent-loop.md](04-agent-loop.md) — multi-turn agent loop.
- [05-tools.md](05-tools.md) — read, write, edit, and bash tools.
- [06-sessions-branching.md](06-sessions-branching.md) — persisted branching session tree.
- [07-tui-bubbletea.md](07-tui-bubbletea.md) — Bubble Tea terminal UI.
- [08-roadmap-deferred.md](08-roadmap-deferred.md) — deferred work and roadmap.

## v1 Scope

v1 will include the following subsystems:

1. **Authentication** — focus will support Codex login through ChatGPT-subscription OAuth/PKCE and will refresh stored tokens as needed. Pay-per-token API key support will be deferred. *(Captured Pi notes 7-13, 25.)*
2. **Provider** — the first provider will be OpenAI Codex through a Responses-style streaming interface over SSE. v1 will use SSE-only transport. *(Captured Pi notes 26-30.)*
3. **Agent loop** — focus will run a multi-turn coding-agent loop that sends user intent, model context, tool results, and follow-up turns until the task completes or needs user input. *(Captured Pi notes 14-16, 21-24.)*
4. **Tools** — v1 will include all four core tools: `read`, `write`, `edit`, and `bash`. *(Captured Pi notes 14-16.)*
5. **Sessions** — focus will persist a branching session tree so users can resume and branch prior work. Session compaction will be deferred. *(Captured Pi notes 17-20.)*
6. **TUI** — focus will provide a basic interactive terminal UI built with Bubble Tea, Lip Gloss, and Bubbles. *(Captured Pi notes 17-20.)*

The v1 build order is forced: **auth -> provider/single Responses call -> agent loop + tools -> persisted branching sessions -> TUI**. At the highest level, the dependency chain is **auth -> provider -> loop+tools -> TUI**. Later design docs should preserve this order so implementation can validate one layer before depending on it from the next.

## Non-Goals

focus will not port pi's TypeScript extensibility surfaces. The following are explicitly out of scope for v1 and should not shape the core Go design:

- extensions
- skills
- prompt templates as a TypeScript extensibility surface
- themes as a TypeScript extensibility surface
- Pi packages
- `jiti` or other TypeScript runtime loading

focus should prefer a compact Go-native core over compatibility with pi's package or extension ecosystem.

## Milestones

1. **Auth milestone** — design and implement Codex OAuth/PKCE login and token refresh storage boundaries.
2. **Provider milestone** — make one authenticated streaming Responses call over SSE through the first provider abstraction.
3. **Loop and tools milestone** — connect the provider to the multi-turn agent loop and the four tools.
4. **Sessions milestone** — persist conversation state as a branching session tree.
5. **TUI milestone** — expose the workflow through a basic Bubble Tea interface.

## Open Questions / Deferred

Deferred v1 features will be summarized in [08-roadmap-deferred.md](08-roadmap-deferred.md). The canonical deferred set is:

- WebSocket transport; v1 will use SSE only. *(Captured Pi notes 26-30.)*
- Session compaction; v1 will persist branching sessions without compaction. *(Captured Pi notes 17-20.)*
- API-key fallback; v1 will start with ChatGPT-subscription Codex OAuth/PKCE. *(Captured Pi note 25.)*
- Print/JSON mode, RPC mode, and SDK mode. *(Captured Pi notes 21-24.)*
- A second provider or second authentication mechanism. *(Captured Pi notes 21-25.)*

Open questions that should be resolved in later design docs:

- The Go module path and exact on-disk layout are not decided and should be handled by [01-architecture.md](01-architecture.md).
- Protocol-level OAuth, provider endpoint, header, event, and field details should be specified in [02-auth-codex-oauth.md](02-auth-codex-oauth.md) and [03-provider-codex-responses.md](03-provider-codex-responses.md), not in this overview.
