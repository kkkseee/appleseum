package integration_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/wire"
)

func signInByCode(signIn func(ctx context.Context, email, password, code string) (account.Session, error)) *testApple {
	return &testApple{signIn: func(ctx context.Context, email, password, code string) (account.Session, error) {
		if code == "" {
			return nil, applekit.ErrTwoFactorRequired
		}
		return signIn(ctx, email, password, code)
	}}
}

func loginWithCode(t *testing.T, h *harness, email string) {
	t.Helper()
	h.request(t, "POST", "/api/login", wire.LoginRequest{Email: email, Password: "password-marker"}, 401, nil)
	h.request(t, "POST", "/api/login", wire.LoginRequest{Email: email, Password: "password-marker", Code: "123456"}, 200, nil)
}

func savedAccounts(t *testing.T, h *harness) wire.SavedAccounts {
	t.Helper()
	var saved wire.SavedAccounts
	h.request(t, "GET", "/api/accounts/saved", nil, 200, &saved)
	return saved
}

func TestSavedAccountsSurviveLogoutAndSwitch(t *testing.T) {
	dir := t.TempDir()
	h := rememberedHarness(t, server.Config{DataDir: dir, Apple: signInByCode(func(_ context.Context, email, _, _ string) (account.Session, error) {
		return &fakeApple{owner: strings.Split(email, "@")[0]}, nil
	})})
	defer stopRemembered(h)

	loginWithCode(t, h, "alice@example.test")
	saved := savedAccounts(t, h)
	if saved.ActiveSessionId != "local" || len(saved.Accounts) != 1 || saved.Accounts[0].Email != "alice@example.test" || saved.Accounts[0].Pinned {
		t.Fatalf("unexpected initial saved accounts: %+v", saved)
	}
	h.request(t, "POST", "/api/accounts/pin", wire.PinRequest{SessionId: saved.ActiveSessionId, Pinned: true}, 200, &saved)
	if len(saved.Accounts) != 1 || !saved.Accounts[0].Pinned {
		t.Fatalf("active account not marked saved: %+v", saved)
	}
	h.request(t, "POST", "/api/logout", nil, 204, nil)
	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account != nil {
		t.Fatal("logout kept the active account")
	}
	saved = savedAccounts(t, h)
	if len(saved.Accounts) != 1 || !saved.Accounts[0].Pinned || saved.Accounts[0].Email != "alice@example.test" || saved.Accounts[0].SessionId == saved.ActiveSessionId {
		t.Fatalf("saved account lost on logout: %+v", saved)
	}
	var raw struct {
		Accounts []map[string]any `json:"accounts"`
	}
	h.request(t, "GET", "/api/accounts/saved", nil, 200, &raw)
	allowed := map[string]bool{"session_id": true, "email": true, "name": true, "country": true, "storefront": true, "pinned": true}
	for key := range raw.Accounts[0] {
		if !allowed[key] {
			t.Fatalf("saved account exposes unexpected field %q", key)
		}
	}
	snapshotAlice := saved.Accounts[0].SessionId
	var accountInfo wire.Account
	h.request(t, "POST", "/api/accounts/switch", wire.SwitchRequest{SessionId: snapshotAlice}, 200, &accountInfo)
	if accountInfo.Email != "alice@example.test" || accountInfo.Id != "alice" {
		t.Fatalf("switch returned another account: %+v", accountInfo)
	}
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account == nil || state.Account.Id != "alice" || !savedAccounts(t, h).Accounts[0].Pinned {
		t.Fatalf("switched account not active or no longer saved: %+v", state.Account)
	}

	h.request(t, "POST", "/api/logout", nil, 204, nil)
	loginWithCode(t, h, "bob@example.test")
	saved = savedAccounts(t, h)
	h.request(t, "POST", "/api/accounts/pin", wire.PinRequest{SessionId: saved.ActiveSessionId, Pinned: true}, 200, &saved)
	h.request(t, "POST", "/api/logout", nil, 204, nil)
	saved = savedAccounts(t, h)
	if len(saved.Accounts) != 2 {
		t.Fatalf("expected two saved accounts, got %+v", saved)
	}
	ids := map[string]string{}
	for _, item := range saved.Accounts {
		ids[item.Email] = item.SessionId
	}
	h.request(t, "POST", "/api/accounts/switch", wire.SwitchRequest{SessionId: ids["alice@example.test"]}, 200, &accountInfo)
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account == nil || state.Account.Id != "alice" {
		t.Fatalf("switch to alice failed: %+v", state.Account)
	}
	if saved = savedAccounts(t, h); len(saved.Accounts) != 2 || saved.Accounts[0].Email != "alice@example.test" || !saved.Accounts[0].Pinned || saved.Accounts[1].Email != "bob@example.test" {
		t.Fatalf("switch erased another saved session: %+v", saved)
	}
	h.request(t, "POST", "/api/accounts/switch", wire.SwitchRequest{SessionId: ids["bob@example.test"]}, 200, &accountInfo)
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account == nil || state.Account.Id != "bob" {
		t.Fatalf("switch to bob failed: %+v", state.Account)
	}
	h.request(t, "POST", "/api/logout", nil, 204, nil)
	if saved = savedAccounts(t, h); len(saved.Accounts) != 2 {
		t.Fatalf("logout erased saved sessions: %+v", saved)
	}
	h.request(t, "POST", "/api/accounts/pin", wire.PinRequest{SessionId: ids["bob@example.test"], Pinned: false}, 200, &saved)
	if len(saved.Accounts) != 1 || saved.Accounts[0].Email != "alice@example.test" {
		t.Fatalf("unpin did not remove only bob: %+v", saved)
	}
}

type acquireApple struct {
	fakeApple
	acquire func(ctx context.Context, appId int64) (applekit.AcquireResult, error)
}

func (f *acquireApple) Acquire(ctx context.Context, appId int64) (applekit.AcquireResult, error) {
	return f.acquire(ctx, appId)
}

func TestAcquireEndpointAcquiresFreeAppAndMapsErrors(t *testing.T) {
	dir := t.TempDir()
	var acquired []int64
	var usedBy []string
	h := rememberedHarness(t, server.Config{DataDir: dir, Apple: signInByCode(func(_ context.Context, email, _, _ string) (account.Session, error) {
		owner := strings.Split(email, "@")[0]
		session := &acquireApple{fakeApple: fakeApple{owner: owner}}
		session.acquire = func(_ context.Context, appId int64) (applekit.AcquireResult, error) {
			acquired = append(acquired, appId)
			usedBy = append(usedBy, owner)
			if appId == 999 {
				return applekit.AcquireResult{}, applekit.ErrAppNotFree
			}
			return applekit.AcquireResult{AppId: appId, Status: applekit.AcquireStatusAcquired}, nil
		}
		return session, nil
	})})
	defer stopRemembered(h)
	loginWithCode(t, h, "buyer@example.test")

	var result wire.AcquireResponse
	h.request(t, "POST", "/api/appstore/acquire", wire.AcquireRequest{Url: "https://apps.apple.com/ru/app/example/id123456789"}, 200, &result)
	if !result.Ok || result.AppId != "123456789" || result.Status != "acquired" || result.AccountEmail != "buyer@example.test" {
		t.Fatalf("unexpected acquire response: %+v", result)
	}
	if len(acquired) != 1 || acquired[0] != 123_456_789 {
		t.Fatalf("fake Apple did not acquire: %v", acquired)
	}
	h.request(t, "POST", "/api/appstore/acquire", wire.AcquireRequest{AppId: "123456789"}, 200, &result)
	if len(acquired) != 2 || acquired[1] != 123_456_789 {
		t.Fatal("numeric app_id not accepted")
	}
	if _, err := deviceDb(t, dir).Exec("INSERT INTO catalog(id,account_id,app_id,name,delisted) VALUES('owned-555','buyer',555,'Owned',0)"); err != nil {
		t.Fatal(err)
	}
	h.request(t, "POST", "/api/appstore/acquire", wire.AcquireRequest{AppId: "555"}, 200, &result)
	if result.Status != "already_owned" || result.AccountEmail != "buyer@example.test" || len(acquired) != 2 {
		t.Fatalf("owned app not skipped: %+v calls=%v", result, acquired)
	}
	var failure struct {
		Code string `json:"code"`
	}
	h.request(t, "POST", "/api/appstore/acquire", wire.AcquireRequest{AppId: "999"}, 422, &failure)
	if failure.Code != "app_not_free" {
		t.Fatalf("paid app mapped to %q", failure.Code)
	}
	for _, input := range []wire.AcquireRequest{
		{Url: "https://evil.example/app/id123"},
		{Url: "http://apps.apple.com/app/id123"},
		{Url: "https://apps.apple.com/ru/app/example"},
		{AppId: "abc"},
		{Url: "https://apps.apple.com/app/id123", AppId: "123"},
	} {
		body := h.request(t, "POST", "/api/appstore/acquire", input, 400, nil)
		var rejected map[string]string
		if err := json.Unmarshal(body, &rejected); err != nil || rejected["code"] != "invalid_request" {
			t.Fatalf("invalid acquire input accepted: %+v %s", input, body)
		}
	}
	if len(acquired) != 3 {
		t.Fatalf("rejected input reached Apple: %v", acquired)
	}

	h.request(t, "POST", "/api/logout", nil, 204, nil)
	loginWithCode(t, h, "second@example.test")
	saved := savedAccounts(t, h)
	h.request(t, "POST", "/api/accounts/pin", wire.PinRequest{SessionId: saved.ActiveSessionId, Pinned: true}, 200, &saved)
	h.request(t, "POST", "/api/logout", nil, 204, nil)
	loginWithCode(t, h, "third@example.test")
	saved = savedAccounts(t, h)
	var secondId string
	for _, item := range saved.Accounts {
		if item.Email == "second@example.test" {
			secondId = item.SessionId
		}
	}
	if secondId == "" {
		t.Fatalf("second account snapshot missing: %+v", saved)
	}
	h.request(t, "POST", "/api/appstore/acquire", wire.AcquireRequest{AppId: "321", SessionId: secondId}, 200, &result)
	if result.AccountEmail != "second@example.test" || result.AppId != "321" || result.Status != "acquired" {
		t.Fatalf("acquire for saved session used wrong account: %+v", result)
	}
	if usedBy[len(usedBy)-1] != "second" {
		t.Fatalf("saved session was not opened: %v", usedBy)
	}
	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account == nil || state.Account.Id != "third" {
		t.Fatalf("acquire for saved session switched active account: %+v", state.Account)
	}
}
