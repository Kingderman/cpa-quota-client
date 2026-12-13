package quotaclient

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	tierOne = `{"threshold":200000,"input_milli":1500,"output_milli":1000,"cache_read_milli":1000,"cache_creation_milli":1000}`
	tierTwo = `{"threshold":500000,"input_milli":2000,"output_milli":1250,"cache_read_milli":1500,"cache_creation_milli":1750}`
)

func withTiers(price, mode, tiers string) string {
	// 扩展字段可出现在基础字段前面。
	return `{"context_tiers":[` + tiers + `],"context_mode":"` + mode + `",` + price[1:]
}

func TestPriceContractExample(t *testing.T) {
	doc, err := os.ReadFile("../../docs/client-prices.md")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := strings.Cut(string(doc), "```json")
	example, _, end := strings.Cut(code, "```")
	if !ok || !end {
		t.Fatal("价目表契约缺少 JSON 联调示例")
	}
	rows, err := decodePrices([]byte(example), testKey)
	if err != nil || len(rows) != 4 || rows[0].ContextMode != "" || rows[1].ContextMode != "progressive" {
		t.Fatal("契约中的统一报价和阶梯报价无法按示例展开")
	}
	for i, expected := range [][4]string{
		{"5.00", "10.00", "0.125", "0.25"},
		{"7.50", "10.00", "0.125", "0.25"},
		{"10.00", "12.50", "0.1875", "0.4375"},
	} {
		row := rows[i+1]
		display := [4]string{
			FormatTierPrice(row.InputMicro, row.InputMilli),
			FormatTierPrice(row.OutputMicro, row.OutputMilli),
			FormatTierPrice(row.CacheReadMicro, row.CacheReadMilli),
			FormatTierPrice(row.CacheCreationMicro, row.CacheCreationMilli),
		}
		if display != expected {
			t.Fatalf("契约示例第 %d 档单价与说明不符：%v", i+1, display)
		}
	}
}

func TestFetchContextPrices(t *testing.T) {
	model := strings.Replace(samplePrice, "示例/model-1", "tier-model", 1)
	for _, mode := range []string{"whole", "progressive"} {
		t.Run(mode, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.RequestURI != "/team"+pricesPath ||
					!slices.Equal(r.Header.Values("Authorization"), []string{"Bearer " + testKey}) ||
					r.Header.Get("Cache-Control") != "no-store" || r.ContentLength != 0 {
					t.Error("分段报价不应改变请求接口、上传上下文或使用其他凭据")
				}
				fmt.Fprintf(w, `{"items":[%s,%s]}`, samplePrice, withTiers(model, mode, tierOne+","+tierTwo))
			}))
			defer s.Close()
			got, err := (HTTPPriceProvider{}).Fetch(t.Context(), s.URL+"/team/v1", testKey)
			if err != nil || len(got) != 4 || got[0].ContextMode != "" || got[0].Model != "示例/model-1" {
				t.Fatalf("统一报价与分段报价混合返回有误：%v，%v", got, err)
			}
			rows := got[1:]
			for i, want := range [][6]int64{
				{0, 200000, 1000, 1000, 1000, 1000},
				{200001, 500000, 1500, 1000, 1000, 1000},
				{500001, 0, 2000, 1250, 1500, 1750},
			} {
				p := rows[i]
				fields := [...]int64{p.MinContextTokens, p.MaxContextTokens, p.InputMilli, p.OutputMilli, p.CacheReadMilli, p.CacheCreationMilli}
				if fields != want || p.ContextMode != mode || p.Model != "tier-model" || p.Currency != "USD" ||
					p.InputMicro != 1234567 || p.OutputMicro != math.MaxInt64 || p.CacheReadMicro != 1 || p.CacheCreationMicro != 0 {
					t.Fatalf("第 %d 行区间、倍率或基础单价有误：%+v", i+1, p)
				}
			}
			for length, want := range map[int64]int{0: 0, 200000: 0, 200001: 1, 500000: 1, 500001: 2, math.MaxInt64: 2} {
				for i, row := range rows {
					contains := length >= row.MinContextTokens && (row.MaxContextTokens == 0 || length <= row.MaxContextTokens)
					if contains != (i == want) {
						t.Fatalf("区间重叠或断档，长度 %d 应仅落在第 %d 行", length, want+1)
					}
				}
			}
		})
	}
}

func TestPriceTierLimitsAndDefaults(t *testing.T) {
	const max = `{"threshold":9007199254740991,"input_milli":1,"output_milli":1000000,"cache_read_milli":1,"cache_creation_milli":1000000}`
	for _, mode := range []string{`"context_mode":"",`, ""} {
		item := strings.Replace(withTiers(samplePrice, "", max), `"context_mode":"",`, mode, 1)
		rows, err := decodePrices([]byte(`{"items":[`+item+`]}`), testKey)
		if err != nil || len(rows) != 2 || rows[0].ContextMode != "whole" || rows[1].MinContextTokens != 1<<53 ||
			rows[1].InputMilli != 1 || rows[1].OutputMilli != 1_000_000 {
			t.Fatalf("合法上限或默认模式错误：%v，%v", rows, err)
		}
	}
	flat, _ := decodePrices([]byte(`{"items":[`+samplePrice+`]}`), testKey)
	empty, err := decodePrices([]byte(`{"items":[`+withTiers(samplePrice, "", "")+`]}`), testKey)
	if err != nil || !slices.Equal(flat, empty) {
		t.Fatal("空阶梯应兼容统一报价")
	}
	var tiers []string
	for i := 1; i <= 33; i++ {
		tiers = append(tiers, strings.Replace(tierOne, "200000", fmt.Sprint(i), 1))
	}
	var items []string
	// 124 × 33 + 4 = 4096 条展开行。额外一个模型会超限。
	for i := 0; i < 125; i++ {
		n := 32
		if i == 124 {
			n = 3
		}
		model := strings.Replace(samplePrice, "model-1", fmt.Sprintf("model-%d", i), 1)
		items = append(items, withTiers(model, "whole", strings.Join(tiers[:n], ",")))
	}
	body := strings.Join(items, ",")
	got, err := decodePrices([]byte(`{"items":[`+body+`]}`), testKey)
	if err != nil || len(got) != maxPrices {
		t.Fatal("每模型 32 个阈值且共 4096 行应通过")
	}
	for _, bad := range []string{
		body + "," + strings.Replace(samplePrice, "model-1", "other", 1),
		withTiers(samplePrice, "whole", strings.Join(tiers, ",")),
	} {
		if rows, err := decodePrices([]byte(`{"items":[`+bad+`]}`), testKey); err != errPricesReply || rows != nil {
			t.Fatal("阈值或展开行数超限未拒绝")
		}
	}
}

func TestPriceTiersRejectPartialAndInvalid(t *testing.T) {
	item := withTiers(samplePrice, "whole", tierOne)
	edit := func(old, new string) string { return strings.Replace(item, old, new, 1) }
	bad := []string{
		edit("whole", "other"), edit(`"whole"`, "null"), edit(`"whole"`, `"whole","context_mode":"whole"`),
		edit(`"context_tiers":`, `"context_tiers":[],"context_tiers":`),
		edit("["+tierOne+"]", "null"), edit("["+tierOne+"]", "{}"), edit("["+tierOne+"]", "[]"),
		edit(`"context_tiers":[`+tierOne+`],`, ""),
		edit(tierOne, "null"), edit(tierOne, "{}"), edit(tierOne, tierOne+","+tierOne),
		edit(tierOne, tierTwo+","+tierOne), edit(`"threshold":`, `"threshold":1,"threshold":`),
		edit(`"output_milli":`, `"price_input":1,"output_milli":`),
		edit(`,"cache_read_milli":1000`, ""), edit("cache_read_milli", "CACHE_READ_MILLI"),
		edit("model-1", "sk-private"), item + "," + samplePrice,
	}
	for _, n := range []string{"0", "-1", "1.5", "1e2", "null", "false", `"2"`, "[]", "{}", "9007199254740992", "9223372036854775808"} {
		bad = append(bad, edit("200000", n), edit("1500", n))
	}
	for field, value := range map[string]string{"input_milli": "1500", "output_milli": "1000", "cache_read_milli": "1000", "cache_creation_milli": "1000"} {
		key := `"` + field + `":`
		bad = append(bad, edit(key, key+"1000,"+key), edit(key+value, key+"1000001"), edit(key+value, key+"0"))
	}
	prefix := strings.Replace(samplePrice, "model-1", "plain", 1)
	for i, b := range bad {
		rows, err := decodePrices([]byte(`{"items":[`+prefix+","+b+`]}`), testKey)
		if rows != nil || err != errPricesReply {
			t.Errorf("第 %d 个坏阶梯没有触发整表拒绝", i)
		}
	}
}

func TestFormatTierPriceAndMultiplier(t *testing.T) {
	for _, tc := range []struct {
		micro, milli int64
		want         string
	}{
		{1234567, 0, "1.234567"}, {1234567, 1000, "1.234567"}, {1234567, 1500, "1.8518505"},
		{1, 1, "0.000000001"}, {1, 1001, "0.000001001"}, {0, 1750, "0.00"},
		{5_000_000, 1500, "7.50"}, {math.MaxInt64, 1, "9223372036.854775807"},
		{math.MaxInt64, 1_000_000, "9223372036854775.807"},
	} {
		if got := FormatTierPrice(tc.micro, tc.milli); got != tc.want {
			t.Errorf("%d × %d 显示为 %s，期望 %s", tc.micro, tc.milli, got, tc.want)
		}
	}
	for milli, want := range map[int64]string{0: "1×", 1: "0.001×", 1000: "1×", 1500: "1.5×", 1750: "1.75×", 1_000_000: "1000×"} {
		if got := FormatMultiplier(milli); got != want {
			t.Errorf("%d 显示为 %s，期望 %s", milli, got, want)
		}
	}
}
