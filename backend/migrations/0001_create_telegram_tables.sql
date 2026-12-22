-- 0001_create_telegram_tables.sql
-- Run with search_path = plugin_data_com_paca_telegram, public.

-- Singleton row: the one Telegram bot this Paca instance sends through.
CREATE TABLE IF NOT EXISTS telegram_bot (
    id            BOOLEAN     PRIMARY KEY DEFAULT TRUE CHECK (id),
    -- AES-256-GCM, hex(nonce || ciphertext+tag). Empty = no bot configured.
    token_enc     TEXT        NOT NULL DEFAULT '',
    -- Kept when the token is removed, so adding the same bot back keeps
    -- everyone connected.
    bot_id        TEXT        NOT NULL DEFAULT '',
    username      TEXT        NOT NULL DEFAULT '',
    -- The next getUpdates offset: everything before it has been processed.
    update_offset BIGINT      NOT NULL DEFAULT 0,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO telegram_bot (id) VALUES (TRUE) ON CONFLICT (id) DO NOTHING;

-- The chat each user connected, and what they want to receive there.
CREATE TABLE IF NOT EXISTS telegram_links (
    user_id    UUID        PRIMARY KEY,
    chat_id    TEXT        NOT NULL,
    chat_name  TEXT        NOT NULL DEFAULT '',
    events     JSONB       NOT NULL DEFAULT '[]',
    -- Why the last message could not be delivered; empty when it was.
    last_error TEXT        NOT NULL DEFAULT '',
    linked_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- One-time codes that prove a Telegram chat belongs to a Paca user.
CREATE TABLE IF NOT EXISTS telegram_link_codes (
    user_id    UUID   PRIMARY KEY,
    code       TEXT   NOT NULL UNIQUE,
    -- Unix seconds.
    expires_at BIGINT NOT NULL
);
