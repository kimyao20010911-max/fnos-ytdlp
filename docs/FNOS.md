# 飞牛 fnOS 版（.fpk）

**成品**：`ytdlp/ytdlp_1.0.2_x86.fpk`（152.5 MB，x86_64，内置 yt-dlp 2026.11.23）

## 版本记录

| 版本 | 变更 |
|---|---|
| 1.0.0 | 初版：Web 界面 + 内置 Linux 版 yt-dlp/ffmpeg/deno |
| 1.0.1 | 升级 yt-dlp 到 2026.11.23，修复 `addOnDisposeCallback` 导致的 JS 挑战失败 |
| 1.0.2 | 新增「诊断」按钮；格式失败自动切换客户端重试；页面显示 yt-dlp/deno 版本；cookies 失效时给出明确提示；失败时自动附 `-F` 格式表 |

NAS 没有桌面，所以这一版是 **Web 界面**：安装后从应用中心打开，浏览器访问 `http://<NAS地址>:8899`。

包内自带 `yt-dlp`、静态 `ffmpeg`、`deno` 与 Go 编写的 Web 服务，安装后无需再装任何依赖。

---

## 一、包里有什么

| 路径（安装后） | 内容 |
|---|---|
| `/var/apps/ytdlp/target/server/ytdlp-server` | Go 静态 Web 服务（x86-64 ELF） |
| `…/server/yt-dlp` | yt-dlp 官方 Linux 单文件版 |
| `…/server/ffmpeg` | 静态 ffmpeg（BtbN linux64-gpl） |
| `…/server/deno` | Deno Linux 版，供 YouTube JS 挑战使用 |
| `/var/apps/ytdlp/var/` | cookies.txt、config.json、日志 info.log、临时目录 |
| `/var/apps/ytdlp/var/info.log` | 服务日志（启动/停止/错误） |
| 共享目录 `ytdlp` | 默认下载位置（`<共享>/yt-dlp`），可在页面里改 |

界面功能：URL 输入、cookies.txt 上传/清除、目录浏览选择、输出格式（最高画质 / MP4 兼容 / 仅音频）、代理填写、实时进度与日志、取消下载。

## 二、安装

1. 把 `ytdlp_1.0.2_x86.fpk` 拷到 NAS 能访问的位置；
2. 打开 **应用中心 → 手动安装**，选择该文件；
3. 安装完成后，桌面/应用中心出现「yt-dlp 下载器」，点击即打开 Web 界面；
4. 也可以直接访问 `http://<NAS-IP>:8899`。

> **注意：本包未签名。** 官方 `fnpack` 在 Windows 上有 bug（写临时文件时被系统拒绝），
> 这里是按官方包结构手工组装的，等价于 `fnpack build --nosign`。
> 如果 fnOS 拒绝安装未签名包，需要启用开发者模式，或用你自己的开发者证书重新签名：
> ```bash
> fnpack cert import -key developer.key -crt developer.crt
> fnpack build            # 在源码目录，产出带签名的 fpk
> ```

## 三、使用

1. 粘贴视频链接 → 选择保存目录（默认共享目录下的 `yt-dlp`）→ 开始下载；
2. 会员/年龄限制/出现 `Sign in to confirm you're not a bot` 时，上传 `cookies.txt`；
3. 下载失败时点 **「诊断」** 按钮：服务端会跑一次 `yt-dlp -F`，把格式表直接显示在日志区，不用登 SSH；
4. 下载完成后，文件出现在共享目录里，可直接用飞牛的文件管理或 SMB 取走。

页脚会显示当前 `yt-dlp` / `deno` 版本；日志开头也会打印版本和 cookies 条数，出问题先看这两行。

导出 cookies 的步骤与 Windows 版相同：无痕窗口登录 YouTube → 打开 `robots.txt` → 用 Get cookies.txt LOCALLY 导出 → 关闭无痕窗口。

> cookies 会过期（数周～数月），而且浏览器会轮换。1.0.2 会在检测到 `cookies are no longer valid` 时直接提示「请重新导出」，不再只报 bot 校验。

## 四、端口与路径

- 服务端口：`8899`，在 `manifest` 的 `service_port` 与 `app/ui/config` 里声明；被占用时改这两处后重新打包。
- 下载目录默认值来自 `TRIM_DATA_SHARE_PATHS`（`config/resource` 里声明的 `ytdlp` 共享目录）下的 `yt-dlp` 子目录。
- Web 界面只监听端口、无登录鉴权，**请只在可信内网使用**，不要直接映射到公网。

## 五、从源码重建

前置：Go 1.21+、Python 3.11+、Linux 版 `yt-dlp` / 静态 `ffmpeg` / `deno` 三个二进制。

```powershell
# 一键：交叉编译 + 打包（会自动从 tools/ 与 downloads/ 取素材）
.\build-fnos.ps1
```

脚本做四件事：

1. `GOOS=linux GOARCH=amd64 go build` 出 `ytdlp-server`；
2. 把四个二进制放进 `ytdlp/app/server/`；
3. 调 `fnos-src/build_fpk.py` 生成 `app.tgz`（显式写入 0755，避免 Windows tar 丢执行位）与 `manifest`（含 app.tgz 的 md5 checksum）；
4. 打出 `ytdlp_1.0.2_x86.fpk` 并校验结构。

素材获取（任选，建议挂代理）：

```powershell
curl -L -o downloads\yt-dlp_linux https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux
curl -L -o downloads\deno-linux.zip https://github.com/denoland/deno/releases/latest/download/deno-x86_64-unknown-linux-gnu.zip
curl -L -o downloads\ffmpeg-linux.tar.xz https://github.com/BtbN/FFmpeg-Builds/releases/latest/download/ffmpeg-master-latest-linux64-gpl.tar.xz
```

## 六、ARM 版怎么办

fnOS 也有 ARM 设备。要出 ARM 包需要替换三样东西并改 `platform = arm`：

- yt-dlp：官方只提供 `yt-dlp_linux_aarch64`；
- ffmpeg：需要 arm64 静态构建；
- deno：`deno-aarch64-unknown-linux-gnu.zip`。

Go 服务本身用 `GOARCH=arm64` 重新编译即可。包内路径与脚本都不用改。

## 七、已验证 / 未验证

| 项目 | 状态 |
|---|---|
| Web 服务启动、API、进度与日志 | ✅ 已在 Windows 上以同源代码验证（含本地 HTTP 文件下载） |
| cookies 上传、配置持久化、目录浏览 | ✅ 已验证 |
| Linux 二进制架构与权限位 | ✅ 已校验：四个文件均为 x86-64 ELF、0755 |
| fpk 结构与 manifest/checksum | ✅ 已校验：checksum 与 app.tgz 的 md5 一致 |
| **在真实 fnOS 设备上安装运行** | ✅ 1.0.0 已实测：安装、打开页面、上传 cookies 均正常（2026-11-24） |
| **实际下载 YouTube** | ⚠️ 1.0.0 因内置 yt-dlp 过旧失败；1.0.1 升级到 2026.11.23；**1.0.2 待你在设备上验证**（本机已用同源代码验证版本上报、诊断接口、下载流程） |
| 未签名包能否被接受 | ✅ 实测可安装 |

## 八、yt-dlp 失效了怎么更新（重要）

YouTube 大约每几个月改一次播放器 JS，旧版 yt-dlp 就会报
`n challenge solving failed` / `Only images are available` / `Requested format is not available`。
**这不是本应用的 bug，升级 yt-dlp 即可。**

两种更新方式：

**A. 只换 yt-dlp 二进制（最快，SSH 一条命令）**

```bash
# 在能访问 GitHub 的机器上下载后 scp 过去，或 NAS 自己 curl：
curl -L -o /tmp/yt-dlp https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux
install -m 755 /tmp/yt-dlp /var/apps/ytdlp/target/server/yt-dlp
/var/apps/ytdlp/target/server/yt-dlp --version     # 确认版本
```

然后重启应用（应用中心停止→启动）。

**B. 重新安装新版 fpk（推荐，顺带更新其它组件）**

用 `build-fnos.ps1` 重新打包（会自动拉取素材并写入新版本号），在应用中心覆盖安装；
cookies、下载目录、配置都在 `var/` 里，不会被覆盖。

> 包内 `deno` 一般不需要跟着更新，除非 yt-dlp 明确要求更高版本。

## 九、常见问题

| 现象 | 处理 |
|---|---|
| 应用中心提示签名/来源不受信任 | 用开发者证书重新签名，或开启开发者模式后再装 |
| 打开页面 404 / 无法连接 | 看 `var/info.log`；确认 8899 未被占用，`cmd/main start` 是否返回 0 |
| 页面能开但下载报 403 / 人机校验 | 上传 cookies；或在页面「代理」里填 NAS 可用的代理 |
| `n challenge solving failed` / `Only images are available` | 包内 yt-dlp 过旧，按第八节升级 |
| `Requested format is not available` | 1.0.2 会自动换 `web_safari`、`default,tv` 重试；仍失败就点「诊断」看 `-F` 格式表，通常是 SABR/DRM 或会员权限 |
| `Sign in to confirm you're not a bot` | cookies 过期或 NAS 出口 IP 被标记：重导 cookies、配代理 |
| 下载目录不可写 | 换到共享目录下，或确认应用对该共享有写权限 |
| 想改端口 | 改 `manifest` 的 `service_port` 与 `app/ui/config` 的 `port`，重新打包安装 |
