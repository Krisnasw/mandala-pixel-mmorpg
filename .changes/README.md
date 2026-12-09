# Changesets

Each user-visible change adds **one file** to `.changes/unreleased/`. At release, the files are collected into
`CHANGELOG.md` under a version header and deleted.

## File name

`<kind>-<YYYYMMDD>-<short-slug>.md`, e.g. `fixed-20261209-ws-close-codes.md`

## Format

```markdown
---
kind: Added        # Added | Changed | Deprecated | Removed | Fixed | Security
---
Relay WebSocket close codes from upstream to the client.
```

One or two sentences, written for players/operators, not for code reviewers.

## Release

See [.agents/workflows/release.md](../.agents/workflows/release.md).
