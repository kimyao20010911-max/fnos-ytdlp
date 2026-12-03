# fnos-ytdlp

[English](README.en.md) | 简体中文

飞牛 fnOS 上的 YouTube 下载器：浏览器打开 Web 界面，粘贴链接即可下载最高画质视频与音频，由 ffmpeg 合并后存到 NAS 的共享目录。

- 后端：Go 单文件静态二进制（无运行时依赖）
- 前端：单页 Web UI（内嵌进二进制）
- 下载：yt-dlp（Linux 版）+ ffmpeg（静态）+ deno（YouTube JS 挑战）
- 打包：标准 fnOS `.fpk`（应用中心手动安装）

> 当前版本：**1.0.2**（内置 yt-dlp 2026.11.23）

## 功能

| 功能 | 说明 |
|---|---|
| URL 下载 | 支持 YouTube 及 yt-dlp 支持的站点 |
| cookies 上传 | 会员/年龄限制/人机校验时使用；每次任务复制工作副本，不修改原件 |
| 保存目录 | 页面内浏览共享目录选择；默认共享目录下 `yt-dlp` |
| 输出格式 | 最高画质（自动容器）/ MP4 兼容（H.264+AAC）/ 仅音频 mp3 |
| 代理 | 页面可填，适配 NAS 需要走代理的网络 |
| 进度与日志 | 实时百分比、速度、ETA、ffmpeg 合并状态 |
| 诊断 | 一键跑 `yt-dlp -F`，格式表直接显示在页面（不用登 SSH） |
| 自动回退 | 格式取不到时自动换 `web_safari` / `default,tv` 客户端重试 |
| 版本可见 | 页脚显示 yt-dlp / deno 版本 |

## 安装

1. 从 [Releases](https://github.com/) 下载 `ytdlp_1.0.2_x86.fpk`；
2. fnOS 应用中心 → 手动安装 → 选择该文件；
3. 打开「yt-dlp 下载器」，或访问 `http://<NAS-IP>:8899`；
4. 需要登录态时导出 `cookies.txt` 并在页面里上传。

> 包未签名（详见 `docs/FNOS.md`）。若系统拒绝安装未签名包，用你自己的开发者证书重新签名。

## 从源码构建

需要：Go 1.21+、Python 3.11+、Linux 版 yt-dlp / 静态 ffmpeg / deno 三个二进制（脚本可自动下载）。

```powershell
# Windows（PowerShell）
.\scripts\build.ps1
```

脚本会：交叉编译 `GOOS=linux GOARCH=amd64` → 放入 `app/server/` → 调 `src/build_fpk.py` 生成 `app.tgz` 与带 checksum 的 `manifest` → 输出 `ytdlp_<version>_x86.fpk`。

## 仓库结构

```
manifest                 fnOS 应用元数据（版本、端口、校验和）
cmd/                     生命周期脚本（start/stop/status、安装回调）
config/                  privilege / resource（运行身份、共享目录）
app/ui/                  桌面入口与图标
src/main.go              Go 后端（HTTP API + 调用 yt-dlp）
src/web/index.html       Web 界面
src/build_fpk.py         手工组装 fpk（显式写入 0755，避免 Windows tar 丢执行位）
scripts/build.ps1        一键构建
docs/FNOS.md             安装、端口、排障、签名与 ARM 说明
```

## 维护提示

YouTube 大约每几个月改一次播放器 JS，表现为：

- `n challenge solving failed`
- `Only images are available`
- `Requested format is not available`

这不是本项目的 bug，**升级 yt-dlp 即可**（`docs/FNOS.md` 第八节有两种方式，最快是只替换 `server/yt-dlp` 二进制）。

## 依赖与许可

本项目代码以 MIT 许可发布。安装包内捆绑的第三方组件遵循各自许可：

- [yt-dlp](https://github.com/yt-dlp/yt-dlp)：Unlicense
- [FFmpeg](https://ffmpeg.org/)（BtbN 静态构建）：GPL v3（**再分发 fpk 时需遵守 GPL**）
- [Deno](https://deno.com/)：MIT

## 免责声明

仅用于下载你有权访问且版权允许的内容。请遵守目标网站的服务条款，不要用于批量抓取或二次分发。
