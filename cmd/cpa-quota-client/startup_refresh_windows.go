package main

type startupRefresh uint8

const (
	manualRefresh startupRefresh = iota
	refreshStartupQuota
	refreshStartupPrices
)

// fetchStartup runs once after the first instance loads the saved connection.
// Its two requests are independent of the current page and of each other.
func (a *desktop) fetchStartup() {
	if a.startupFetched {
		return
	}
	a.startupFetched = true
	if !a.configured() || !a.remembered || a.cfg.Validate() != nil {
		return
	}
	if ctx, id, ok := a.startupQuota.begin(); ok {
		a.fetchRemote(ctx, id, overview, refreshStartupQuota)
	}
	if ctx, id, ok := a.startupPrices.begin(); ok {
		a.fetchRemote(ctx, id, prices, refreshStartupPrices)
	}
	a.refresh()
}

func (a *desktop) cancelStartupRefresh() {
	a.startupQuota.invalidate()
	a.startupPrices.invalidate()
	a.startupQuotaDetails = false
}

func (a *desktop) quotaLoading() bool {
	return a.startupQuota.cancel != nil || a.page == overview && a.request.cancel != nil
}

func (a *desktop) pricesLoading() bool {
	return a.startupPrices.cancel != nil || a.page == prices && a.request.cancel != nil
}
