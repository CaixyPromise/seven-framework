package governance

import (
	"regexp"
	"strings"
	"testing"
)

var (
	ddlTokens            = regexp.MustCompile(`(?s)'(?:''|\\.|[^'\\])*'|/\*.*?\*/|--[^\r\n]*`)
	postgresTableComment = regexp.MustCompile(`(?i)^COMMENT\s+ON\s+TABLE\s+` + dg0QualifiedTable + `\s+IS\s+'value'\s*$`)
	mysqlTableComment    = regexp.MustCompile(`(?i)\bCOMMENT\s*=?\s*'value'`)
)

// Inspect static Up DDL only. Mask literal contents before splitting statements
// so punctuation or SQL examples in a description cannot create a declaration.
func missingTableComments(source, dialect string) []string {
	up, _, _ := strings.Cut(source, "-- +goose Down")
	ddl := ddlTokens.ReplaceAllStringFunc(up, func(token string) string {
		if token[0] != '\'' {
			return " "
		}
		if strings.TrimSpace(token[1:len(token)-1]) == "" {
			return "''"
		}
		return "'value'"
	})
	qualified := func(m []string) string {
		schema := m[1]
		if schema == "" && dialect == "postgres" {
			schema = "public"
		}
		if schema == "" {
			return m[2]
		}
		return schema + "." + m[2]
	}
	var created, missing []string
	documented := map[string]bool{}
	for _, statement := range strings.Split(ddl, ";") {
		statement = strings.TrimSpace(statement)
		if dialect == "postgres" {
			if m := postgresTableComment.FindStringSubmatch(statement); m != nil {
				documented[qualified(m)] = true
			}
		}
		m := dg0CreateTablePattern.FindStringSubmatch(statement)
		if m == nil {
			continue
		}
		name := qualified(m)
		created = append(created, name)
		// Column comments are inside the table body. Only table options count.
		if dialect == "mysql" {
			if end := strings.LastIndexByte(statement, ')'); end >= 0 && mysqlTableComment.MatchString(statement[end+1:]) {
				documented[name] = true
			}
		}
	}
	for _, name := range created {
		if !documented[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

func TestDG0QualifiedTableComments(t *testing.T) {
	for _, tc := range []struct{ dialect, ddl, missing string }{
		{"postgres", `CREATE TABLE IF NOT EXISTS "tenant" . "project_pin" ("userId" bigint);
 COMMENT ON TABLE tenant.project_pin IS 'Team''s pinned projects; per user';`, ""},
		{"postgres", `CREATE TABLE public.project_pin (id bigint); COMMENT ON TABLE "project_pin" IS 'Pins';`, ""},
		{"postgres", `CREATE TABLE a.project_pin (id bigint); COMMENT ON TABLE b.project_pin IS 'Pins';`, "a.project_pin"},
		{"postgres", `CREATE TABLE project_pin (id bigint); COMMENT ON TABLE project_pin IS '  ';
 -- +goose Down
 COMMENT ON TABLE project_pin IS 'Pins';`, "public.project_pin"},
		{"mysql", "CREATE TABLE IF NOT EXISTS `work`.`project_pin` (id bigint COMMENT 'id') ENGINE=InnoDB COMMENT='Pins';", ""},
		{"mysql", `CREATE TABLE project_pin (id bigint COMMENT 'id'); /* COMMENT='fake' */`, "project_pin"},
	} {
		if got := strings.Join(missingTableComments(tc.ddl, tc.dialect), ","); got != tc.missing {
			t.Errorf("%s missing=%q want=%q", tc.ddl, got, tc.missing)
		}
	}
}
