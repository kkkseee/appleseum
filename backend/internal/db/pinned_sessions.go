package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/fault"
)

// PinnedSession is a saved Apple account session: identity and parameters
// readable without the key, and the same sealed secrets as sessions.secrets.
type PinnedSession struct {
	Id            string
	Owner         string
	Email         string
	Name          string
	DeviceId      string
	Parameters    applekit.SessionParameters
	Sealed        []byte
	PasswordSaved bool
}

// PinnedSessionSummary is what the account list may show; it never carries secrets.
type PinnedSessionSummary struct {
	Id         string
	Owner      string
	Email      string
	Name       string
	Storefront string
}

// PinnedSessionWrite holds the fields of a snapshot being saved.
type PinnedSessionWrite struct {
	ScopeId       string
	DeviceId      string
	Owner         string
	Email         string
	Name          string
	Parameters    applekit.SessionParameters
	Sealed        []byte
	PasswordSaved bool
}

// ListPinnedSessions returns saved accounts of one workspace in saving order.
func (d *Db) ListPinnedSessions(ctx context.Context, scopeId string) ([]PinnedSessionSummary, error) {
	return collect(ctx, d.conn, func(row scanner) (PinnedSessionSummary, error) {
		var item PinnedSessionSummary
		err := row.Scan(&item.Id, &item.Owner, &item.Email, &item.Name, &item.Storefront)
		return item, err
	}, "SELECT id,owner_id,email,name,storefront FROM pinned_sessions WHERE scope_id=? ORDER BY created_at,id", scopeId)
}

// ReadPinnedSession returns one saved account including its sealed secrets.
func (d *Db) ReadPinnedSession(ctx context.Context, scopeId, id string) (PinnedSession, error) {
	return readPinnedSession(ctx, d.conn, scopeId, id)
}

func readPinnedSession(ctx context.Context, q querier, scopeId, id string) (PinnedSession, error) {
	var record PinnedSession
	var storefront, authenticated, lastSuccess string
	var bag []byte
	err := q.QueryRowContext(ctx, `SELECT id,owner_id,email,name,COALESCE(device_id,''),storefront,authenticated_at,last_success_at,pod,bag,secrets,password_saved
 FROM pinned_sessions WHERE scope_id=? AND id=?`, scopeId, id).Scan(&record.Id, &record.Owner, &record.Email, &record.Name,
		&record.DeviceId, &storefront, &authenticated, &lastSuccess, &record.Parameters.Pod, &bag, &record.Sealed, &record.PasswordSaved)
	if err != nil {
		return record, found(err)
	}
	record.Parameters.Storefront = storefront
	record.Parameters.AuthenticatedAt, record.Parameters.LastSuccessAt = parseTime(authenticated), parseTime(lastSuccess)
	if len(bag) > 0 {
		err = decodeBag(bag, &record.Parameters.Bag)
	}
	return record, err
}

// PinSession saves or refreshes the account's snapshot and returns its id.
func (d *Db) PinSession(ctx context.Context, input PinnedSessionWrite) (string, error) {
	bag, err := encodeBag(input.Parameters.Bag)
	if err != nil {
		return "", err
	}
	var id string
	err = d.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT id FROM pinned_sessions WHERE scope_id=? AND owner_id=?", input.ScopeId, input.Owner).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			id = NewId()
			_, err = tx.ExecContext(ctx, `INSERT INTO pinned_sessions(id,scope_id,owner_id,email,name,storefront,device_id,authenticated_at,last_success_at,pod,bag,secrets,password_saved,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				id, input.ScopeId, input.Owner, input.Email, input.Name, input.Parameters.Storefront, nullableDevice(input.DeviceId),
				timeText(input.Parameters.AuthenticatedAt), timeText(input.Parameters.LastSuccessAt), input.Parameters.Pod,
				bag, input.Sealed, input.PasswordSaved, time.Now().UTC().Format(time.RFC3339Nano))
			return err
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE pinned_sessions SET email=?,name=?,storefront=?,device_id=?,authenticated_at=?,last_success_at=?,pod=?,bag=?,secrets=?,password_saved=?
 WHERE scope_id=? AND id=?`, input.Email, input.Name, input.Parameters.Storefront, nullableDevice(input.DeviceId),
			timeText(input.Parameters.AuthenticatedAt), timeText(input.Parameters.LastSuccessAt), input.Parameters.Pod,
			bag, input.Sealed, input.PasswordSaved, input.ScopeId, id)
		return err
	})
	return id, err
}

// SyncPinnedSession refreshes an already saved account; an account that was
// not pinned is left untouched.
func (d *Db) SyncPinnedSession(ctx context.Context, input PinnedSessionWrite) error {
	bag, err := encodeBag(input.Parameters.Bag)
	if err != nil {
		return err
	}
	_, err = d.conn.ExecContext(ctx, `UPDATE pinned_sessions SET email=?,name=?,storefront=?,device_id=?,authenticated_at=?,last_success_at=?,pod=?,bag=?,secrets=?,password_saved=?
 WHERE scope_id=? AND owner_id=?`, input.Email, input.Name, input.Parameters.Storefront, nullableDevice(input.DeviceId),
		timeText(input.Parameters.AuthenticatedAt), timeText(input.Parameters.LastSuccessAt), input.Parameters.Pod,
		bag, input.Sealed, input.PasswordSaved, input.ScopeId, input.Owner)
	return err
}

// UpdatePinnedSessionSecrets stores renewed parameters and secrets of a saved account by id.
func (d *Db) UpdatePinnedSessionSecrets(ctx context.Context, scopeId, id string, parameters applekit.SessionParameters, sealed []byte) error {
	bag, err := encodeBag(parameters.Bag)
	if err != nil {
		return err
	}
	n, err := changed(ctx, d.conn, `UPDATE pinned_sessions SET storefront=?,authenticated_at=?,last_success_at=?,pod=?,bag=?,secrets=? WHERE scope_id=? AND id=?`,
		parameters.Storefront, timeText(parameters.AuthenticatedAt), timeText(parameters.LastSuccessAt), parameters.Pod, bag, sealed, scopeId, id)
	if err == nil && n == 0 {
		return fault.NotFound
	}
	return err
}

// UnpinSession removes one saved account from this workspace.
func (d *Db) UnpinSession(ctx context.Context, scopeId, id string) error {
	n, err := changed(ctx, d.conn, "DELETE FROM pinned_sessions WHERE scope_id=? AND id=?", scopeId, id)
	if err == nil && n == 0 {
		return fault.NotFound
	}
	return err
}

// UnpinOwnerSession removes this workspace's snapshot of one account, if any.
func (d *Db) UnpinOwnerSession(ctx context.Context, scopeId, owner string) error {
	_, err := d.conn.ExecContext(ctx, "DELETE FROM pinned_sessions WHERE scope_id=? AND owner_id=?", scopeId, owner)
	return err
}

// HasPinnedSession reports whether this workspace keeps a snapshot of the account.
func (d *Db) HasPinnedSession(ctx context.Context, scopeId, owner string) (bool, error) {
	return exists(ctx, d.conn, "SELECT 1 FROM pinned_sessions WHERE scope_id=? AND owner_id=?", scopeId, owner)
}

// SwitchToPinnedSession makes a saved account the active session of the
// workspace. Other snapshots, including the previous account's, stay saved.
func (d *Db) SwitchToPinnedSession(ctx context.Context, scopeId, activeId, pinnedId string) (PinnedSession, error) {
	var target PinnedSession
	err := d.tx(ctx, func(tx *sql.Tx) error {
		var err error
		if target, err = readPinnedSession(ctx, tx, scopeId, pinnedId); err != nil {
			return err
		}
		if target.DeviceId == "" {
			return fault.ActionUnavailable
		}
		found, err := exists(ctx, tx, "SELECT 1 FROM devices WHERE id=?", target.DeviceId)
		if err != nil {
			return err
		}
		if !found {
			return fault.ActionUnavailable
		}
		bag, err := encodeBag(target.Parameters.Bag)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO accounts(id,name) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name", target.Owner, target.Name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE devices SET account_id=? WHERE id=?", target.Owner, target.DeviceId); err != nil {
			return err
		}
		n, err := changed(ctx, tx, `UPDATE sessions SET device_id=?,authenticated_at=?,last_success_at=?,storefront=?,pod=?,bag=?,secrets=?,password_saved=?
 WHERE id=? AND (scope='local' OR expires_at>?)`, target.DeviceId, timeText(target.Parameters.AuthenticatedAt), timeText(target.Parameters.LastSuccessAt),
			target.Parameters.Storefront, target.Parameters.Pod, bag, target.Sealed, target.PasswordSaved, activeId, time.Now().Unix())
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("session no longer exists")
		}
		// Downloads of the previous account must not continue under the new one.
		return cancelSessionDownloads(ctx, tx, "?", activeId)
	})
	return target, err
}

func nullableDevice(id string) any {
	if id == "" {
		return nil
	}
	return id
}
