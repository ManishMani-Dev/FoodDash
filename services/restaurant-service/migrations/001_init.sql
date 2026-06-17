CREATE TABLE IF NOT EXISTS restaurants (
    id        UUID PRIMARY KEY,
    name      TEXT NOT NULL,
    city      TEXT NOT NULL,
    owner_id  UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS menu_items (
    id            UUID PRIMARY KEY,
    restaurant_id UUID NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    price_cents   BIGINT NOT NULL CHECK (price_cents >= 0),
    available     BOOLEAN NOT NULL DEFAULT true
);

CREATE INDEX IF NOT EXISTS idx_restaurants_city ON restaurants(city);
CREATE INDEX IF NOT EXISTS idx_menu_items_restaurant ON menu_items(restaurant_id);

-- Seed data so the demo has something to browse.
INSERT INTO restaurants (id, name, city, owner_id) VALUES
  ('11111111-1111-1111-1111-111111111111', 'Spice Garden', 'Kolkata', '99999999-9999-9999-9999-999999999999'),
  ('22222222-2222-2222-2222-222222222222', 'Pizza Loco',   'Kolkata', '99999999-9999-9999-9999-999999999999')
ON CONFLICT (id) DO NOTHING;

INSERT INTO menu_items (id, restaurant_id, name, price_cents, available) VALUES
  ('aaaaaaaa-0000-0000-0000-000000000001', '11111111-1111-1111-1111-111111111111', 'Paneer Tikka',  29900, true),
  ('aaaaaaaa-0000-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', 'Butter Naan',    5900, true),
  ('bbbbbbbb-0000-0000-0000-000000000001', '22222222-2222-2222-2222-222222222222', 'Margherita',    34900, true),
  ('bbbbbbbb-0000-0000-0000-000000000002', '22222222-2222-2222-2222-222222222222', 'Garlic Bread',  14900, true)
ON CONFLICT (id) DO NOTHING;
