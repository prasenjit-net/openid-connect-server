-- API resources that administrators manage. Those in the configuration file are not here.
CREATE TABLE oauth_resources (
    id          text PRIMARY KEY,
    audience    text NOT NULL UNIQUE,
    scopes      text[] NOT NULL,
    enabled     boolean NOT NULL,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL
);
