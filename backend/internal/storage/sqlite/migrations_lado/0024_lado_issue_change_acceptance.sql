-- LADO fork: the issue snapshot a developer accepted when approving a plan
-- whose issue changed after the plan was made (issue #134,
-- domain.LadoPlanApproval.AcceptedIssueSHA256).
--
-- '' means the approval accepted no change: the dispatch compares the issue
-- with the revision's pinned snapshot. Otherwise the column holds the sha256
-- of the issue snapshot the developer saw and chose to ignore, and the
-- dispatch compares with it instead. No CHECK: the task service checks the
-- form, and other tables refer to lado_plan_approvals, so the Down step drops
-- the column rather than rebuilding the table.

-- +goose Up
ALTER TABLE lado_plan_approvals ADD COLUMN accepted_issue_snapshot_sha256 TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE lado_plan_approvals DROP COLUMN accepted_issue_snapshot_sha256;
