package security

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const MaxSQLBytes = 16 << 10

var (
	ErrEmptyQuery         = errors.New("empty SQL")
	ErrMultipleStmts      = errors.New("expected a single statement")
	ErrNonSelectStmt      = errors.New("only SELECT queries are supported")
	ErrMutatingCTE        = errors.New("mutating CTE is not allowed")
	ErrSelectInto         = errors.New("SELECT INTO is not allowed")
	ErrLockingClause      = errors.New("locking clauses are not allowed")
	ErrForbiddenFunc      = errors.New("unsupported function")
	ErrParameterizedQuery = errors.New("use literal values instead of placeholders")
	ErrUnsupportedSQL     = errors.New("unsupported SQL syntax or size")
)

type SQLGuard struct{}

func NewSQLGuard() *SQLGuard { return &SQLGuard{} }

// This is a conservative lexical policy, not a PostgreSQL parser. PostgreSQL
// parses one extended-protocol statement under a dedicated read-only role.
func (*SQLGuard) ValidateReadOnlySelect(sql string) error {
	if len(sql) > MaxSQLBytes || !utf8.ValidString(sql) || strings.ContainsRune(sql, 0) {
		return ErrUnsupportedSQL
	}
	var tokens []string
	for len(sql) > 0 {
		part, rest, kind := nextToken(sql)
		sql = rest
		switch kind {
		case space, comment:
			continue
		case literal:
			if part[0] == '$' || strings.Contains(part, "\\") {
				return ErrUnsupportedSQL
			}
			part = "'"
		case quoted:
			part = `"`
		case invalid:
			return ErrUnsupportedSQL
		case symbol:
			if part == "$" {
				return ErrParameterizedQuery
			}
			if !strings.Contains("(),;.[]+-*/%<>=!|:", part) {
				return ErrUnsupportedSQL
			}
		case word:
			part = strings.ToLower(part)
		}
		if len(tokens) > 0 && tokens[len(tokens)-1] == ";" {
			return ErrMultipleStmts
		}
		tokens = append(tokens, part)
	}
	n := len(tokens)
	if n == 0 {
		return ErrEmptyQuery
	}
	if tokens[n-1] == ";" {
		tokens = tokens[:n-1]
		n--
	}
	if n == 0 {
		return ErrEmptyQuery
	}
	if tokens[0] != "select" && tokens[0] != "with" && tokens[0] != "values" {
		return ErrNonSelectStmt
	}
	depth := 0
	seenSelect := false
	for i := 0; i < n; i++ {
		t := tokens[i]
		switch t {
		case "select":
			if depth == 0 {
				seenSelect = true
			}
		case "insert", "delete", "update", "merge":
			if tokens[0] == "with" && depth > 0 {
				return ErrMutatingCTE
			}
			return ErrNonSelectStmt
		case "into":
			return ErrSelectInto
		case "for":
			return ErrLockingClause
		case "operator", "uescape", "call", "copy", "execute", "create", "drop", "alter", "do", "set", "reset", "prepare", "table", "truncate", "grant", "revoke", "lock", "vacuum", "analyze":
			return ErrUnsupportedSQL
		case "(":
			depth++
			if depth > 64 {
				return ErrUnsupportedSQL
			}
			if i > 0 {
				name := tokens[i-1]
				if name == `"` {
					return ErrForbiddenFunc
				}
				if isLetter(name[0]) {
					if i >= 2 && tokens[i-2] == "." && (i < 3 || tokens[i-3] != "pg_catalog" || (i >= 4 && tokens[i-4] == ".")) {
						return ErrForbiddenFunc
					}
					if !allowedCall(name) {
						return ErrForbiddenFunc
					}
				}
			}
		case ")":
			depth--
			if depth < 0 {
				return ErrUnsupportedSQL
			}
		case ":":
			if i+2 >= n || tokens[i+1] != ":" || !builtinType(tokens[i+2]) || (i+3 < n && tokens[i+3] == ".") {
				return ErrUnsupportedSQL
			}
			i++
		}
	}
	if depth != 0 || n < 2 {
		return ErrUnsupportedSQL
	}
	if !seenSelect {
		return ErrNonSelectStmt
	}
	return nil
}

func builtinType(s string) bool {
	switch s {
	case "text", "varchar", "integer", "int", "int2", "int4", "int8", "bigint", "numeric", "float4", "float8", "date", "timestamp", "timestamptz", "interval", "boolean", "bool", "uuid", "json", "jsonb":
		return true
	}
	return false
}

func allowedCall(s string) bool {
	switch s {
	// SQL syntax followed by a parenthesized expression.
	case "select", "as", "from", "in", "exists", "where", "and", "or", "not", "over", "partition", "filter", "by", "having", "on", "values", "join", "when", "then", "else", "distinct", "union", "all", "materialized", "lateral", "any", "some", "array", "row", "grouping", "within":
		return true
	case "count", "sum", "min", "max", "avg", "coalesce", "nullif", "greatest", "least", "round", "floor", "ceil", "abs", "lower", "upper", "length", "trim", "substring", "concat", "now", "date_trunc", "date_part", "extract", "row_number", "rank", "dense_rank", "lag", "lead", "first_value", "last_value", "array_agg", "string_agg", "json_agg", "jsonb_agg", "generate_series", "unnest", "bool_and", "bool_or":
		return true
	}
	return false
}
