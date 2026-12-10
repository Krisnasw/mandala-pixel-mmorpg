---
kind: Fixed
---
Signing back in right after leaving (or from a second window) no longer loads a stale character: the server now waits for the previous session's save before reading it, so EXP, items and gold from the last minutes are not lost.
