PRAGMA user_version = 25;

-- Cancellation is requested, never declared: a concurrent cancel request marks
-- the turn and interrupts the runtime, and the coordinator that owns the turn
-- writes its terminal state. Two writers cannot disagree about one outcome.
ALTER TABLE workbench_turns ADD COLUMN cancel_requested_at TEXT;
