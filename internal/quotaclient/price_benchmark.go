package quotaclient

import (
	"math/big"
	"strings"
)

const cnyPerUSD = 7

// IsStandard 标识仅用作费用倍率基准的模型。按价目表的去重规则匹配完整模型名。
func (p Price) IsStandard() bool {
	return strings.ToLower(p.Model) == "standard"
}

// PriceBenchmark 只保留这次同步中各币种 standard 的非缓存输入基础现价。
type PriceBenchmark struct {
	refs map[string]priceReference
}

type priceReference struct {
	baseRows   int
	inputMicro int64
}

// NewPriceBenchmark 必须在隐藏 standard 前调用。阶梯价展开后只有起点为零的行是基础档。
func NewPriceBenchmark(raw []Price) PriceBenchmark {
	b := PriceBenchmark{refs: make(map[string]priceReference, 2)}
	for _, p := range raw {
		if !p.IsStandard() {
			continue
		}
		ref := b.refs[p.Currency]
		if p.MinContextTokens == 0 {
			ref.baseRows++
			ref.inputMicro = p.InputMicro
		}
		b.refs[p.Currency] = ref // 缺基础档也算已提供该币种，不能用另一币种掩盖坏数据。
	}
	return b
}

// Label 用本档折后输入单价除以 standard 的折后基础输入价。各档独立，不累乘，
// 不叠加折扣或基准模型的阶梯倍率。分段计价时展示的是本段倍率而非整笔加权倍率。
// 优先同币种，只有缺少同币种基准时才按固定汇率跨币种比较。无法比较时返回空串。
func (b PriceBenchmark) Label(p Price) string {
	if p.InputMicro < 0 || p.InputMilli < 0 || p.InputMilli > maxMultiplier ||
		(p.Currency != "USD" && p.Currency != "CNY") {
		return ""
	}
	ref, same := b.refs[p.Currency]
	if !same {
		if p.Currency == "USD" {
			ref = b.refs["CNY"]
		} else {
			ref = b.refs["USD"]
		}
	}
	if ref.baseRows != 1 || ref.inputMicro <= 0 {
		return ""
	}

	// 先在有理数上完成换算，再一次性四舍五入，避免 int64 溢出和浮点舍入误差。
	ratio := big.NewRat(p.InputMicro, ref.inputMicro)
	if p.InputMilli != 0 && p.InputMilli != baseMilli {
		ratio.Mul(ratio, big.NewRat(p.InputMilli, baseMilli))
	}
	if !same {
		fx := big.NewRat(cnyPerUSD, 1)
		if p.Currency == "USD" {
			ratio.Mul(ratio, fx)
		} else {
			ratio.Quo(ratio, fx)
		}
	}
	return "x" + strings.TrimSuffix(strings.TrimRight(ratio.FloatString(2), "0"), ".")
}
