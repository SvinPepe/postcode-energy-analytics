-- Meters and tariffs refer to the resource catalog with their unit, so an archive
-- code such as WATER or m3 cannot be loaded beside the agreed water / м³.
-- ImportArchive fills resources before this runs; the insert only covers a
-- database whose catalog lacks the demo resource.
ALTER TABLE resources ADD CONSTRAINT resources_resource_unit_key UNIQUE (resource_id, unit);
INSERT INTO resources (resource_id, name, unit, unit_label, reading_step)
VALUES ('water', 'Холодная вода', 'м³', 'м³', 0.001)
ON CONFLICT DO NOTHING;
ALTER TABLE meters ADD CONSTRAINT meters_resource_unit_fkey
    FOREIGN KEY (resource_id, unit) REFERENCES resources (resource_id, unit);
ALTER TABLE tariffs ADD CONSTRAINT tariffs_resource_unit_fkey
    FOREIGN KEY (resource_id, unit) REFERENCES resources (resource_id, unit);
