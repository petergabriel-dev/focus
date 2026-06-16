# 08 Roadmap and Deferred Work

## Purpose and How to Use This Doc

This document is the sequencing and deferral control point for Focus v1. Subsystem docs should cross-link here when discussing post-v1 work rather than re-listing the deferred set locally. If a future design decision changes the v1 boundary, update this document first, then update the affected subsystem doc to reference the revised decision.

Focus v1 is a Go coding agent inspired by Pi, not a 1:1 TypeScript port. The v1 product shape is: Codex OAuth/PKCE authentication, one Codex Responses provider over SSE, a headless multi-turn agent loop, four filesystem/process tools, persisted branching sessions, and a Bubble Tea TUI.

## v1 Milestone Sequence

The build order is fixed. Each milestone should leave behind a thin, verifiable vertical slice for the next subsystem rather than a broad framework.

| Order | Milestone | Goal | Entry Gate | Deliverable | Verification | Status |
|---:|---|---|---|---|---|---|
| 1 | Auth gate | Establish the Codex OAuth/PKCE boundary and token persistence needed by the provider. | Config root decision is sufficient for local credential storage. | Browser-based Codex OAuth/PKCE flow with refresh/use semantics isolated behind the auth package boundary. | A local run can obtain or load credentials without invoking provider, loop, session, or TUI code. | Complete |
| 2 | Single Responses call | Prove one authenticated Codex Responses request over SSE. | Auth gate can supply credentials. | Minimal provider client that sends one request and streams/parses one response path. | A targeted provider smoke test or local command can make exactly one Responses call and surface streamed output. | Complete |
| 3 | Loop + tools | Build the headless agent loop around the provider and v1 tools. | Provider can perform one streamed call. | Multi-turn loop with tool dispatch and result feedback for `read`, `write`, `edit`, and `bash`. | A headless run can complete at least one tool-using turn and continue until model completion or current-turn abort. | Complete |
| 4 | Persisted branching sessions | Persist the headless loop into resumable tree-shaped sessions. | Loop state and transcript events are stable enough to serialize. | Session storage under the Focus config root with create/resume/fork/switch/navigation semantics. | A session can be created, resumed, forked, and navigated without requiring the TUI. | Complete |
| 5 | TUI | Make the Bubble Tea interface the primary v1 user experience. | Headless agent and session APIs are usable without UI dependencies. | Bubble Tea/Lip Gloss/Bubbles TUI for prompt entry, streaming output, tool status, and session/tree interaction. | A user can authenticate if needed, run an agent session, observe streaming/tool activity, and navigate persisted branches from the TUI. | Complete |

## Cross-Subsystem Readiness and Dependencies

- `auth -> provider`: the provider depends on an auth boundary that hides Codex OAuth/PKCE details and token refresh behavior.
- `provider -> agent`: the agent loop depends on streamed provider events, but should not depend on transport-specific UI behavior.
- `agent -> tools`: tools are invoked by the headless loop through stable request/result contracts; the TUI must not call tool implementations directly.
- `agent/session -> TUI`: persisted branching sessions wrap the headless loop before the TUI becomes the main surface.
- `config` supports all milestones but should remain minimal until concrete storage paths are needed.

## Canonical Deferred List

The following list is the single authoritative deferred set for currently captured v1 decisions. Later design docs should link here instead of restating this list.

1. **WebSocket transport** — v1 is SSE-only for the Codex Responses provider.
2. **Session compaction** — [Completed] Session compaction is fully implemented with safe turn cut points, prefix-history parallel summarization, manual compact triggers, and auto-compaction.
3. **API-key fallback** — [Phase 1 Complete] Consent-gated fallback to personal API keys on ChatGPT-subscription OAuth usage exhaustion is fully implemented in TUI and headless (--on-exhausted). [Phase 2 Pending] General multi-vendor provider stream integration is deferred.
4. **Permission/approval/sandbox system** — user permission dialogs, tool execution sandbox policies, or command authorization workflows are post-v1.
5. **RPC mode** — long-running external RPC/server integration is post-v1.
6. **SDK mode** — embeddable library/SDK surfaces are post-v1.
7. **Second provider/auth mechanism** — additional providers or alternate first-class auth mechanisms are post-v1.

Additional items may be deferred by subsystem docs, but they should either be local implementation details or be promoted into this canonical list if they affect product scope, build order, public interfaces, or compatibility expectations.

## Not a Deferred Item / Explicit Non-Goals

Pi TypeScript extensibility surfaces are not a v1 compatibility target and are not required v1 work. Focus may learn from Pi concepts, but v1 does not promise TypeScript extension APIs, Pi plugin compatibility, or a TypeScript-port architecture. If extensibility is reconsidered later, it should be designed as a Focus-native post-v1 capability rather than treated as unfinished v1 scope.

TUI support is also not deferred. The TUI is the primary v1 user experience and is intentionally sequenced after the headless auth, provider, loop, tools, and session foundations are in place.

## How Later Docs Should Update This List

When a later design doc proposes new scope or moves work across the v1 boundary:

1. Update this roadmap first.
2. State whether the change affects the forced milestone order.
3. Add or remove exactly one canonical deferred-list entry when the change is product-level.
4. In the subsystem doc, link back to this document instead of maintaining a duplicate deferred inventory.

## Evidence Footer

This roadmap reflects the current design set: `00-overview.md` through `07-tui-bubbletea.md`. The milestone sequence matches the forced build order: auth gate -> single Responses call -> loop+tools -> persisted branching sessions -> TUI. The canonical deferred list includes WebSocket transport, compaction, API-key fallback, permission/approval/sandbox system, RPC mode, SDK mode, and second provider/auth mechanism, consistent with the captured v1 boundary decisions.

## Open Questions / Deferred

None beyond the canonical deferred list above.
