package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"time"

	"github.com/zhongwater123/A-NAS/internal/sqlitedb"
)

// The film page's events (#877): what the page sent, a batch at a time.

// VenusEvent is one event of a batch as it is kept: its data is the JSON
// object the page sent, checked already; ExportNumber is which of the work's
// exports it belongs to, 0 for none.
type VenusEvent struct {
	Name         string
	At           time.Time
	Data         string
	ExportNumber int
}

// VenusEventRecord is a kept event as the CSV export reads it.
type VenusEventRecord struct {
	Owner, Project, RequestKey string
	Position                   int
	VenusEvent
	Received time.Time
}

// VenusEventsKept reports whether owner's batch requestKey for project was
// kept already.
func (c *conn) VenusEventsKept(ctx context.Context, owner, project, requestKey string) (bool, error) {
	var kept bool
	err := queryRow(ctx, c.q, `SELECT EXISTS (SELECT 1 FROM venus_events
		WHERE owner_user_id = ? AND project_id = ? AND request_key = ?)`, owner, project, requestKey).Scan(&kept)
	return kept, err
}

// VenusEventCount is how many of owner's events named name project has kept
// that happened at or before at.
func (c *conn) VenusEventCount(ctx context.Context, owner, project, name string, at time.Time) (int, error) {
	var count int
	err := queryRow(ctx, c.q, `SELECT COUNT(*) FROM venus_events
		WHERE project_id = ? AND owner_user_id = ? AND name = ? AND at <= ?`,
		project, owner, name, sqlitedb.FormatTime(at)).Scan(&count)
	return count, err
}

// AddVenusEvent keeps event as the one at position of owner's batch
// requestKey for project, received at received.
func (tx *Tx) AddVenusEvent(ctx context.Context, owner, project, requestKey string, position int, event VenusEvent, received time.Time) error {
	var number sql.NullInt64
	if event.ExportNumber > 0 {
		number = sql.NullInt64{Int64: int64(event.ExportNumber), Valid: true}
	}
	_, err := tx.tx.ExecContext(ctx, `INSERT INTO venus_events(owner_user_id, project_id, request_key, position, name, at,
		data_json, export_number, received_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		owner, project, requestKey, position, event.Name, sqlitedb.FormatTime(event.At), event.Data, number,
		sqlitedb.FormatTime(received))
	return err
}

// DeleteVenusEvents forgets owner's events of project. A project's own go
// with it (the trigger of the step that made the table); the sample's are
// forgotten here.
func (tx *Tx) DeleteVenusEvents(ctx context.Context, owner, project string) error {
	_, err := tx.tx.ExecContext(ctx, "DELETE FROM venus_events WHERE owner_user_id = ? AND project_id = ?", owner, project)
	return err
}

// DeleteOwnerVenusEvents forgets every event of owner, the sample's too.
func (tx *Tx) DeleteOwnerVenusEvents(ctx context.Context, owner string) error {
	_, err := tx.tx.ExecContext(ctx, "DELETE FROM venus_events WHERE owner_user_id = ?", owner)
	return err
}

// VenusEventFields are the names of the fields the kept events' data has,
// in order.
func (c *conn) VenusEventFields(ctx context.Context) ([]string, error) {
	return column[string](ctx, c.q, `SELECT DISTINCT field.key FROM venus_events, json_each(venus_events.data_json) AS field
		ORDER BY field.key`)
}

// EachVenusEvent calls each with every kept event, a work's together, each
// work's in the order they happened.
func (c *conn) EachVenusEvent(ctx context.Context, each func(VenusEventRecord) error) error {
	rows, err := c.q.QueryContext(ctx, `SELECT owner_user_id, project_id, request_key, position, name, at, data_json,
		export_number, received_at FROM venus_events ORDER BY project_id, owner_user_id, at, received_at, request_key, position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var record VenusEventRecord
		var at, received string
		var number sql.NullInt64
		if err := rows.Scan(&record.Owner, &record.Project, &record.RequestKey, &record.Position, &record.Name, &at,
			&record.Data, &number, &received); err != nil {
			return err
		}
		record.At, record.Received = timeOrZero(at), timeOrZero(received)
		record.ExportNumber = int(number.Int64)
		if err := each(record); err != nil {
			return err
		}
	}
	return rows.Err()
}

// OpenReadOnly opens the database in root to read, as the VideoCut service
// left it: it takes it to no other step, writes nothing and creates
// nothing, so that a command reads it while the service runs.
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
