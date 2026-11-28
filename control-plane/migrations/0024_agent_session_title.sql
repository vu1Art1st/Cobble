PRAGMA user_version = 24;

-- An operator-visible title for a Session. The runtime owns status and identity;
-- the title is the one Session field an operator may edit.
ALTER TABLE agent_sessions ADD COLUMN title TEXT;

CREATE TRIGGER agent_sessions_title_bounded_on_insert
BEFORE INSERT ON agent_sessions
WHEN NEW.title IS NOT NULL
    AND (length(trim(NEW.title)) < 1 OR length(NEW.title) > 200)
BEGIN
    SELECT RAISE(ABORT, 'agent session title must be 1..200 characters');
END;

CREATE TRIGGER agent_sessions_title_bounded_on_update
BEFORE UPDATE OF title ON agent_sessions
WHEN NEW.title IS NOT NULL
    AND (length(trim(NEW.title)) < 1 OR length(NEW.title) > 200)
BEGIN
    SELECT RAISE(ABORT, 'agent session title must be 1..200 characters');
END;
