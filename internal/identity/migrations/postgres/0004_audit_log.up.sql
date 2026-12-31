-- Names are snapshots and nothing references other tables, so entries outlive
-- the users and clients they describe.
CREATE TABLE audit_log (
    id          text COLLATE "C" PRIMARY KEY, -- starts with the time
    at          timestamptz NOT NULL,
    action      text NOT NULL,
    result      text NOT NULL,
    actor_kind  text NOT NULL,
    actor_id    text NOT NULL,
    actor_name  text NOT NULL,
    target_kind text NOT NULL,
    target_id   text NOT NULL,
    target_name text NOT NULL,
    detail      text NOT NULL,
    address     text NOT NULL,
    request_id  text NOT NULL
);
CREATE INDEX audit_log_at_idx ON audit_log (at);
