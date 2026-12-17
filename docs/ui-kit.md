# CPA 额度助手界面组件库

![原生组件样张，150% 缩放](images/ui-kit.png)

样张由客户端的 Windows 绘图代码生成。新页面复用下表中的实现，修改公共样式后重新生成样张，检查常规、悬停、按下、禁用和键盘焦点状态。

## 信息层级

- **小窗**占 348 × 228 个逻辑像素。左上显示当前项目，右上依次是展开、悬浮窗和更多。优先展示本轮速度，下方两行按右边缘对齐缓存命中率和总余额。
- **概览**占 844 × 566 个逻辑像素。顶部显示大号余额和横向进度条，下方列出总额度、已占用和重置卡。中部展示当前 Key 最近一次成功请求的输出量、首字延迟、生成耗时和速度。底部保留本机会话。切换项目只改变本地读数。
- **全部会话**把项目、短 ID、模型、趋势和缓存命中率放在同一行。超过四项时可展开列表，暂时收起额度区。点击整行查看详情，返回时保留原页。
- **详情**保留顶部导航。速度和缓存支持查看最近 20 或 60 个样本。上下文构成只在详情中展示。
- **额度**只显示服务器提供的字段。只有总额时，直接并列显示金额和比例。只有实际返回多个档位或周期限制时才提供分档显示。查询与重置分开，重置需要二次确认。

## 共享实现

| 用途 | 规则 | 源码 |
| --- | --- | --- |
| 颜色与尺寸 | 白底，主字 `#1A1C1F`、正文 `#5D5D5D`、辅助字 `#707070`、强调蓝 `#0169CC`。中性灰用于悬停和分隔，红色用于异常或余额告警 | [design_windows.go](../cmd/cpa-quota-client/design_windows.go) |
| 操作与表单 | 黑底主按钮、描边次按钮、轻量图标按钮。开关表示开或关，复选框表示单独勾选的选项。胶囊按钮聚焦时，主按钮有内嵌白环，次按钮使用蓝色描边 | [design_windows.go](../cmd/cpa-quota-client/design_windows.go) |
| 确认窗口 | 宽 408，左右留白 24，标题 21 加粗，按钮高 36。更新、重置和[代金券](images/voucher-confirm.png)默认聚焦取消或暂不更新。[退出](images/close-remember.png)默认聚焦最小化到托盘 | [tray_dialog_windows.go](../cmd/cpa-quota-client/tray_dialog_windows.go) · [voucher_dialog_windows.go](../cmd/cpa-quota-client/voucher_dialog_windows.go) |
| 更新与通知 | [更新确认](images/update-confirm.png)用蓝色星光卡展示版本变化。普通通知配蓝色信息图标，异常用红色警告。恢复路径和下载地址使用可滚动、可复制的只读编辑框。图形资源或对话框创建失败时保留系统提示 | [notice_dialog_windows.go](../cmd/cpa-quota-client/notice_dialog_windows.go) · [update_summary_windows.go](../cmd/cpa-quota-client/update_summary_windows.go) |
| 互斥选项 | 同组等宽，高 36 个逻辑像素。浅灰底配白色滑块，加粗标明当前选择。8 组选项共用绘图与状态读取 | [segments_windows.go](../cmd/cpa-quota-client/segments_windows.go) |
| 图标 | 27 个矢量符号以中心定位。点击范围由外层按钮决定。展开和收起方向相反，刷新只用于重新查询或同步 | [icons_windows.go](../cmd/cpa-quota-client/icons_windows.go) |
| 原生交互 | 每个按钮有可访问名称，常用图标提供悬停提示。主导航方向键移动焦点，按回车确认切页，避免误丢设置草稿 | [controls_windows.go](../cmd/cpa-quota-client/controls_windows.go) · [tooltip_windows.go](../cmd/cpa-quota-client/tooltip_windows.go) |
| 缩放 | 按 96 DPI 布局，统一计算物理像素边界。边框与分隔线使用单个物理像素。数字按实际字宽适配 | [canvas_windows.go](../cmd/cpa-quota-client/canvas_windows.go) |
| 余额条 | 轨道高 28 个逻辑像素，蓝色余量和浅灰底轨间隔最多 4 个逻辑像素。四角星呼应票券，每个物理像素内采样 16 次以平滑星芒轮廓。星云与流星以 6 秒为周期，移入指针另有 1.2 秒高光 | [balance_motion_windows.go](../cmd/cpa-quota-client/balance_motion_windows.go) · [balance_track_windows.go](../cmd/cpa-quota-client/balance_track_windows.go) |
| 重置卡 | 数量和操作共用一个票券按钮。[确认窗](images/reset-confirm.png)展示张数变化，焦点默认在取消。仅在重置确认并取回总余额比例后播放 5.2 秒局部动效。原位蓄力约 1.6 秒，交错光丝与星点加速汇聚。约第 3.4 秒抵达新余额，轨道短暂收紧，星芒只在末端爆发一次。辉光向左铺满已填充的轨道后消退。外溢星光避让数字，按 Esc 可跳过 | [banked_reset_windows.go](../cmd/cpa-quota-client/banked_reset_windows.go) · [reset_dialog_windows.go](../cmd/cpa-quota-client/reset_dialog_windows.go) · [reset_motion_windows.go](../cmd/cpa-quota-client/reset_motion_windows.go) · [reset_lights_windows.go](../cmd/cpa-quota-client/reset_lights_windows.go) |
| 数字滚轮 | 每列独立起转，连续加速、匀速旋转、减速停稳。符号保持静止，满额时百位从空白滑入。过渡数字不写入可访问名称，最终显示服务端返回的完整精度 | [reset_reel_windows.go](../cmd/cpa-quota-client/reset_reel_windows.go) |
| Fast 提示 | 概览整条本机会话、列表中命中的会话行和小窗速度栏使用左右渐隐的浅蓝底色。流星分布在背景的不同高度，以 4 秒为周期向右划过，避开折线和端点。速度详情和悬停详情只保留蓝色闪电。悬浮窗圆心显示 TPS，上方弧线显示总剩余额度比例。外沿的浅蓝波纹和盘内流星表示 Fast | [fast_particles_windows.go](../cmd/cpa-quota-client/fast_particles_windows.go) · [fast_motion_windows.go](../cmd/cpa-quota-client/fast_motion_windows.go) · [float_draw_windows.go](../cmd/cpa-quota-client/float_draw_windows.go) |
| 动效 | 主窗进入详情约 260 毫秒，返回约 210 毫秒。切换方向时从当前进度继续。开关与分段滑块采用临界阻尼。默认跟随系统，也可在设置中关闭 | [metric_motion_windows.go](../cmd/cpa-quota-client/metric_motion_windows.go) · [ui_motion_windows.go](../cmd/cpa-quota-client/ui_motion_windows.go) |

布局与文案参考 Apple 人机界面指南中的 [Layout](https://developer.apple.com/design/human-interface-guidelines/layout)、[Segmented controls](https://developer.apple.com/design/human-interface-guidelines/segmented-controls) 和 [Writing](https://developer.apple.com/design/human-interface-guidelines/writing)。保留 Windows 原生窗口、菜单、编辑框和键盘操作。

## 重新生成

在 Windows 仓库根目录运行下列 PowerShell 命令。测试使用合成会话和示例余额，覆盖 100%、125%、150%、175% 和 200% 缩放。

```powershell
$previous = $env:CPA_UI_PREVIEW_DIR
try {
    $env:CPA_UI_PREVIEW_DIR = Join-Path (Get-Location) 'build\ui-preview'
    go test -count=1 -run 'TestDesignSystem|TestSegmentKeys|TestCompactLayout|TestAccountOverview|TestResetDialog|TestOverviewSessionScope|TestDesktopPreviews|TestUpdateDialogLayout|TestVoucherDialog' ./cmd/cpa-quota-client
} finally {
    $env:CPA_UI_PREVIEW_DIR = $previous
}
```

在 `build/ui-preview` 核对 `mini-144.png`、`account-120.png`、`account-board-120.png`、`confirm-3-120.png` 和 `ui-kit-144.png`。分别对应[小窗](images/compact.png)、[概览](images/overview.png)、[全部会话](images/multiple.png)、[重置确认](images/reset-confirm.png)和[组件样张](images/ui-kit.png)。修改交互时也要运行[原生窗口测试](client-quota.md#在本机验证界面)。

核对 `update-144.png`、`update-domestic-144.png`、`update-long-144.png`，检查两个来源和最长四段版本号。版本号仅用于演示。其他弹窗使用 `notice-*.png`、`close-*.png`、`voucher-confirm-*.png`。预览里的原生输入框使用示例文本，复制和只读行为在隐藏窗口中验证。
