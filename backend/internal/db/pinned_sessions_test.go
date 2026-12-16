package db

import (
	"context"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/fault"
)

func seedPinnedDevice(t *testing.T, s *Db, id, accountId string) {
	t.Helper()
	uuid := make([]byte, 16)
	uuid[0] = id[0]
	uuid[1] = id[len(id)-1]
	_, err := s.conn.Exec(`INSERT INTO devices(id,account_id,uuid,local_user_id,model,os_version,language,locale,compliance_id,time_zone) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		id, accountId, uuid, "tester", "MacBookPro18,1", "26.5", "en-US", "en_US", "compliance", "0")
	if err != nil {
		t.Fatal(err)
	}
}

func TestPinnedSessionsSaveListSyncSwitchAndUnpin(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO accounts(id,name) VALUES('owner-a','A'),('owner-b','B')"); err != nil {
		t.Fatal(err)
	}
	seedPinnedDevice(t, s, "device-a", "owner-a")
	seedPinnedDevice(t, s, "device-b", "owner-b")
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,device_id,csrf,secrets,storefront,authenticated_at,last_success_at) VALUES('local','local','device-b','csrf',?,'143469-12,29','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z')", []byte("sealed-b")); err != nil {
		t.Fatal(err)
	}
	paramsA := applekit.SessionParameters{
		Storefront: "143469-12,29", Pod: "42",
		AuthenticatedAt: time.Unix(1_700_000_000, 0), LastSuccessAt: time.Unix(1_700_000_100, 0),
		Bag: applekit.ServiceBag{BuyProductURL: "https://p42-buy.itunes.apple.com/WebObjects/MZBuy.woa/wa/buyProduct"},
	}
	input := PinnedSessionWrite{ScopeId: "local", DeviceId: "device-a", Owner: "owner-a", Email: "a@example.test", Name: "Alice", Parameters: paramsA, Sealed: []byte("sealed-a"), PasswordSaved: true}
	idA, err := s.PinSession(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Sealed = []byte("sealed-a2")
	if again, err := s.PinSession(ctx, input); err != nil || again != idA {
		t.Fatalf("pinning again changed id: %s %v", again, err)
	}
	if _, err := s.PinSession(ctx, PinnedSessionWrite{ScopeId: "other", DeviceId: "device-b", Owner: "owner-b", Email: "b@example.test", Name: "Bob", Parameters: paramsA, Sealed: []byte("sealed-other")}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListPinnedSessions(ctx, "local")
	if err != nil || len(list) != 1 || list[0].Id != idA || list[0].Email != "a@example.test" || list[0].Storefront != "143469-12,29" {
		t.Fatalf("unexpected local list: %+v %v", list, err)
	}
	if other, err := s.ListPinnedSessions(ctx, "other"); err != nil || len(other) != 1 || other[0].Owner != "owner-b" {
		t.Fatalf("scopes not isolated: %+v %v", other, err)
	}
	record, err := s.ReadPinnedSession(ctx, "local", idA)
	if err != nil || record.Owner != "owner-a" || string(record.Sealed) != "sealed-a2" || record.DeviceId != "device-a" || !record.PasswordSaved || record.Parameters.Bag.BuyProductURL == "" || !record.Parameters.AuthenticatedAt.Equal(paramsA.AuthenticatedAt) {
		t.Fatalf("unexpected saved session: %+v %v", record, err)
	}
	if _, err := s.ReadPinnedSession(ctx, "other", idA); !fault.Is(err, fault.NotFound) {
		t.Fatalf("foreign scope read succeeded: %v", err)
	}
	if ok, err := s.HasPinnedSession(ctx, "local", "owner-a"); err != nil || !ok {
		t.Fatalf("pinned flag lost: %v %v", ok, err)
	}
	if ok, err := s.HasPinnedSession(ctx, "local", "owner-b"); err != nil || ok {
		t.Fatalf("wrong pinned flag: %v %v", ok, err)
	}
	input.Sealed = []byte("sealed-a3")
	input.Parameters.LastSuccessAt = time.Unix(1_700_000_200, 0)
	if err = s.SyncPinnedSession(ctx, input); err != nil {
		t.Fatal(err)
	}
	if record, err = s.ReadPinnedSession(ctx, "local", idA); err != nil || string(record.Sealed) != "sealed-a3" || !record.Parameters.LastSuccessAt.Equal(input.Parameters.LastSuccessAt) {
		t.Fatalf("sync lost: %+v %v", record, err)
	}
	unknown := input
	unknown.Owner = "owner-unknown"
	if err = s.SyncPinnedSession(ctx, unknown); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasPinnedSession(ctx, "local", "owner-unknown"); ok {
		t.Fatal("sync created a snapshot")
	}
	switched, err := s.SwitchToPinnedSession(ctx, "local", "local", idA)
	if err != nil || switched.Owner != "owner-a" || string(switched.Sealed) != "sealed-a3" {
		t.Fatalf("switch failed: %+v %v", switched, err)
	}
	var deviceId, storefront, secrets string
	var accountId string
	if err = s.conn.QueryRow("SELECT COALESCE(device_id,''),storefront,secrets FROM sessions WHERE id='local'").Scan(&deviceId, &storefront, &secrets); err != nil || deviceId != "device-a" || storefront != "143469-12,29" || secrets != "sealed-a3" {
		t.Fatalf("active session not adopted: %s %s %s %v", deviceId, storefront, secrets, err)
	}
	if err = s.conn.QueryRow("SELECT COALESCE(account_id,'') FROM devices WHERE id='device-a'").Scan(&accountId); err != nil || accountId != "owner-a" {
		t.Fatalf("device not rebound: %s %v", accountId, err)
	}
	if _, err = s.SwitchToPinnedSession(ctx, "local", "local", "missing"); !fault.Is(err, fault.NotFound) {
		t.Fatalf("missing snapshot accepted: %v", err)
	}
	if err = s.UnpinSession(ctx, "local", idA); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReadPinnedSession(ctx, "local", idA); !fault.Is(err, fault.NotFound) {
		t.Fatalf("unpinned snapshot remains: %v", err)
	}
	if err = s.UnpinSession(ctx, "local", idA); !fault.Is(err, fault.NotFound) {
		t.Fatalf("unpinning twice did not report missing: %v", err)
	}
	if _, err = s.PinSession(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err = s.UnpinOwnerSession(ctx, "local", "owner-a"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasPinnedSession(ctx, "local", "owner-a"); ok {
		t.Fatal("owner unpin left snapshot")
	}
}
