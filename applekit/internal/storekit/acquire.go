package storekit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"howett.net/plist"

	"github.com/hyperion-cs/appleseum/applekit/internal/httpx"
	"github.com/hyperion-cs/appleseum/applekit/internal/plistutil"
)

const (
	// AcquireStatusAcquired is a newly granted free license.
	AcquireStatusAcquired = "acquired"
	// AcquireStatusAlreadyOwned is a license the account already had.
	AcquireStatusAlreadyOwned = "already_owned"
)

const (
	acquirePricingParameters = "STDQ"
	acquireFallbackPath      = "/WebObjects/MZBuy.woa/wa/buyProduct"
	acquireMaxResponseSize   = 4_194_304
	acquireLookupMaxSize     = 1_048_576
	acquireMaxAttempts       = 6
	acquireFreePrice         = "0"
)

var (
	// ErrAppNotFree rejects paid apps before any purchase request is sent.
	ErrAppNotFree = errors.New("app is not free: paid apps cannot be acquired")
	// ErrAppPriceUnknown means the public App Store lookup did not confirm a zero price.
	ErrAppPriceUnknown = errors.New("app price could not be verified as free")
)

// AcquireResult is the outcome of obtaining a free App Store license.
type AcquireResult struct {
	AppId  int64
	Status string
}

// Acquire obtains a free license for appId through Apple's buyProduct endpoint.
// The price is checked through the public App Store lookup first: a paid app or
// an app whose price is unknown never reaches the purchase endpoint.
func (s *Session) Acquire(ctx context.Context, appId int64) (AcquireResult, error) {
	if appId <= 0 {
		return AcquireResult{}, errors.New("acquire requires a positive app id")
	}
	if err := ctx.Err(); err != nil {
		return AcquireResult{}, err
	}
	if err := s.confirmFreePrice(ctx, appId); err != nil {
		return AcquireResult{}, err
	}
	endpoint, err := s.buyProductEndpoint()
	if err != nil {
		return AcquireResult{}, err
	}
	kb, err := s.kbsync(ctx)
	if err != nil {
		return AcquireResult{}, err
	}
	body, err := plist.Marshal(map[string]any{
		"appExtVrsId":               "0",
		"buyWithoutAuthorization":   "true",
		"creditDisplay":             "",
		"guid":                      s.Account.Guid,
		"hasAskedToFulfillPreorder": "true",
		"hasBeenAuthedForBuy":       "true",
		"hasDoneAgeCheck":           "true",
		"kbsync":                    kb,
		"needDiv":                   "0",
		"origPage":                  "Software-" + strconv.FormatInt(appId, 10),
		"origPageLocation":          "Buy",
		"price":                     acquireFreePrice,
		"pricingParameters":         acquirePricingParameters,
		"productType":               "C",
		"salableAdamId":             strconv.FormatInt(appId, 10),
		"serialNumber":              deviceSerialNumber(s.Account.Guid),
	}, plist.XMLFormat)
	if err != nil {
		return AcquireResult{}, err
	}
	reqCtx := httpx.WithPlatform(httpx.WithProfile(ctx, httpx.Configurator), s.Platform())
	for attempt := 0; attempt < acquireMaxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return AcquireResult{}, err
		}
		if s.amd.Provider != nil {
			headers, err := s.metadata.Headers()
			if err != nil {
				return AcquireResult{}, err
			}
			req.Header = headers
			if err := s.addAmdHeaders(req.Header); err != nil {
				return AcquireResult{}, err
			}
		} else {
			req.Header.Set("User-Agent", httpx.UserAgentFor(reqCtx))
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
		req.Header.Set("iCloud-DSID", s.Account.DirectoryServicesId)
		req.Header.Set("X-Dsid", s.Account.DirectoryServicesId)
		req.Header.Set("X-Apple-Store-Front", s.Account.StoreFront)
		req.Header.Set("X-Token", s.Account.PasswordToken)
		resp, err := s.Client.Do(req)
		if err != nil {
			return AcquireResult{}, fmt.Errorf("acquire request: %w", err)
		}
		raw, readErr := httpx.ReadResponseBody(resp, acquireMaxResponseSize)
		resp.Body.Close()
		if readErr != nil {
			return AcquireResult{}, readErr
		}
		if action := resp.Header.Get("X-Apple-AMD-Action"); action != "" {
			if s.amd.Provider == nil {
				return AcquireResult{}, fmt.Errorf("acquire requires AMD action %q without a controller", action)
			}
			if attempt == acquireMaxAttempts-1 {
				return AcquireResult{}, errors.New("acquire exceeded the AMD action limit")
			}
			handled, err := s.amd.HandleAction(ctx, s.Client, s.metadata, resp.Header, s.Account.Guid, s.now())
			if err != nil {
				return AcquireResult{}, fmt.Errorf("acquire AMD action: %w", err)
			}
			if handled {
				continue
			}
		}
		if authenticationRejected(resp.StatusCode, raw) {
			return AcquireResult{}, s.rejected("acquire", resp.StatusCode)
		}
		return s.acquireResult(appId, resp.StatusCode, raw)
	}
	return AcquireResult{}, errors.New("acquire exceeded the AMD action limit")
}

// acquireResult classifies Apple's buyProduct reply. An already-owned license
// comes back either as failureType 5002 or as HTTP 500.
func (s *Session) acquireResult(appId int64, status int, raw []byte) (AcquireResult, error) {
	if status == http.StatusInternalServerError && len(bytes.TrimSpace(raw)) == 0 {
		return AcquireResult{AppId: appId, Status: AcquireStatusAlreadyOwned}, nil
	}
	data := map[string]any{}
	decodeErr := decodePlist(raw, &data)
	if status != http.StatusOK {
		if status == http.StatusInternalServerError && decodeErr != nil {
			return AcquireResult{AppId: appId, Status: AcquireStatusAlreadyOwned}, nil
		}
		return AcquireResult{}, fmt.Errorf("acquire HTTP %d", status)
	}
	if decodeErr != nil {
		return AcquireResult{}, fmt.Errorf("acquire response: %w", decodeErr)
	}
	failureType := numToString(data["failureType"])
	if failureType == "5002" {
		return AcquireResult{AppId: appId, Status: AcquireStatusAlreadyOwned}, nil
	}
	if reason := reauthenticationReason(data); reason != "" {
		return AcquireResult{}, s.rejectedFor("acquire", status, reason)
	}
	message := asString(data["customerMessage"])
	if message == "Subscription Required" {
		return AcquireResult{}, errors.New("acquire requires an Apple Arcade subscription")
	}
	if failureType != "" || message != "" {
		return AcquireResult{}, fmt.Errorf("acquire refused: failureType=%q customerMessage=%q", failureType, message)
	}
	if asString(data["jingleDocType"]) != "purchaseSuccess" {
		return AcquireResult{}, errors.New("acquire failed: unexpected response document")
	}
	if result, ok := plistutil.Int64(data["status"]); !ok || result != 0 {
		return AcquireResult{}, errors.New("acquire failed: Apple did not report success")
	}
	s.authenticated()
	return AcquireResult{AppId: appId, Status: AcquireStatusAcquired}, nil
}

// buyProductEndpoint uses the bag's buyProduct URL, or the pod-based Apple path.
func (s *Session) buyProductEndpoint() (string, error) {
	endpoint := s.amd.Bag.BuyProductURL
	if endpoint == "" {
		endpoint = "https://" + s.buyHost() + acquireFallbackPath
	}
	if !httpx.IsAppleUrl(endpoint) {
		return "", errors.New("bag has an invalid buyProduct endpoint")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	query := u.Query()
	query.Set("guid", s.Account.Guid)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

// confirmFreePrice reads the public App Store lookup for the account's
// storefront. Only a confirmed price of zero proceeds to purchase.
func (s *Session) confirmFreePrice(ctx context.Context, appId int64) error {
	country := CountryFromStorefront(s.Account.StoreFront)
	if country == "" {
		country = "us"
	}
	query := url.Values{
		"id":      {strconv.FormatInt(appId, 10)},
		"country": {country},
		"entity":  {"software"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, itunesLookupUrl+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return fmt.Errorf("acquire price lookup: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acquire price lookup HTTP %d", resp.StatusCode)
	}
	raw, err := httpx.ReadResponseBody(resp, acquireLookupMaxSize)
	if err != nil {
		return err
	}
	var reply struct {
		Results []struct {
			TrackId    int64           `json:"trackId"`
			Price      json.RawMessage `json:"price"`
			TrackPrice json.RawMessage `json:"trackPrice"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return fmt.Errorf("acquire price lookup: %w", err)
	}
	for _, result := range reply.Results {
		if result.TrackId != appId {
			continue
		}
		for _, value := range []json.RawMessage{result.Price, result.TrackPrice} {
			price, free, known := parseLookupPrice(value)
			if !known {
				continue
			}
			if !free {
				return fmt.Errorf("%w (price %s)", ErrAppNotFree, price)
			}
			return nil
		}
		return fmt.Errorf("%w: app %d has no price in the store lookup", ErrAppPriceUnknown, appId)
	}
	return fmt.Errorf("%w: app %d is absent from the store lookup", ErrAppPriceUnknown, appId)
}

func parseLookupPrice(raw json.RawMessage) (price string, free, known bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return "", false, false
	}
	if text[0] == '"' {
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "", false, false
		}
		text = strings.TrimSpace(value)
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return text, false, false
	}
	return text, value == 0, true
}
