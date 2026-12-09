# Workflow: add a changeset

1. Pick the kind: Added, Changed, Deprecated, Removed, Fixed, Security.
2. Create `.changes/unreleased/<kind-lowercase>-<YYYYMMDD>-<slug>.md`:

   ```markdown
   ---
   kind: Fixed
   ---
   One or two sentences for players/operators.
   ```

3. Skip for internal-only changes (refactors, docs typos, tooling) unless behaviour changes.
