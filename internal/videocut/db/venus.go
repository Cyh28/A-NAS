package db

import (
	"context"
	"errors"
	"time"

	"github.com/zhongwater123/A-NAS/internal/sqlitedb"
)

// The reads and writes of Venus's projects (docs/specs/venus.md): a
// project, its list of files and the request keys that made or generated
// it.

// VenusProjectRow is a project as kept. Settings is its settings as JSON.
type VenusProjectRow struct {
	ID, Owner, Name, State, Settings string
	Reported, Created, Updated       time.Time
	// GrantID is the photo grant its videos are reached by, "" before the
	// first arrives.
	GrantID string
}

// VenusFileRow is a file of a project's list as kept. TakenAt keeps the
// offset the browser told it with; "" when it did not.
type VenusFileRow struct {
	ID                string
	Name              string
	Size              int64
	ModifiedAt        time.Time
	Read, ReadFailed  bool
	Duration          *float64
	Width, Height     *int
	TakenAt           string
	Selected, Starred bool
	AssetID, Analysis string
	// AssetAdded is when the video was given to the project.
	AssetAdded time.Time
}

// VenusCounts are what the list shows of a project's files.
type VenusCounts struct {
	Files, Read, Selected, Uploaded, Analysed, Skipped int
}

// VenusSummaryRow is a project in the list, with its counts.
type VenusSummaryRow struct {
	VenusProjectRow
	VenusCounts
}

const venusProjectColumns = "id, owner_user_id, name, state, settings_json, reported_at, created_at, updated_at, grant_id"

func scanVenusProject(scan func(...any) error, extra ...any) (VenusProjectRow, error) {
	var row VenusProjectRow
	var reported, created, updated string
	dest := append([]any{&row.ID, &row.Owner, &row.Name, &row.State, &row.Settings, &reported, &created, &updated, &row.GrantID}, extra...)
	if err := scan(dest...); err != nil {
		return VenusProjectRow{}, err
	}
	row.Reported, row.Created, row.Updated = timeOrZero(reported), timeOrZero(created), timeOrZero(updated)
	return row, nil
}

// VenusProject is owner's project id and its files in their order;
// ErrNotFound when owner has none.
func (c *conn) VenusProject(ctx context.Context, owner, id string) (VenusProjectRow, []VenusFileRow, error) {
	row, err := scanVenusProject(queryRow(ctx, c.q, "SELECT "+venusProjectColumns+" FROM venus_projects WHERE id = ? AND owner_user_id = ?", id, owner).Scan)
	if err != nil {
		return VenusProjectRow{}, nil, err
	}
	files, err := c.venusFiles(ctx, id)
	return row, files, err
}

func (c *conn) venusFiles(ctx context.Context, projectID string) ([]VenusFileRow, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT id, name, size, modified_at, read, read_failed, duration, width, height,
			taken_at, selected, starred, asset_id, analysis, asset_added_at FROM venus_files WHERE project_id = ? ORDER BY position`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []VenusFileRow{}
	for rows.Next() {
		var file VenusFileRow
		var modified, added string
		if err := rows.Scan(&file.ID, &file.Name, &file.Size, &modified, &file.Read, &file.ReadFailed, &file.Duration,
			&file.Width, &file.Height, &file.TakenAt, &file.Selected, &file.Starred, &file.AssetID, &file.Analysis, &added); err != nil {
			return nil, err
		}
		file.AssetAdded = timeOrZero(added)
		if file.ModifiedAt, err = time.Parse(time.RFC3339Nano, modified); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}

// VenusProjects are owner's projects, the most recently changed first, at
// most limit of them.
func (c *conn) VenusProjects(ctx context.Context, owner string, limit int) ([]VenusSummaryRow, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT `+venusProjectColumns+`,
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id),
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id AND f.read),
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id AND f.selected),
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id AND f.selected AND f.asset_id <> ''),
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id AND f.selected AND f.analysis IN ('done', 'skipped')),
			(SELECT COUNT(*) FROM venus_files f WHERE f.project_id = p.id AND f.selected AND f.analysis = 'skipped')
		FROM venus_projects p WHERE owner_user_id = ? ORDER BY updated_at DESC, id LIMIT ?`, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VenusSummaryRow
	for rows.Next() {
		var row VenusSummaryRow
		counts := &row.VenusCounts
		project, err := scanVenusProject(rows.Scan, &counts.Files, &counts.Read, &counts.Selected, &counts.Uploaded, &counts.Analysed, &counts.Skipped)
		if err != nil {
			return nil, err
		}
		row.VenusProjectRow = project
		out = append(out, row)
	}
	return out, rows.Err()
}

// VenusNames are the names of owner's projects but except.
func (c *conn) VenusNames(ctx context.Context, owner, except string) (map[string]bool, error) {
	return set(column[string](ctx, c.q, "SELECT name FROM venus_projects WHERE owner_user_id = ? AND id <> ?", owner, except))
}

// PutVenusProject keeps row and its files, in their order, in place of
// what was kept of it.
func (tx *Tx) PutVenusProject(ctx context.Context, row VenusProjectRow, files []VenusFileRow) error {
	_, err := tx.tx.ExecContext(ctx, `INSERT INTO venus_projects(`+venusProjectColumns+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, state = excluded.state, settings_json = excluded.settings_json,
			reported_at = excluded.reported_at, updated_at = excluded.updated_at, grant_id = excluded.grant_id`,
		row.ID, row.Owner, row.Name, row.State, row.Settings, sqlitedb.FormatTime(row.Reported), sqlitedb.FormatTime(row.Created),
		sqlitedb.FormatTime(row.Updated), row.GrantID)
	if err != nil {
		return err
	}
	if _, err := tx.tx.ExecContext(ctx, "DELETE FROM venus_files WHERE project_id = ?", row.ID); err != nil {
		return err
	}
	for i, file := range files {
		_, err := tx.tx.ExecContext(ctx, `INSERT INTO venus_files(project_id, id, position, name, size, modified_at, read, read_failed,
				duration, width, height, taken_at, selected, starred, asset_id, analysis, asset_added_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.ID, file.ID, i, file.Name, file.Size, sqlitedb.FormatTime(file.ModifiedAt), file.Read, file.ReadFailed,
			file.Duration, file.Width, file.Height, file.TakenAt, file.Selected, file.Starred, file.AssetID, file.Analysis, addedAt(file.AssetAdded))
		if err != nil {
			return err
		}
	}
	return nil
}

// ReportVenus keeps at as owner's project id's last 报到; ErrNotFound
// when owner has no such project, or it is importing and its last 报到 was
// at lapsed or before: such a one is dropped, and a late 报到 does not
// bring it back.
func (c *conn) ReportVenus(ctx context.Context, owner, id string, at, lapsed time.Time) error {
	result, err := c.q.ExecContext(ctx, `UPDATE venus_projects SET reported_at = ? WHERE id = ? AND owner_user_id = ?
		AND NOT (state = 'importing' AND reported_at <= ?)`,
		sqlitedb.FormatTime(at), id, owner, sqlitedb.FormatTime(lapsed))
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return err
	} else if changed == 0 {
		return ErrNotFound
	}
	return nil
}

// VenusProjectCount is how many projects owner has.
func (c *conn) VenusProjectCount(ctx context.Context, owner string) (int, error) {
	var count int
	err := queryRow(ctx, c.q, "SELECT COUNT(*) FROM venus_projects WHERE owner_user_id = ?", owner).Scan(&count)
	return count, err
}

// DeleteVenusProject forgets project id, its files and its request keys.
func (tx *Tx) DeleteVenusProject(ctx context.Context, id string) error {
	_, err := tx.tx.ExecContext(ctx, "DELETE FROM venus_projects WHERE id = ?", id)
	return err
}

// DeleteOwnerVenusProjects forgets every Venus project of owner.
func (tx *Tx) DeleteOwnerVenusProjects(ctx context.Context, owner string) error {
	_, err := tx.tx.ExecContext(ctx, "DELETE FROM venus_projects WHERE owner_user_id = ?", owner)
	return err
}

// VenusUnreported are the projects waiting for a 报到 whose last was at
// cutoff or before, as owner and id: importing or uploading ones, and
// pending ones with a file not read yet. A pending one with every file
// read needs none, and is left out, or each sweep would take it again.
func (c *conn) VenusUnreported(ctx context.Context, cutoff time.Time) ([][2]string, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT owner_user_id, id FROM venus_projects p
		WHERE state IN ('importing', 'pending', 'uploading') AND reported_at <= ?
			AND (state <> 'pending' OR EXISTS (SELECT 1 FROM venus_files f WHERE f.project_id = p.id AND NOT f.read))
		ORDER BY reported_at`, sqlitedb.FormatTime(cutoff))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var pair [2]string
		if err := rows.Scan(&pair[0], &pair[1]); err != nil {
			return nil, err
		}
		out = append(out, pair)
	}
	return out, rows.Err()
}

// VenusRequest is what owner's requestKey asked for and the project it
// made or generated; ErrNotFound when the key is new.
func (c *conn) VenusRequest(ctx context.Context, owner, requestKey string) (request, projectID string, err error) {
	err = queryRow(ctx, c.q, "SELECT request, project_id FROM venus_requests WHERE owner_user_id = ? AND request_key = ?", owner, requestKey).
		Scan(&request, &projectID)
	return request, projectID, err
}

// AddVenusRequest keeps owner's requestKey as request, on projectID.
func (tx *Tx) AddVenusRequest(ctx context.Context, owner, requestKey, request, projectID string) error {
	_, err := tx.tx.ExecContext(ctx, "INSERT INTO venus_requests(owner_user_id, request_key, request, project_id) VALUES(?, ?, ?, ?)",
		owner, requestKey, request, projectID)
	return err
}

// addedAt is when a video was given, "" before one was.
func addedAt(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return sqlitedb.FormatTime(at)
}

// VenusGenerating reports whether a project other than except is
// generating, whoever's it is: the NAS makes one film at a time, and a
// project whose videos have all arrived waits for it (排队中).
func (c *conn) VenusGenerating(ctx context.Context, except string) (bool, error) {
	var found bool
	err := queryRow(ctx, c.q, "SELECT EXISTS(SELECT 1 FROM venus_projects WHERE id <> ? AND state = 'generating')",
		except).Scan(&found)
	return found, err
}

// StartQueuedVenus moves the project queued longest, whoever's it is, on to
// generating when none is generating (轮到): the NAS makes one film at a
// time. Queued projects wait in the order they were asked to generate,
// which last changed them. It answers the project started, "" when none.
func (tx *Tx) StartQueuedVenus(ctx context.Context) (string, error) {
	var id string
	err := queryRow(ctx, tx.q, `SELECT id FROM venus_projects WHERE state = 'queued'
		AND NOT EXISTS (SELECT 1 FROM venus_projects WHERE state = 'generating')
		ORDER BY updated_at, id LIMIT 1`).Scan(&id)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = tx.tx.ExecContext(ctx, "UPDATE venus_projects SET state = 'generating' WHERE id = ?", id)
	return id, err
}

// SetVenusGrant records grantID as Venus project id's grant.
func (d *DB) SetVenusGrant(ctx context.Context, id, grantID string) error {
	_, err := d.db.ExecContext(ctx, "UPDATE venus_projects SET grant_id = ? WHERE id = ?", grantID, id)
	return err
}
