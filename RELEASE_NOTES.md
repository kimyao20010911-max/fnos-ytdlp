## fnos-ytdlp v1.0.2

### 新增

- **诊断按钮**：页面上一键运行 `yt-dlp -F`，格式表直接显示在日志区，不用登 SSH 排查
- **客户端自动回退**：`Requested format is not available` 时依次尝试 `web_safari`（HLS）、`default,tv`
- **版本可见**：页脚显示 `v1.0.2 · yt-dlp 2026.11.23 · deno 2.9.8`，任务日志开头也打印一行

### 修复

- 升级内置 yt-dlp 到 **2026.11.23**，修复 `TypeError: a.addOnDisposeCallback is not a function` 导致的 JS 挑战失败与「只有图片格式」
- cookies 被浏览器轮换时，明确提示「请重新导出」，不再只显示 bot 校验
- 格式全部失败时自动附上 `-F` 输出，便于判断是 SABR、DRM 还是会员权限问题
- 显式向 yt-dlp 传递 `--js-runtimes deno:<path>`，不再依赖 PATH 中恰好有 deno
- 版本号改为从 `TRIM_APPVER` 读取，页脚不再固定显示 1.0.0

### 安装

应用中心 → 手动安装 → `ytdlp_1.0.2_x86.fpk`（覆盖旧版，`var/` 下的 cookies 与配置保留）。

### 说明

- 平台：x86_64
- 包未签名（可用开发者证书重签）
- 内置 ffmpeg 为 GPL 构建，再分发请遵守 GPL
