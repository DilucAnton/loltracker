package db

import (
	"database/sql"
	"fmt"
	"os"
)

func RunMigrations(db *sql.DB, path string) error {
	sqlBytes, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration file: %w", err)
	}

	_, err = db.Exec(string(sqlBytes))
	if err != nil {
		return fmt.Errorf("execute migration: %w", err)
	}

	return nil
}
