-- LADO fork: how an AO automation runs in a project in LADO mode (issue #135,
-- domain.LadoAutomationAccess).
--
-- lado_automation_access holds one automation's access and its extra
-- allowances, a JSON list of {kind, value} (domain.LadoAutomationAllowance).
-- No row means read_only with no extra allowances, so automations that
-- existed before this migration run read-only.
--
-- lado_automation_launches records each read-only automation session's start
-- with the sha256 of the allowances it was given
-- (domain.LadoAutomationAllowancesSHA256). A later run continues a session
-- only while that sha256 matches the current allowances.
--
-- automation_id and session_id refer to AO's automations.id and sessions.id
-- without a FOREIGN KEY and neither table has a change trigger, like
-- lado_project_settings: upstream rebuilds and deletes its own rows.

-- +goose Up
CREATE TABLE lado_automation_access (
    automation_id TEXT PRIMARY KEY NOT NULL CHECK (automation_id <> ''),
    access        TEXT NOT NULL DEFAULT 'read_only' CHECK (access IN ('read_only', 'writes')),
    allowances    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(allowances) AND json_type(allowances) = 'array'),
    updated_at    TIMESTAMP NOT NULL
);

CREATE TABLE lado_automation_launches (
    session_id        TEXT PRIMARY KEY NOT NULL CHECK (session_id <> ''),
    automation_id     TEXT NOT NULL CHECK (automation_id <> ''),
    allowances_sha256 TEXT NOT NULL CHECK (length(allowances_sha256) = 64),
    launched_at       TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE lado_automation_launches;
DROP TABLE lado_automation_access;
