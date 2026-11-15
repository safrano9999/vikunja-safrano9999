# powermove_vault

Upload and download attachments with one `action` tool. Existing attachment
list/delete actions remain in the catalog. Each action requires its own route
scope and the normal task permission (write for upload, read for download).

```json
{"action":"upload","task":199,"file_name":"letter.txt","mime_type":"text/plain","base64":"SGVsbG8K"}
```

Remote callers provide standard padded Base64 and a filename; no server path is
required. `mime_type` supplies the multipart part type, while Vikunja detects the
stored MIME from bytes. The result is attachment metadata, including its ID and
file name, size and detected MIME.

```json
{"action":"download","task":199,"attachment_id":42,"offset":0,"length":4096}
```

Downloads return `file_name`, `size`, `mime_type`, `base64`, `offset`,
`returned_bytes`, and `next_offset`. Decode each block separately and append
bytes. Repeat with `next_offset` until it is null. Blocks default to at most
4096 raw bytes so the duplicated MCP text/structured response fits the default
20 KiB gateway budget. A caller can request a smaller `length`.

`VIKUNJA_POWERMOVE_VAULT_MAX_FILE_MB` controls the file ceiling in MiB (default 2,
valid 1–256; invalid values fall back to 2). Both decoded and encoded upload sizes
are checked. The HTTP request ceiling grows to base64 size plus 1 MiB of envelope
space, with a minimum of 4 MiB. The server's existing attachment size ceiling also
applies. Reverse proxies and clients may impose smaller upload limits; a larger
server setting cannot override those. Oversized transfers fail clearly with 413.

Optional server-local `file_path` (instead of base64) and `save_path` require
`VIKUNJA_POWERMOVE_VAULT_PATH`. Provision a dedicated staging root with a subdirectory
named after the authenticated user's numeric ID. Paths are relative to that user's
subdirectory and confined with `os.Root`, including symlinks. Upload paths must be
regular files. Downloads create new mode-0600 files and never overwrite an existing
file. With no staging root configured these options return 403. This is independent
of Vikunja's internal attachment storage, which must not be used as staging.

Private design reference: [go-vikunja/vikunja#4358](https://github.com/go-vikunja/vikunja/issues/4358),
opened by safrano9999. The remote content/filename/MIME requirement is supported;
explicit encoded-size checks and chunked downloads address the maintainer's warning
about large Base64 payloads. No upstream issue comment is required.
