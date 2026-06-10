# 07 Bubble Tea TUI

## Purpose and Scope

Focus v1 will include a basic interactive terminal UI built with the Charm stack: Bubble Tea for the event loop, Bubbles for reusable widgets, and Lip Gloss for styling/layout. The TUI will be the primary interactive entry point started by `cmd/focus`, while the agent core remains usable and testable as a headless package.

This document defines the design for `internal/tui`: its Bubble Tea model/update/view structure, UI components, key bindings, streaming behavior, and wiring to the headless agent/session boundaries.

## TUI Boundary and Non-goals

The TUI will render state and translate user actions into calls to application-facing agent/session APIs. It must not embed provider, OAuth, tool execution, session persistence, or agent-loop business logic.

`internal/tui` should depend on an agent-facing application boundary that can:

- start a user turn for the active session/branch;
- stream agent status/content/tool/metadata events;
- request cancellation of the active run;
- create, resume, fork, switch, and inspect sessions/branches through session adapters.

Non-goals for this design:

- porting Pi's TypeScript TUI renderer, component tree, or differential rendering system;
- defining Codex/OpenAI protocol details;
- defining print/JSON, RPC, SDK, WebSocket, or API-key fallback modes;
- adding TypeScript extensibility surfaces.

## Bubble Tea Architecture

Focus will use Bubble Tea's standard `Model`, `Init`, `Update`, and `View` shape. `Update` will handle typed messages and return the next model plus command(s). Commands will perform asynchronous work, such as starting an agent turn, reading the next stream event, loading sessions, or requesting cancellation, and will send messages back into `Update`.

External Charm documentation should be re-checked during implementation for exact API names and behavior. At design level:

- Bubble Tea will own the terminal event loop.
- Bubbles will provide `viewport` for the transcript, `textarea` for the input editor, and `spinner` for running status.
- Lip Gloss will provide styles, borders, spacing, color, and responsive layout helpers.

### Message Categories

The TUI should use typed Bubble Tea messages for:

- terminal/window events: resize, focus, key input;
- editor events: text changes, submit, slash command selection;
- agent events: run started, assistant message started, text/thinking deltas, tool-call status/result, final metadata, usage, error, run finished;
- cancellation events: abort requested, abort completed, abort failed;
- session events: create/resume/fork/switch/tree loaded;
- UI events: spinner ticks, overlay open/close, status timeout.

### Update Flow Sketch

```text
Update(msg):
  if key submit and editor has text: return model, startTurnCmd(text, session)
  if agentRunStarted: mark running; append pending assistant item; return model, nextStreamCmd(run)
  if agentStreamEvent: apply event to transcript/status; return model, nextStreamCmd(run)
  if key escape while running: mark aborting; return model, cancelRunCmd(run)
  if session command selected: return model, sessionCmd(selection)
  update focused Bubble component; return model, cmd
```

## State Model

The root TUI model should keep only presentation state plus handles/IDs needed to call the application boundary:

- `viewport`: scrollable transcript component state;
- `textarea`: input editor component state;
- `spinner`: running/aborting status component state;
- `transcriptItems`: rendered user messages, assistant messages, thinking sections, tool-call rows, tool results, errors, and metadata summaries;
- `status`: current footer/status text, e.g. idle, streaming, tool running, aborted, error;
- `activeSession`: current session ID, branch ID, display name, and optional dirty/loading flags;
- `runState`: idle/running/aborting plus current run ID/cancel token reference supplied by the agent boundary;
- `overlays`: current modal/selector state for resume, tree, model/settings if present;
- `layout`: terminal width/height and derived panel sizes;
- `errors`: recent recoverable errors shown in transcript/status.

The model should not contain provider clients, auth credentials, tool implementations, or persistence internals.

## View Composition

`View` will compose the terminal screen from the model state without performing side effects. The intended vertical layout is:

```text
header/session summary
transcript viewport
status/spinner line
textarea editor
footer/key hints
```

The view should calculate sizes from the latest terminal dimensions, render the transcript through the viewport, render the textarea at the bottom, and apply Lip Gloss styles consistently. It should not start agent runs, mutate sessions, or execute tools; those side effects belong to commands returned from `Update`.

## Agent-core Wiring

The TUI will drive the agent through messages and commands:

1. A user submits text from the textarea.
2. `Update` appends a user transcript item, clears the editor, marks the run as starting, and returns a `startTurn` command.
3. The command calls the headless agent boundary with active session/branch and user input.
4. The command returns an agent-run-started message or an error message.
5. After a run starts, the TUI schedules stream-read commands that convert headless agent events into Bubble Tea messages.
6. `Update` applies each event to transcript/status and schedules the next stream-read command until final/error/cancel completion.
7. Abort keys return a cancellation command that calls the boundary's cancel operation rather than directly stopping provider/tool code.

Agent events should map to UI updates as follows:

- assistant-message start: create a pending assistant transcript item;
- thinking/text delta: append to the relevant section of the active assistant item;
- tool-call start/progress/result: render tool status and result summary/content using the tool event payload;
- final metadata/usage: attach compact metadata to the assistant item or footer;
- error: show an error transcript item and return to idle unless the boundary reports a recoverable continuation state;
- cancelled: mark the assistant item/status as aborted and return to idle.

Queued steering/follow-up semantics are deferred. In v1, submitting while a run is active should either be disabled or captured as local draft text without sending it until the current run completes.

## Components

### Scrollable Transcript

The transcript will be rendered through a Bubbles `viewport`. It should support normal scrolling, auto-scroll while at the bottom, and preserving scroll position when the user scrolls up during streaming. Transcript rendering should be derived from `transcriptItems` and styled with Lip Gloss.

Transcript item types should include:

- startup/header notice;
- user message;
- assistant message with streaming text;
- optional thinking section with collapsed/expanded display;
- tool-call row, status, and result content/error flag;
- session/branch notices;
- error/cancellation notices;
- final metadata/usage summary.

### Input Editor

The input editor will use Bubbles `textarea`. It should support multiline input, bracketed paste as provided by the terminal/Bubble Tea stack, and a submit binding. V1 should include plain text prompts and slash commands for the minimal command set. Rich editor features such as `@` file references, path completion, images, and shell command prefixes may be designed later unless separately prioritized.

### Streaming Output

Streaming assistant output will be represented as transcript deltas applied to the active assistant item. The viewport should re-render after each event and auto-scroll only when appropriate. Thinking deltas and tool output visibility should be independently collapsible where key bindings enable it.

### Spinner and Status

A Bubbles `spinner` will run while the agent is starting, streaming, running tools, or aborting. The footer/status line should display concise state such as `thinking`, `streaming`, `tool: read_file`, `aborting`, `idle`, or `error`.

### Header, Footer, and Overlays

The header should show Focus branding plus active session/branch/model summary when known. The footer should show status and key hints. Optional overlays/selectors should be Bubble Tea states for resume, tree/branch navigation, model/settings selection, and confirmation dialogs. These overlays should call session/application APIs rather than manipulating stores directly.

## Key Bindings

| Binding | V1 behavior |
| --- | --- |
| `Enter` | Submit current textarea when not in multiline modifier mode and no run is active. |
| `Shift+Enter` or configured multiline mode | Insert newline in textarea, subject to terminal support. |
| `Esc` | Abort active run; close overlay when an overlay is focused; otherwise clear transient UI state. |
| `Ctrl+C` | Clear current input if non-empty; otherwise quit after confirmation or immediate quit policy. |
| `Ctrl+L` | Open model selector if model switching is available; otherwise deferred/no-op hint. |
| `Ctrl+P` | Cycle prompt/profile/model preset if supported; otherwise deferred. |
| `Shift+Tab` or `Ctrl+T` | Toggle thinking visibility for transcript items. |
| `Ctrl+O` | Toggle expanded tool output for the focused/latest tool result. |
| `PageUp`/`PageDown` | Scroll transcript viewport by page. |
| `Up`/`Down` | Move within textarea or overlay; may scroll transcript when viewport is focused. |
| `/new` | Create a new session via session boundary. |
| `/resume` | Open resume picker backed by session list/load APIs. |
| `/tree` | Open branch/tree view for active session. |
| `/fork` | Fork active session/branch through session boundary. |
| `/quit` | Exit the TUI. |

Minimal v1 slash commands should include `/new`, `/resume`, `/tree`, `/fork`, and `/quit`. Commands such as `/login`, `/model`, `/settings`, `/name`, `/session`, `/clone`, rich file references, images, and shell prefixes may be added if the corresponding application boundaries are present; otherwise they should be marked unavailable or deferred in help text.

## Session and Branch UI

The TUI should expose persisted branching sessions as adapters over `internal/session` operations:

- startup may create a new session or resume the most recent session depending on CLI/application policy;
- `/resume` should show a picker of persisted sessions and switch the active session on selection;
- `/new` should create a new session and clear the rendered transcript to that session's current history;
- `/tree` should render the current session's branch tree, branch labels, and current position;
- `/fork` should create a branch from the current point and switch to it;
- branch navigation/switching should reload transcript state from session history rather than mutating UI-only history.

The TUI should not own persistence, branch graph algorithms, or history compaction.

## Error and Cancellation Behavior

Provider, tool, auth, and session errors should arrive through the application boundary as typed errors/events. The TUI should render errors visibly, preserve the user's draft when possible, stop the spinner, and return to a safe idle state.

Cancellation should be explicit: `Esc` during a run will request cancellation through the agent boundary. The UI should enter `aborting` state until it receives cancelled, final, or error confirmation. Tool results marked `isError` should be displayed as tool errors but should not be interpreted by the TUI as execution control flow beyond the event semantics supplied by the agent core.

## Testing Strategy

TUI tests should focus on state transitions and rendering contracts without running providers or tools:

- unit-test `Update` transitions for submit, stream deltas, tool events, abort, errors, and session commands;
- use fake agent/session boundaries that emit deterministic events;
- snapshot or golden-test selected `View` output at stable terminal widths where practical;
- test viewport auto-scroll behavior for streaming and user-scrolled states;
- test key binding conflicts for editor, overlay, and global bindings.

## Evidence Footer

- Focus architecture boundary: `docs/design/01-architecture.md` defines `internal/tui` as the Bubble Tea + Lip Gloss + Bubbles UI shell and requires it to call the headless agent boundary rather than embed agent logic.
- Agent event/cancellation boundary: `docs/design/04-agent-loop.md` defines the UI-independent agent loop, stream events, tool-call events, and abort semantics consumed by the TUI.
- Tool/session context: `docs/design/05-tools.md` defines tool result shape; `docs/design/06-sessions-branching.md` defines create/resume/fork/switch/navigate session operations.
- Captured Pi notes 17-20 select the Charm stack and explicitly reject porting Pi's TypeScript TUI renderer; captured Pi notes 4-6 make interactive TUI central to the project.
- Pi feature checklist: `../pi/packages/coding-agent/README.md:153-158` describes the interactive header/messages/editor/footer layout; `README.md:166-170` lists editor affordances; `README.md:188-191` lists tree/fork/clone commands; `README.md:209-225` lists common abort/quit/tree shortcuts and queued-message behavior; `README.md:255-266` describes tree/fork/clone branching UI behavior.
- Pi TUI checklist only: `../pi/packages/tui/README.md:7-14` lists TS TUI renderer/features; `README.md:149-163` describes its component interface; `README.md:295-425` lists editor/loader components; `README.md:565-591` covers key detection/differential rendering. Focus will not port these TS internals.
- External Charm documentation facts about Bubble Tea `Model`/`Init`/`Update`/`View`, commands, Bubbles `viewport`/`textarea`/`spinner`, and Lip Gloss styling should be re-checked during implementation.

## Open Questions / Deferred

- Exact application-facing agent/session interface names are deferred to implementation.
- Queueing user follow-ups while a run is active is deferred.
- Print/JSON, RPC, SDK, WebSocket, API-key fallback, compaction, second provider/auth, and TypeScript extensibility are deferred.
- Rich editor features such as `@` file references, path completion, images, shell prefixes, and advanced autocomplete are deferred unless prioritized for v1.
- Exact model/settings/login command availability depends on the surrounding application/auth design.
