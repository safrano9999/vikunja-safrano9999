# powermove_budget

This is behavior of existing list tools. Task lists default to `id`, `title`,
`done`, `project_id`, `due_date`, `labels.title` and relative `link`. Explicit
`fields` or `expand` overrides the slim default. Read a single task for its full
text, or request `description` explicitly.

```json
{"filter":"project_id = 15","sort_by":["id"],"order_by":["asc"],"per_page":50}
```

Paginated responses preserve `total`, `page`, `per_page`, `total_pages` and add
`returned_count`, `truncated`, `next_page`, `next_arguments`. Whole items are
included until the serialized MCP result (text and structured forms together,
including JSON escaping) plus 256 bytes for the transport envelope reaches
`VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES`. The default is 20480 bytes;
unset, noninteger and nonpositive settings use that default. It is read when the
MCP module starts. See `config.conf_example` for config.sh-managed deployments.

**Continue with the exact `next_arguments` on the same tool/action until null.**
A partial page keeps `next_page` on that page and advances `powermove_offset`;
using only `next_page` would repeat items. After that page is exhausted the page
number increases and the offset resets. Filters, fields and effective page size
are preserved. `truncated` means this API page has an unreturned remainder; a
complete page may still have a next page. Do not change the filter/sort midway.
As with the underlying offset-based API, concurrent insertions/deletions can
change page membership; this is not a frozen snapshot.

If even one complete item or the continuation metadata cannot fit, the call fails
with 413 instead of dropping that item. Reduce `fields` or fetch it individually.
The budget applies to paginated item lists; individual reads, discovery schemas,
webhook event-name lists and mutations retain their normal response shape.
