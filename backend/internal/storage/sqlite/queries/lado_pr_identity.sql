-- LADO fork: the active tracked PRs that share a provider number (issue
-- #175). resolve-comments takes only a number, and the same number can be
-- open in more than one repository; the service narrows these candidates by
-- the calling session and the review thread ids. Keep this file ASCII:
-- sqlc 1.31 cuts a query after a non-ASCII character.

-- name: LadoListActivePRsByNumber :many
SELECT * FROM pr
WHERE number = ? AND pr_state NOT IN ('merged', 'closed')
ORDER BY updated_at DESC, url;
