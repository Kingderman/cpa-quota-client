# CPA 额度助手

Windows x64 原生桌面客户端。打开就能查看本机 Codex 各个会话的上下文占用、输出速度和缓存命中率。配置兼容的 CPA 服务后，还可以查询当前插件 Key 的剩余额度。

**[下载 Windows x64 便携版](https://github.com/Kingderman/cpa-quota-client/releases/latest/download/cpa-quota-client-windows-amd64.zip)** · [版本与校验文件](https://github.com/Kingderman/cpa-quota-client/releases/latest) · [使用指南](docs/client-quota.md) · [价目表接口](docs/client-prices.md)

![CPA 额度助手概览](docs/images/overview.png)

页面截图使用合成数据。实际额度、报价和模型名称取决于你的服务器与本机会话。

## 快速使用

1. 解压便携包，双击 `cpa-quota-client.exe`。查看本机 Codex 指标无需填写密钥。
2. 多个主会话运行时，点击一行选择任务，再点指标卡查看详情。
3. 要查询额度，在「设置」中填写 CPA 基础地址和 `cum-` 开头的插件 Key，保存后点击「查询额度」。不要填写服务器管理密钥。
4. 点击「打开悬浮窗」或右键点击托盘图标。拖动仪表外圈可调整位置，客户端会记住开关和位置。

## 桌面仪表

![悬浮仪表及鼠标悬停详情](docs/images/float-hover.png)

上方圆弧是上下文占用率，中央整数是输出速度，底部四点各代表 25% 的缓存命中率。鼠标悬停可查看详细读数。多会话时，点击数字切换任务，双击返回主窗口。

关闭主窗口时可选择收进托盘或完全退出。勾选「记住我的选择」后，仍可在「设置 → 默认退出方式」中改回每次询问。右键点击悬浮窗或托盘图标，选择「退出应用」则直接退出。

## 数据与隐私

- **本机会话**。客户端读取 `%CODEX_HOME%\sessions`，默认使用 `%USERPROFILE%\.codex\sessions`。仅统计主会话，部分上下文分类根据可见内容估算。缺少计时或用量时显示「—」。
- **历史曲线**。在最近 20 或 60 个样本间切换，悬停查看时间和数值，单击锁定数据点。速度统计包括平均值、峰值和谷值。
- **额度与价格**。只有手动查询或同步时才会联系配置的 CPA 服务器，不上传本机会话内容。额度查询需服务器提供 `/quota` 资源。统一、整笔及分段价格需服务器另行提供 `/prices` 资源。
- **本地设置**。选择记住 Key 时，客户端使用当前 Windows 用户的 DPAPI 加密保存地址和密钥。请勿将密钥、设置文件或真实会话日志上传到公开仓库或 Issue。

<details>
<summary>查看多会话、指标详情与价目表截图</summary>

![多会话看板](docs/images/multiple.png)
![上下文分项](docs/images/context.png)
![输出速度历史](docs/images/speed.png)
![缓存命中率历史](docs/images/cache.png)
![模型排序、星标收藏与上下文阶梯价目表](docs/images/catalog-tiers.png)
![价格详情：服务端原价和现价](docs/images/tier-details.png)
![设置](docs/images/settings-tray.png)
![退出选项](docs/images/close-remember.png)

</details>

## 从源码构建

在 Windows x64 上安装 Go 1.26 或更高版本。在仓库根目录用 PowerShell 运行以下命令。有 MinGW 的 `windres.exe` 时，打包脚本会嵌入程序图标和版本信息。

```powershell
go mod download
go test ./...
.\scripts\build-client.ps1
```

生成的便携包位于 `build/cpa-quota-client-windows-amd64.zip`。更多测试说明见[本机验证指南](docs/client-quota.md#在本机验证界面)。

## 许可

本项目沿用 [MIT 许可证](LICENSE)，保留原作者的版权声明。Windows 便携包内附 Go 和 `golang.org/x/sys` 的许可证。
