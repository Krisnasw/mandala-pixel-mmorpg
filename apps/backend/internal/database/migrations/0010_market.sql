-- The market (auction house). The world loads listings and claims at start and is their authority.
CREATE TABLE game.auctions (
  id          bigint      PRIMARY KEY,
  seller_id   bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  seller_name text        NOT NULL,
  item        jsonb       NOT NULL,
  price       bigint      NOT NULL CHECK (price > 0),
  expires_at  timestamptz NOT NULL,
  created_at  timestamptz NOT NULL
);

-- Gold and items waiting to be collected: sale proceeds, expired listings, purchases that did not fit.
CREATE TABLE game.auction_claims (
  character_id bigint PRIMARY KEY REFERENCES game.characters (id) ON DELETE CASCADE,
  gold         bigint NOT NULL DEFAULT 0 CHECK (gold >= 0),
  items        jsonb  NOT NULL DEFAULT '[]'
);

CREATE TABLE game.auction_sales (
  id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id bigint      REFERENCES game.characters (id) ON DELETE SET NULL,
  buyer_id  bigint      REFERENCES game.characters (id) ON DELETE SET NULL,
  base      text        NOT NULL,
  item      jsonb       NOT NULL,
  price     bigint      NOT NULL,
  at        timestamptz NOT NULL
);
CREATE INDEX auction_sales_at_idx ON game.auction_sales (at DESC);
