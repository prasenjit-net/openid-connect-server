ALTER TABLE consents DROP COLUMN IF EXISTS ended;
ALTER TABLE refresh_families DROP COLUMN IF EXISTS ended;
ALTER TABLE access_tokens DROP COLUMN IF EXISTS ended;
ALTER TABLE authorization_codes DROP COLUMN IF EXISTS ended;
ALTER TABLE authz_transactions DROP COLUMN IF EXISTS ended;
