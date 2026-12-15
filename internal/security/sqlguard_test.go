package security

import (
	"errors"
	"testing"
)

func TestSQLGuard_ValidateReadOnlySelect(t *testing.T) {
	guard := NewSQLGuard()

	valid := []string{
		"SELECT id, status FROM orders WHERE created_at > now() - interval '1 day' LIMIT 50",
		"WITH recent AS (SELECT id, user_id FROM orders WHERE total > 100) SELECT u.id, count(r.id) FROM users u JOIN recent r ON r.user_id = u.id GROUP BY u.id",
		"SELECT id FROM orders UNION ALL SELECT id FROM archived_orders",
		"SELECT id, ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY created_at DESC) FROM orders",
	}

	for _, q := range valid {
		if err := guard.ValidateReadOnlySelect(q); err != nil {
			t.Errorf("expected valid query to pass, got %v for %q", err, q)
		}
	}

	invalid := []struct {
		name    string
		sql     string
		wantErr error
	}{
		{"empty", "   ", ErrEmptyQuery},
		{"multi_stmt", "SELECT 1; DROP TABLE users;", ErrMultipleStmts},
		{"insert", "INSERT INTO users (name) VALUES ('x')", ErrNonSelectStmt},
		{"update", "UPDATE users SET active = false", ErrNonSelectStmt},
		{"delete", "DELETE FROM users WHERE id = 1", ErrNonSelectStmt},
		{"drop", "DROP TABLE orders", ErrNonSelectStmt},
		{"mutating_cte", "WITH d AS (DELETE FROM orders RETURNING id) SELECT * FROM d", ErrMutatingCTE},
		{"select_into", "SELECT * INTO temp_users FROM users", ErrSelectInto},
		{"for_update", "SELECT * FROM orders WHERE id = 1 FOR UPDATE", ErrLockingClause},
		{"pg_sleep", "SELECT pg_sleep(5)", ErrForbiddenFunc},
		{"qualified_pg_sleep", "SELECT pg_catalog.pg_sleep(5)", ErrForbiddenFunc},
		{"values_pg_sleep", "VALUES (pg_sleep(5))", ErrForbiddenFunc},
		{"advisory_lock", "SELECT pg_advisory_lock(42)", ErrForbiddenFunc},
		{"nested_pg_read_file", "SELECT CASE WHEN 1=1 THEN pg_read_file('/etc/passwd') ELSE '' END", ErrForbiddenFunc},
		{"dblink", "SELECT * FROM dblink('dbname=mydb', 'SELECT 1') AS t(a int)", ErrForbiddenFunc},
		{"param_ref", "SELECT * FROM orders WHERE user_id = $1", ErrParameterizedQuery},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := guard.ValidateReadOnlySelect(tc.sql)
			if err == nil {
				t.Fatalf("expected error for %q, got nil", tc.sql)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected %v, got %v", tc.wantErr, err)
			}
		})
	}
}
