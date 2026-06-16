# Decisions

| ADR | Status | Summary | Read when |
|---|---|---|---|
| [ADR-0001](ADR-0001-go-rewrite-no-typescript-extensibility.md) | Active | Go rewrite inspired by Pi; no TypeScript extension compatibility in v1. | Starting architecture/module work or considering Pi compatibility. |
| [ADR-0002](ADR-0002-codex-subscription-oauth.md) | Active | Codex ChatGPT-subscription OAuth/PKCE auth; API-key fallback deferred despite unofficial ToS/breakage risk. | Implementing auth/token storage or considering alternate auth. |
| [ADR-0003](ADR-0003-sse-only-codex-transport.md) | Active | Codex Responses provider uses SSE-only transport for v1; WebSocket deferred. | Implementing provider streaming or considering alternate transports. |
| [ADR-0004](ADR-0004-bubble-tea-tui.md) | Active | Bubble Tea, Lip Gloss, and Bubbles are the v1 TUI stack over a headless core. | Implementing TUI behavior or changing UI/core boundaries. |
| [ADR-0005](ADR-0005-branching-session-tree.md) | Active | v1 persists parent-linked branching session trees; compaction deferred. | Implementing sessions, branch navigation, or persistence. |
| [ADR-0006](ADR-0006-single-provider-no-registry.md) | Active | Directly construct the Codex client without registry or lazy-loading abstractions. | Adding a second provider or refactoring model resolution. |
| [ADR-0007](ADR-0007-agent-loop-tools-execution-model.md) | Active | Parallel tools dispatch, same-path mutation serialization, step cap, DI seams, and bash safety constraints. | Modifying agent loop execution state transitions, tools, or SessionStore. |
| [ADR-0008](ADR-0008-session-persistence.md) | Active | Session persistence seam & durability model (O_APPEND+fsync vs atomic-replace). | Implementing or refactoring transcript persistence, branch navigation, or session management. |
| [ADR-0009](ADR-0009-m5-tui-integration-model.md) | Active | M5 TUI Integration Model & App-TUI Boundary. | Modifying the interactive TUI layer, keyboard shortcuts, or event routing. |
| [ADR-0010](ADR-0010-per-session-model-effort-persistence-selector.md) | Active | Per-session model/effort persistence & reasoning-effort selector. | Modifying model selection, reasoning effort cycling, or session persistence. |
| [ADR-0011](ADR-0011-print-json-mode.md) | Active | Non-interactive Print/JSON mode with stdout purity, schema stability, and deterministic exit codes. | Implementing or modifying print/JSON mode, headless execution, or CLI flag parsing. |
| [ADR-0012](ADR-0012-session-compaction.md) | Active | Session compaction with safe turn cut points, prefix-history parallel summarization, and auto-compaction. | Implementing session compaction, auto-compaction trigger, or context reconstruction. |
| [ADR-0013](ADR-0013-auth-mechanism-abstraction-consent-gated-api-key-fallback.md) | Active | Auth mechanism abstraction and consent-gated API-key fallback. | Refactoring auth, adding fallback keys, or managing rate limits and retry logic. |

