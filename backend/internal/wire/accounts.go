package wire

import (
	"strings"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/fault"
)

const (
	maxAccountSessionId = 128
	maxAcquireUrl       = 1_024
	maxAcquireAppId     = 32
)

// SavedAccount is one account session available in this workspace: identity
// and whether its session is saved. Secrets never appear in API responses.
type SavedAccount struct {
	SessionId  string `json:"session_id"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	Country    string `json:"country"`
	Storefront string `json:"storefront"`
	Pinned     bool   `json:"pinned"`
}

// SavedAccounts lists the workspace accounts and names the active session.
type SavedAccounts struct {
	Accounts        []SavedAccount `json:"accounts"`
	ActiveSessionId string         `json:"active_session_id"`
}

// PinRequest turns saving of one account's session on or off.
type PinRequest struct {
	SessionId string `json:"session_id"`
	Pinned    bool   `json:"pinned"`
}

func (r PinRequest) Validate() error {
	return invalid(Text(r.SessionId, maxAccountSessionId) && strings.TrimSpace(r.SessionId) != "")
}

// SwitchRequest selects a saved session as the active account.
type SwitchRequest struct {
	SessionId string `json:"session_id"`
}

func (r SwitchRequest) Validate() error {
	return invalid(Text(r.SessionId, maxAccountSessionId) && strings.TrimSpace(r.SessionId) != "")
}

// AcquireRequest names a free App Store app by its store URL or numeric id.
// SessionId optionally picks a saved account instead of the active one.
type AcquireRequest struct {
	Url       string `json:"url"`
	AppId     string `json:"app_id"`
	SessionId string `json:"session_id"`
}

func (r AcquireRequest) Validate() error {
	hasUrl, hasId := strings.TrimSpace(r.Url) != "", strings.TrimSpace(r.AppId) != ""
	if hasUrl == hasId || !Text(r.Url, maxAcquireUrl) || !Text(r.AppId, maxAcquireAppId) || !Text(r.SessionId, maxAccountSessionId) {
		return fault.InvalidRequest
	}
	_, ok := r.adamId()
	return invalid(ok)
}

// AdamId returns the validated App Store numeric id of the request.
func (r AcquireRequest) AdamId() int64 {
	id, _ := r.adamId()
	return id
}

func (r AcquireRequest) adamId() (int64, bool) {
	if appId := strings.TrimSpace(r.AppId); appId != "" {
		if strings.Trim(appId, "0123456789") != "" {
			return 0, false
		}
		return applekit.ParseAppStoreId(appId)
	}
	return applekit.ParseAppStoreId(r.Url)
}

// AcquireResponse is the outcome of adding a free app to the account.
type AcquireResponse struct {
	Ok           bool   `json:"ok"`
	AppId        string `json:"app_id"`
	Status       string `json:"status"`
	AccountEmail string `json:"account_email"`
}
