package quotaclient

import (
	"math"
	"testing"
)

func TestFormatUSDPriceInCNY(t *testing.T) {
	cases := []struct {
		micro, milli int64
		want         string
	}{
		{0, 0, "0.00"},
		{1, 0, "0.000007"},
		{1, 1, "0.000000007"},
		{1_234_567, 1000, "8.641969"},
		{5_000_000, 1500, "52.50"},
		{math.MaxInt64, 0, "64563604257983.430649"},
		{math.MaxInt64, 1_000_000, "64563604257983430.649"},
	}
	for _, tc := range cases {
		if got := FormatUSDPriceInCNY(tc.micro, tc.milli); got != tc.want {
			t.Errorf("FormatUSDPriceInCNY(%d, %d) = %q, want %q", tc.micro, tc.milli, got, tc.want)
		}
	}
}
