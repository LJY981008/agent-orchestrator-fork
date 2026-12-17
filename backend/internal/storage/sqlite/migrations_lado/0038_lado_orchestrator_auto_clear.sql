-- LADO fork: the orchestrator chat's auto clear (issue #186,
-- domain.LadoOrchestratorAutoClear, docs/LJY-PRD/TDD.md "Orchestrator auto
-- clear").
--
-- When a human sends a message to the project's orchestrator chat after it
-- has been idle for longer than orchestrator_auto_clear_idle_minutes and its
-- context is larger than orchestrator_auto_clear_context_tokens, the chat
-- service writes the project memo, clears the conversation and sends the
-- message as the first message of the new conversation. The column defaults
-- turn it on with 60 minutes and 80,000 tokens, so existing rows and new
-- rows both have it on.

-- +goose Up
ALTER TABLE lado_project_settings
    ADD COLUMN orchestrator_auto_clear INTEGER NOT NULL DEFAULT 1 CHECK (orchestrator_auto_clear IN (0, 1));
ALTER TABLE lado_project_settings
    ADD COLUMN orchestrator_auto_clear_idle_minutes INTEGER NOT NULL DEFAULT 60 CHECK (orchestrator_auto_clear_idle_minutes BETWEEN 5 AND 1440);
ALTER TABLE lado_project_settings
    ADD COLUMN orchestrator_auto_clear_context_tokens INTEGER NOT NULL DEFAULT 80000 CHECK (orchestrator_auto_clear_context_tokens BETWEEN 10000 AND 2000000);

-- +goose Down
ALTER TABLE lado_project_settings DROP COLUMN orchestrator_auto_clear_context_tokens;
ALTER TABLE lado_project_settings DROP COLUMN orchestrator_auto_clear_idle_minutes;
ALTER TABLE lado_project_settings DROP COLUMN orchestrator_auto_clear;
