-- The Endless Rift's weekly ladder (best climb of each character per week, a party member counts with the
-- party's size) and the Daily Rift's board (one run per character per day). Both outlive restarts and reach
-- offline characters (the top three of a day are mailed after it ends), so they live in the database.
CREATE TABLE game.rift_scores (
  week         bigint  NOT NULL,
  character_id bigint  NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  floor        integer NOT NULL,
  secs         integer NOT NULL, -- time of the climb up to that floor
  party        integer NOT NULL DEFAULT 1,
  PRIMARY KEY (week, character_id)
);
CREATE INDEX rift_scores_rank_idx ON game.rift_scores (week, floor DESC, secs);

CREATE TABLE game.drift_scores (
  day          bigint  NOT NULL,
  character_id bigint  NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  waves        integer NOT NULL,
  secs         integer NOT NULL,
  rewarded     boolean NOT NULL DEFAULT false, -- the top-three letter was sent
  PRIMARY KEY (day, character_id)
);
CREATE INDEX drift_scores_rank_idx ON game.drift_scores (day, waves DESC, secs);
