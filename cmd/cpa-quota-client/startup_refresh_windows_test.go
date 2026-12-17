package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestStartupRefreshKeepsSeparateRequestLifetimes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("unexpected request method")
		}
		switch r.URL.Path {
		case "/v0/resource/plugins/cpa-usage-manager/prices":
			fmt.Fprint(w, `{"items":[{"model":"manual-price","currency":"USD","input_micro":1,"output_micro":2,"cache_read_micro":0,"cache_creation_micro":0}]}`)
		default:
			t.Error("unexpected request")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	a := newDesktop(96)
	defer close(a.done)
	a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: "cum-startup-test_key"}
	a.page = prices
	// Leave both startup results pending independently of a user's price refresh.
	quotaContext, quotaID, _ := a.startupQuota.begin()
	priceContext, priceID, _ := a.startupPrices.begin()
	a.fetch()
	if priceContext.Err() == nil || quotaContext.Err() != nil {
		t.Fatal("manual price refresh should replace only the startup price request")
	}

	a.answers <- reply{id: priceID, startup: refreshStartupPrices, items: []quotaclient.Price{{Model: "old-price"}}}
	a.collect()
	if len(a.catalog.items) != 0 && a.catalog.items[0].Model == "old-price" {
		t.Fatal("a late startup price result replaced manual data")
	}
	if a.request.cancel != nil {
		select {
		case result := <-a.answers:
			a.answers <- result
			a.collect()
		case <-time.After(3 * time.Second):
			t.Fatal("manual price response never arrived")
		}
	}
	if len(a.catalog.items) != 1 || a.catalog.items[0].Model != "manual-price" {
		t.Fatal("manual price response was not applied")
	}
	// A pending startup balance survives navigation.
	a.cancelRequests()
	if !a.quotaLoading() || quotaContext.Err() != nil {
		t.Fatal("navigation cancelled the independent startup balance")
	}
	a.clearRemote()
	a.cfg.APIKey = "cum-changed-test_key"
	a.answers <- reply{id: quotaID, startup: refreshStartupQuota, err: fmt.Errorf("old quota response")}
	a.collect()
	if quotaContext.Err() == nil || a.reading.status != "" || a.quotaLoading() {
		t.Fatal("a response from the previous connection survived a Key change")
	}
}

func TestStartupRefreshConsumesItsOnlyAttemptWithoutAValidSavedKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected request")
		http.NotFound(w, r)
	}))
	defer server.Close()
	for _, cfg := range []quotaclient.Settings{
		{},
		{ServerURL: server.URL},
		{ServerURL: server.URL, APIKey: "invalid"},
	} {
		a := newDesktop(96)
		a.cfg, a.remembered = cfg, true
		a.fetchStartup()
		a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: "cum-synthetic-only"}
		a.fetchStartup()
		if !a.startupFetched || a.startupQuota.id != 0 || a.startupPrices.id != 0 {
			t.Fatal("startup issued a read for invalid settings or tried again after settings changed")
		}
		close(a.done)
	}
}

func TestStartupRefreshSavedConnection(t *testing.T) {
	const key = "cum-startup-test_key"
	const base = "/v0/resource/plugins/cpa-usage-manager/"
	// Neither initial request may depend on the other returning.
	started := make(chan string, 2)
	release := make(chan struct{})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("expected a read with the saved plugin key")
		}
		switch r.URL.Path {
		case base + "quota", base + "prices":
			select {
			case started <- r.URL.Path:
			case <-r.Context().Done():
				return
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			if r.URL.Path == base+"quota" {
				fmt.Fprint(w, `{"quota_version":2,"limits":[{"period":"total","limit_usd":"50.00","remaining_usd":"36.80"}]}`)
			} else {
				fmt.Fprint(w, `{"items":[{"model":"startup-price","currency":"USD","input_micro":1,"output_micro":2,"cache_read_micro":0,"cache_creation_micro":0}]}`)
			}
		case base + "performance":
			fmt.Fprint(w, `{"latest":{"output_tokens":1280,"generation_ms":12500,"ttft_ms":680}}`)
		case base + "banked-resets":
			fmt.Fprint(w, `{"remaining":3,"eligible":true,"has_usage":true,"revision":"60a47de31c221603d99feaa1e084bcaf"}`)
		case base + "vouchers":
			fmt.Fprint(w, `{"revision":"60a47de31c221603d99feaa1e084bcaf","eligible":true,"mode":"increase_limit","spent_micro_usd":13200000,"quota_micro_usd":50000000,"items":[]}`)
		default:
			t.Errorf("unexpected request at startup: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a := newDesktop(96)
	defer close(a.done)
	defer a.clearRemote()
	a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: key}
	a.page, a.compact, a.remembered = overview, true, true
	a.fetchStartup()
	if _, _, hint := a.balanceText(); hint != "正在查询…" || !a.pricesLoading() {
		t.Fatal("compact startup loading state is missing")
	}
	a.changePage(prices, "")
	seen := map[string]bool{}
	for range 2 {
		select {
		case path := <-started:
			seen[path] = true
		case <-time.After(3 * time.Second):
			t.Fatal("startup quota and price requests did not run concurrently")
		}
	}
	close(release)
	if !seen[base+"prices"] || !seen[base+"quota"] {
		t.Fatal("expected exactly one of each initial request")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.collect()
		a.cancelRequests() // Navigation must not drop the subsequent read-only requests.
		a.collectBankedReset()
		if !a.pricesLoading() && !a.quotaLoading() && !a.banked.pending() && a.performanceRequest.cancel == nil && a.vouchers.read.cancel == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	a.fetchStartup()
	amount, pct := a.reading.totalBalance()
	if requests.Load() != 5 || a.vouchers.status.Revision == "" || a.startupQuota.id != 1 || a.startupPrices.id != 1 ||
		amount != "$36.80" || pct != "73.6%" || a.banked.status.Remaining != 3 ||
		a.reading.performance.status != "" || a.reading.performance.description() == "" ||
		len(a.catalog.items) != 1 || a.catalog.items[0].Model != "startup-price" || a.page != prices {
		t.Fatalf("startup snapshot incomplete: %d requests, %s %s, %d cards, %q, %d prices",
			requests.Load(), amount, pct, a.banked.status.Remaining, a.reading.performance.description(), len(a.catalog.items))
	}
}
