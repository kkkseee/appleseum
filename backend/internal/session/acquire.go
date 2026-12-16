package session

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	acquireTimeout = 3 * time.Minute
)

// AcquireApp adds a free App Store app to the active account, or to the saved
// account named by sessionId, and reports whether it was acquired or already owned.
func (w *Workspace) AcquireApp(ctx context.Context, appId int64, sessionId string) (wire.AcquireResponse, error) {
	if appId <= 0 {
		return wire.AcquireResponse{}, fault.InvalidRequest
	}
	if sessionId == "" || sessionId == w.Id {
		return w.acquireActive(ctx, appId)
	}
	return w.acquirePinned(ctx, appId, sessionId)
}

func (w *Workspace) acquireActive(ctx context.Context, appId int64) (wire.AcquireResponse, error) {
	identity, accountCtx, err := w.signedIn()
	if err != nil {
		return wire.AcquireResponse{}, err
	}
	ctx, cancel := bound(w.r.cfg.Trace(ctx), accountCtx, acquireTimeout)
	defer cancel()
	if err = w.apple.Lock(ctx); err != nil {
		return wire.AcquireResponse{}, err
	}
	defer w.apple.Unlock()
	_, err = w.r.db.CatalogName(ctx, identity.Owner, appId)
	if err == nil {
		return alreadyOwnedResponse(appId, identity.Account.Email), nil
	}
	if !fault.Is(err, fault.NotFound) {
		return wire.AcquireResponse{}, err
	}
	var result applekit.AcquireResult
	err = w.call(ctx, func(session account.Session) error {
		acquirer, ok := session.(account.AcquireSession)
		if !ok {
			return fault.ActionUnavailable
		}
		var e error
		result, e = acquirer.Acquire(ctx, appId)
		return e
	})
	if err != nil {
		return wire.AcquireResponse{}, w.acquireFailure(ctx, err)
	}
	return wire.AcquireResponse{
		Ok: true, AppId: strconv.FormatInt(appId, 10), Status: result.Status, AccountEmail: identity.Account.Email,
	}, nil
}

func (w *Workspace) acquirePinned(ctx context.Context, appId int64, sessionId string) (wire.AcquireResponse, error) {
	record, err := w.r.db.ReadPinnedSession(ctx, w.Id, sessionId)
	if err != nil {
		return wire.AcquireResponse{}, err
	}
	_, err = w.r.db.CatalogName(ctx, record.Owner, appId)
	if err == nil {
		return alreadyOwnedResponse(appId, record.Email), nil
	}
	if !fault.Is(err, fault.NotFound) {
		return wire.AcquireResponse{}, err
	}
	if record.DeviceId == "" {
		return wire.AcquireResponse{}, fault.ActionUnavailable
	}
	ctx, cancel := context.WithTimeout(w.r.cfg.Trace(ctx), acquireTimeout)
	defer cancel()
	if err = w.apple.Lock(ctx); err != nil {
		return wire.AcquireResponse{}, err
	}
	defer w.apple.Unlock()
	key := w.sessionKey()
	if len(key) != account.KeySize {
		return wire.AcquireResponse{}, fault.SessionKeyRequired
	}
	defer clear(key)
	secrets, err := account.Open(key, w.Id, record.Sealed)
	if err != nil {
		return wire.AcquireResponse{}, fault.SessionKeyRequired
	}
	defer secrets.Clear()
	deviceLock := w.r.deviceLock(record.DeviceId)
	if err = deviceLock.Lock(ctx); err != nil {
		return wire.AcquireResponse{}, err
	}
	defer deviceLock.Unlock()
	w.mu.Lock()
	client := w.transport
	w.mu.Unlock()
	var roundTripper http.RoundTripper
	if client != nil {
		roundTripper = client.Transport
	}
	device := w.r.db.Device(record.DeviceId, w.Id)
	auth, err := applekit.NewAuthenticator(applekit.AuthenticatorOptions{Store: device, Transport: roundTripper})
	if err != nil {
		return wire.AcquireResponse{}, fault.Of(err)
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
	openSecrets := applekit.SessionSecrets{PasswordToken: secrets.PasswordToken, Cookies: append([]applekit.SessionCookie(nil), secrets.Cookies...)}
	session, err := w.r.cfg.Apple.Open(auth, identity, openSecrets, client)
	if err != nil {
		return wire.AcquireResponse{}, fault.Of(err)
	}
	acquirer, ok := session.(account.AcquireSession)
	if !ok {
		account.Release(session)
		return wire.AcquireResponse{}, fault.ActionUnavailable
	}
	result, acquireErr := acquirer.Acquire(ctx, appId)
	if acquireErr == nil {
		if err = w.savePinned(ctx, record, session, secrets.Password, key, auth); err != nil && w.r.cfg.Report != nil {
			w.r.cfg.Report("pinned_save", err)
		}
	}
	if transportClient := account.Release(session); transportClient != nil {
		w.mu.Lock()
		w.transport = transportClient
		w.mu.Unlock()
	}
	if acquireErr != nil {
		return wire.AcquireResponse{}, savedAcquireFailure(acquireErr)
	}
	return wire.AcquireResponse{
		Ok: true, AppId: strconv.FormatInt(appId, 10), Status: result.Status, AccountEmail: record.Email,
	}, nil
}

func (w *Workspace) savePinned(ctx context.Context, record db.PinnedSession, session account.Session, password string, key []byte, auth *applekit.Authenticator) error {
	secrets, err := session.SessionSecrets()
	if err != nil {
		return err
	}
	defer func() {
		secrets.PasswordToken = ""
		clear(secrets.Cookies)
	}()
	sealed, err := account.Seal(key, w.Id, account.Secrets{Password: password, PasswordToken: secrets.PasswordToken, Cookies: secrets.Cookies})
	if err != nil {
		return err
	}
	if err = account.Register(auth, session); err != nil {
		return err
	}
	return w.r.db.UpdatePinnedSessionSecrets(ctx, w.Id, record.Id, session.SessionParameters(), sealed)
}

func alreadyOwnedResponse(appId int64, email string) wire.AcquireResponse {
	return wire.AcquireResponse{Ok: true, AppId: strconv.FormatInt(appId, 10), Status: applekit.AcquireStatusAlreadyOwned, AccountEmail: email}
}

func (w *Workspace) acquireFailure(ctx context.Context, err error) error {
	var code fault.Code
	if errors.As(err, &code) {
		return code
	}
	switch {
	case errors.Is(err, applekit.ErrAppNotFree):
		return fault.AppNotFree
	case errors.Is(err, applekit.ErrAppPriceUnknown):
		return fault.AppPriceUnknown
	}
	return w.appleFailure(ctx, err)
}

// savedAcquireFailure maps an error of a saved (not active) account without
// signing the workspace's active account out.
func savedAcquireFailure(err error) error {
	var code fault.Code
	if errors.As(err, &code) {
		return code
	}
	switch {
	case errors.Is(err, applekit.ErrAppNotFree):
		return fault.AppNotFree
	case errors.Is(err, applekit.ErrAppPriceUnknown):
		return fault.AppPriceUnknown
	case errors.Is(err, applekit.ErrSessionExpired):
		return fault.SessionExpired
	default:
		return fault.AppleUnavailable
	}
}
