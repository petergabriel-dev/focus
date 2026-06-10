# 05 Tools

## Purpose and scope

Focus v1 will provide exactly four model-callable tools: `read`, `write`, `edit`, and `bash`. These tools will be owned by `internal/tools` and exposed to the agent loop through a provider-neutral registry. The agent core should remain headless and testable without real filesystem or shell effects by depending on tool interfaces and injectable filesystem/process implementations.

This document defines the v1 contracts for tool schemas, execution behavior, validation, safety, result formatting, and error reporting. It does not add Pi's other read-only helper tools and does not port Pi's TypeScript extensibility surfaces.

## Registry and common ToolResult contract

The tool registry will publish tool definitions and dispatch tool calls by name. The agent loop will not contain name-specific tool execution logic. Unknown tool names will produce a tool-result error for the model.

A tool definition should include:

```json
{
  "name": "read",
  "description": "Read a text or supported image file from the active working directory.",
  "inputSchema": { "type": "object" }
}
```

Every tool execution will return a provider-neutral result compatible with the agent-loop design:

```json
{
  "callId": "provider-tool-call-id",
  "name": "read",
  "isError": false,
  "content": "human-readable result text or compact structured JSON string",
  "metadata": {
    "path": "/absolute/resolved/path",
    "truncated": false
  }
}
```

Required result fields:

| Field | Requirement |
| --- | --- |
| `callId` | Original model tool-call id. |
| `name` | Tool name requested by the model. |
| `isError` | `false` for successful execution; `true` for validation, runtime, timeout, abort, unknown-tool, or non-zero bash failures. |
| `content` | Text fed back to the model. It should be concise, deterministic, and include enough detail for the model to recover. |
| `metadata` | Optional structured diagnostics such as resolved paths, byte counts, line ranges, truncation details, exit code, timeout, or first changed line. |

Tool handlers should not panic or crash the agent process for expected failures. They will convert failures into `isError: true` results.

## Common validation and safety rules

All tools will apply these common rules before execution:

1. Arguments must be valid JSON objects matching the tool's schema. Unknown properties should be rejected unless the schema explicitly allows them.
2. Required fields must be present and have the declared JSON type.
3. String fields must be valid UTF-8 after provider JSON decoding.
4. Numeric fields must be finite integers where the schema says `integer`.
5. Tool execution must accept a cancellation context from the agent loop and stop promptly when the turn is aborted.
6. Result content should be bounded. Large file or command output will be truncated before it is returned to the model.
7. Validation failures will return tool-result errors with actionable messages; they will not be thrown past the agent loop.

Safety rules are design-level checks, not a full sandbox. Focus v1 should avoid inventing a broad permission system, but tool results should make potentially risky behavior observable through resolved paths, working directory, command exit metadata, and truncation metadata.

## Path handling and mutation serialization

File tools (`read`, `write`, `edit`) will interpret paths as follows:

- Relative paths will resolve against the active working directory for the session/turn.
- Absolute paths may be accepted, but the resolved absolute path should be recorded in result metadata and may be logged for diagnostics.
- Paths should be cleaned/resolved before use, including removal of a leading `@` convenience prefix and normalization of Unicode space variants where practical.
- Empty paths, paths containing NUL bytes, and paths that cannot be resolved by the host filesystem will be rejected.
- Symlink behavior will follow the host filesystem unless a future policy introduces a sandbox.
- Returned metadata should include the caller-supplied path and the resolved path when they differ or when an absolute path is used.

Mutating tools (`write`, `edit`) should serialize operations that target the same resolved file path. This will avoid races between concurrent tool calls that modify one file. Mutations to different files may execute concurrently if the tool runner supports it and the agent loop has not requested sequential dispatch.

## `read` tool contract

### Purpose

`read` will read a text file or supported image file from the active working directory. Text output will be line-oriented and bounded; image output will return a model-consumable note/attachment metadata according to provider support.

### JSON input schema

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["path"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to read. Relative paths resolve against the active working directory."
    },
    "offset": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional 1-indexed first line to return for text files."
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional maximum number of lines to return for text files."
    }
  }
}
```

### Output/result format

Successful text reads will return content containing the selected file text, plus any truncation or continuation notice. Metadata should include:

```json
{
  "path": "src/main.go",
  "resolvedPath": "/work/project/src/main.go",
  "kind": "text",
  "offset": 1,
  "lineCountReturned": 120,
  "truncated": false,
  "continuationOffset": null
}
```

Text output should default to at most 2,000 lines and 50 KiB. If the result is truncated, the tool should include a notice explaining how to continue with `offset` and `limit`. If the first requested line alone exceeds the byte budget, the result should include a specific notice rather than silently omitting the file.

Successful image reads should return a short textual note plus metadata such as MIME type, size, and resolved path. Provider-specific attachment conversion will happen outside this contract if supported.

### Validation and safety rules

- `offset` is 1-indexed. An offset greater than the number of text lines will return an error result.
- `limit` applies after `offset`.
- Directories will be rejected.
- Unsupported binary files should return an error result unless handled as supported images.
- Read errors, permission errors, decode errors, and missing files will be reported as `isError: true` results.

## `write` tool contract

### Purpose

`write` will replace or create a file with exact UTF-8 text content. It will create parent directories as needed.

### JSON input schema

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["path", "content"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to create or replace. Relative paths resolve against the active working directory."
    },
    "content": {
      "type": "string",
      "description": "Full UTF-8 file content to write."
    }
  }
}
```

### Output/result format

A successful write will return concise text such as `Wrote 1234 bytes to src/file.go.` Metadata should include:

```json
{
  "path": "src/file.go",
  "resolvedPath": "/work/project/src/file.go",
  "bytesWritten": 1234,
  "createdParentDirectories": true
}
```

### Validation and safety rules

- The tool will reject empty paths, NUL-containing paths, paths resolving to directories, and invalid argument shapes.
- Content will be written as UTF-8 exactly as provided.
- Parent directories should be created when absent.
- Same-file writes and edits will be serialized by resolved path.
- Filesystem errors will be returned to the model as error results with the resolved path when available.

## `edit` tool contract

### Purpose

`edit` will perform one or more exact text replacements in a single file. All replacements will be matched against the original file content, then applied atomically as one mutation if validation succeeds.

### JSON input schema

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["path", "edits"],
  "properties": {
    "path": {
      "type": "string",
      "minLength": 1,
      "description": "File path to edit. Relative paths resolve against the active working directory."
    },
    "edits": {
      "type": "array",
      "minItems": 1,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["oldText", "newText"],
        "properties": {
          "oldText": {
            "type": "string",
            "minLength": 1,
            "description": "Exact text to replace. Must match exactly once in the original normalized file."
          },
          "newText": {
            "type": "string",
            "description": "Replacement text."
          }
        }
      }
    }
  }
}
```

### Edit-match semantics

- The file will be read as text before mutation.
- A UTF-8 BOM should be stripped for matching and restored according to implementation policy if the original file had one.
- Line endings should be normalized for matching, then restored to the file's original dominant line-ending style when writing.
- Every `oldText` must be non-empty and must match exactly one non-overlapping region in the original normalized content.
- All edits are matched against the original content, not against content produced by earlier edits in the same request.
- Duplicate matches, missing matches, overlapping edit ranges, and no-op replacements will reject the entire edit request.
- If any validation fails, the file will not be modified.

### Output/result format

A successful edit will return a compact diff/patch-style summary or a short success message. Metadata should include:

```json
{
  "path": "src/file.go",
  "resolvedPath": "/work/project/src/file.go",
  "editCount": 2,
  "firstChangedLine": 42,
  "lineEnding": "lf"
}
```

### Validation and safety rules

- The target must exist and be a text file.
- Empty `edits` arrays are invalid.
- Unknown fields in edit objects are invalid.
- Same-file edits and writes will be serialized by resolved path.
- Filesystem, decode, match, overlap, and no-change failures will be returned as error results containing the reason and no partial write.

## `bash` tool contract

### Purpose

`bash` will run a shell command in the active working directory and return bounded combined output. It is intended for build, test, inspection, and small automation tasks requested by the model.

### JSON input schema

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["command"],
  "properties": {
    "command": {
      "type": "string",
      "minLength": 1,
      "description": "Shell command to execute in the active working directory."
    },
    "timeout": {
      "type": "integer",
      "minimum": 1,
      "description": "Optional timeout in seconds. The process tree will be killed on timeout."
    }
  }
}
```

### Execution, timeout, and working-directory behavior

- The command will run through the platform shell in the active working directory.
- The runner will verify the working directory exists before spawning.
- The tool will stream or accumulate stdout and stderr while the process runs.
- On cancellation from the agent loop, the process tree should be killed and the result marked as an abort error.
- On timeout, the process tree should be killed and the result marked as a timeout error.
- Timeout values are seconds. If omitted, the tool should not apply a per-command timeout; the runner should still be cancellable by the agent context.
- The command string will not be rewritten by the tool beyond passing it to the shell.

### Output/result format

Successful commands will return combined stdout and stderr content. Metadata should include:

```json
{
  "cwd": "/work/project",
  "exitCode": 0,
  "timedOut": false,
  "aborted": false,
  "truncated": false,
  "fullOutputPath": null
}
```

Command output returned to the model should be truncated to the last 2,000 lines and 50 KiB. If truncation occurs, the full output may be saved to a temporary file and the result content and metadata should include that path.

### Validation and safety rules

- Empty commands are invalid.
- Invalid timeout values are invalid.
- Missing or inaccessible working directories produce error results.
- Non-zero exit codes produce `isError: true` results that still include the captured output and `exitCode` metadata.
- Timeout and abort results should include output captured before termination when available.

## Error reporting to the model

Errors will be represented as normal tool-result messages with `isError: true`. The agent loop should append them to the transcript and continue according to the tool-use state machine rather than crashing.

Error content should include:

- the tool name;
- a short category such as `validation_error`, `not_found`, `permission_denied`, `match_error`, `timeout`, `aborted`, or `exit_error`;
- an actionable human-readable message;
- relevant safe metadata such as path, resolved path, cwd, exit code, timeout seconds, or truncation status.

Example error result shape:

```json
{
  "callId": "call_123",
  "name": "edit",
  "isError": true,
  "content": "match_error: oldText matched 2 locations; each edit must match exactly once.",
  "metadata": {
    "path": "src/file.go",
    "resolvedPath": "/work/project/src/file.go"
  }
}
```

## Headless testing plan

The tool package should be testable without a real project filesystem or shell by injecting filesystem, clock/tempfile, process-runner, and cancellation dependencies. Tests should cover:

- JSON schema validation and rejection of unknown fields;
- relative and absolute path resolution metadata;
- read offset/limit behavior, out-of-bounds offsets, text truncation, and binary/image handling;
- write parent-directory creation and same-file mutation serialization;
- edit exact-match, duplicate-match, missing-match, overlap, no-change, BOM, and line-ending behavior;
- bash success, non-zero exit, stdout/stderr capture, truncation, timeout, abort, and working-directory failure;
- conversion of all expected failures into `ToolResult` errors.

## Evidence Footer

- Pi exposes four coding-agent tools (`read`, `write`, `edit`, `bash`) in `../pi/packages/coding-agent/README.md:96`, `../pi/packages/coding-agent/package.json:4`, and `../pi/packages/coding-agent/src/core/tools/index.ts:138-145`.
- Path resolution in Pi expands/resolves paths relative to cwd, normalizes Unicode spaces, strips an `@` prefix, and uses async read-path resolution (`../pi/packages/coding-agent/src/core/tools/path-utils.ts:41-49`, `path-utils.ts:86-87`, `read.ts:238`).
- Pi's truncation defaults are 2,000 lines and 50 KiB, with head truncation for reads and tail truncation for bash/output snapshots (`../pi/packages/coding-agent/src/core/tools/truncate.ts:11-12`, `truncate.ts:78+`, `truncate.ts:168+`, `output-accumulator.ts:92`).
- Pi's read schema and behavior include `path`, `offset`, `limit`, text/image support, 1-indexed offset/limit, out-of-bounds rejection, and continuation notices (`../pi/packages/coding-agent/src/core/tools/read.ts:20-23`, `read.ts:212`, `read.ts:254-321`).
- Pi's write tool accepts `path` and `content`, creates parent directories, writes UTF-8, serializes mutations, and returns byte-count success (`../pi/packages/coding-agent/src/core/tools/write.ts:14-17`, `write.ts:201-222`, `file-mutation-queue.ts:34-55`).
- Pi's edit tool uses `path` plus `edits[]` with `oldText`/`newText`, rejects invalid match cases, normalizes/restores line endings, strips BOM, and returns diff metadata (`../pi/packages/coding-agent/src/core/tools/edit.ts:33-52`, `edit.ts:120`, `edit.ts:307-356`, `edit-diff.ts:19-23`, `edit-diff.ts:137`, `edit-diff.ts:193-253`).
- Pi's bash tool accepts `command` and optional timeout, runs in cwd, kills the process tree on abort/timeout, truncates output to the last 2,000 lines/50 KiB, may save full output to temp, and reports abort/timeout/non-zero errors (`../pi/packages/coding-agent/src/core/tools/bash.ts:24-26`, `bash.ts:66-121`, `bash.ts:279`, `bash.ts:291`, `bash.ts:386-398`).
- Focus design context requires a provider-neutral `ToolResult`, registry-based dispatch, unknown-tool result errors, `internal/tools` ownership, and headless agent-core testing (`docs/design/04-agent-loop.md`, `docs/design/01-architecture.md`).

## Open Questions / Deferred

- Exact default bash timeout value and maximum allowed timeout will be chosen during implementation/config design.
- Exact supported image MIME types and provider attachment mapping are deferred.
- Any future filesystem sandbox, allow/deny policy, or user confirmation workflow is deferred beyond v1 tool contracts.
