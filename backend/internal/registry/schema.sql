CREATE TABLE IF NOT EXISTS branches (
    branch_id text PRIMARY KEY,
    name text NOT NULL,
    region_id text NOT NULL,
    area_m2 numeric NOT NULL CHECK (area_m2 > 0),
    consumer_category text NOT NULL DEFAULT 'Прочие потребители',
    includes_vat boolean NOT NULL DEFAULT false
);
ALTER TABLE branches ADD COLUMN IF NOT EXISTS consumer_category text NOT NULL DEFAULT 'Прочие потребители';
ALTER TABLE branches ADD COLUMN IF NOT EXISTS includes_vat boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS actors (
    user_id uuid PRIMARY KEY REFERENCES public.users(id),
    role text NOT NULL,
    branch_id text REFERENCES branches,
    region_id text
);
CREATE TABLE IF NOT EXISTS branch_photos (
    photo_id uuid PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branches,
    storage_key text NOT NULL,
    filename text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
