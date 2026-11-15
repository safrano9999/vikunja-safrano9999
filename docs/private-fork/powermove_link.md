# powermove_link

This is behavior of existing task tools, not another tool. `tasks_read`,
`tasks_create`, `tasks_list`, project task lists and task lookup by index return
`link: "/tasks/{id}"` for each task. The link is included even when `fields`
omits `id`. It works relative to any configured Web UI and needs normal login.

```json
{"task":199,"fields":["title"]}
```

The result includes `title` and `link`. Pass `web_ui_bases` to retain labeled
absolute `web_links`. No base is guessed from the MCP address, and task results
without bases no longer report `missing_base_url`. Project share link behavior
is unchanged; creating a share remains an explicit operation.
