CREATE TABLE pending_registrations (
    hash          text PRIMARY KEY,
    name          text NOT NULL,
    email         text NOT NULL, -- lowercased by the service layer
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL
);
CREATE INDEX pending_registrations_email_idx ON pending_registrations (email);
CREATE INDEX pending_registrations_expires_at_idx ON pending_registrations (expires_at);
