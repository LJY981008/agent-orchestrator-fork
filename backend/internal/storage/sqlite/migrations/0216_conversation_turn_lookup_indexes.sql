-- +goose Up
-- The active-lineage queries ask, for every turn of an inherited branch, whether
-- it has a message or an activity at or before the fork point. Without an index
-- led by turn_id each of those lookups scanned the whole table, so reading a
-- long conversation took longer than the chat reconnect limit.
-- IF NOT EXISTS: some databases got these same indexes by hand first.
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn ON conversation_activities(turn_id, sequence);

-- +goose Down
DROP INDEX IF EXISTS idx_conversation_activities_turn;
DROP INDEX IF EXISTS idx_conversation_messages_turn;
