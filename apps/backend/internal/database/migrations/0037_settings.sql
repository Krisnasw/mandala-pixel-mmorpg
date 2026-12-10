-- Server-wide switches an admin flips at runtime (e.g. world events on/off) and that survive a restart.
CREATE TABLE game.settings (
  key   text PRIMARY KEY,
  value text NOT NULL
);
