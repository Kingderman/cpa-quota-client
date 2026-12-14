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
}

type Limit struct {
	Period           string      `json:"period"`
	WindowMinutes    int64       `json:"window_minutes,omitempty"`
	RemainingPercent json.Number `json:"remaining_percent"`
	RemainingUSD     string      `json:"remaining_usd,omitempty"`
}

type Result struct {
	FiveHour        Window  `json:"five_hour"`
	Weekly          Window  `json:"weekly"`
	Limits          []Limit `json:"limits,omitzero"`
	SpentUSD        string  `json:"spent_usd,omitempty"`
	AmountsIncluded bool    `json:"amounts_included,omitempty"`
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

// Rows 只返回已启用的限额及服务器允许展示的累计金额。
// 旧版无可显示的限额时返回空列表，由前端提示旧版接口没有可展示的数据。
func (r Result) Rows() []Row {
	rows := make([]Row, 0, len(r.Limits)+1)
	if r.Limits == nil {
		if r.FiveHour.Status == "limited" && r.FiveHour.RemainingPercent != nil {
			rows = append(rows, Row{"5 小时剩余", r.FiveHour.RemainingPercent.String() + "%"})
		}
		if r.Weekly.Status == "limited" && r.Weekly.RemainingPercent != nil {
			rows = append(rows, Row{"本周剩余", r.Weekly.RemainingPercent.String() + "%"})
		}
		return rows
	}
	for _, limit := range r.Limits {
		if label := limit.label(); label != "" {
			rows = append(rows, Row{label, limit.RemainingPercent.String() + "%"})
		}
	}
	if len(r.Limits) == 0 && r.SpentUSD != "" {
		rows = append(rows, Row{"累计花费", "$" + r.SpentUSD})
	}
	return rows
}

// AmountRows only uses exact amounts supplied by the server. A row can have
// a percentage but no monetary cap, e.g. a token or concurrency limit.
func (r Result) AmountRows() []Row {
	if !r.AmountsIncluded {
		return nil
	}
	if len(r.Limits) == 0 {
		return r.Rows() // metered spending is not remaining money
	}
	rows := make([]Row, 0, len(r.Limits))
	for _, limit := range r.Limits {
		label := limit.label()
		if label == "" {
			continue
		}
		value := "未设金额"
		if limit.Period == "concurrent" {
			value = "不适用"
		} else if limit.RemainingUSD != "" {
			value = "$" + limit.RemainingUSD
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
	Status    string          `json:"status"`
	Remaining json.RawMessage `json:"remaining_percent"`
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
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return Result{}, errReply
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
	limits, spent, err := decodeLimits(wire.Limits, wire.SpentUSD, amounts)
	if err != nil {
		return Result{}, err
	}
	return Result{FiveHour: fiveHour, Weekly: weekly, Limits: limits, SpentUSD: spent, AmountsIncluded: amounts}, nil
}

func decodeLimits(raw, rawSpent json.RawMessage, amounts bool) ([]Limit, string, error) {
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
		remaining, err := decodePercent(w.Remaining)
		if err != nil {
			return nil, "", err
		}
		var usd string
		if amounts && w.RemainingUSD != nil {
			if w.Period == "concurrent" || !decodeQuotaUSD(w.RemainingUSD, &usd) {
				return nil, "", errReply
			}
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

func decodeQuotaUSD(raw json.RawMessage, dest *string) bool {
	if json.Unmarshal(raw, dest) != nil || !spentUSDPattern.MatchString(*dest) {
		return false
	}
	_, err := money.ParseUSD(*dest)
	return err == nil
}

func decodeWindow(raw json.RawMessage, five bool) (Window, error) {
	var w wireWindow
	if err := json.Unmarshal(raw, &w); err != nil {
		return Window{}, errReply
	}
	switch w.Status {
	case "unlimited", "not_five_hour":
		if (w.Status == "not_five_hour" && !five) || !bytes.Equal(w.Remaining, []byte("null")) {
			return Window{}, errReply
		}
		return Window{Status: w.Status}, nil
	case "limited":
		n, err := decodePercent(w.Remaining)
		if err != nil {
			return Window{}, err
		}
		return Window{Status: w.Status, RemainingPercent: &n}, nil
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
