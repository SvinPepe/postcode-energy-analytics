CREATE TABLE IF NOT EXISTS monthly_attendance (
    branch_id text NOT NULL REFERENCES branches,
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    open_days integer CHECK (open_days BETWEEN 0 AND 31),
    open_hours integer CHECK (open_hours >= 0),
    visitors bigint CHECK (visitors >= 0),
    context text NOT NULL DEFAULT '',
    source text NOT NULL,
    PRIMARY KEY (branch_id,period)
);
CREATE INDEX IF NOT EXISTS monthly_attendance_period ON monthly_attendance(period);

-- Region 77 is a separate demonstration area without an archive regions row.
-- Weather is exposed only for regions of branches the caller can access.
CREATE TABLE IF NOT EXISTS monthly_weather (
    region_id text NOT NULL,
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    station_proxy text NOT NULL,
    normal_temperature_c numeric,
    mean_temperature_c numeric,
    hdd18 numeric CHECK (hdd18 >= 0),
    cdd22 numeric CHECK (cdd22 >= 0),
    source text NOT NULL,
    PRIMARY KEY (region_id,period)
);

CREATE TABLE IF NOT EXISTS llm_daily_usage (
    day date PRIMARY KEY,
    attempts integer NOT NULL CHECK (attempts > 0)
);
