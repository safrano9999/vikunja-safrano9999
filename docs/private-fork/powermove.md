# Powermove MCP extensions

These extensions build on the private `safrano9999/vikunja-safrano9999` fork.
`powermove`, `find_action` and `do_action` originated as our own fork extensions.
The former checkpoint `powermove` tool and its storage are removed, without a
legacy alias. Existing task data and attachments are unaffected.

- [powermove_hooks](powermove_hooks.md): project webhooks and Watermill receiver.
- [powermove_scalpel](powermove_scalpel.md): exact, locked HTML replacements.
- [powermove_link](powermove_link.md): relative links in task responses.
- [powermove_vault](powermove_vault.md): remote attachment transfers.
- [powermove_follow](powermove_follow.md): human notification subscriptions.
- [powermove_budget](powermove_budget.md): complete, bounded list responses.

All new tools are directly callable and discoverable through `find_action`.
Multi-operation tools use `action`. The same API-token route scopes and model
permissions apply through direct calls and `do_action`; discovery is filtered by
those scopes. Configurable limits are not secrets. Never store signing keys or
API tokens in this documentation.

Additional private-fork tool: [Watchvikunja scan](watchvikunja_scan.md), specified
in task #191 and delivered as a separate PR after the eight Powermove PRs.
