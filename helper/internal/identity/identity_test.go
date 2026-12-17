package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
)

func testDERPMap() *tailcfg.DERPMap {
	return &tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{
		7: {RegionID: 7, RegionCode: "test", Nodes: []*tailcfg.DERPNode{{Name: "7a", RegionID: 7, HostName: "derp.invalid"}}},
	}}
}

func writeKey(t *testing.T, path string, regionID tailcfg.DERPRegionID) *tailcat.PrivateKey {
	t.Helper()
	key := tailcat.NewPrivateKey()
	key.Public.RegionID = regionID
	b, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestLoadPinnedKeyUsesSavedRegionAndShortAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.key")
	key := writeKey(t, path, 7)

	loaded, err := LoadOrCreate(context.Background(), path, testDERPMap())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Region == nil || loaded.Region.RegionID != 7 {
		t.Fatalf("region = %+v, want region 7", loaded.Region)
	}
	ci, err := tailcat.ParseAddr(loaded.Addr())
	if err != nil {
		t.Fatal(err)
	}
	if ci.ServerPublic != key.Public.ServerPublic || ci.RegionID != 7 || !ci.PresharedKey.Equal(key.Public.PresharedKey) {
		t.Fatalf("address does not describe the saved key: %+v", ci)
	}
	if len(ci.Region) != 0 {
		t.Fatal("address embeds the full DERP region; want short form")
	}
}

func TestCreateSavesPinnedOwnerOnlyKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "server.key")
	ctx := context.Background()
	created, err := LoadOrCreate(ctx, path, testDERPMap())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved tailcat.PrivateKey
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Public.RegionID != 7 {
		t.Fatalf("saved key region = %v, want pinned 7", saved.Public.RegionID)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("key file mode = %v, want 0600", st.Mode().Perm())
		}
	}
	loaded, err := LoadOrCreate(ctx, path, testDERPMap())
	if err != nil {
		t.Fatal(err)
	}
	if created.Addr() != loaded.Addr() {
		t.Fatal("reloaded key gives a different address")
	}
}

func TestEphemeralAddressesDiffer(t *testing.T) {
	ctx := context.Background()
	a, err := Ephemeral(ctx, testDERPMap())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Ephemeral(ctx, testDERPMap())
	if err != nil {
		t.Fatal(err)
	}
	if a.Addr() == b.Addr() {
		t.Fatal("two ephemeral identities share an address")
	}
}

func TestRejectsIncompleteKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.key")
	writeKey(t, path, -1)
	if _, err := LoadOrCreate(context.Background(), path, testDERPMap()); err == nil {
		t.Fatal("loaded a key without a pinned region")
	}
}

func TestDERPMapCacheRoundTrip(t *testing.T) {
	cache := DERPMapCache{Dir: t.TempDir()}
	url := "https://example.invalid/derpmap.json"
	if err := cache.Put(url, []byte(`{"Regions":{}}`), `"v1"`); err != nil {
		t.Fatal(err)
	}
	data, etag, storedAt, ok := cache.Get(url)
	if !ok || string(data) != `{"Regions":{}}` || etag != `"v1"` {
		t.Fatalf("Get = %q, %q, ok=%v", data, etag, ok)
	}
	if time.Since(storedAt) > time.Minute {
		t.Fatalf("storedAt = %v, want recent", storedAt)
	}
	if err := cache.Put(url, []byte(`{"Regions":{}}`), ""); err != nil {
		t.Fatal(err)
	}
	if _, etag, _, ok := cache.Get(url); !ok || etag != "" {
		t.Fatalf("after clearing etag: ok=%v etag=%q", ok, etag)
	}
}

func TestDERPMapCacheSkipsNetworkFetchWhileFresh(t *testing.T) {
	var requests int
	dm := testDERPMap()
	body, err := json.Marshal(dm)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Etag", `"v1"`)
		w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	expand := func() *tailcfg.DERPRegion {
		ci := tailcat.ConnInfo{RegionID: 7}
		err := ci.Expand(context.Background(), tailcat.DERPMapURL(srv.URL), DERPMapCache{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if len(ci.Region) != 1 {
			t.Fatalf("regions = %v, want 1", ci.Region)
		}
		return ci.Region[0]
	}
	if reg := expand(); reg.RegionID != 7 {
		t.Fatalf("region = %v, want 7", reg.RegionID)
	}
	if requests != 1 {
		t.Fatalf("requests after first expand = %d, want 1", requests)
	}
	if reg := expand(); reg.RegionID != 7 {
		t.Fatalf("region = %v, want 7", reg.RegionID)
	}
	if requests != 1 {
		t.Fatalf("requests after cached expand = %d, want 1", requests)
	}
}
