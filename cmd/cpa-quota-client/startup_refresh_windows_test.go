package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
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
