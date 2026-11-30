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
CREATE TABLE IF NOT EXISTS regions (
    region_id text PRIMARY KEY,
    name text NOT NULL,
    climate_proxy text NOT NULL,
    timezone text NOT NULL
);
CREATE TABLE IF NOT EXISTS localities (
    city_id text PRIMARY KEY,
    region_id text NOT NULL REFERENCES regions,
    name text NOT NULL,
    latitude double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    UNIQUE (city_id, region_id),
    UNIQUE (region_id, name)
);
CREATE TABLE IF NOT EXISTS branch_types (
    type_id text PRIMARY KEY,
    name text NOT NULL
);
CREATE TABLE IF NOT EXISTS equipment_types (
    equipment_type text PRIMARY KEY,
    name text NOT NULL
);
CREATE TABLE IF NOT EXISTS resources (
    resource_id text PRIMARY KEY,
    name text NOT NULL,
    unit text NOT NULL,
    unit_label text NOT NULL,
    reading_step numeric NOT NULL CHECK (reading_step > 0)
);
CREATE TABLE IF NOT EXISTS registry_roles (
    role_id text PRIMARY KEY,
    name text NOT NULL
);
CREATE TABLE IF NOT EXISTS work_types (
    work_type text PRIMARY KEY,
    name text NOT NULL
);
CREATE TABLE IF NOT EXISTS custom_field_definitions (
    field_id text PRIMARY KEY,
    label text NOT NULL,
    value_type text NOT NULL CHECK (value_type IN ('text', 'number', 'date', 'boolean')),
    UNIQUE (field_id, value_type)
);
CREATE TABLE IF NOT EXISTS archive_users (
    external_id text PRIMARY KEY,
    user_id uuid NOT NULL UNIQUE REFERENCES actors(user_id),
    display_name text NOT NULL
);
CREATE TABLE IF NOT EXISTS actor_branch_access (
    user_id uuid NOT NULL REFERENCES archive_users(user_id),
    branch_id text NOT NULL REFERENCES branches,
    PRIMARY KEY (user_id, branch_id)
);
CREATE TABLE IF NOT EXISTS branch_details (
    branch_id text PRIMARY KEY REFERENCES branches,
    locality text NOT NULL,
    type_id text NOT NULL REFERENCES branch_types,
    address text NOT NULL,
    postal_code text,
    floors integer NOT NULL CHECK (floors > 0),
    staff_count integer NOT NULL CHECK (staff_count >= 0),
    timezone text NOT NULL,
    heating_type text NOT NULL,
    building_year integer NOT NULL CHECK (building_year > 0),
    employee_id text NOT NULL REFERENCES archive_users(external_id),
    manager_id text NOT NULL REFERENCES archive_users(external_id),
    photo_path text NOT NULL,
    photo_is_placeholder boolean NOT NULL
);
CREATE TABLE IF NOT EXISTS opening_hours (
    branch_id text NOT NULL REFERENCES branches,
    iso_weekday integer NOT NULL CHECK (iso_weekday BETWEEN 1 AND 7),
    opens_at time,
    closes_at time,
    PRIMARY KEY (branch_id, iso_weekday),
    CHECK ((opens_at IS NULL AND closes_at IS NULL)
        OR (opens_at IS NOT NULL AND closes_at IS NOT NULL AND opens_at < closes_at))
);
CREATE TABLE IF NOT EXISTS equipment (
    equipment_id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branches,
    equipment_type text NOT NULL REFERENCES equipment_types,
    label text NOT NULL,
    active boolean NOT NULL
);
CREATE TABLE IF NOT EXISTS custom_field_values (
    branch_id text NOT NULL REFERENCES branches,
    field_id text NOT NULL,
    value_type text NOT NULL,
    value jsonb NOT NULL,
    PRIMARY KEY (branch_id, field_id),
    FOREIGN KEY (field_id, value_type) REFERENCES custom_field_definitions (field_id, value_type),
    CHECK (jsonb_typeof(value) = CASE WHEN value_type IN ('text', 'date') THEN 'string' ELSE value_type END)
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
