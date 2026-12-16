package storekit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit/internal/ams"
	"github.com/hyperion-cs/appleseum/applekit/internal/applebackemu"
	"github.com/hyperion-cs/appleseum/applekit/internal/plistutil"
)

const (
	acquireFixtureUrl = "https://p42-buy.itunes.apple.com/WebObjects/MZFinance.woa/wa/buyProduct"
)

func acquireAccount() Account {
	account := downloadAccount()
	account.Pod = "42"
	return account
}

func acquireBackend(t *testing.T, bag ams.Bag, account Account, steps ...applebackemu.Step) (*Session, *applebackemu.Server) {
	t.Helper()
	s, backend := catalogBackend(t, applebackemu.InMemory, steps...)
	s.Account = account
	s.hardware = []byte{0, 17, 34, 51, 68, 85}
	s.amd.Bag = bag
	return s, backend
}

func acquireStep(t *testing.T, account Account, endpoint string, appId int64, response applebackemu.Response) applebackemu.Step {
	t.Helper()
	u, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("guid", account.Guid)
	u.RawQuery = query.Encode()
	expected := map[string]string{
		"appExtVrsId":               "0",
		"buyWithoutAuthorization":   "true",
		"creditDisplay":             "",
		"guid":                      account.Guid,
		"hasAskedToFulfillPreorder": "true",
		"hasBeenAuthedForBuy":       "true",
		"hasDoneAgeCheck":           "true",
		"needDiv":                   "0",
		"origPage":                  fmt.Sprintf("Software-%d", appId),
		"origPageLocation":          "Buy",
		"price":                     "0",
		"pricingParameters":         "STDQ",
		"productType":               "C",
		"salableAdamId":             fmt.Sprintf("%d", appId),
	}
	header := http.Header{
		"Content-Type":        {"application/x-www-form-urlencoded; charset=utf-8"},
		"iCloud-DSID":         {account.DirectoryServicesId},
		"X-Dsid":              {account.DirectoryServicesId},
		"X-Apple-Store-Front": {account.StoreFront},
		"X-Token":             {account.PasswordToken},
	}
	return applebackemu.Step{
		Name: "buy product", Method: http.MethodPost, Url: u.String(), Header: header, Response: response,
		Check: func(request applebackemu.Request) error {
			var body map[string]any
			if _, err := plistutil.Unmarshal(request.Body, &body); err != nil {
				return fmt.Errorf("invalid buyProduct plist: %w", err)
			}
			if len(body) != len(expected)+2 {
				return fmt.Errorf("buyProduct field count %d", len(body))
			}
			for name, value := range expected {
				if body[name] != value {
					return fmt.Errorf("buyProduct field %s mismatch", name)
				}
			}
			if kb, _ := body["kbsync"].(string); kb == "" {
				return errors.New("buyProduct kbsync missing")
			}
			if serial, _ := body["serialNumber"].(string); len(serial) != 10 {
				return errors.New("buyProduct serialNumber invalid")
			}
			return nil
		},
	}
}

func acquireReply(t *testing.T, fields map[string]any) applebackemu.Response {
	t.Helper()
	response, err := applebackemu.PlistResponse(fields)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func freeLookup(t *testing.T, body string) applebackemu.Step {
	t.Helper()
	return lookupStep(t, "kz", []int64{123}, body)
}

func TestAcquireFreeAppUsesBagBuyProduct(t *testing.T) {
	account := acquireAccount()
	steps := []applebackemu.Step{
		freeLookup(t, `{"results":[{"trackId":123,"price":0}]}`),
		acquireStep(t, account, acquireFixtureUrl, 123, acquireReply(t, map[string]any{"jingleDocType": "purchaseSuccess", "status": 0})),
	}
	s, backend := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account, steps...)
	result, err := s.Acquire(context.Background(), 123)
	if err != nil {
		t.Fatal(err)
	}
	if result.AppId != 123 || result.Status != AcquireStatusAcquired {
		t.Fatalf("unexpected acquire result: %+v", result)
	}
	if len(backend.Requests()) != 2 {
		t.Fatalf("expected lookup and buy requests, got %d", len(backend.Requests()))
	}
}

func TestAcquireFallsBackToPodBuyProductEndpoint(t *testing.T) {
	for _, pod := range []string{"42", ""} {
		t.Run("pod-"+pod, func(t *testing.T) {
			account := acquireAccount()
			account.Pod = pod
			host := "buy.itunes.apple.com"
			if pod != "" {
				host = "p" + pod + "-buy.itunes.apple.com"
			}
			endpoint := "https://" + host + acquireFallbackPath
			steps := []applebackemu.Step{
				freeLookup(t, `{"results":[{"trackId":123,"trackPrice":"0"}]}`),
				acquireStep(t, account, endpoint, 123, acquireReply(t, map[string]any{"jingleDocType": "purchaseSuccess", "status": 0})),
			}
			s, _ := acquireBackend(t, ams.Bag{}, account, steps...)
			result, err := s.Acquire(context.Background(), 123)
			if err != nil || result.Status != AcquireStatusAcquired {
				t.Fatalf("fallback acquire failed: %+v %v", result, err)
			}
		})
	}
}

func TestAcquireRejectsPaidAppWithoutPurchaseRequest(t *testing.T) {
	account := acquireAccount()
	s, backend := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account,
		freeLookup(t, `{"results":[{"trackId":123,"price":19.99}]}`))
	_, err := s.Acquire(context.Background(), 123)
	if !errors.Is(err, ErrAppNotFree) {
		t.Fatalf("paid app was not rejected: %v", err)
	}
	if len(backend.Requests()) != 1 {
		t.Fatalf("paid app reached the purchase endpoint: %d requests", len(backend.Requests()))
	}
}

func TestAcquireRejectsUnknownPriceWithoutPurchaseRequest(t *testing.T) {
	account := acquireAccount()
	s, backend := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account,
		freeLookup(t, `{"results":[]}`))
	_, err := s.Acquire(context.Background(), 123)
	if !errors.Is(err, ErrAppPriceUnknown) {
		t.Fatalf("unknown price was not rejected: %v", err)
	}
	if len(backend.Requests()) != 1 {
		t.Fatalf("unknown price reached the purchase endpoint: %d requests", len(backend.Requests()))
	}
}

func TestAcquireReportsAlreadyOwned(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response applebackemu.Response
	}{
		{"license exists", acquireReply(t, map[string]any{"failureType": "5002", "customerMessage": "Already purchased"})},
		{"http 500", applebackemu.Response{StatusCode: 500}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := acquireAccount()
			s, _ := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account,
				freeLookup(t, `{"results":[{"trackId":123,"price":0}]}`),
				acquireStep(t, account, acquireFixtureUrl, 123, tc.response))
			result, err := s.Acquire(context.Background(), 123)
			if err != nil || result.Status != AcquireStatusAlreadyOwned || result.AppId != 123 {
				t.Fatalf("already owned not reported: %+v %v", result, err)
			}
		})
	}
}

func TestAcquireRefusesExpiredSessionAndFailures(t *testing.T) {
	account := acquireAccount()
	s, _ := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account,
		freeLookup(t, `{"results":[{"trackId":123,"price":0}]}`),
		acquireStep(t, account, acquireFixtureUrl, 123, acquireReply(t, map[string]any{"failureType": "2034"})))
	if _, err := s.Acquire(context.Background(), 123); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expired token not classified: %v", err)
	}

	for _, tc := range []struct {
		name     string
		response applebackemu.Response
	}{
		{"failure", acquireReply(t, map[string]any{"failureType": "2059", "customerMessage": "Item temporarily unavailable"})},
		{"not purchased", acquireReply(t, map[string]any{"jingleDocType": "buyProductFailure"})},
		{"status", acquireReply(t, map[string]any{"jingleDocType": "purchaseSuccess", "status": 1})},
		{"http error", applebackemu.Response{StatusCode: 403, Body: []byte("<plist><dict></dict></plist>")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := acquireBackend(t, ams.Bag{BuyProductURL: acquireFixtureUrl}, account,
				freeLookup(t, `{"results":[{"trackId":123,"price":0}]}`),
				acquireStep(t, account, acquireFixtureUrl, 123, tc.response))
			result, err := s.Acquire(context.Background(), 123)
			if err == nil || result.Status != "" {
				t.Fatalf("failure accepted: %+v", result)
			}
		})
	}
}

func TestAcquireRejectsNonAppleBagEndpoint(t *testing.T) {
	account := acquireAccount()
	s, backend := acquireBackend(t, ams.Bag{BuyProductURL: "https://attacker.example/buy"}, account,
		freeLookup(t, `{"results":[{"trackId":123,"price":0}]}`))
	if _, err := s.Acquire(context.Background(), 123); err == nil {
		t.Fatal("non-Apple buyProduct endpoint accepted")
	}
	if len(backend.Requests()) != 1 {
		t.Fatalf("invalid endpoint reached the network: %d requests", len(backend.Requests()))
	}
}
