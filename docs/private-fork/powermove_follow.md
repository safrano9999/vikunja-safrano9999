# powermove_follow

Create or delete the authenticated human user's task or project subscription.
This uses existing notification preferences, inherited subscriptions and opt-out
semantics. Agent handoffs use `powermove_hooks`.

```json
{"action":"create","entity":"task","entity_id":199}
```

Use `action=delete` to unfollow. Each action requires its explicit v2 token scope
(`subscriptions.create` or `subscriptions.delete`)
and access to the task/project. This does not subscribe another account or change
notification delivery settings. Discover the schema through
`find_action(action="powermove_follow")`.

These new opt-in scopes must be granted to the integration token by its owner.
Task/project permissions alone do not grant notification changes. Legacy v1
subscription routes remain excluded from API-token access.
