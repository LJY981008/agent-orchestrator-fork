-- +goose Up

-- LADO fork (issue #130): the fork's migration 0216 added
-- idx_conversation_messages_turn_sequence and
-- idx_conversation_activities_turn_sequence, (turn_id, sequence) indexes for
-- the per-turn lineage lookups of a long conversation. Upstream AO answers the
-- same lookups with its partial (turn_id, conversation_id, sequence) _turn_lineage
-- indexes (20261128072745042), and every query that turnQueryPlans in
-- store/conversation_query_plan_test.go checks searches those. So the fork's
-- two indexes only cost writes, and they go.
--
-- Upstream also burns version 216, so the 0216 file no longer ships. A database
-- that ran it still has its history row; it goes too, so goose's history never
-- names a migration no file ships. The row is the fork's only while the fork's
-- index exists: any other build that recorded 216 left no such index.
DELETE FROM goose_db_version
WHERE version_id = 216
  AND EXISTS (
    SELECT 1 FROM sqlite_master
    WHERE type = 'index' AND name = 'idx_conversation_messages_turn_sequence'
  );
DROP INDEX IF EXISTS idx_conversation_messages_turn_sequence;
DROP INDEX IF EXISTS idx_conversation_activities_turn_sequence;

-- +goose Down
-- The 216 history row is not restored: no file ships under that number.
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn_sequence ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn_sequence ON conversation_activities(turn_id, sequence);
