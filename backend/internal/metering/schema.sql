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
