# Workflow: cut a release

1. Choose the version (semver): breaking → major, Added → minor, only Fixed/Security → patch.
2. Read every file in `.changes/unreleased/` (skip `.gitkeep`).
3. In `CHANGELOG.md`, insert below the intro:

   ```markdown
   ## [x.y.z] - YYYY-MM-DD
   ### Added
   - ...
   ### Fixed
   - ...
   ```

   Group by kind in the order Added, Changed, Deprecated, Removed, Fixed, Security; omit empty groups.
4. Delete the consumed files from `.changes/unreleased/` (keep `.gitkeep`).
5. Commit `release: vX.Y.Z` and tag `vX.Y.Z` — only when the user asks to commit/tag.
