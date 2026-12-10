---
kind: Fixed
---
The world event and its schedule are saved for real now: `game.world_state` refused the `wevent` kind
(migration 0038 widens its check), which made every save fail with a check-constraint error in the log.
