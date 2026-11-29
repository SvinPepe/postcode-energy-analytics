ALTER TABLE actors ADD COLUMN branch_access_overridden boolean NOT NULL DEFAULT false;

ALTER TABLE actor_branch_access
    DROP CONSTRAINT actor_branch_access_user_id_fkey,
    ADD CONSTRAINT actor_branch_access_user_id_fkey FOREIGN KEY (user_id) REFERENCES actors(user_id);

-- The archive keeps the fields and external IDs with which it was imported.
-- Cards created in the app can start with only the details the admin enters.
ALTER TABLE branch_details
    ALTER COLUMN locality DROP NOT NULL,
    ALTER COLUMN type_id DROP NOT NULL,
    ALTER COLUMN address DROP NOT NULL,
    ALTER COLUMN floors DROP NOT NULL,
    ALTER COLUMN staff_count DROP NOT NULL,
    ALTER COLUMN timezone DROP NOT NULL,
    ALTER COLUMN heating_type DROP NOT NULL,
    ALTER COLUMN building_year DROP NOT NULL,
    ALTER COLUMN employee_id DROP NOT NULL,
    ALTER COLUMN manager_id DROP NOT NULL,
    ALTER COLUMN photo_path DROP NOT NULL,
    ALTER COLUMN photo_is_placeholder SET DEFAULT false,
    ADD COLUMN employee_user_id uuid REFERENCES actors(user_id),
    ADD COLUMN manager_user_id uuid REFERENCES actors(user_id);
