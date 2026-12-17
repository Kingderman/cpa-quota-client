# CPA 额度助手

Windows x64 原生桌面客户端。用小窗查看本机 Codex 的输出速度和缓存命中率。连接兼容的 CPA 服务后，能查询当前插件 Key 的剩余额度、重置次数和最近一次成功请求的性能。

**[下载 Windows x64 便携版](https://github.com/Kingderman/cpa-quota-client/releases/latest/download/cpa-quota-client-windows-amd64.zip)** · [版本与校验文件](https://github.com/Kingderman/cpa-quota-client/releases/latest) · [使用指南](docs/client-quota.md) · [价目表接口](docs/client-prices.md) · [界面组件库](docs/ui-kit.md)

![CPA 额度助手小窗](docs/images/compact.png)

截图使用合成数据。实际额度、报价和模型名称取决于你的服务器与本机会话。

## 快速使用

1. 解压便携包，双击 `cpa-quota-client.exe`。查看本机 Codex 指标无需填写密钥。
2. 点击速度或缓存命中率查看历史，按 `Esc` 返回。点击右上角的双箭头或按 `Ctrl+M` 展开完整概览，再点一次收回小窗。
3. 多个会话同时运行时，点击项目名切换会话，选择「全部会话」可并排比较各项目的速度和缓存命中率。
4. 点「连接服务」或「… → 设置」，填写 CPA 基础地址和 `cum-` 开头的插件 Key。保存后，点剩余额度右侧的刷新图标查询。不要填写服务器管理密钥。勾选「记住 Key」后，下次启动会自动查询一次额度和价目表。仅恢复窗口或再次双击运行中的程序不会重复查询。
5. 小窗优先显示总余额。将鼠标停在刷新图标上或打开「…」，可查看剩余比例和上次查询时间。仅有周期限额时，展开查看服务端实际返回的限额。
6. 展开概览即可查看**剩余额度**。星光随余额减少而变淡。指针移入时，一道高光会沿额度条掠过。服务端提供总额与余额时，条下方还会显示总额度和已占用金额。中间的「服务端最近请求」列出输出量、首字延迟、生成耗时和速度。[了解读数](docs/client-quota.md#最近一次请求的性能)
7. 点击蓝色的「使用重置卡」票券，核对[使用前后的张数](docs/images/reset-confirm.png)。只有点「确认使用 1 张」才会提交。服务端确认且总余额刷新成功后，亮星会在原位蓄力，再加速冲向新余额。金额和百分比的字轮随之停稳，星芒在余额末端绽开，辉光从右向左铺满已恢复的部分。按 `Esc` 可跳过。[查看使用条件](docs/client-quota.md#banked-reset)
8. 点击右上角的悬浮窗图标打开桌面仪表。拖动仪表外圈调整位置，客户端会记住开关和位置。
9. 管理员发券后，刷新额度并展开概览，点击重置卡旁的「代金券」选择一张。确认后，独立 Key 的总额度上限会提高，或从累计花费中抵扣并保留余券。[查看代金券规则](docs/client-quota.md#代金券)

![剩余额度、重置卡、服务端最近请求与本机会话](docs/images/overview.png)

## 更新客户端

助手启动时会在后台检查一次新版本，使用「设置」中的**更新源**，可选 **GitHub**（默认）或 **Gitee（国内）**。[更新提醒](docs/images/update-confirm.png)并列显示当前版本和新版本，右上角标明更新源。默认选中「暂不更新」，本次运行不再自动提醒。选择「更新并重启」后才会下载并安装。检查失败或已经是最新版时不会弹窗。

也可以在设置、托盘或悬浮窗菜单中手动点「检查更新」。手动检查沿用原有的一键更新流程，发现新版时会直接下载、校验、替换 EXE 并重启。更新请求不携带 CPA Key，也不会自动切换来源。[查看更新与恢复说明](docs/client-quota.md#检查更新与恢复)

**从 v0.1 升级**：旧版没有这个按钮。首次请先从[正式发布页](https://github.com/Kingderman/cpa-quota-client/releases/latest)下载含更新功能的新版，校验 ZIP，右键托盘图标选择「退出应用」，再用包内根目录的 `cpa-quota-client.exe` 替换原文件。保留原路径和本地设置。[更新失败时如何恢复](docs/client-quota.md#检查更新与恢复)

## 桌面仪表

![悬浮仪表及鼠标悬停详情](docs/images/float-hover.png)

上方蓝色弧线表示当前 Key 最近一次查询到的**总剩余额度比例**，没有总额比例时显示灰色虚线。中央整数是输出速度（TPS）。悬停可查看精确速度、剩余额度和缓存命中率。多会话时，点击数字切换任务，双击返回主窗口。

关闭主窗口时可选择收进托盘或完全退出。勾选「记住我的选择」后，仍可在「设置 → 默认退出方式」中改回每次询问。右键点击悬浮窗或托盘图标，选择「退出应用」则直接退出。

## 两处速度怎么读

小窗、完整概览底部的本机会话和悬浮窗使用本轮 Codex 日志，按 CodexStatusbar v6 的方法计算。运行时显示平滑后的读数，`~` 表示暂时沿用本轮上一次测量。正常结束后按整轮输出量除以模型生成时间重新计算。缺少可靠计时时显示「—」。[查看本地 TPS 算法](docs/client-quota.md#本地输出速度)

概览中间的「服务端最近请求」随启动查询或手动查询额度刷新，使用服务器返回的单次请求数据。一次本地任务可以包含多次请求，同一个 Key 也可以在多台设备上使用，所以两处读数可能不同。

## Fast 响应提示

当 CPA 确认已向上游发出 `priority` 或 `fast` 请求，**蓝色闪电**会出现在输出速度旁，细小的流星从左向右掠过整条会话栏。速度详情只保留闪电。悬浮窗外沿出现浅蓝波纹，流星从数字背后斜掠而过。即使上游最终返回 `default`，提示仍可显示。动画只表示已发出优先请求，实际速度仍按本轮日志计算。

![使用合成数据展示 Fast 状态](docs/images/priority-tps.gif)

需要配套宿主与插件支持 [Fast 回执接口](docs/client-quota.md#fast-响应提示)。多会话按轮次分别匹配。缺少轮次标识时，等待响应完成后按响应 ID 匹配。在「设置 → 界面动效」中可选择「跟随系统」「流畅」或「关闭」。关闭后保留静态提示。

## 数据与隐私

- **本机会话**。客户端读取 `%CODEX_HOME%\sessions`，默认使用 `%USERPROFILE%\.codex\sessions`。仅统计主会话，部分上下文分类根据可见内容估算。缺少计时或用量时显示「—」。
- **历史曲线**。在最近 20 或 60 个样本间切换，悬停查看时间和数值，单击锁定数据点。速度统计包括平均值、峰值和谷值。
- **额度与价格**。读取到已保存的 CPA 连接后，启动时各请求一次 `/quota` 和 `/prices`。也可手动刷新。额度查询成功后再读取 `/performance`、`/banked-resets` 和 `/vouchers`。只有点击并确认后才会请求对应的 `/banked-resets/redeem` 或 `/vouchers/redeem`。旧服务器缺少可选接口时仍能查看额度。这些请求均不上传本机会话内容。
- **Fast 回执**。配置地址和插件 Key 后，概览或悬浮窗可见且检测到运行中的任务或新近响应时，助手会自动向同一服务器请求 `/fast-status`。匹配在本机完成，不发送会话 ID、响应 ID、其哈希或对话内容。
- **本地设置**。选择记住 Key 时，客户端使用当前 Windows 用户的 DPAPI 加密保存地址和密钥。请勿将密钥、设置文件或真实会话日志上传到公开仓库或 Issue。

<details>
<summary>查看多会话、指标详情与价目表截图</summary>

![多会话看板](docs/images/multiple.png)
![上下文分项](docs/images/context.png)
![输出速度历史](docs/images/speed.png)
![缓存命中率历史](docs/images/cache.png)
![模型排序、星标收藏与上下文分档](docs/images/catalog-tiers.png)

![模型分档价格详情](docs/images/tier-details.png)
![设置](docs/images/settings-tray.png)
![退出选项](docs/images/close-remember.png)

</details>

## 从源码构建

在 Windows x64 上使用 Go 1.26+ 和 PowerShell 5.1+。构建正式版需要将 MinGW 的 `windres.exe` 加入 PATH。下面的命令构建 v0.1.6。

```powershell
go mod download
go test ./...
.\scripts\build-client.ps1 -Version '0.1.6'
```

脚本生成 `build/cpa-quota-client-windows-amd64.zip` 和 `build/SHA256SUMS.txt`，不自动发布。省略 `-Version` 时只识别当前提交上的正式版本标签；无标签则生成不支持更新的开发版。详见[构建与发布](docs/client-quota.md#从源码构建)及[本机验证指南](docs/client-quota.md#在本机验证界面)。

## 贡献者

- [Yhx888](https://github.com/Yhx888)：在 [PR #5](https://github.com/Kingderman/cpa-quota-client/pull/5) 中统一了 Codex 风格浅色界面，并修复了多档缩放下的边框与线条偏差。

## 许可

本项目沿用 [MIT 许可证](LICENSE)，保留原作者的版权声明。Windows 便携包内附 Go 和 `golang.org/x/sys` 的许可证。
