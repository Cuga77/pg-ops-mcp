\set ON_ERROR_STOP on
\getenv diagnostic_password DIAGNOSTIC_PASSWORD
\getenv load_password LOAD_PASSWORD
CREATE ROLE ops_reader LOGIN PASSWORD :'diagnostic_password';
CREATE ROLE ops_load LOGIN PASSWORD :'load_password';
ALTER ROLE ops_reader SET default_transaction_read_only = on;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE TEMP ON DATABASE opsdb FROM PUBLIC;
GRANT pg_read_all_stats TO ops_reader;

CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

CREATE TABLE IF NOT EXISTS users (
    id BIGSERIAL PRIMARY KEY,
    email TEXT NOT NULL,
    tier TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS orders (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    status TEXT NOT NULL,
    amount_cents INT NOT NULL,
    payload TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Намеренно не создаём индекс на orders(user_id, status, created_at),
-- чтобы генерировать заметные Seq Scan в EXPLAIN и pg_stat_statements.
INSERT INTO users (email, tier)
SELECT
    'user_' || g || '@example.com',
    CASE WHEN g % 5 = 0 THEN 'pro' ELSE 'free' END
FROM generate_series(1, 5000) AS g;

INSERT INTO orders (user_id, status, amount_cents, payload)
SELECT
    (g % 5000) + 1,
    CASE WHEN g % 4 = 0 THEN 'failed' WHEN g % 3 = 0 THEN 'pending' ELSE 'paid' END,
    (g % 10000) + 100,
    repeat('x', 120)
FROM generate_series(1, 50000) AS g;

GRANT SELECT ON users, orders TO ops_reader, ops_load;
GRANT UPDATE (status) ON orders TO ops_load;
