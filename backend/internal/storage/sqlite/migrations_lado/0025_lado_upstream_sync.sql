-- LADO fork: a project's upstream, the repository it was forked from (issue
-- #136, domain.LadoUpstreamSync).
--
-- One row per project; no row means the defaults, with no upstream. An empty
-- remote turns the setting off. remote_url is the remote's URL when the
-- setting was saved, without credentials: the verification leaves upstream
-- commits out of commit_messages only while the remote still has it.
-- sync_task_id and sync_issue_ref are the sync task the periodic check
-- created last; they stay apart from the last_check_* columns, which every
-- check overwrites. A NULL last_check_at means no check ran yet. No change
-- trigger and no FOREIGN KEY, like the other LADO project settings.

-- +goose Up
CREATE TABLE lado_upstream_sync (
    project_id               TEXT PRIMARY KEY NOT NULL,
    remote                   TEXT NOT NULL DEFAULT '',
    remote_url               TEXT NOT NULL DEFAULT '',
    branch                   TEXT NOT NULL DEFAULT 'main' CHECK (branch <> ''),
    check_enabled            INTEGER NOT NULL DEFAULT 0 CHECK (check_enabled IN (0, 1)),
    interval_days            INTEGER NOT NULL DEFAULT 7 CHECK (interval_days BETWEEN 1 AND 30),
    commit_threshold         INTEGER NOT NULL DEFAULT 200 CHECK (commit_threshold BETWEEN 1 AND 100000),
    overlap_threshold        INTEGER NOT NULL DEFAULT 0 CHECK (overlap_threshold BETWEEN 0 AND 10000),
    sync_task_id             TEXT NOT NULL DEFAULT '',
    sync_issue_ref           TEXT NOT NULL DEFAULT '',
    last_check_at            TIMESTAMP,
    last_check_upstream_sha  TEXT NOT NULL DEFAULT '',
    last_check_base_sha      TEXT NOT NULL DEFAULT '',
    last_check_new_commits   INTEGER NOT NULL DEFAULT 0 CHECK (last_check_new_commits >= 0),
    last_check_overlap_files INTEGER NOT NULL DEFAULT 0 CHECK (last_check_overlap_files >= 0),
    last_check_outcome       TEXT NOT NULL DEFAULT '' CHECK (last_check_outcome IN
        ('', 'up_to_date', 'notified', 'issue_created', 'open_task', 'error')),
    last_check_error         TEXT NOT NULL DEFAULT '',
    updated_at               TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE lado_upstream_sync;
