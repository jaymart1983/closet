-- migrate:up
-- Password auth, email verification, WebAuthn discoverable passkeys, OTP challenges, and TOTP MFA.

ALTER TABLE auth.users
    ADD COLUMN IF NOT EXISTS password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE auth.users
    ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS auth.email_verification_tokens (
    token_hash TEXT PRIMARY KEY,
    code_hash TEXT NOT NULL,
    email TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    purpose TEXT NOT NULL CHECK (purpose IN ('register', 'reset')),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    attempts INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE auth.email_verification_tokens OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_auth_email_verification_email_purpose
    ON auth.email_verification_tokens (lower(email), purpose, created_at DESC);

CREATE TABLE IF NOT EXISTS auth.webauthn_credentials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    credential_id BYTEA NOT NULL UNIQUE,
    public_key BYTEA NOT NULL,
    attestation_type TEXT NOT NULL DEFAULT 'none',
    aaguid BYTEA NOT NULL DEFAULT ''::bytea,
    sign_count BIGINT NOT NULL DEFAULT 0,
    transports TEXT[] NOT NULL DEFAULT '{}'::text[],
    backup_eligible BOOLEAN NOT NULL DEFAULT FALSE,
    backup_state BOOLEAN NOT NULL DEFAULT FALSE,
    label TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ
);
ALTER TABLE auth.webauthn_credentials OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_auth_webauthn_credentials_user_id
    ON auth.webauthn_credentials (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS auth.webauthn_challenges (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    challenge TEXT NOT NULL UNIQUE,
    purpose TEXT NOT NULL CHECK (purpose IN ('register', 'login')),
    user_id UUID REFERENCES auth.users(id) ON DELETE CASCADE,
    session_data JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ
);
ALTER TABLE auth.webauthn_challenges OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_auth_webauthn_challenges_expires_at
    ON auth.webauthn_challenges (expires_at);

CREATE TABLE IF NOT EXISTS auth.otp_challenges (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel TEXT NOT NULL CHECK (channel IN ('email', 'sms', 'invite')),
    target TEXT NOT NULL,
    user_id UUID REFERENCES auth.users(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    link_token_hash TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE auth.otp_challenges OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_auth_otp_challenges_channel_target
    ON auth.otp_challenges (channel, lower(target), created_at DESC);
CREATE INDEX IF NOT EXISTS idx_auth_otp_challenges_link_token_hash
    ON auth.otp_challenges (link_token_hash)
    WHERE link_token_hash <> '';

CREATE TABLE IF NOT EXISTS auth.totp_factors (
    user_id UUID PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    secret_encrypted TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    verified_at TIMESTAMPTZ,
    last_used_step BIGINT NOT NULL DEFAULT -1
);
ALTER TABLE auth.totp_factors OWNER TO closet_owner;

CREATE TABLE IF NOT EXISTS auth.totp_recovery_codes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES auth.users(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    used_at TIMESTAMPTZ
);
ALTER TABLE auth.totp_recovery_codes OWNER TO closet_owner;
CREATE INDEX IF NOT EXISTS idx_auth_totp_recovery_codes_user_id
    ON auth.totp_recovery_codes (user_id)
    WHERE used_at IS NULL;

REVOKE ALL ON ALL TABLES IN SCHEMA auth FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA auth TO closet_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA auth TO closet_app;

-- migrate:down
DROP TABLE IF EXISTS auth.totp_recovery_codes;
DROP TABLE IF EXISTS auth.totp_factors;
DROP TABLE IF EXISTS auth.otp_challenges;
DROP TABLE IF EXISTS auth.webauthn_challenges;
DROP TABLE IF EXISTS auth.webauthn_credentials;
DROP TABLE IF EXISTS auth.email_verification_tokens;
ALTER TABLE auth.users
    DROP COLUMN IF EXISTS email_verified_at,
    DROP COLUMN IF EXISTS password_hash;
