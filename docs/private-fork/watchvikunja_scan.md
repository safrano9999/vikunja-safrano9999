# Watchvikunja scan

`powermove_watchvikunja_scan` implements private task #191 as an additional native
MCP tool. It is available directly and through `find_action` / `do_action`.
The name uses the `powermove_` prefix required for our extensions. The earlier
`vikunja_watchvikunja_scan` spelling is not registered as an alias. This remains
the single scan implementation in PR #10, separate from Powermove list/cursor management.

```json
{}
```

Optional arguments are `include_checked` (boolean, default false), `project_id`
and `task_id` (positive integers). Both ID filters intersect with the fixed
label and unfinished-task filters; neither bypasses them.

The scan reads every page of labels visible to the caller and matches
`watchvikunja` anywhere in their titles, case-insensitively. It then reads every
page of visible, unfinished tasks with any of those labels. Matching tasks are
returned once, including those with no qualifying checklist items. Tasks in the
trash and tasks the caller cannot read are excluded by the normal v2 handlers.

Descriptions may contain Markdown task lists, HTML checkbox inputs or the
TipTap `data-type="taskItem"` / `data-checked` representation used by Vikunja.
Only checklist items containing U+1F999 (🦙) qualify. Checked items require
`include_checked=true`. Item indexes are zero-based positions among **all**
checkboxes, including non-llama and excluded checked items. Nested list text is
kept with its own item. Code examples, scripts and style content do not become
monitoring items. Email addresses are extracted from visible item text, retain
their first spelling, and are deduplicated case-insensitively; hidden `mailto:`
addresses are not included.

```json
{
  "scanned_at": "2026-11-15T12:00:00Z",
  "matched_labels": [{"id": 7, "title": "watchvikunja-mail"}],
  "tasks": [{
    "task_id": 42,
    "title": "Wait for confirmation",
    "project_id": 3,
    "due_date": "2026-11-20T22:59:00Z",
    "url": "https://tasks.example.org/tasks/42",
    "watch_items": [{
      "index": 2,
      "text": "🦙 Confirmation from contact@example.org",
      "checked": false,
      "emails": ["contact@example.org"]
    }]
  }],
  "totals": {"tasks": 1, "open_watch_items": 1}
}
```

`url` uses the configured service public URL, with a relative `/tasks/{id}`
fallback when none is configured. `matched_labels` lists all visible matching
labels, including unattached labels. `totals.tasks` counts returned tasks;
`totals.open_watch_items` counts only unchecked returned items. Empty collections
are arrays, never null. The scan is a live read across API pages, not a database
snapshot; task edits made during a scan can affect its result.

Required scopes are `mcp.access`, `labels.read_all` and `tasks.read_all`.
No write scope is required. Standard API-token usage bookkeeping still applies;
the tool does not modify tasks, labels, subscriptions or checkboxes, and never
contacts MailFathom or sends mail. Both discovery forms advertise read-only,
non-destructive, closed-world semantics.

The result is complete or an explicit error: it is never silently truncated.
The existing `VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES` limit also bounds the
serialized MCP scan response. If it is exceeded, the call returns 413 and no
partial scan. Narrow the scan with `project_id` / `task_id`, or configure a larger
budget. A failed page likewise fails the entire scan.

Regression coverage includes HTML/Markdown parsing, nesting, stable indexes,
email extraction, multi-page enumeration, completed and inaccessible tasks,
intersection of ID filters, minimal read-only scopes, unchanged task state,
discovery annotations, and oversized-result rejection.
