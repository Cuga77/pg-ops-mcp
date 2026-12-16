#!/bin/sh
# Two real PostgreSQL sessions. No HTTP, Go client or MCP calls.
set -eu
db=$(docker ps --filter label=pg-ops-mcp.lab=postgres --format '{{.ID}}')
if [ "$(printf '%s\n' "$db" | grep -c .)" -ne 1 ]; then
    echo "Нужен один запущенный стенд make demo." >&2
    exit 1
fi

# Start the second connection only once the first one owns the row.
docker exec -i "$db" psql -XqAt -U ops_load -d opsdb -v ON_ERROR_STOP=1 <<'SQL' | (
BEGIN;
SELECT pg_backend_pid() FROM orders WHERE id = 913 FOR UPDATE NOWAIT;
SELECT pg_sleep(40);
ROLLBACK;
SQL
    read -r holder
    echo "Процесс $holder удерживает заказ № 913 в течение 40 секунд."
    docker exec -i "$db" psql -XqAt -U ops_load -d opsdb -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
SET LOCAL lock_timeout = '50s';
SELECT pg_backend_pid() AS waiter \gset
\echo Процесс :waiter ждёт освобождения строки. Нажмите «Проверить через MCP».
SELECT id AS locked_order FROM orders WHERE id = 913 FOR UPDATE \gset
ROLLBACK;
\echo Обе транзакции завершены. Повторите проверку.
SQL
)
