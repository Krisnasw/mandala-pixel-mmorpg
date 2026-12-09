-- The auction house. A listing holds its item (one stack, as the client's Item) while it is on sale and
-- keeps its row afterwards (sold, cancelled or expired) for history and fair-price averages.
CREATE TABLE game.market_listings (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id   bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  seller_name text        NOT NULL,
  buyer_id    bigint      REFERENCES game.characters (id) ON DELETE SET NULL,
  buyer_name  text        NOT NULL DEFAULT '',
  base        text        NOT NULL,
  rar         smallint    NOT NULL DEFAULT 0,
  qty         integer     NOT NULL CHECK (qty > 0),
  item        jsonb       NOT NULL,
  price       bigint      NOT NULL CHECK (price > 0),
  status      text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'sold', 'cancelled', 'expired')),
  created_at  timestamptz NOT NULL,
  expires_at  timestamptz NOT NULL,
  closed_at   timestamptz
);
CREATE INDEX market_listings_active_idx ON game.market_listings (expires_at) WHERE status = 'active';
CREATE INDEX market_listings_seller_idx ON game.market_listings (seller_id, id DESC);
CREATE INDEX market_listings_buyer_idx ON game.market_listings (buyer_id, id DESC) WHERE buyer_id IS NOT NULL;
CREATE INDEX market_listings_sales_idx ON game.market_listings (base, closed_at DESC) WHERE status = 'sold';

-- What a character may collect at any banker: sale proceeds (gold), cancelled and expired items, and items
-- bought while the bag was full. One row per gold sum or item; collecting deletes the rows it hands out.
CREATE TABLE game.market_claims (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  character_id bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  gold         bigint      NOT NULL DEFAULT 0 CHECK (gold >= 0),
  item         jsonb,
  listing_id   bigint      REFERENCES game.market_listings (id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL,
  CHECK (gold > 0 OR item IS NOT NULL)
);
CREATE INDEX market_claims_character_idx ON game.market_claims (character_id, id);
