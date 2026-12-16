package quotaclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"

	"github.com/Kingderman/cpa-quota-client/internal/money"
)

const quotaVersion2 = 2
const monetaryPeriods = 5 // window, daily, weekly, monthly, and total (not concurrent)

var (
	errQuotaData    = errors.New("额度数据异常，请检查服务器响应")
	errQuotaVersion = errors.New("不支持服务器的额度协议版本，请检查客户端版本")
)

type wireQuotaV2Limit struct {
	Period        string          `json:"period"`
	WindowMinutes json.RawMessage `json:"window_minutes"`
	LimitUSD      json.RawMessage `json:"limit_usd"`
	RemainingUSD  json.RawMessage `json:"remaining_usd"`
}

// decodeQuotaV2 treats each response as one full snapshot. Only the cap from
// the same row and response is used; no legacy percentage is consulted.
func decodeQuotaV2(rawLimits, rawSpent json.RawMessage) (Result, error) {
	var wire []wireQuotaV2Limit
	if json.Unmarshal(rawLimits, &wire) != nil || wire == nil || len(wire) > monetaryPeriods {
		return Result{}, errQuotaData
	}
	out := Result{QuotaVersion: quotaVersion2, Limits: make([]Limit, 0, len(wire))}
	if rawSpent != nil {
		if len(wire) != 0 || !decodeQuotaUSD(rawSpent, &out.SpentUSD) {
			return Result{}, errQuotaData
		}
	}

	var ordered [monetaryPeriods]Limit
	for _, w := range wire {
		i := limitIndex(w.Period)
		if i < 0 || i >= monetaryPeriods || ordered[i].Period != "" {
			return Result{}, errQuotaData
		}
		row := Limit{Period: w.Period}
		if w.Period == "window" {
			if json.Unmarshal(w.WindowMinutes, &row.WindowMinutes) != nil || row.WindowMinutes <= 0 {
				return Result{}, errQuotaData
			}
		} else if w.WindowMinutes != nil {
			return Result{}, errQuotaData
		}
		limit, cap, capOK := quotaUSD(w.LimitUSD)
		usd, left, leftOK := quotaUSD(w.RemainingUSD)
		if !capOK || !leftOK || cap < 0 || left < 0 || left > cap {
			return Result{}, errQuotaData
		}
		row.LimitUSD, row.RemainingUSD = limit, usd
		row.RemainingPercent = monetaryPercent(cap, left)
		ordered[i] = row
	}
	for _, row := range ordered {
		if row.Period != "" {
			out.Limits = append(out.Limits, row)
		}
	}
	return out, nil
}

func monetaryPercent(cap, left money.Micro) json.Number {
	if cap == 0 {
		return "0.0"
	}
	// Inputs are validated: 0 <= left <= cap, so the 128-bit quotient is at most 1000.
	hi, lo := bits.Mul64(uint64(left), 1000)
	tenths, _ := bits.Div64(hi, lo, uint64(cap))
	return json.Number(fmt.Sprintf("%d.%d", tenths/10, tenths%10))
}
