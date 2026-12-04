package db

import (
	"errors"
	"path/filepath"

	"github.com/zhongwater123/A-NAS/internal/sqlitedb"
)

// OpenReadOnly opens the database in root to read, as the VideoCut service
// left it: it takes it to no other step, writes nothing and creates
// nothing, so that a command reads it while the service runs.
// #877 adds the same function (venusevents.go): the two branches keep one.
func OpenReadOnly(root string) (*DB, error) {
	path := filepath.Join(root, DatabaseName)
	database, err := sqlitedb.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	// sql.Open does not touch the file: a missing one fails here, not later.
	if err := database.Ping(); err != nil {
		return nil, errors.Join(err, database.Close())
	}
	return &DB{conn: conn{q: database}, db: database}, nil
}
