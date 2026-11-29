CREATE TABLE IF NOT EXISTS meters (
    meter_id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branches,
    resource_id text NOT NULL,
    unit text NOT NULL
);
CREATE TABLE IF NOT EXISTS readings (
    meter_id text REFERENCES meters,
    reading_date date NOT NULL,
    value numeric NOT NULL CHECK (value >= 0),
    PRIMARY KEY (meter_id, reading_date)
);
CREATE TABLE IF NOT EXISTS meter_events (
    meter_id text NOT NULL,
    event_date date NOT NULL,
    kind text NOT NULL CHECK (kind IN ('replacement', 'reset')),
    previous_final numeric NOT NULL CHECK (previous_final >= 0),
    recorded_by uuid,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (meter_id, event_date),
    FOREIGN KEY (meter_id, event_date) REFERENCES readings(meter_id, reading_date) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS tariffs (
    tariff_id text PRIMARY KEY,
    region_id text NOT NULL,
    resource_id text NOT NULL,
    unit text NOT NULL,
    consumer_category text NOT NULL,
    includes_vat boolean NOT NULL,
    valid_from date NOT NULL,
    valid_until date NOT NULL CHECK (valid_until > valid_from),
    rate numeric NOT NULL CHECK (rate >= 0),
    source text NOT NULL
);
CREATE TABLE IF NOT EXISTS reading_revisions (
    revision_id bigserial PRIMARY KEY,
    meter_id text NOT NULL REFERENCES meters,
    reading_date date NOT NULL,
    old_value numeric,
    new_value numeric NOT NULL,
    changed_by uuid,
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS monthly_usage (
    branch_id text NOT NULL REFERENCES branches,
    resource_id text NOT NULL,
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    unit text NOT NULL,
    quantity numeric,
    cost_rub numeric,
    coverage text NOT NULL,
    cost_status text NOT NULL,
    calculation_id text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, resource_id, period)
);
CREATE INDEX IF NOT EXISTS monthly_usage_period ON monthly_usage (resource_id, period);
