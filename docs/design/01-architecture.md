# 01 Architecture

## Purpose / Evidence

focus will be a new Go coding agent inspired by pi's coding-agent, not a 1:1 port. pi is useful evidence for the v1 subsystem set: its coding-agent package describes read/bash/edit/write tools and session management, while the package README describes built-in tools, modes, sessions/branching, provider/auth model, and TypeScript extensibility surfaces. pi's AI package also exposes OpenAI Codex Responses and OAuth modules. focus should copy the shape of the core workflow, but should not port pi-specific TypeScript extensibility surfaces such as extensions, skills, prompt templates, themes, Pi packages, or runtime TS loading. *(Sources: `../pi/packages/coding-agent/package.json`, `../pi/packages/coding-agent/README.md`, `../pi/packages/ai/package.json`; Captured Pi notes 1-3.)*

v1 will include Codex ChatGPT-subscription OAuth/PKCE authentication, a Responses-over-SSE provider, a multi-turn agent loop, all four tools (`read`, `write`, `edit`, `bash`), persisted branching sessions, and a Bubble Tea terminal UI. API-key fallback, WebSocket transport, session compaction, and pi-compatible TS extension surfaces are deferred. *(Captured Pi notes 7-20, 25-30.)*

## Proposed Module Path

Proposed Go module path:

```text
github.com/petergabriel-dev/focus
```

This is a proposal based on the current local project owner/name and should be confirmed at build time when the repository host, import path, and release location are final. If the project will live under a different personal or company namespace, the module path should be updated before the first tagged release.

## Proposed Package Layout

```text
cmd/focus/              CLI entrypoint and process wiring
internal/auth/          Codex OAuth/PKCE login, refresh, and token store boundary
internal/provider/      Provider interface and Codex Responses-over-SSE implementation
internal/agent/         Headless multi-turn loop and turn orchestration
internal/tools/         read, write, edit, bash tool implementations and registry
internal/session/       Persisted session tree, branches, transcripts, metadata
internal/tui/           Bubble Tea + Lip Gloss + Bubbles UI shell
internal/config/        Config directory resolution and shared config loading
internal/app/           Composition root used by cmd/focus and future frontends
```

The exact layout is proposed, not final. It should be confirmed when the initial Go module is created. Package names should remain small and dependency-directed; higher-level packages may depend on lower-level interfaces, but lower-level packages should not import UI or CLI code. *(Captured Pi notes 21-24.)*

## Component Boundaries

- **`cmd/focus`** will parse flags, initialize config paths, and start the TUI. Any non-interactive CLI commands should stay limited to setup/debug until deferred print/JSON, RPC, or SDK modes are intentionally added.
- **`internal/app`** will be the composition root that wires auth, provider, agent, tools, session storage, and UI adapters.
- **`internal/auth`** will own authentication state and expose token access/refresh through an interface. It should avoid provider endpoint details beyond what is needed for auth; protocol details belong in `02-auth-codex-oauth.md`.
- **`internal/provider`** will expose a streaming model-provider interface and contain the first Codex Responses-over-SSE implementation. Endpoint/header/event specifics belong in `03-provider-codex-responses.md`.
- **`internal/agent`** will own the multi-turn coding loop. It should depend on provider, tool, and session interfaces, not concrete UI packages.
- **`internal/tools`** will implement the four v1 tools and keep filesystem/process effects behind narrow tool interfaces.
- **`internal/session`** will persist and load a branching session tree. Branching is in scope; compaction is deferred. *(Captured Pi notes 17-20.)*
- **`internal/tui`** will render interactive state using Bubble Tea, Lip Gloss, and Bubbles. It should call the headless agent boundary rather than embed agent logic. *(Captured Pi notes 17-20.)*

## Dependency / Data-Flow Graph

Package dependency direction should preserve the headless core boundary. Package dependency diagram:

```text
cmd/focus
  -> internal/app
       -> internal/tui
       -> internal/agent
            -> internal/provider
                 -> internal/auth
            -> internal/tools
            -> internal/session
       -> internal/config
```

`internal/app` is the composition root and may wire concrete packages together. `internal/agent` should see provider, tools, and sessions through interfaces. `internal/provider` may use auth to obtain valid credentials. `internal/tui` should depend on an application/agent-facing API, not provider or tool internals.

Data-flow sequence for a typical v1 task:

```text
1. cmd/focus resolves ~/.config/focus and starts app wiring.
2. auth ensures usable Codex OAuth credentials are available.
3. tui or CLI submits user intent to the headless agent core.
4. agent loads or creates a session branch.
5. agent sends the next turn to provider; provider streams SSE events back.
6. agent requests read/write/edit/bash tool calls when needed.
7. tools return results; agent appends turn/tool results to the session branch.
8. agent continues until completion or user input is required.
9. tui renders streamed output, tool status, and branch/session state.
```

## Headless Agent Core Boundary

The agent core is testable headless: `internal/agent` will be testable without a terminal UI. It should accept mock provider, tool registry, and session store interfaces so unit tests can run deterministic multi-turn scenarios without Bubble Tea, real network calls, or real shell/filesystem effects.

This boundary is required for v1: the TUI should be an adapter over the agent core, not the place where loop behavior lives. The same boundary should later allow non-TUI modes, even though print/JSON mode, RPC mode, and SDK mode are deferred. *(Captured Pi notes 21-24.)*

## Proposed On-Disk Layout

All paths are proposed and should be confirmed at build time. The default configuration root should be:

```text
~/.config/focus/
```

Proposed contents:

```text
~/.config/focus/config.toml              user settings, selected defaults
~/.config/focus/credentials.json         OAuth token material and auth metadata
~/.config/focus/sessions/index.json      session list and resume metadata
~/.config/focus/sessions/<session-id>/session.json
~/.config/focus/sessions/<session-id>/nodes.jsonl    message/tool nodes with parent links
~/.config/focus/sessions/<session-id>/branches.json  branch heads and labels
~/.config/focus/logs/focus.log           optional local diagnostics
~/.config/focus/cache/                   disposable provider/UI cache data
```

Credentials should be stored separately from session transcripts so permissions and future secure-storage migration can be handled independently. Session storage should be append-friendly while preserving a node tree: each persisted message/tool node should be able to reference its parent so the user can fork at any prior node. Exact schemas are deferred to the auth and session design docs.

## Implementation Sequence

The build order should remain:

1. **Auth** — implement Codex OAuth/PKCE login and refresh storage boundaries. *(Captured Pi notes 7-13, 25.)*
2. **Provider** — make one authenticated Responses-over-SSE call through the provider interface; WebSocket is deferred. *(Captured Pi notes 26-30.)*
3. **Agent loop + tools** — implement the multi-turn loop and `read`, `write`, `edit`, `bash`. *(Captured Pi notes 14-16.)*
4. **Persisted branching sessions** — store and resume session branches; compaction is deferred. *(Captured Pi notes 17-20.)*
5. **TUI** — add the Bubble Tea + Lip Gloss + Bubbles interactive shell. *(Captured Pi notes 17-20.)*

## Open Questions / Deferred

- [x] Confirm the final Go module path before the first build/release. (Resolved: github.com/petergabriel-dev/focus)
- Confirm the exact package layout once the initial module exists.
- Confirm the exact `~/.config/focus/` file names and schemas during auth/session design.
- Deferred: API-key fallback, WebSocket transport, session compaction, print/JSON mode, RPC mode, SDK mode, second provider/auth mechanism, and pi TypeScript extensibility compatibility.

## Evidence Footer

- pi reference package metadata: `../pi/packages/coding-agent/package.json` and `../pi/packages/ai/package.json` at version 0.78.1.
- pi reference README: `../pi/packages/coding-agent/README.md`.
- Captured Pi notes cited inline for project decisions and scope cuts.
