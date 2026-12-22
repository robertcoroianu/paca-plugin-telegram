package main

import (
	"fmt"
	"strconv"

	plugin "github.com/Paca-AI/plugin-sdk-go"
)

// record reads one result row by column name.
type record struct {
	columns []string
	values  []any
}

// str returns a column as a string, "" for NULL or an unknown column.
// Numbers come back from the host's JSON bridge as float64.
func (r record) str(column string) string {
	for i, c := range r.columns {
		if c != column || i >= len(r.values) {
			continue
		}
		switch v := r.values[i].(type) {
		case nil:
			return ""
		case string:
			return v
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return fmt.Sprint(v)
		}
	}
	return ""
}

func (r record) int(column string) int64 {
	n, _ := strconv.ParseInt(r.str(column), 10, 64)
	return n
}

// queryOne returns the first row of a query, or found=false when it has none.
func (p *telegramPlugin) queryOne(sql string, params ...any) (row record, found bool, err error) {
	rows, err := p.query(sql, params...)
	if err != nil || len(rows) == 0 {
		return record{}, false, err
	}
	return rows[0], true, nil
}

func (p *telegramPlugin) query(sql string, params ...any) ([]record, error) {
	var result *plugin.DBQueryResult
	result, err := p.db.Query(sql, params...)
	if err != nil {
		return nil, err
	}
	out := make([]record, len(result.Rows))
	for i, values := range result.Rows {
		out[i] = record{columns: result.Columns, values: values}
	}
	return out, nil
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// truncate shortens s to at most limit characters.
func truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit-1]) + "…"
}
