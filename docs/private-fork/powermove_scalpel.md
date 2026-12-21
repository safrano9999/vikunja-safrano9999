# powermove_scalpel

Replace exact text in the stored HTML description while holding Vikunja's normal
task/view write locks. Requires task read/update scopes and task write access.

```json
{"task":199,"find":"data-checked=\"false\"","replace":"data-checked=\"true\"","expected_count":1,"dry_run":true}
```

The default `expected_count` is 1. A mismatch returns HTTP 409 with the expected
and actual match counts. A dry run returns the proposed description and a
`diff` object with `before` and `after` without changing the task. Omit `dry_run`
to apply. Only description is updated; other fields and concurrent changes to
other text survive. The normal task-updated event is emitted after commit.
Two agents replacing the same old text serialize: the second gets a mismatch.
Unrelated matching fragments can both be edited. Use a sufficiently specific
fragment; matching counts cannot detect an unrelated edit elsewhere in the text.
