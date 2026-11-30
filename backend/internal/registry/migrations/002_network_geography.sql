ALTER TABLE branches
    ADD COLUMN city_id text,
    ADD COLUMN latitude double precision,
    ADD COLUMN longitude double precision,
    ADD COLUMN data_source text NOT NULL DEFAULT '',
    ADD CONSTRAINT branch_locality FOREIGN KEY (city_id, region_id) REFERENCES localities(city_id, region_id),
    ADD CONSTRAINT branch_coordinates CHECK (
        (latitude IS NULL AND longitude IS NULL) OR
        (latitude IS NOT NULL AND longitude IS NOT NULL AND latitude BETWEEN -90 AND 90 AND longitude BETWEEN -180 AND 180)
    );
CREATE INDEX branches_locality ON branches(region_id, city_id);

ALTER TABLE actors
    ADD COLUMN city_id text,
    ADD CONSTRAINT actor_locality FOREIGN KEY (city_id, region_id) REFERENCES localities(city_id, region_id),
    ADD CONSTRAINT city_manager_locality CHECK (role <> 'city_manager' OR (city_id IS NOT NULL AND region_id IS NOT NULL));
