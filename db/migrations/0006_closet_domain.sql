-- migrate:up
-- Closet domain schema: wardrobe items, stylist preferences, saved outfits,
-- AI stylist chat threads/messages, and smart packing trips.

CREATE TABLE IF NOT EXISTS core.wardrobe_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    title TEXT NOT NULL DEFAULT 'Untitled Item',
    category TEXT NOT NULL DEFAULT 'other' CHECK (category IN (
        'top', 'bottom', 'dress', 'outerwear', 'shoes', 'bag', 'accessory', 'activewear', 'other'
    )),
    subcategory TEXT NOT NULL DEFAULT '',
    colors JSONB NOT NULL DEFAULT '[]'::jsonb,
    pattern TEXT NOT NULL DEFAULT 'solid',
    fabric_weight TEXT NOT NULL DEFAULT 'medium' CHECK (fabric_weight IN ('light', 'medium', 'heavy')),
    formality TEXT NOT NULL DEFAULT 'casual' CHECK (formality IN ('casual', 'smart_casual', 'business', 'formal', 'active')),
    seasons JSONB NOT NULL DEFAULT '["spring","summer","fall","winter"]'::jsonb,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    notes TEXT NOT NULL DEFAULT '',
    original_image_path TEXT NOT NULL DEFAULT '',
    cutout_image_path TEXT NOT NULL DEFAULT '',
    polished_image_path TEXT NOT NULL DEFAULT '',
    active_image_variant TEXT NOT NULL DEFAULT 'cutout' CHECK (active_image_variant IN ('cutout', 'polished', 'original')),
    source_type TEXT NOT NULL DEFAULT 'upload' CHECK (source_type IN ('upload', 'camera', 'share', 'google_photos', 'shared_album')),
    source_ref TEXT NOT NULL DEFAULT '',
    in_laundry BOOLEAN NOT NULL DEFAULT FALSE,
    wear_count INTEGER NOT NULL DEFAULT 0,
    last_worn_at TIMESTAMPTZ,
    favorite BOOLEAN NOT NULL DEFAULT FALSE,
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.wardrobe_items OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_wardrobe_items_user_active ON core.wardrobe_items(user_id, archived, category, created_at DESC);
COMMENT ON TABLE core.wardrobe_items IS 'User wardrobe garments and accessories with AI-extracted metadata and image variants.';

CREATE TABLE IF NOT EXISTS core.stylist_preferences (
    user_id UUID PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    home_location TEXT NOT NULL DEFAULT '',
    home_lat DOUBLE PRECISION,
    home_lon DOUBLE PRECISION,
    temp_unit TEXT NOT NULL DEFAULT 'F' CHECK (temp_unit IN ('F', 'C')),
    enable_laundry_tracking BOOLEAN NOT NULL DEFAULT FALSE,
    considerations JSONB NOT NULL DEFAULT '[]'::jsonb,
    custom_style_rules TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.stylist_preferences OWNER TO closet_owner;
COMMENT ON TABLE core.stylist_preferences IS 'Per-user stylist settings including local weather home location, standing considerations, and optional laundry/wear tracking toggle.';

CREATE TABLE IF NOT EXISTS core.outfits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    name TEXT NOT NULL DEFAULT 'Saved Outfit',
    occasion TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    item_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    weather_context JSONB NOT NULL DEFAULT '{}'::jsonb,
    favorite BOOLEAN NOT NULL DEFAULT FALSE,
    worn_dates JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.outfits OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_outfits_user_created ON core.outfits(user_id, created_at DESC);
COMMENT ON TABLE core.outfits IS 'Saved wardrobe outfits referencing core.wardrobe_items IDs and optional weather context.';

CREATE TABLE IF NOT EXISTS core.stylist_threads (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    title TEXT NOT NULL DEFAULT 'New Styling Chat',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.stylist_threads OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_stylist_threads_user ON core.stylist_threads(user_id, updated_at DESC);
COMMENT ON TABLE core.stylist_threads IS 'Persistent AI Stylist conversation threads.';

CREATE TABLE IF NOT EXISTS core.stylist_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id UUID NOT NULL REFERENCES core.stylist_threads(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content TEXT NOT NULL DEFAULT '',
    suggested_outfits JSONB NOT NULL DEFAULT '[]'::jsonb,
    weather_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    model TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.stylist_messages OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_stylist_messages_thread ON core.stylist_messages(thread_id, created_at ASC);
COMMENT ON TABLE core.stylist_messages IS 'Individual chat messages and structured outfit suggestions within a stylist thread.';

CREATE TABLE IF NOT EXISTS core.packing_trips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    title TEXT NOT NULL DEFAULT 'Upcoming Trip',
    destination TEXT NOT NULL DEFAULT '',
    dest_lat DOUBLE PRECISION,
    dest_lon DOUBLE PRECISION,
    start_date DATE,
    end_date DATE,
    days_count INTEGER NOT NULL DEFAULT 3,
    occasion_notes TEXT NOT NULL DEFAULT '',
    weather_forecast JSONB NOT NULL DEFAULT '{}'::jsonb,
    packing_items JSONB NOT NULL DEFAULT '[]'::jsonb,
    day_plans JSONB NOT NULL DEFAULT '[]'::jsonb,
    chat_history JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.packing_trips OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_packing_trips_user ON core.packing_trips(user_id, updated_at DESC);
COMMENT ON TABLE core.packing_trips IS 'AI-planned capsule packing lists, destination weather forecasts, and day-by-day outfit itineraries.';

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA core TO closet_app, closet_worker;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA core TO closet_app, closet_worker;
GRANT SELECT ON ALL TABLES IN SCHEMA core TO closet_readonly, closet_explorer;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_ro') THEN
        GRANT SELECT ON ALL TABLES IN SCHEMA core TO closet_ro;
    END IF;
END
$$;

-- migrate:down
DROP TABLE IF EXISTS core.packing_trips;
DROP TABLE IF EXISTS core.stylist_messages;
DROP TABLE IF EXISTS core.stylist_threads;
DROP TABLE IF EXISTS core.outfits;
DROP TABLE IF EXISTS core.stylist_preferences;
DROP TABLE IF EXISTS core.wardrobe_items;
