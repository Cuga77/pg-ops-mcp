package security

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type RegexRedactor struct {
	rules []redactionRule
}

type redactionRule struct {
	re          *regexp.Regexp
	replacement string
}

func NewRegexRedactor() *RegexRedactor {
	return &RegexRedactor{
		rules: []redactionRule{
			// Bearer / JWT tokens
			{
				re:          regexp.MustCompile(`(?i)\b((?:basic|bearer)\s+)[a-z0-9\-._~+/]+=*`),
				replacement: `${1}[REDACTED_TOKEN]`,
			},
			{
				re:          regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
				replacement: `[REDACTED_JWT]`,
			},
			// Authorization header / JSON field without Bearer prefix
			{
				re:          regexp.MustCompile(`(?i)("?authorization"?\s*:\s*)"[^"]*"`),
				replacement: `${1}"[REDACTED]"`,
			},
			{
				re:          regexp.MustCompile(`(?i)(\\"authorization\\"\s*:\s*)\\"[^"]*\\"`),
				replacement: `${1}\"[REDACTED]\"`,
			},
			{
				re:          regexp.MustCompile(`(?i)\b(authorization\s*:\s*)[^\s,;'"}\]]+`),
				replacement: `${1}[REDACTED]`,
			},
			// Email addresses
			{
				re:          regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`),
				replacement: `[REDACTED_EMAIL]`,
			},
			// Password / secret / token / private_key key-value assignments (including compound names like access_token, client_secret, db_password)
			{
				re:          regexp.MustCompile(`(?i)\b([a-z0-9_]*(?:password|passwd|secret|api_key|private_key|token)"?)(\s*(?:=|:)\s*)'(?:''|[^'])*'`),
				replacement: `${1}${2}'[REDACTED]'`,
			},
			{
				re:          regexp.MustCompile(`(?i)(\\"[a-z0-9_]*(?:password|passwd|secret|api_key|private_key|token)\\"\s*:\s*)\\"[^"]*\\"`),
				replacement: `${1}\"[REDACTED]\"`,
			},
			{
				re:          regexp.MustCompile(`(?i)("[a-z0-9_]*(?:password|passwd|secret|api_key|private_key|token)"\s*:\s*)"[^"]*"`),
				replacement: `${1}"[REDACTED]"`,
			},
			{
				re:          regexp.MustCompile(`(?i)\b([a-z0-9_]*(?:password|passwd|secret|api_key|private_key|token))(\s*(?:=|:)\s*)"[^"]*"`),
				replacement: `${1}${2}"[REDACTED]"`,
			},
			// Phone numbers: require explicit '+' prefix or separators/parentheses to avoid matching Unix timestamps or numeric IDs
			{
				re:          regexp.MustCompile(`(?:\+\d{1,3}[\s\-]?(?:\(\d{3}\)|\d{3})[\s\-]?\d{3}[\s\-]?\d{2}[\s\-]?\d{2}|\(\d{3}\)[\s\-]?\d{3}[\s\-]?\d{2}[\s\-]?\d{2}|\b\d{3}[\s\-]\d{3}[\s\-]\d{2}[\s\-]\d{2})\b`),
				replacement: `[REDACTED_PHONE]`,
			},
			// Credit card-like 16-digit sequences
			{
				re:          regexp.MustCompile(`\b(?:\d{4}[\s\-]?){3}\d{4}\b`),
				replacement: `[REDACTED_CARD]`,
			},
		},
	}
}

func (r *RegexRedactor) redactText(input string) string {
	out := input
	for _, rule := range r.rules {
		out = rule.re.ReplaceAllString(out, rule.replacement)
	}
	return out
}

func (r *RegexRedactor) Redact(input string) string {
	if s := strings.TrimSpace(input); strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		clean, err := r.RedactJSON(input)
		if err != nil {
			return "[REDACTED]"
		}
		return clean
	}
	return r.redactText(input)
}

// Hide all SQL string literals and comments, including ones unrelated to
// recognizable key names. A truncated or ambiguous token hides the whole field.
func (r *RegexRedactor) redactSQL(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		token, rest, k := nextToken(s)
		switch k {
		case invalid:
			return "[REDACTED]"
		case comment:
			b.WriteByte(' ')
		case literal:
			if strings.Contains(token, "\\") {
				return "[REDACTED]"
			}
			b.WriteString("'[REDACTED]'")
		default:
			b.WriteString(token)
		}
		s = rest
	}
	return r.redactText(b.String())
}

var secretKey = regexp.MustCompile(`(?i)(authorization|password|passwd|secret|api_key|private_key|token)$`)

func (r *RegexRedactor) clean(v any, sql bool) any {
	switch value := v.(type) {
	case map[string]any:
		for key, child := range value {
			if secretKey.MatchString(key) {
				value[key] = "[REDACTED]"
				continue
			}
			switch key {
			case "query", "blocked_query", "blocking_query", "Filter", "Index Cond", "Recheck Cond", "Join Filter", "Hash Cond", "Merge Cond", "Sort Key", "Group Key", "Output", "One-Time Filter", "TID Cond", "Run Condition", "Cache Key", "Presorted Key", "Function Call", "Order By", "Conflict Filter":
				value[key] = r.clean(child, true)
			default:
				value[key] = r.clean(child, sql)
			}
		}
	case []any:
		for i, child := range value {
			value[i] = r.clean(child, sql)
		}
	case string:
		if sql || strings.Contains(value, "'") {
			return r.redactSQL(value)
		}
		return r.redactText(value)
	}
	return v
}

// Preserve numeric precision, even for plan estimates larger than 2^53.
func (r *RegexRedactor) RedactJSON(input string) (string, error) {
	if !json.Valid([]byte(input)) {
		return "", errors.New("invalid diagnostic JSON")
	}
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return "", err
	}
	out, err := json.Marshal(r.clean(value, false))
	return string(out), err
}
