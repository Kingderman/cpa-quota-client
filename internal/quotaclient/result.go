package quotaclient

import (
	"bytes"
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"

	"github.com/Kingderman/cpa-quota-client/internal/money"
)

// Window 保存旧协议的状态和服务端百分比原文。
type Window struct {
	Status           string       `json:"status"`
	RemainingPercent *json.Number `json:"remaining_percent"`
	RemainingUSD     string       `json:"remaining_usd,omitempty"`
}

type Limit struct {
	Period           string      `json:"period"`
	WindowMinutes    int64       `json:"window_minutes,omitempty"`
	LimitUSD         string      `json:"limit_usd,omitempty"`
	RemainingPercent json.Number `json:"remaining_percent,omitempty"`
	RemainingUSD     string      `json:"remaining_usd,omitempty"`
}

type Result struct {
	FiveHour        Window  `json:"five_hour"`
	Weekly          Window  `json:"weekly"`
	Limits          []Limit `json:"limits,omitzero"`
	SpentUSD        string  `json:"spent_usd,omitempty"`
	AmountsIncluded bool    `json:"amounts_included,omitempty"` // legacy capability only
	QuotaVersion    int     `json:"quota_version,omitempty"`
}

// Row 是两端共用的额度展示项。
type Row struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

var limitPeriods = [...]struct {
	period string
	label  string
}{
	{"window", ""},
	{"daily", "今日剩余"},
	{"weekly", "本周剩余"},
	{"monthly", "本月剩余"},
	{"total", "总额度剩余"},
	{"concurrent", "并发剩余"},
}

func limitIndex(period string) int {
	for i, entry := range limitPeriods {
		if entry.period == period {
			return i
		}
	}
	return -1
}

// MonetaryPercent indicates that percentages exclusively reflect monetary caps.
func (r Result) MonetaryPercent() bool { return r.QuotaVersion == quotaVersion2 }

func (r Result) NoMonetaryLimits() bool {
	return r.MonetaryPercent() && len(r.Limits) == 0 && r.SpentUSD == ""
}

const unavailableValue = "暂不可用"

// displayLimits adapts the two historical top-level buckets to the same UI rows.
func (r Result) displayLimits() []Limit {
	if r.Limits != nil {
		return r.Limits
	}
	var limits []Limit
	buckets := [...]struct {
		period  string
		minutes int64
		bucket  Window
	}{
		{"window", 300, r.FiveHour},
		{"weekly", 0, r.Weekly},
	}
	for _, b := range buckets {
		if b.bucket.Status != "limited" {
			continue
		}
		row := Limit{Period: b.period, WindowMinutes: b.minutes, RemainingUSD: b.bucket.RemainingUSD}
		if b.bucket.RemainingPercent != nil {
			row.RemainingPercent = *b.bucket.RemainingPercent
		}
		limits = append(limits, row)
	}
	return limits
}

// Rows preserves historical percentages and uses the locally calculated values for v2.
func (r Result) Rows() []Row {
	limits := r.displayLimits()
	rows := make([]Row, 0, len(limits)+1)
	for _, limit := range limits {
		if label := limit.label(); label != "" {
			value := unavailableValue
			if limit.RemainingPercent != "" {
				value = limit.RemainingPercent.String() + "%"
			}
			rows = append(rows, Row{label, value})
		}
	}
	if len(limits) == 0 && r.SpentUSD != "" {
		rows = append(rows, Row{"累计花费", "$" + r.SpentUSD})
	}
	return rows
}

// AmountRows never reconstructs a balance from a percentage.
func (r Result) AmountRows() []Row {
	limits := r.displayLimits()
	if len(limits) == 0 {
		return r.Rows() // metered spending is not remaining money
	}
	if !r.AmountsIncluded && !r.MonetaryPercent() {
		found := false
		for _, limit := range limits {
			found = found || limit.RemainingUSD != ""
		}
		if !found {
			return nil
		}
	}
	rows := make([]Row, 0, len(limits))
	for _, limit := range limits {
		label := limit.label()
		if label == "" {
			continue
		}
		value := unavailableValue
		switch {
		case limit.RemainingUSD != "":
			value = "$" + limit.RemainingUSD
		case limit.Period == "concurrent":
			value = "不适用"
		case r.AmountsIncluded:
			value = "未设金额"
		}
		rows = append(rows, Row{label, value})
	}
	return rows
}

func (l Limit) label() string {
	i := limitIndex(l.Period)
	if i < 0 {
		return ""
	}
	if l.Period != "window" {
		return limitPeriods[i].label
	}
	minutes, unit := l.WindowMinutes, " 分钟剩余"
	if minutes%60 == 0 {
		minutes /= 60
		unit = " 小时剩余"
	}
	return strconv.FormatInt(minutes, 10) + unit
}

type wireWindow struct {
	Status       string          `json:"status"`
	Remaining    json.RawMessage `json:"remaining_percent"`
	RemainingUSD json.RawMessage `json:"remaining_usd"`
}

type wireLimit struct {
	Period        string          `json:"period"`
	WindowMinutes json.RawMessage `json:"window_minutes"`
	Remaining     json.RawMessage `json:"remaining_percent"`
	RemainingUSD  json.RawMessage `json:"remaining_usd"`
}

var spentUSDPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,12})[.][0-9]{2,6}$`)

func decodeResult(data []byte) (Result, error) {
	var wire struct {
		FiveHour        json.RawMessage `json:"five_hour"`
		Weekly          json.RawMessage `json:"weekly"`
		Limits          json.RawMessage `json:"limits"`
		SpentUSD        json.RawMessage `json:"spent_usd"`
		AmountsIncluded json.RawMessage `json:"amounts_included"`
		QuotaVersion    json.RawMessage `json:"quota_version"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return Result{}, errReply
	}
	if wire.QuotaVersion != nil {
		var v int
		if json.Unmarshal(wire.QuotaVersion, &v) != nil || v != quotaVersion2 {
			return Result{}, errQuotaVersion
		}
		return decodeQuotaV2(wire.Limits, wire.SpentUSD)
	}
	fiveHour, fiveErr := decodeWindow(wire.FiveHour, true)
	weekly, weekErr := decodeWindow(wire.Weekly, false)
	if wire.Limits == nil {
		if fiveErr != nil || weekErr != nil || wire.SpentUSD != nil {
			return Result{}, errReply
		}
		return Result{FiveHour: fiveHour, Weekly: weekly}, nil
	}
	amounts := bytes.Equal(wire.AmountsIncluded, []byte("true"))
	limits, spent, err := decodeLegacyLimits(wire.Limits, wire.SpentUSD)
	if err != nil {
		return Result{}, err
	}
	return Result{FiveHour: fiveHour, Weekly: weekly, Limits: limits, SpentUSD: spent, AmountsIncluded: amounts}, nil
}

func decodeLegacyLimits(raw, rawSpent json.RawMessage) ([]Limit, string, error) {
	var wire []wireLimit
	if err := json.Unmarshal(raw, &wire); err != nil || wire == nil || len(wire) > len(limitPeriods) {
		return nil, "", errReply
	}
	limits := make([]Limit, 0, len(wire))
	previous := -1
	for _, w := range wire {
		index := limitIndex(w.Period)
		if index <= previous {
			return nil, "", errReply
		}
		previous = index
		var minutes int64
		if w.Period == "window" {
			if err := json.Unmarshal(w.WindowMinutes, &minutes); err != nil || minutes < 1 || minutes > 1440 {
				return nil, "", errReply
			}
		} else if w.WindowMinutes != nil {
			return nil, "", errReply
		}
		remaining, usd, err := decodeLegacyValues(w.Remaining, w.RemainingUSD)
		if err != nil || (w.Period == "concurrent" && usd != "") {
			return nil, "", errReply
		}
		limits = append(limits, Limit{Period: w.Period, WindowMinutes: minutes, RemainingPercent: remaining, RemainingUSD: usd})
	}
	if len(limits) != 0 {
		if rawSpent != nil {
			return nil, "", errReply
		}
		return limits, "", nil
	}
	var spent string
	if !decodeQuotaUSD(rawSpent, &spent) {
		return nil, "", errReply
	}
	return limits, spent, nil
}

func quotaUSD(raw json.RawMessage) (string, money.Micro, bool) {
	var value string
	if json.Unmarshal(raw, &value) != nil || !spentUSDPattern.MatchString(value) {
		return "", 0, false
	}
	micro, err := money.ParseUSD(value)
	return value, micro, err == nil
}

func decodeQuotaUSD(raw json.RawMessage, dest *string) bool {
	value, _, ok := quotaUSD(raw)
	*dest = value
	return ok
}

func decodeLegacyValues(rawPercent, rawUSD json.RawMessage) (json.Number, string, error) {
	var usd string
	if rawUSD != nil && !bytes.Equal(rawUSD, []byte("null")) && !decodeQuotaUSD(rawUSD, &usd) {
		return "", "", errReply
	}
	if rawPercent == nil || bytes.Equal(rawPercent, []byte("null")) {
		if usd != "" {
			return "", usd, nil
		}
		return "", "", errReply
	}
	n, err := decodePercent(rawPercent)
	return n, usd, err
}

func decodeWindow(raw json.RawMessage, five bool) (Window, error) {
	var w wireWindow
	if err := json.Unmarshal(raw, &w); err != nil {
		return Window{}, errReply
	}
	switch w.Status {
	case "unlimited", "not_five_hour":
		if (w.Status == "not_five_hour" && !five) || !bytes.Equal(w.Remaining, []byte("null")) || w.RemainingUSD != nil {
			return Window{}, errReply
		}
		return Window{Status: w.Status}, nil
	case "limited":
		n, usd, err := decodeLegacyValues(w.Remaining, w.RemainingUSD)
		if err != nil {
			return Window{}, err
		}
		out := Window{Status: w.Status, RemainingUSD: usd}
		if n != "" {
			out.RemainingPercent = &n
		}
		return out, nil
	default:
		return Window{}, errReply
	}
}

func decodePercent(raw json.RawMessage) (json.Number, error) {
	// JSON 已验证语法。只接受裸数字，保留服务端给出的十进制字面值。
	if len(raw) == 0 || len(raw) > 32 || raw[0] < '0' || raw[0] > '9' {
		return "", errReply
	}
	n := json.Number(raw)
	v, _, err := big.ParseFloat(n.String(), 10, 128, big.ToNearestEven)
	if err != nil || v.Cmp(big.NewFloat(100)) > 0 {
		return "", errReply
	}
	return n, nil
}
