# Windows 客户端价目表接口

Windows 客户端可解析统一报价和按输入上下文计价的阶梯报价。本文定义客户端同步契约，实际报价取决于服务器是否提供该资源路由。服务端接入后，用户可手动同步当前 Key 可见的模型及价格。客户端不内置报价，不读取管理端的计价规则，也不参与结算。

## 同步请求

`GET /v0/resource/plugins/cpa-usage-manager/prices`

沿用[额度查询](client-quota.md)的 CPA 基础地址、反向代理前缀和插件 Key。客户端只在用户主动同步时请求，凭据只放在 `Authorization: Bearer cum-…` 请求头。请求不含查询参数、模型输入或本地 Codex 数据。无需宿主管理密钥。

非本机连接须使用 HTTPS。客户端不跟随重定向，不自动轮询，不把价格写到磁盘。请求和响应都应使用 `Cache-Control: no-store`。

## 成功响应

服务器返回 HTTP 200 和 UTF-8 JSON。以下联调数据包含一个采用旧格式的统一报价模型和一个有两道阈值的分段计价模型。将 `progressive` 改为 `whole` 即可测试整笔计价。

```json
{
  "items": [
    {
      "model": "example-model",
      "currency": "USD",
      "input_micro": 1000000,
      "output_micro": 2500000,
      "cache_read_micro": 125000,
      "cache_creation_micro": 0
    },
    {
      "model": "example-tiered",
      "currency": "USD",
      "input_micro": 5000000,
      "output_micro": 10000000,
      "cache_read_micro": 125000,
      "cache_creation_micro": 250000,
      "context_mode": "progressive",
      "context_tiers": [
        {
          "threshold": 200000,
          "input_milli": 1500,
          "output_milli": 1000,
          "cache_read_milli": 1000,
          "cache_creation_milli": 1000
        },
        {
          "threshold": 500000,
          "input_milli": 2000,
          "output_milli": 1250,
          "cache_read_milli": 1500,
          "cache_creation_milli": 1750
        }
      ]
    }
  ]
}
```

四项基础单价均按**每百万 Token**计算，单位为指定币种的百万分之一。例如 `cache_read_micro: 125000` 表示每百万个缓存读取 Token 收取 0.125 USD。每个类别的档内标称单价等于对应的基础微单位价格乘以千分倍率再除以十亿。客户端使用整数计算，保留最少 2 位、最多 9 位小数，不提前舍入。

价目表和档位详情默认展示原币种。点击「切换人民币」后，美元报价的基础价和档内标称单价在客户端按 **1 USD = 7 CNY** 换算，显示为 CNY*；原始人民币报价仍为 CNY，不再乘 7。倍率不变。切换无需联网，适用于本次运行，不写入设置，也不改变服务端报价、额度或结算。

## 服务端字段映射

服务端应先按出示的插件 Key 筛选可见模型，解析各模型适用的 Token 规则，再按下表组装响应。不得将管理接口返回的规则对象直接透传，不返回匹配表达式、规则 ID、渠道凭据、汇率或用量明细。

| 客户端字段 | 服务端来源 | 含义 |
| --- | --- | --- |
| `model` | 当前 Key 可用的模型标识 | 1 至 128 个字符，可含中英文、数字、内部空格及 `._/+:@()~-` |
| `currency` | `currency` | 仅 `USD` 或 `CNY` |
| `input_micro` | `price_input` | 非缓存输入基础单价 |
| `output_micro` | `price_output` | 输出基础单价 |
| `cache_read_micro` | `price_cache_read` | 缓存读取基础单价 |
| `cache_creation_micro` | `price_cache_creation` | 缓存写入基础单价 |
| `context_mode` | `context_mode` | 可选，`whole` 为整笔，`progressive` 为分段 |
| `context_tiers` | `context_tiers` | 可选，最多 32 个阈值，按输入长度严格递增 |

每个阈值对象保留 `threshold`、`input_milli`、`output_milli`、`cache_read_milli`、`cache_creation_milli` 五个同名字段，缺一不可。`threshold` 为 1 到 9,007,199,254,740,991 之间的整数。四个倍率字段为 1 至 1,000,000 的整数，1000 表示 1 倍，1500 表示 1.5 倍。

## 上下文边界与计价方式

判档长度 N 是服务器按规则归一后的**非缓存输入、缓存读取和缓存写入之和**。输出与推理不参与判档。Codex 概览的本机上下文占用不等于该计费长度，客户端不据此推断费用。

只有 N **严格超过**阈值才进入下一档。客户端按下表展开示例中的 `example-tiered`，所有单价均为 USD / 百万 Token。

| 输入上下文 N | 非缓存输入 | 输出 | 缓存读取 | 缓存写入 |
| --- | ---: | ---: | ---: | ---: |
| 0–200,000 | 5.00 | 10.00 | 0.125 | 0.25 |
| 200,001–500,000 | 7.50 | 10.00 | 0.125 | 0.25 |
| ≥ 500,001 | 10.00 | 12.50 | 0.1875 | 0.4375 |

- **整笔**（`whole`）采用最高命中档的四项倍率，作用于本次请求全部对应类别的用量。
- **分段**（`progressive`）表中列出各段的标称单价。服务端按每一段长度占 N 的比例加权各类倍率，包括输出倍率，最后对每类金额向上取整。不能将最高档单价应用到整笔请求，也不能把每段费用分别取整。

例如仅有 600,000 个非缓存输入 Token 时，整笔模式为 0.6 × 10 = 6.00 USD，分段模式为 0.2 × 5 + 0.3 × 7.5 + 0.1 × 10 = 4.25 USD。

## 兼容与校验

- 返回 `{"items":[]}` 表示已接入且没有可显示的价格。缺少 `items` 或返回 `null` 均属于格式错误。
- 原有六个字段均为必填项。基础单价只接受 0 至 9223372036854775807 的 JSON 整数。零表示免费，不能用零代替未知价格。
- 统一报价省略两个阶梯字段，也可返回空数组和空模式。非空阶梯省略模式或使用空模式时按 `whole` 处理。非空模式必须附带非空阶梯，不接受 `null`。
- 响应体不超过 1 MiB，展开后最多 4096 行。一个模型的每个阈值增加一行，基础档占一行。同一币种下模型标识忽略大小写后须唯一。界面按完整模型标识合并第一列，模型以首次出现为序；各档报价与原始币种保持独立。跨页时会再次显示该页模型名。
- 仅返回上面定义的字段，禁止重复字段或在模型标识中包含密钥、控制字符。任何一行无效时，整次同步失败，避免展示不完整的价格。

## 未接入与错误

HTTP 404 或 501 表示价目表接口尚未开通。HTTP 401 或 403 表示密钥无效或无权访问。其他非 200 状态、超时、重定向和无效响应均按同步失败处理。客户端不展示服务器的原始错误正文。

对接代码在 `internal/quotaclient/prices.go` 和 `internal/quotaclient/price_tiers.go`。默认实现 `HTTPPriceProvider` 通过 `PriceProvider.Fetch` 返回展开后的 `[]Price`。每行保留基础单价、各类倍率、模式及上下限，`MaxContextTokens == 0` 表示无上限。接口未开通时可用 `errors.Is(err, quotaclient.ErrPricesUnavailable)` 判断。
