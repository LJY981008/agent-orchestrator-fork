-- +goose Up
-- The active-lineage queries ask, for every turn of an inherited branch, whether
-- it has a message or an activity at or before the fork point. Without an index
-- led by turn_id each of those lookups scanned the whole table, so reading a
-- long conversation took longer than the chat reconnect limit.
-- Some databases got (turn_id, sequence) indexes by hand first, named
-- idx_conversation_messages_turn and idx_conversation_activities_turn. Upstream
-- AO creates indexes under those two names without IF NOT EXISTS, so they are
-- dropped here and the indexes take names upstream does not use.
DROP INDEX IF EXISTS idx_conversation_messages_turn;
DROP INDEX IF EXISTS idx_conversation_activities_turn;
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn_sequence ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn_sequence ON conversation_activities(turn_id, sequence);

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_activities_turn_sequence;
DROP INDEX IF EXISTS idx_conversation_messages_turn_sequence;
