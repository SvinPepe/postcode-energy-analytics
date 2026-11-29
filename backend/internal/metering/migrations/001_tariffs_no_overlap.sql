-- Tariffs of one region, resource, unit, consumer category and VAT flag must not
-- overlap: an overlap leaves the month without a single rate and hides its cost.
CREATE EXTENSION IF NOT EXISTS btree_gist;
ALTER TABLE tariffs ADD CONSTRAINT tariffs_no_overlap EXCLUDE USING gist (
    region_id WITH =,
    resource_id WITH =,
    unit WITH =,
    consumer_category WITH =,
    includes_vat WITH =,
    daterange(valid_from, valid_until) WITH &&
);
