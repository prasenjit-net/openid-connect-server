-- The browser session that an entry is about, or in which it happened.
ALTER TABLE audit_log ADD COLUMN session_id text NOT NULL DEFAULT '';
-- The IP address from which the browser was last seen.
ALTER TABLE sessions ADD COLUMN address text NOT NULL DEFAULT '';
