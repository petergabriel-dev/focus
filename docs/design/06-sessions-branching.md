# 06 Sessions and Branching

## Purpose and scope

Focus v1 will persist sessions as branching trees of message nodes. This is in scope for v1 because the agent should let a user resume work, inspect prior turns, fork from an earlier point, and switch among alternatives without losing the original path.

Focus is a Go coding agent inspired by Pi, not a 1:1 clone. The design below will use Pi's session model as evidence, but it will define a Focus-native storage contract under `~/.config/focus/`. The session store is UI-independent and callable from the headless agent core and all frontends. Deferred features are tracked in the [canonical deferred list](08-roadmap-deferred.md).

Compaction is deferred. v1 should store complete message/tool-result history and build context by walking the selected branch.

## Session store boundary

`internal/session` will own persisted session trees, branch metadata, transcript reconstruction, and recovery rules. It should expose a small store interface to `internal/agent` rather than leaking filesystem details into the agent loop or TUI.

The boundary should support:

- creating a session for a working directory and optional name;
- resuming/listing sessions from an index;
- appending user, assistant, and tool-result nodes to a selected branch;
- loading branch context for provider conversion;
- navigating the node tree and switching the active branch/head;
- forking a new branch or new session from any existing node.

The store should not depend on Bubble Tea, terminal rendering, provider HTTP types, or CLI flag parsing. It should preserve the provider-neutral message/content semantics defined in `04-agent-loop.md` and the tool-result metadata defined in `05-tools.md`.

## Core concepts

### Session

A session will be a persisted workspace conversation rooted at one first node. Session metadata will include a stable `sessionId`, creation/update timestamps, working directory, optional title/name, schema version, and active branch/head information.

### Node

A node will be the persisted unit of conversation history. Every node except the root will have a `parentId` pointing to another node in the same session. This parent link is the semantic source of truth for history. The physical file may be append-friendly JSONL, but Focus must not treat `nodes.jsonl` line order as a flat conversation transcript.

Nodes should represent message-like records from the agent model:

- `user` nodes for user turns;
- `assistant` nodes for streamed/final assistant output, thinking summaries, tool calls, provider metadata, usage, stop reason, and status;
- `toolResult` nodes for tool execution results associated with prior assistant tool calls;
- optional future metadata nodes only if they keep parent-link semantics clear.

### Branch, active leaf, and active branch

A branch will be a named or generated pointer to a node head. The active leaf is the node currently selected for appends. The active branch is the branch whose head should advance when the agent appends nodes.

A single node may have multiple children. When the active leaf is not the only child of its parent, the session tree has diverged. Branch metadata should help the UI present those alternatives, but the tree remains valid even if branch labels are minimal or regenerated.

### Fork, switch, and navigate

- **Navigate** will move the selected leaf to a parent, child, sibling, or explicit node id without creating content.
- **Switch branch** will select an existing branch head as the active leaf.
- **Branch/fork within a session** will create a new branch pointer at an existing node, then future appends will create new child nodes from that point.
- **Fork new session** will copy or reference a path from root to a chosen node into a new session directory, then allow independent appends. v1 should prefer copying the needed ancestor nodes so a forked session remains durable if the source session is later deleted.

## Node and message schema

The on-disk node schema should preserve the T5/T4 message envelope:

| Field | Requirement |
| --- | --- |
| `id` | Stable node id unique within the session. |
| `parentId` | Parent node id, or `null` for the root node. |
| `turnId` | Stable id grouping nodes produced by one user turn and continuations. |
| `type` | Persisted record type, usually `message`. |
| `role` | `user`, `assistant`, or `toolResult`. |
| `createdAt` | RFC 3339 timestamp. |
| `content` | Ordered content parts: `text`, `thinking`, `toolCall`, `toolResult`, and optional future `image`. |
| `provider` | Optional provider/model/response ids and diagnostics. |
| `usage` | Optional assistant usage metadata. |
| `stopReason` | Optional assistant stop reason. |
| `status` | `streaming`, `complete`, `error`, or `aborted`. |

Short illustrative node:

```json
{
  "type": "message",
  "id": "node_02H...",
  "parentId": "node_01H...",
  "turnId": "turn_9",
  "role": "assistant",
  "createdAt": "2026-06-06T12:00:00Z",
  "content": [
    { "type": "text", "text": "I updated the parser." },
    { "type": "toolCall", "callId": "call_1", "name": "edit", "arguments": { "path": "parser.go" }, "status": "complete" }
  ],
  "status": "complete",
  "stopReason": "toolUse"
}
```

Tool-result nodes should keep the tool contract intact:

```json
{
  "type": "message",
  "id": "node_02J...",
  "parentId": "node_02H...",
  "turnId": "turn_9",
  "role": "toolResult",
  "createdAt": "2026-06-06T12:00:02Z",
  "content": [
    { "type": "toolResult", "callId": "call_1", "name": "edit", "isError": false, "content": "Applied patch.", "metadata": { "path": "/repo/parser.go" } }
  ],
  "status": "complete"
}
```

## On-disk layout

Focus will use the architecture proposal under the default configuration root:

```text
~/.config/focus/sessions/index.json
~/.config/focus/sessions/<session-id>/session.json
~/.config/focus/sessions/<session-id>/nodes.jsonl
~/.config/focus/sessions/<session-id>/branches.json
```

These paths and exact schemas should be confirmed at build time, but the tree requirement is not optional for v1.

### `index.json`

`index.json` will summarize sessions for listing/resume without reading every node file. It should include schema version, session ids, working directories, display names, created/updated timestamps, and last active branch/head.

```json
{
  "schemaVersion": 1,
  "sessions": [
    { "id": "sess_123", "name": "parser refactor", "workingDir": "/repo", "updatedAt": "2026-06-06T12:00:00Z", "activeBranchId": "main" }
  ]
}
```

### `session.json`

`session.json` will hold durable per-session metadata:

```json
{
  "schemaVersion": 1,
  "sessionId": "sess_123",
  "createdAt": "2026-06-06T11:00:00Z",
  "updatedAt": "2026-06-06T12:00:00Z",
  "workingDir": "/repo",
  "name": "parser refactor",
  "activeBranchId": "main",
  "activeNodeId": "node_02J..."
}
```

### `nodes.jsonl`

`nodes.jsonl` will contain one JSON object per persisted node. Appending node records is acceptable for durability and streaming writes, but each record must carry `id` and `parentId`, and context reconstruction must follow parent links. This format supports forking at any node because a new child can point at an earlier parent without rewriting prior records or creating a flat append-only transcript.

### `branches.json`

`branches.json` will map branch ids to heads and optional labels/bookmarks:

```json
{
  "schemaVersion": 1,
  "activeBranchId": "main",
  "branches": {
    "main": { "headNodeId": "node_02J...", "label": "main" },
    "br_fix_alt": { "headNodeId": "node_02K...", "label": "alternate fix" }
  }
}
```

Branch metadata is an index over the node tree, not the source of the transcript. If branch metadata is missing but nodes are readable, recovery should be able to infer leaves and create default labels.

## Persistence rules

- Node ids should be generated before writes and remain stable.
- A node's `parentId` must either be `null` for the root or reference an existing node in the same session.
- Appending to the active branch should write the node, then advance the branch head and session/index metadata.
- `nodes.jsonl` may be append-only physically, but Focus must not build context by taking all lines in file order.
- The active branch/head should be persisted in `branches.json` and mirrored in `session.json`/`index.json` for quick resume.
- Writes to `session.json`, `branches.json`, and `index.json` should use atomic replace where practical. Node append should flush/sync according to the durability policy chosen during implementation.
- If an assistant message is interrupted, the partial node may be stored with `status: "aborted"` or `status: "error"`; resume should not treat it as an in-progress stream.
- Provider-specific fields should remain optional so older sessions can be loaded even when provider implementations evolve.

## Operations

### Create session

Create will allocate a `sessionId`, create the session directory, initialize `session.json`, `nodes.jsonl`, and `branches.json`, and update `index.json`. The first user message may be appended immediately as the root node with `parentId: null`, or the session may exist empty until the first turn. If empty sessions are allowed, the first append will establish the root and active branch head.

### Resume session

Resume will load `index.json`, locate the selected session, read `session.json`, load branch metadata, and lazily or eagerly index `nodes.jsonl` by node id. The active leaf will be `branches[activeBranchId].headNodeId` unless the user requests another branch/node. Missing active metadata should recover to the most recent valid leaf.

### Append node

Append will validate the parent, write the node, and advance the active branch head to the new node. During one agent turn, user, assistant, and tool-result nodes will share `turnId` while retaining normal parent links.

### Branch at node

Branch will create a new branch record whose `headNodeId` is the selected node. The next append on that branch will create a new child of that node. No transcript copying is required for an in-session branch.

### Switch branch

Switch will set `activeBranchId` and `activeNodeId` to an existing branch head. It must not mutate nodes. Subsequent appends will extend the selected branch.

### Navigate tree

Navigate will select a parent, child, sibling, explicit node id, branch head, root, or leaf for inspection. A UI may expose this as a tree view, but the store operation should be generic. Navigating to a historical node should not advance a branch head until the user explicitly branches/forks or appends there under a selected branch policy.

### Fork new session

Fork new session will create a new session directory whose initial tree contains the path from source root to the selected node. The new session may preserve original node ids with a source-session marker or remap ids; implementation should choose one policy and record it in `session.json`. The new session's active branch head will be the selected node or its remapped equivalent.

### Clone active branch

Clone is optional for v1 UI. If included, it should create a new branch at the current active leaf in the same session, or a new session containing the active root-to-leaf path, depending on user intent.

### Labels and bookmarks

Labels/bookmarks are optional metadata over branches or nodes. They should not affect context reconstruction.

## Context building

To build provider context for the active branch, the session store will:

1. start at the active leaf;
2. follow `parentId` links to the root;
3. reverse the collected nodes into chronological order;
4. filter/convert nodes into the provider-neutral messages expected by the agent/provider layer;
5. omit deferred compaction behavior.

The context builder should never rely on all lines in `nodes.jsonl` being part of the active branch. Sibling branches and abandoned alternatives remain in the file but are excluded unless selected by traversal.

System prompt material should come from the prompt/config boundary, not from normal session message nodes, unless a future schema explicitly adds prompt metadata. Tool-result content should preserve `callId`, `name`, `isError`, `content`, and metadata so provider conversion can pair results with tool calls.

## Lifecycle and recovery

Session lifecycle should include create, list, resume, rename/update metadata, and delete/archive if a later UI needs it. v1 must at least support create and resume because persisted branching is in scope.

Recovery rules should be conservative:

- unknown top-level JSON fields should be ignored;
- unknown required schema versions should fail with a clear error instead of corrupting data;
- duplicate node ids should mark the session invalid until repair rather than silently choosing one;
- missing parents should make affected descendants unreachable from normal context builds;
- malformed JSONL lines should be reported with line numbers;
- if branch heads point to missing nodes, the store should fall back to valid leaves when possible and surface a warning.

Schema versioning should be explicit in `index.json`, `session.json`, and `branches.json`. Node records should include enough `type`/version information to support future migration without changing the tree invariant.

## UI-independent design and testability

The session store should be testable with temporary directories and fake clocks/ID generators. Unit tests should cover root-to-leaf context ordering, branch creation at historical nodes, switching branch heads, forked-session creation, corrupted metadata recovery, and resumed active branch selection.

The TUI may render tree navigation, branch labels, and resume pickers, but these are adapters over store operations. Future print/JSON, RPC, or SDK modes should be able to use the same session APIs when those modes are intentionally added.

## Evidence Footer

- `../pi/packages/coding-agent/package.json:4` describes Pi's coding-agent package as including session management; Focus uses this as subsystem evidence, not as a 1:1 port target.
- `../pi/packages/coding-agent/README.md:236` says Pi sessions are JSONL files with a tree structure where each entry has `id` and `parentId`, enabling in-place branching without creating new files.
- `../pi/packages/coding-agent/README.md:240-248` says Pi sessions auto-save under `~/.pi/agent/sessions/` by working directory and documents continue/resume/no-session/name/session/fork options.
- `../pi/packages/coding-agent/README.md:255-266` describes `/tree` navigation, branch switching, `/fork`, `/clone`, and CLI `--fork` behavior.
- `../pi/packages/coding-agent/README.md:269-277` describes compaction and says full history remains in JSONL; Focus defers compaction for v1.
- `../pi/packages/coding-agent/docs/session-format.md:1-11` defines Pi's JSONL session file where entries form a tree via `id`/`parentId` and identifies the file location.
- `../pi/packages/coding-agent/docs/session-format.md:19-25` notes Pi's v2 tree structure and v3 rename; Focus will define its own schema version.
- `../pi/packages/coding-agent/docs/session-format.md:45-117` describes content blocks and user/assistant/toolResult/usage message shapes relevant to preserving Focus message semantics.
- `../pi/packages/coding-agent/docs/session-format.md:173-181` defines a session entry base with `type`, `id`, `parentId`, and timestamp.
- `../pi/packages/coding-agent/docs/session-format.md:186-199` describes session header metadata as separate from tree entries.
- `../pi/packages/coding-agent/docs/session-format.md:200-217` gives user/assistant/toolResult session message examples.
- `../pi/packages/coding-agent/docs/session-format.md:226-244` describes compaction and branch summaries; Focus leaves compaction and any branch summaries deferred or UI policy.
- `../pi/packages/coding-agent/docs/session-format.md:293-305` explains the tree structure: first entry has `parentId: null`, later entries point to parents, branching creates new children, and a leaf is the current position.
- `../pi/packages/coding-agent/docs/session-format.md:307-317` says context building walks current leaf to root; Focus will walk active branch root-to-leaf and omit compaction in v1.
- `../pi/packages/coding-agent/docs/session-format.md:361-407` lists session manager methods for create/open/continue/fork, append operations, and tree navigation helpers.

## Open Questions / Deferred

- Confirm exact schema names, id formats, timestamp precision, and atomic-write policy during implementation.
- Decide whether forked sessions preserve source node ids or remap ids with source metadata.
- Decide whether v1 UI exposes clone and bookmarks, or only create/resume/fork/switch/navigate.
- Deferred: See the [canonical deferred list](08-roadmap-deferred.md).
