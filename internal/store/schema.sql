CREATE TABLE IF NOT EXISTS accounts (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    email            TEXT NOT NULL UNIQUE,
    host             TEXT NOT NULL,
    port             INTEGER NOT NULL,
    security         TEXT NOT NULL,
    username         TEXT NOT NULL,
    provider_id      TEXT NOT NULL DEFAULT '',
    password_sealed  BLOB,
    color_index      INTEGER NOT NULL DEFAULT 0,
    auth_failures    INTEGER NOT NULL DEFAULT 0,
    last_error_short TEXT NOT NULL DEFAULT '',
    last_error_full  TEXT NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS folders (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id    INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL,
    name          TEXT NOT NULL,
    uid_validity  INTEGER NOT NULL DEFAULT 0,
    bootstrapped  INTEGER NOT NULL DEFAULT 0,
    UNIQUE (account_id, kind)
);

CREATE TABLE IF NOT EXISTS messages (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id  INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    folder_id   INTEGER NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
    uid         INTEGER NOT NULL,
    from_name   TEXT NOT NULL DEFAULT '',
    from_addr   TEXT NOT NULL DEFAULT '',
    subject     TEXT NOT NULL DEFAULT '',
    date        INTEGER NOT NULL,
    read        INTEGER NOT NULL DEFAULT 0,
    junk        INTEGER NOT NULL DEFAULT 0,
    UNIQUE (folder_id, uid)
);
CREATE INDEX IF NOT EXISTS messages_date ON messages(date DESC, id DESC);
CREATE INDEX IF NOT EXISTS messages_account ON messages(account_id, date DESC, id DESC);

CREATE TABLE IF NOT EXISTS bodies (
    message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    raw        BLOB NOT NULL
);

CREATE TABLE IF NOT EXISTS autoconfig_cache (
    domain      TEXT PRIMARY KEY,
    host        TEXT NOT NULL,
    port        INTEGER NOT NULL,
    security    TEXT NOT NULL,
    username    TEXT NOT NULL,
    source      TEXT NOT NULL,
    provider_id TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS allowed_images (
    sender TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value BLOB NOT NULL
);
