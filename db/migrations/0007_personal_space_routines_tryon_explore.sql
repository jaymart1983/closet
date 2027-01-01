-- migrate:up
-- Closet v2 domain schema:
--   1. Personal Space Tiles (modular blocks: text, checklist, link, album_link, photo)
--   2. Tile-Linked AI Sync Routines & Run History
--   3. Virtual Try-On Fitting Room (Avatars & Render Sessions)
--   4. AI Style Explore & Smart Shopper Recommendations
--   5. Additive wardrobe_items columns (garment_slot, source_tile_id, source_album_url, source_image_hash)

CREATE TABLE IF NOT EXISTS core.space_tiles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    title TEXT NOT NULL DEFAULT 'Untitled Tile',
    slug TEXT NOT NULL DEFAULT '',
    icon TEXT NOT NULL DEFAULT '✨',
    color_accent TEXT NOT NULL DEFAULT 'teal',
    description TEXT NOT NULL DEFAULT '',
    blocks JSONB NOT NULL DEFAULT '[]'::jsonb,
    pinned BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.space_tiles OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_space_tiles_user
    ON core.space_tiles(user_id, pinned DESC, sort_order ASC, updated_at DESC);
COMMENT ON TABLE core.space_tiles IS 'Modular Personal Space tiles holding notes, checklists, links, Google Photos shared album links, and direct photos.';

CREATE TABLE IF NOT EXISTS core.ai_routines (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    name TEXT NOT NULL DEFAULT 'AI Routine',
    description TEXT NOT NULL DEFAULT '',
    routine_type TEXT NOT NULL DEFAULT 'closet_sync' CHECK (routine_type IN ('closet_sync', 'style_profile', 'custom')),
    linked_tile_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    instructions TEXT NOT NULL DEFAULT '',
    schedule TEXT NOT NULL DEFAULT 'manual' CHECK (schedule IN ('manual', 'hourly', 'every_6h', 'daily')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    auto_polish BOOLEAN NOT NULL DEFAULT TRUE,
    sync_removals BOOLEAN NOT NULL DEFAULT TRUE,
    last_run_at TIMESTAMPTZ,
    last_status TEXT NOT NULL DEFAULT '',
    last_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.ai_routines OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_ai_routines_user
    ON core.ai_routines(user_id, created_at DESC);
COMMENT ON TABLE core.ai_routines IS 'Tile-linked AI automation routines for closet syncing, style profiling, and custom workflows.';

CREATE TABLE IF NOT EXISTS core.routine_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    routine_id UUID NOT NULL REFERENCES core.ai_routines(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'completed', 'failed')),
    added_count INTEGER NOT NULL DEFAULT 0,
    updated_count INTEGER NOT NULL DEFAULT 0,
    removed_count INTEGER NOT NULL DEFAULT 0,
    log_entries JSONB NOT NULL DEFAULT '[]'::jsonb,
    error_message TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);
ALTER TABLE core.routine_runs OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_routine_runs_routine
    ON core.routine_runs(routine_id, started_at DESC);
COMMENT ON TABLE core.routine_runs IS 'Execution log and diff counts for AI routine runs.';

CREATE TABLE IF NOT EXISTS core.tryon_avatars (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    label TEXT NOT NULL DEFAULT 'My Fitting Model',
    original_image_path TEXT NOT NULL DEFAULT '',
    prepared_image_path TEXT NOT NULL DEFAULT '',
    active_variant TEXT NOT NULL DEFAULT 'original' CHECK (active_variant IN ('prepared', 'original')),
    prep_notes TEXT NOT NULL DEFAULT '',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.tryon_avatars OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_tryon_avatars_user
    ON core.tryon_avatars(user_id, is_default DESC, updated_at DESC);
COMMENT ON TABLE core.tryon_avatars IS 'Private full-body user model photos and studio-prepared fitting room basewear variants.';

CREATE TABLE IF NOT EXISTS core.tryon_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    avatar_id UUID REFERENCES core.tryon_avatars(id) ON DELETE SET NULL,
    name TEXT NOT NULL DEFAULT 'Fitting Room Look',
    selected_items JSONB NOT NULL DEFAULT '[]'::jsonb,
    result_image_path TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    favorite BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.tryon_sessions OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_tryon_sessions_user
    ON core.tryon_sessions(user_id, favorite DESC, created_at DESC);
COMMENT ON TABLE core.tryon_sessions IS 'Generated virtual try-on composite looks combining a fitting avatar with Closet and/or Explore garments.';

CREATE TABLE IF NOT EXISTS core.explore_recommendations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    linked_tile_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    mode TEXT NOT NULL DEFAULT 'match_style' CHECK (mode IN ('match_style', 'expand_style')),
    prompt TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    brand TEXT NOT NULL DEFAULT '',
    retailer TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'other',
    garment_slot TEXT NOT NULL DEFAULT 'upper' CHECK (garment_slot IN (
        'upper', 'lower', 'dress', 'outerwear', 'socks', 'shoes', 'underwear', 'bra', 'accessory'
    )),
    color TEXT NOT NULL DEFAULT '',
    price_estimate TEXT NOT NULL DEFAULT '',
    product_url TEXT NOT NULL DEFAULT '',
    image_url TEXT NOT NULL DEFAULT '',
    cached_image_path TEXT NOT NULL DEFAULT '',
    why_it_fits TEXT NOT NULL DEFAULT '',
    style_tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    saved_wishlist BOOLEAN NOT NULL DEFAULT FALSE,
    affiliate_ready_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE core.explore_recommendations OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_explore_recs_user
    ON core.explore_recommendations(user_id, saved_wishlist DESC, created_at DESC);
COMMENT ON TABLE core.explore_recommendations IS 'AI Style Explore & Shopper recommendations grounded via web search, try-on ready, with wishlist and affiliate hook.';

-- Additive wardrobe_items extensions for garment_slot & tile/album diff sync
ALTER TABLE core.wardrobe_items
    ADD COLUMN IF NOT EXISTS garment_slot TEXT NOT NULL DEFAULT 'upper',
    ADD COLUMN IF NOT EXISTS source_tile_id UUID REFERENCES core.space_tiles(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS source_album_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS source_image_hash TEXT NOT NULL DEFAULT '';

-- Backfill garment_slot cleanly from existing category / subcategory / title
UPDATE core.wardrobe_items
SET garment_slot = CASE
    WHEN lower(coalesce(subcategory, '') || ' ' || coalesce(title, '')) ~ '(^|[^a-z])(bra|bralette|sports bra)([^a-z]|$)' THEN 'bra'
    WHEN lower(coalesce(subcategory, '') || ' ' || coalesce(title, '')) ~ '(^|[^a-z])(underwear|panties|brief|thong|boxer|lingerie)([^a-z]|$)' THEN 'underwear'
    WHEN lower(coalesce(subcategory, '') || ' ' || coalesce(title, '')) ~ '(^|[^a-z])(sock|socks|tights|hosiery|stocking)([^a-z]|$)' THEN 'socks'
    WHEN category = 'top' THEN 'upper'
    WHEN category = 'bottom' THEN 'lower'
    WHEN category = 'dress' THEN 'dress'
    WHEN category = 'outerwear' THEN 'outerwear'
    WHEN category = 'shoes' THEN 'shoes'
    WHEN category IN ('bag', 'accessory') THEN 'accessory'
    WHEN category = 'activewear' AND lower(coalesce(subcategory, '') || ' ' || coalesce(title, '')) ~ '(legging|short|pant|jogger|tight)' THEN 'lower'
    WHEN category = 'activewear' THEN 'upper'
    ELSE 'accessory'
END
WHERE garment_slot IS NULL OR garment_slot = '' OR garment_slot = 'upper';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'wardrobe_items_garment_slot_check'
          AND conrelid = 'core.wardrobe_items'::regclass
    ) THEN
        ALTER TABLE core.wardrobe_items
            ADD CONSTRAINT wardrobe_items_garment_slot_check
            CHECK (garment_slot IN ('upper', 'lower', 'dress', 'outerwear', 'socks', 'shoes', 'underwear', 'bra', 'accessory'));
    END IF;
END
$$;

-- Expand source_type check cleanly to allow space_tile and routine_sync alongside existing values
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'wardrobe_items_source_type_check'
          AND conrelid = 'core.wardrobe_items'::regclass
    ) THEN
        ALTER TABLE core.wardrobe_items DROP CONSTRAINT wardrobe_items_source_type_check;
    END IF;
    ALTER TABLE core.wardrobe_items
        ADD CONSTRAINT wardrobe_items_source_type_check
        CHECK (source_type IN ('upload', 'camera', 'share', 'google_photos', 'shared_album', 'space_tile', 'routine_sync'));
END
$$;

CREATE INDEX IF NOT EXISTS idx_wardrobe_items_slot
    ON core.wardrobe_items(user_id, archived, garment_slot, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wardrobe_items_source_tile
    ON core.wardrobe_items(user_id, source_tile_id)
    WHERE source_tile_id IS NOT NULL;

-- Grants for core schema only (zero auth grants)
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA core TO closet_app, closet_worker;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA core TO closet_app, closet_worker;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_readonly') THEN
        GRANT SELECT ON ALL TABLES IN SCHEMA core TO closet_readonly;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_explorer') THEN
        GRANT SELECT ON ALL TABLES IN SCHEMA core TO closet_explorer;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_ro') THEN
        GRANT SELECT ON ALL TABLES IN SCHEMA core TO closet_ro;
    END IF;
END
$$;

-- migrate:down
DROP TABLE IF EXISTS core.explore_recommendations;
DROP TABLE IF EXISTS core.tryon_sessions;
DROP TABLE IF EXISTS core.tryon_avatars;
DROP TABLE IF EXISTS core.routine_runs;
DROP TABLE IF EXISTS core.ai_routines;
ALTER TABLE core.wardrobe_items
    DROP COLUMN IF EXISTS source_image_hash,
    DROP COLUMN IF EXISTS source_album_url,
    DROP COLUMN IF EXISTS source_tile_id,
    DROP COLUMN IF EXISTS garment_slot;
DROP TABLE IF EXISTS core.space_tiles;
