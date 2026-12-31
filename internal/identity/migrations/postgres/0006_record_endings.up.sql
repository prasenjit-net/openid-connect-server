-- When, by whom and why a record was revoked. Empty if that is not known.
ALTER TABLE authz_transactions ADD COLUMN ended jsonb NOT NULL DEFAULT '{}';
ALTER TABLE authorization_codes ADD COLUMN ended jsonb NOT NULL DEFAULT '{}';
ALTER TABLE access_tokens ADD COLUMN ended jsonb NOT NULL DEFAULT '{}';
ALTER TABLE refresh_families ADD COLUMN ended jsonb NOT NULL DEFAULT '{}';
ALTER TABLE consents ADD COLUMN ended jsonb NOT NULL DEFAULT '{}';
