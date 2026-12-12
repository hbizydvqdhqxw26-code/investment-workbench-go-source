package data

import "fmt"

// sqliteInstant handles ISO timestamps and modernc's default time.String
// storage, whose offset has no colon and is followed by a zone name.
// column is an internal SQL identifier.
func sqliteInstant(column string) string {
	return fmt.Sprintf(`coalesce(julianday(%[1]s), julianday(
		substr(%[1]s, 1, 18 + instr(substr(%[1]s, 20), ' ')) ||
		substr(ltrim(substr(%[1]s, 20), '.0123456789 '), 1, 3) || ':' ||
		substr(ltrim(substr(%[1]s, 20), '.0123456789 '), 4, 2)))`, column)
}
