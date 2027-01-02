CREATE TABLE email_verifications (
    hash       text PRIMARY KEY,
    user_id    text NOT NULL,
    email      text NOT NULL, -- the address the link was sent to
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX email_verifications_user_idx ON email_verifications (user_id);
CREATE INDEX email_verifications_expires_at_idx ON email_verifications (expires_at);
