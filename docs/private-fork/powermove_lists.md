# Personal Powermove lists and live GO

Private tasks [#189](https://ucore.tailbab54f.ts.net:3005/tasks/189) and
[#190](https://ucore.tailbab54f.ts.net:3005/tasks/190) share one implementation,
exposed as **`powermove_lists`**. The direct tool and `find_action` / `do_action`
catalog use the same action dispatcher. There is no unprefixed alias and no
revival of the old frozen-list checkpoint tool from closed PR #1.

The existing `powermove_hooks`, `powermove_scalpel`, `powermove_vault` and
`powermove_follow` do different work. The scanner in PR #10 is independently
named `powermove_watchvikunja_scan`.

## Confirmed rules

- Each user owns their definitions and cursor. Link shares cannot create or
  access personal Powermoves. Existing task/project permissions, including
  inherited access, still decide which tasks are visible.
- `action=default` gets or creates one default per owner. Its immutable
  definition selects open, non-archived tasks in ascending ID order. Trash is
  always excluded. Its cursor can be set or advanced.
- Custom definitions reuse Vikunja filters, project/view membership, search
  and task sort fields. `include_done` and `include_archived` default to false.
  Set them explicitly to include completed or archived work in a custom list.
- Manual includes and excludes survive refresh. An exclusion wins until
  `reset_override` removes it. Includes override selection filters, but never
  permissions, trash exclusion or the done/archive switches.
- Membership is deduplicated by stable task ID. No task is copied, renumbered,
  moved or completed by Powermove operations.
- Sorting and shuffling preserve the current task ID. `group_by` can make
  project, priority, or the smallest label ID the primary grouping.
- Shuffling persists the resulting order. Refresh removes stale members,
  retains the relative order of surviving members and appends new matches.
- GO (`advance`) evaluates the live list. It returns only the current task,
  plus the definition/version and cursor status; it does not return the walk's
  other tasks or their descriptions.
- At the end GO returns `round_completed: true`, the message
  **`Runde abgeschlossen`**, and moves to the beginning. For the default this is
  the smallest readable open, non-archived ID. Custom lists restart at the first
  member of their own current order.
- If the current task is deleted, no longer readable, completed in an open-only
  list, or otherwise leaves the selection, GO reports `needs_position: true`
  and `Neue Position erforderlich`. It does not silently choose a replacement.
  Use `set` with a current member to continue.
- An empty list returns a null task and `Keine passenden Aufgaben`.
- Every mutation after creation requires the last returned `version`. A stale
  version returns HTTP 409. Read the new state before deciding to retry. Do not
  automatically retry an `advance`, since another session may have advanced it.

## Tool actions

| Action | Arguments beyond `action` | Result |
|---|---|---|
| `default` | none | Existing or newly created default definition |
| `create` | `name`, optional `selection` | New custom definition |
| `list` | optional `page`, `per_page`, `q` | Owner's definitions, paginated |
| `read` | `id` | Stored definition and version |
| `update` | `id`, `version`, `name`, `selection` | Replaced definition; overrides/cursor retained |
| `delete` | `id`, `version` | Removes definition and references only |
| `members` | `id`, optional `page`, `per_page` | Live ordered task IDs, paginated |
| `cursor` | `id` | One current task and validity status |
| `set` | `id`, `version`, `task_id` | Selects one member without listing all tasks |
| `advance` | `id`, `version` | GO to next live member, or wrap/end/position status |
| `refresh` | `id`, `version` | Refresh references while retaining cursor identity |
| `include`, `exclude`, `reset_override` | `id`, `version`, `task_ids` | Change explicit membership overrides |
| `sort` | `id`, `version`, optional `sort_by`, `order_by`, `group_by` | Clear shuffle and apply task ordering |
| `shuffle` | `id`, `version` | Persist a new random order |

Example custom selection:

```json
{
  "action": "create",
  "name": "Offene Arbeit über mehrere Projekte",
  "selection": {
    "filter": "project_id in 1,3 && labels in 5,7",
    "sort_by": ["priority", "id"],
    "order_by": ["desc", "asc"],
    "include_done": false,
    "include_archived": false
  }
}
```

Use the returned ID and version for subsequent calls. To follow an existing view,
set `selection.project_id` and `selection.view_id`. Without explicit sort fields,
the view's task positions determine the order; its filter is evaluated on each GO.
The Powermove read path does not repair or rewrite view positions.

## Persistence, API and limits

The additive migration creates `powermoves` and `powermove_tasks`. A nullable
unique default-owner key ensures at most one default per user while permitting
multiple custom lists. Membership has a unique `(powermove_id, task_id)` key and
unique non-null positions. Override provenance remains distinct from filter
matches. The sole stored cursor is `current_task_id` (zero means unset); no
separate mutable array index can disagree with it.

All writes use a transaction and an optimistic version claim before replacing
membership. Deleting a user removes their Powermove definitions and references.
Deleting a Powermove never deletes tasks. The default has no materialized member
rows; `set` and `advance` query only the requested/next ID instead of enumerating
the default list.

The API is v2 only: `/api/v2/powermoves`, `/default`, `/{id}`,
`/{id}/members`, `/{id}/cursor`, and `/{id}/control`.
Existing tokens gain no permissions automatically. Grant the required
`powermoves` routes explicitly. MCP actions returning/evaluating task data also
require the existing `tasks.read_all` scope; the catalog only advertises allowed
actions. Generic REST endpoints are not separately exposed as MCP tools.

Materialized custom selections and explicit membership reads are limited to
10,000 references. Oversized selections fail with HTTP 413 instead of silently
storing or returning an incomplete walk. Membership edits accept at most 1,000
IDs per call. These limits do not impose a 10,000-task enumeration on the default
cursor's direct set/advance path.

The change is intended for review in the private fork. Creating the PR does not
merge it or update the running Vikunja image.
