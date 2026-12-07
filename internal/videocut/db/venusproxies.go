package db

import (
	"context"
	"time"

	"github.com/zhongwater123/A-NAS/internal/sqlitedb"
)

// The reads and writes of Venus's preview proxies (#934,
// docs/architecture/venus-preview-proxy.md, 决策 2): a row a video of a
// project, written only by these statements, never with the project's
// files, and gone with the project.

// How a video's proxy stands (VideoCutProjectAsset.proxy).
const (
	ProxyPending = "pending"
	ProxyReady   = "ready"
	ProxyFailed  = "failed"
)

// VenusProxyRow is a video's proxy as kept. ObjectID is the content the
// video was given as, "" for one given before #852 J1. Reason is why it
// failed, "" while it has not.
type VenusProxyRow struct {
	ProjectID, AssetID, ObjectID string
	Added                        time.Time
	State, Reason                string
}

// AddVenusProxy notes that project projectID was given its video assetID
// as objectID at at: its proxy waits to be made. A video the project was
// given already keeps its row, as it stands.
func (tx *Tx) AddVenusProxy(ctx context.Context, projectID, assetID, objectID string, at time.Time) error {
	_, err := tx.tx.ExecContext(ctx, `INSERT INTO venus_proxies(project_id, asset_id, object_id, added_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(project_id, asset_id) DO NOTHING`, projectID, assetID, objectID, sqlitedb.FormatTime(at))
	return err
}

// VenusProxy is project projectID's video assetID's proxy; ErrNotFound
// when the project was not given it.
func (c *conn) VenusProxy(ctx context.Context, projectID, assetID string) (VenusProxyRow, error) {
	var (
		proxy VenusProxyRow
		added string
	)
	err := queryRow(ctx, c.q, `SELECT project_id, asset_id, object_id, added_at, state, reason FROM venus_proxies
		WHERE project_id = ? AND asset_id = ?`, projectID, assetID).
		Scan(&proxy.ProjectID, &proxy.AssetID, &proxy.ObjectID, &added, &proxy.State, &proxy.Reason)
	proxy.Added = timeOrZero(added)
	return proxy, err
}

// VenusProxyStates are how project projectID's videos' proxies stand, by
// video.
func (c *conn) VenusProxyStates(ctx context.Context, projectID string) (map[string]string, error) {
	rows, err := c.q.QueryContext(ctx, "SELECT asset_id, state FROM venus_proxies WHERE project_id = ?", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[string]string{}
	for rows.Next() {
		var asset, state string
		if err := rows.Scan(&asset, &state); err != nil {
			return nil, err
		}
		states[asset] = state
	}
	return states, rows.Err()
}

// SetVenusProxy sets how project projectID's video assetID's proxy stands
// and why it failed ("" when it did not); false when the project no longer
// has it, as when it was deleted meanwhile.
func (c *conn) SetVenusProxy(ctx context.Context, projectID, assetID, state, reason string) (bool, error) {
	result, err := c.q.ExecContext(ctx, "UPDATE venus_proxies SET state = ?, reason = ? WHERE project_id = ? AND asset_id = ?",
		state, reason, projectID, assetID)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}
