# CPA 额度助手

Windows x64 原生桌面客户端。查看本机 Codex 各会话的上下文占用、输出速度和缓存命中率。连接兼容的 CPA 服务后，能查询当前插件 Key 的剩余额度、重置次数和最近一次成功请求的性能。

**[下载 Windows x64 便携版](https://github.com/Kingderman/cpa-quota-client/releases/latest/download/cpa-quota-client-windows-amd64.zip)** · [版本与校验文件](https://github.com/Kingderman/cpa-quota-client/releases/latest) · [使用指南](docs/client-quota.md) · [价目表接口](docs/client-prices.md)

![CPA 额度助手概览](docs/images/overview.png)

截图使用合成数据。实际额度、报价和模型名称取决于你的服务器与本机会话。

## 快速使用

1. 解压便携包，双击 `cpa-quota-client.exe`。查看本机 Codex 指标无需填写密钥。
2. 多个主会话运行时，点击一行选择任务，再点指标卡查看详情。
3. 要查询额度，在「设置」中填写 CPA 基础地址和 `cum-` 开头的插件 Key，保存后点击「查询额度」。不要填写服务器管理密钥。

   勾选「记住 Key」后，下次启动助手时会自动查询一次额度和一次价目表。从最小化、托盘或悬浮窗恢复，或再次双击已在运行的程序，都不会重新查询。

4. 在「可用额度」选择「百分比」或「金额」。新版使用同次响应的金额上限和余额在本地计算百分比；连接旧服务端时仍可显示它实际提供的数据。
5. 在「可用额度」查看 **Banked Reset** 剩余次数。需要恢复额度时，点击「重置额度」，核对本次消耗和重置后的剩余次数，再点击「确认重置」。成功后消耗 1 次，刷新当前 Key 的各周期和总额度。[查看使用条件](docs/client-quota.md#banked-reset)
6. 在额度卡底部查看当前 Key 最近一次成功请求的 TPS、输出 Token 数、生成耗时和首字延迟。点击「查询额度」刷新。[了解计算方法与缺失值](docs/client-quota.md#最近一次请求的性能)
7. 点击「打开悬浮窗」或右键点击托盘图标。拖动仪表外圈可调整位置，客户端会记住开关和位置。悬浮窗和上方会话卡继续显示本机 Codex 数据。

## 更新客户端

助手启动时会在后台检查一次新版本，使用「设置」中的**更新源**，可选 **GitHub**（默认）或 **Gitee（国内）**。发现新版时，弹窗会显示目标版本。确认后才会下载并安装。暂不更新时，本次运行不再自动提醒。检查失败或已经是最新版时不会弹窗。

也可以在设置、托盘或悬浮窗菜单中手动点「检查更新」。手动检查沿用原有的一键更新流程，发现新版时会直接下载、校验、替换 EXE 并重启。更新请求不携带 CPA Key，也不会自动切换来源。[查看更新与恢复说明](docs/client-quota.md#检查更新与恢复)

**从 v0.1 升级**：旧版没有这个按钮。首次请先从[正式发布页](https://github.com/Kingderman/cpa-quota-client/releases/latest)下载含更新功能的新版，校验 ZIP，右键托盘图标选择「退出应用」，再用包内根目录的 `cpa-quota-client.exe` 替换原文件。保留原路径和本地设置。[更新失败时如何恢复](docs/client-quota.md#检查更新与恢复)

## 桌面仪表

![悬浮仪表及鼠标悬停详情](docs/images/float-hover.png)

上方圆弧是上下文占用率，中央整数是输出速度，底部四点各代表 25% 的缓存命中率。鼠标悬停可查看详细读数。多会话时，点击数字切换任务，双击返回主窗口。

关闭主窗口时可选择收进托盘或完全退出。勾选「记住我的选择」后，仍可在「设置 → 默认退出方式」中改回每次询问。右键点击悬浮窗或托盘图标，选择「退出应用」则直接退出。

## 两处速度怎么读

上方「本地输出速度」、会话列表和悬浮窗使用本轮 Codex 日志，按 CodexStatusbar v6 的方法计算。运行时显示平滑后的读数，`~` 表示暂时沿用本轮上一次测量。正常结束后按整轮输出量除以模型生成时间重新计算。缺少可靠计时时显示「—」。[查看本地 TPS 算法](docs/client-quota.md#本地输出速度)

下方「此 Key 最近一次请求」随启动查询或手动查询额度刷新，使用服务器返回的单次请求数据。一次本地任务可以包含多次请求，同一个 Key 也可以在多台设备上使用，所以两处读数可能不同。

## Fast 响应提示

当 CPA 确认已向上游发出 `priority` 或 `fast` 请求，输出速度卡片的闪电会变成**实心蓝色**，右侧出现粒子光轨。即使上游最终返回 `default`，提示仍可显示。动画只表示已发出优先请求，实际速度仍按本轮日志计算。

![使用合成数据展示 Fast 响应的输出速度卡片](docs/images/priority-tps.gif)

需要配套宿主与插件支持 [Fast 回执接口](docs/client-quota.md#fast-响应提示)。多会话按轮次分别匹配。缺少轮次标识时，等待响应完成后按响应 ID 匹配。关闭 Windows 动画效果可保留静态提示。

## 数据与隐私

- **本机会话**。客户端读取 `%CODEX_HOME%\sessions`，默认使用 `%USERPROFILE%\.codex\sessions`。仅统计主会话，部分上下文分类根据可见内容估算。缺少计时或用量时显示「—」。
- **历史曲线**。在最近 20 或 60 个样本间切换，悬停查看时间和数值，单击锁定数据点。速度统计包括平均值、峰值和谷值。
- **额度与价格**。读取到已保存的 CPA 连接后，启动时各请求一次 `/quota` 和 `/prices`。也可手动刷新。额度查询成功后再读取 `/performance` 和 `/banked-resets`。只有点击重置并确认才会请求 `/banked-resets/redeem`。旧服务器缺少可选接口时仍能查看额度。这些请求均不上传本机会话内容。
- **Fast 回执**。配置地址和插件 Key 后，概览或悬浮窗可见且检测到运行中的任务或新近响应时，助手会自动向同一服务器请求 `/fast-status`。匹配在本机完成，不发送会话 ID、响应 ID、其哈希或对话内容。
- **本地设置**。选择记住 Key 时，客户端使用当前 Windows 用户的 DPAPI 加密保存地址和密钥。请勿将密钥、设置文件或真实会话日志上传到公开仓库或 Issue。

<details>
<summary>查看多会话、指标详情与价目表截图</summary>

![多会话看板](docs/images/multiple.png)
![上下文分项](docs/images/context.png)
![输出速度历史](docs/images/speed.png)
![缓存命中率历史](docs/images/cache.png)
![旧版界面：模型排序、星标收藏与上下文分档](docs/images/catalog-tiers.png)

上图是旧版价目表。v0.1.2 在当前折扣右侧依次显示上下文长度、该档费用倍率和输出价格。

![价格详情：服务端原价和现价](docs/images/tier-details.png)
![设置](docs/images/settings-tray.png)
![重置额度确认窗](docs/images/banked-reset.png)
![退出选项](docs/images/close-remember.png)

</details>

## 从源码构建

在 Windows x64 上使用 Go 1.26+ 和 PowerShell 5.1+。构建正式版需要将 MinGW 的 `windres.exe` 加入 PATH。下面以本地测试版 v0.1.6.2 为例。

```powershell
go mod download
go test ./...
.\scripts\build-client.ps1 -Version '0.1.6.2'
```

脚本生成 `build/cpa-quota-client-windows-amd64.zip` 和 `build/SHA256SUMS.txt`，不自动发布。省略 `-Version` 时只识别当前提交上的正式版本标签；无标签则生成不支持更新的开发版。详见[构建与发布](docs/client-quota.md#从源码构建)及[本机验证指南](docs/client-quota.md#在本机验证界面)。

## 贡献者

- [Yhx888](https://github.com/Yhx888)：在 [PR #5](https://github.com/Kingderman/cpa-quota-client/pull/5) 中统一了 Codex 风格浅色界面，并修复了多档缩放下的边框与线条偏差。

## 许可

本项目沿用 [MIT 许可证](LICENSE)，保留原作者的版权声明。Windows 便携包内附 Go 和 `golang.org/x/sys` 的许可证。
