# powermove_hooks

Project webhook management uses Vikunja's existing Watermill event bus and API v2
permissions. The single tool supports `list`, `create`, `update`, `delete`, and
`events`. Discover names with `find_action(action="powermove_hooks")`. Each action
requires its corresponding webhook route scope. Project write access is required
for project hooks, including listing. Secrets are write-only.

```json
{"action":"create","project_id":15,"target_url":"https://receiver.example/hooks","events":["task.updated","task.comment.created","task.relation.created","task.attachment.created"],"secret":"<shared-signing-secret>"}
```

Use `action=events` to discover supported events. Update accepts `project_id`,
`webhook_id`, and any of `target_url`, `events`, `secret`; omitted fields remain
unchanged. An empty secret disables signing. The receiver below requires signing.
Delete takes `project_id` and `webhook_id`. List accepts `page` and `per_page`.

## Watermill receiver contract

`pkg/modules/powermovehooks.NewReceiver` accepts a Watermill `message.Publisher`.
It validates the hex HMAC-SHA256 in `X-Vikunja-Signature` against the exact request
bytes using constant-time comparison. It returns 202 only after `Publish`
succeeds, 503 when the queue rejects the event, 401 on signature errors, and 413
on an oversized body. Configure the publisher with a bounded publish timeout.

```go
// publisher is your configured durable Watermill Publisher; its successful
// Publish must mean the broker has acknowledged persistence.
receiver, err := powermovehooks.NewReceiver(secret, publisher, "vikunja-agent-jobs", 1<<20)
if err != nil {
    return err
}
mux.Handle("/hooks", receiver)
// A separate Watermill Router/Subscriber processes messages asynchronously.
```

The message payload is the unmodified JSON body (`event_name`, `time`, `data`).
Its UUID is the hex SHA-256 of that body; `event_name` is also message metadata.
Vikunja currently supplies no event ID. Retries of the same delivery have the same
body and UUID. The downstream consumer must persist deduplication by UUID,
including its side effects in the same transaction where possible, and acknowledge
only after work is durable. Do not infer exactly-once delivery or use an in-memory
queue where restart survival matters. Two different bodies remain distinct.
For multiple webhook sources, use a separate topic or include a configured source
identifier in the consumer's deduplication key.

Example handoff: consume `task.updated`, verify the expected task and completed
step in `data`, then enqueue the next job. This example adds no always-running
receiver service and does not register hooks automatically.
