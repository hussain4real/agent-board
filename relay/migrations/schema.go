// Package migrations exposes the exact relay schema for offline shadow verification.
package migrations

import (
	"database/sql"
	"embed"
)

//go:embed *.sql
var files embed.FS

func Apply(tx *sql.Tx) error {
	entries, err := files.ReadDir(".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := files.ReadFile(entry.Name())
		if err != nil {
			return err
		}
		if _, err = tx.Exec(string(data)); err != nil {
			return err
		}
	}
	return nil
}
