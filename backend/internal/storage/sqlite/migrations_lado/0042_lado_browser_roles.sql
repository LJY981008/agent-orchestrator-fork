-- LADO fork: which execution workers of a project may open the isolated
-- browser (issue #193, domain.LadoBrowserRoles, docs/LJY-PRD/TDD.md 5.16).
--
-- A worker gets `ao lado browser` (#189) when its role has it and its
-- project leaves it on here. The column defaults leave it on for single, part
-- and integration workers, so existing rows and new rows keep what #189 did.
-- The read-only roles have no column: no setting turns the browser on for
-- them.

-- +goose Up
ALTER TABLE lado_project_settings
    ADD COLUMN browser_single INTEGER NOT NULL DEFAULT 1 CHECK (browser_single IN (0, 1));
ALTER TABLE lado_project_settings
    ADD COLUMN browser_part INTEGER NOT NULL DEFAULT 1 CHECK (browser_part IN (0, 1));
ALTER TABLE lado_project_settings
    ADD COLUMN browser_integration INTEGER NOT NULL DEFAULT 1 CHECK (browser_integration IN (0, 1));

-- +goose Down
ALTER TABLE lado_project_settings DROP COLUMN browser_integration;
ALTER TABLE lado_project_settings DROP COLUMN browser_part;
ALTER TABLE lado_project_settings DROP COLUMN browser_single;
