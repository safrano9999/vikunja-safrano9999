# Powermove checkpoint support

This private-fork extension supports a guided review of an explicitly approved,
completely enumerated scope. The MCP `powermove` tool stores the frozen ordered
numeric task IDs, scope, cursor, rule version, approvals and verified outcome.
It presents the current task using the existing authorized `tasks_read` operation.
The caller retains the returned run ID for resumption.

## Operations

- `start` takes `scope`, `task_ids` and `checkpoint`. Every queued task must be
  readable by the caller. The queue is immutable and bounded to 500 tasks.
- `read` takes `id` and returns the current checkpoint and current live task.
- `checkpoint` takes `id`, the last `revision` and a complete replacement
  `checkpoint`. Changing rules requires an increased `rule_version`.
- `advance` takes `id`, the last `revision` and `go: true`. The caller sends this
  only after the user's Go for the current item. Each successful call advances
  exactly one position. Replaying an old revision fails with a conflict.
- `end` takes `id` and the last `revision` and deletes the checkpoint.

A start checkpoint contains `rule_version`, `rules`, `approvals` and `outcome`.
Optional `resource_ids` references existing resource tasks. Store minimal
references and outcomes. Credentials and copies of deleted task content must
be excluded by callers. The server neither extracts nor copies authentication
credentials into checkpoint files. Approval text records the agreed boundary.
Task edits still use the ordinary task tools and their existing authorization.

Discovery and invocation both require the authenticated owner's `tasks:read_one`
and `mcp:access` scopes. Each run is owned by that numeric user ID. Separate tokens
for the same owner may resume the run. Other owners cannot read, change or end it.
Current-task access is rechecked on every response. Deleted or inaccessible
current tasks yield `current_task_status: unavailable`; the user can explicitly
advance past them. New tasks require a new follow-up run.

## Storage

`VIKUNJA_POWERMOVE_EPHEMERAL` accepts exactly `0` and `1`, defaulting to `0`.
Invalid values fail application initialization. The persistent implementation is
new, filesystem-based storage at `VIKUNJA_POWERMOVE_PATH`, default
`files/powermove` relative to `service.rootpath`. This directory must be on a
persistent volume. It retains runs across restarts for up to 30 days.

Mode `1` uses only `VIKUNJA_POWERMOVE_TEMPORARYPATH`. Each application instance
creates a random namespace and holds an advisory lock. A new instance can only
read its own namespace. Startup removes inactive namespaces whose locks can be
acquired, while active instances retain theirs. Graceful shutdown removes this
instance's namespace. Crash residue remains until the next startup using the
same directory or until the host clears its dedicated temporary directory.
Runs in this mode expire after 24 hours. Expired runs are removed on reads and
when that owner starts another run. Expiry uses a fixed deadline from creation.

Both modes use service-owned 0700 directories, 0600 files, unpredictable run IDs,
root-confined filesystem operations, no-follow file opens, cross-process locks,
atomic replacement and fsync. Each owner may retain at most 32 runs, each bounded
to 64 KiB. Storage errors fail the operation. Retrying an uncertain write starts
with `read` to reconcile the revision. The filesystem must support flock and
atomic same-directory renames. This extension supports Unix hosts. Other targets
can compile the application but checkpoint operations fail closed.

The checkpoint store has no database, cache, queue or event-bus dependency.
Ephemeral payloads therefore never enter Vikunja's database storage. Existing
API-token usage events from task reads contain ordinary token-use metadata.
Application errors from this extension omit checkpoint payloads and paths.

## Host temporary directory and Quadlet

For the verified rootless Podman deployment, Vikunja runs as container UID 1000.
Create the dedicated directory with the owning Podman user's `podman unshare`
and map UID 1000 within that namespace. Provision this new directory only.
The directory must exist before the service starts, including after a host reboot.
A Quadlet service `ExecStartPre` can invoke an installed, narrowly scoped helper
that creates it and verifies its ownership and mode.

```ini
[Container]
Environment=VIKUNJA_POWERMOVE_EPHEMERAL=1
Environment=VIKUNJA_POWERMOVE_TEMPORARYPATH=/run/vikunja/powermove
Volume=/tmp/vikunja-powermove-rafael:/run/vikunja/powermove:Z
```

The dedicated host path establishes host-local `/tmp` storage. Keep the existing
files volume for task attachments and for persistent mode. Choose mode `0` to
resume persistent checkpoints after restarts. Changing mode never migrates
checkpoint contents between storage directories. All explicitly requested task
changes persist through Vikunja's ordinary database API in either mode.
