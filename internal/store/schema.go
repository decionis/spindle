package store

import (
	"fmt"
	"strings"
)

// SchemaReport is the result of SchemaCheck.
type SchemaReport struct {
	Tables    int
	Integrity string // "ok" or SQLite's first complaint
}

// requiredColumns are the columns the code reads and writes. Open adds any
// that an older database lacks; SchemaCheck proves that it did.
var requiredColumns = map[string][]string{
	"operations":        {"id", "workspace_id", "payload_hash", "message_id", "source_ids", "state", "created_at", "updated_at", "payload"},
	"deliveries":        {"id", "operation_id", "text", "state", "created_at", "workspace_id", "origin"},
	"provider_journals": {"workspace_id", "provider", "payload"},
	"chat_receipts":     {"workspace_id", "network", "request_id", "message"},
	"source_messages":   {"workspace_id", "network", "message_id", "message", "event_id", "received_at"},
}

// SchemaCheck reports whether the opened database has every table and column
// the gateway needs and passes SQLite's integrity check. It returns an error
// naming what is missing. It changes nothing.
func (s *Store) SchemaCheck() (SchemaReport, error) {
	var r SchemaReport
	if err := s.db.QueryRow("PRAGMA integrity_check").Scan(&r.Integrity); err != nil {
		return r, err
	}
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&r.Tables); err != nil {
		return r, err
	}
	var missing []string
	for table, columns := range requiredColumns {
		have := map[string]bool{}
		rows, err := s.db.Query("SELECT name FROM pragma_table_info(?)", table)
		if err != nil {
			return r, err
		}
		for rows.Next() {
			var name string
			if err = rows.Scan(&name); err != nil {
				rows.Close()
				return r, err
			}
			have[name] = true
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return r, err
		}
		for _, c := range columns {
			if !have[c] {
				missing = append(missing, table+"."+c)
			}
		}
	}
	if r.Integrity != "ok" {
		return r, fmt.Errorf("integrity check: %s", r.Integrity)
	}
	if len(missing) > 0 {
		return r, fmt.Errorf("schema is missing %s", strings.Join(sortStrings(missing), ", "))
	}
	return r, nil
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}
