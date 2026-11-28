DROP TRIGGER IF EXISTS agent_sessions_title_bounded_on_update;
DROP TRIGGER IF EXISTS agent_sessions_title_bounded_on_insert;
ALTER TABLE agent_sessions DROP COLUMN title;
