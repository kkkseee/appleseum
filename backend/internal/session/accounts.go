package session

import (
	"context"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

// SavedAccounts lists the active account and the saved (pinned) sessions of
// this workspace. Only identity fields leave the server.
func (w *Workspace) SavedAccounts(ctx context.Context) (wire.SavedAccounts, error) {
	rows, err := w.r.db.ListPinnedSessions(ctx, w.Id)
	if err != nil {
		return wire.SavedAccounts{}, err
	}
	w.mu.Lock()
	identity, service := w.identity, w.service
	w.mu.Unlock()
	result := wire.SavedAccounts{Accounts: []wire.SavedAccount{}, ActiveSessionId: w.Id}
	activeOwner := ""
	if identity != nil && !service {
		activeOwner = identity.Owner
	}
	activePinned := false
	for _, row := range rows {
		if row.Owner == activeOwner {
			activePinned = true
			continue
		}
		result.Accounts = append(result.Accounts, wire.SavedAccount{
			SessionId: row.Id, Email: row.Email, Name: row.Name,
			Country: applekit.CountryFromStorefront(row.Storefront), Storefront: row.Storefront, Pinned: true,
		})
	}
	if identity != nil && !service {
		result.Accounts = append([]wire.SavedAccount{{
			SessionId: w.Id, Email: identity.Account.Email, Name: identity.Account.Name,
			Country: identity.Account.Country, Storefront: identity.Account.StoreFront, Pinned: activePinned,
		}}, result.Accounts...)
	}
	return result, nil
}

// PinAccount saves or forgets the encrypted session of the selected account.
// The active account is named by the workspace session id, saved ones by their snapshot id.
func (w *Workspace) PinAccount(ctx context.Context, sessionId string, pinned bool) (wire.SavedAccounts, error) {
	w.mu.Lock()
	service := w.service
	w.mu.Unlock()
	if service {
		return wire.SavedAccounts{}, fault.ActionUnavailable
	}
	if err := w.apple.Lock(ctx); err != nil {
		return wire.SavedAccounts{}, err
	}
	defer w.apple.Unlock()
	identity := w.currentIdentity()
	if sessionId == w.Id {
		if identity == nil {
			return wire.SavedAccounts{}, fault.SignInRequired
		}
		if pinned {
			write, err := w.activePinnedWrite(ctx)
			if err != nil {
				return wire.SavedAccounts{}, err
			}
			if _, err = w.r.db.PinSession(ctx, write); err != nil {
				return wire.SavedAccounts{}, err
			}
		} else if err := w.r.db.UnpinOwnerSession(ctx, w.Id, identity.Owner); err != nil {
			return wire.SavedAccounts{}, err
		}
		return w.SavedAccounts(ctx)
	}
	record, err := w.r.db.ReadPinnedSession(ctx, w.Id, sessionId)
	if err != nil {
		return wire.SavedAccounts{}, err
	}
	if pinned {
		return w.SavedAccounts(ctx)
	}
	if identity != nil && record.Owner == identity.Owner {
		err = w.r.db.UnpinOwnerSession(ctx, w.Id, identity.Owner)
	} else {
		err = w.r.db.UnpinSession(ctx, w.Id, sessionId)
	}
	if err != nil {
		return wire.SavedAccounts{}, err
	}
	return w.SavedAccounts(ctx)
}

// SwitchAccount makes a saved account the workspace's active session without
// removing any snapshot. Its device is rebound to the account it belongs to.
func (w *Workspace) SwitchAccount(ctx context.Context, sessionId string) (wire.Account, error) {
	w.mu.Lock()
	service, busy := w.service, w.login.busy
	w.mu.Unlock()
	if service {
		return wire.Account{}, fault.ActionUnavailable
	}
	if sessionId == w.Id {
		identity := w.currentIdentity()
		if identity == nil {
			return wire.Account{}, fault.SignInRequired
		}
		return AccountSummary(*identity), nil
	}
	if busy {
		return wire.Account{}, fault.Busy
	}
	if err := w.apple.Lock(context.WithoutCancel(ctx)); err != nil {
		return wire.Account{}, err
	}
	defer w.apple.Unlock()
	ctx = context.WithoutCancel(ctx)
	w.syncPinned(ctx)
	record, err := w.r.db.SwitchToPinnedSession(ctx, w.Id, w.Id, sessionId)
	if err != nil {
		return wire.Account{}, err
	}
	storefront := record.Parameters.Storefront
	identity := db.Identity{
		Owner: record.Owner,
		Account: applekit.Account{
			Email: record.Email, Name: record.Name,
			StoreFront: storefront, Country: applekit.CountryFromStorefront(storefront),
		},
		Parameters: record.Parameters,
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.device = w.r.db.Device(record.DeviceId, w.Id)
	if err = w.renewAuthenticator(); err != nil {
		return wire.Account{}, fault.Of(err)
	}
	w.accountCancel()
	w.accountCtx, w.accountCancel = context.WithCancel(w.ctx)
	w.identity = &identity
	w.login = loginState{}
	w.catalog = catalogState{status: catalogIdle}
	w.drm.running = false
	w.drm.owner = ""
	w.drm.done = nil
	w.drm.autoCheckedOwner = ""
	w.auth.CancelVerification()
	w.cancelOneTimeLocked()
	w.wakeWorker()
	return AccountSummary(identity), nil
}

// activePinnedWrite reads the active encrypted session without decrypting it.
func (w *Workspace) activePinnedWrite(ctx context.Context) (db.PinnedSessionWrite, error) {
	record, err := w.r.db.ReadSession(ctx, w.Id)
	if err != nil {
		return db.PinnedSessionWrite{}, err
	}
	if len(record.Sealed) == 0 {
		return db.PinnedSessionWrite{}, fault.SignInRequired
	}
	deviceId, err := w.r.db.SessionDevice(ctx, w.Id)
	if err != nil {
		return db.PinnedSessionWrite{}, fault.Of(err)
	}
	passwordSaved, err := w.r.db.SessionPasswordSaved(ctx, w.Id)
	if err != nil {
		return db.PinnedSessionWrite{}, err
	}
	return db.PinnedSessionWrite{
		ScopeId: w.Id, DeviceId: deviceId, Owner: record.Owner,
		Email: record.Account.Email, Name: record.Account.Name,
		Parameters: record.Parameters, Sealed: record.Sealed, PasswordSaved: passwordSaved,
	}, nil
}

// syncPinned refreshes the snapshot of the active account when it is pinned.
func (w *Workspace) syncPinned(ctx context.Context) {
	identity := w.currentIdentity()
	if identity == nil {
		return
	}
	pinned, err := w.r.db.HasPinnedSession(ctx, w.Id, identity.Owner)
	if err != nil || !pinned {
		return
	}
	write, err := w.activePinnedWrite(ctx)
	if err != nil {
		return
	}
	if err = w.r.db.SyncPinnedSession(ctx, write); err != nil && w.r.cfg.Report != nil {
		w.r.cfg.Report("pinned_sync", err)
	}
}
