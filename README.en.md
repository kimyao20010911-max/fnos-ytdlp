# fnos-ytdlp

A YouTube downloader for fnOS (FeiNiu NAS). Open the web UI in a browser, paste a link, and it downloads the best video + audio, merges them with ffmpeg, and saves the result to a shared folder on the NAS.

- Backend: single static Go binary (no runtime dependencies)
- Frontend: one-page web UI (embedded into the binary)
- Download engine: yt-dlp (Linux) + static ffmpeg + Deno (for YouTube JS challenges)
- Packaging: standard fnOS `.fpk`, installed from App Center

> Current version: **1.0.2** (bundles yt-dlp 2026.11.23)

[简体中文](README.md) | English

## Features

| Feature | Description |
|---|---|
| URL download | YouTube and any site supported by yt-dlp |
| cookies.txt upload | For members-only / age-restricted / bot-check cases; a working copy is used per job, the original is never modified |
| Output folder | Browse shared folders in the UI; defaults to `yt-dlp` under the app share |
| Output format | Best quality (auto container) / MP4-compatible (H.264+AAC) / audio-only MP3 |
| Proxy | Configurable in the UI for NAS networks that need one |
| Progress & logs | Live percentage, speed, ETA, ffmpeg merge status |
| Diagnostics | One-click `yt-dlp -F`; the format table is shown in the page (no SSH needed) |
| Auto fallback | Retries with `web_safari` / `default,tv` clients when no formats are returned |
| Version visibility | Footer shows the bundled yt-dlp / Deno versions |

## Install

1. Download `ytdlp_1.0.2_x86.fpk` from [Releases](../../releases);
2. fnOS App Center → Manual install → select the file;
3. Open "yt-dlp 下载器", or visit `http://<NAS-IP>:8899`;
4. Export a `cookies.txt` and upload it if the content requires a login.

> The package is unsigned (see `docs/FNOS.md`). If your system rejects unsigned packages, re-sign it with your own developer certificate.

## Build from source

Requirements: Go 1.21+, Python 3.11+, and the Linux builds of yt-dlp / ffmpeg / Deno (the script downloads them automatically).

```powershell
# Windows (PowerShell)
.\scripts\build.ps1
```

The script cross-compiles `GOOS=linux GOARCH=amd64`, copies binaries into `app/server/`, generates `app.tgz` plus a `manifest` with checksum via `src/build_fpk.py`, and writes `ytdlp_<version>_x86.fpk`.

## Repository layout

```
manifest                 fnOS app metadata (version, port, checksum)
cmd/                     lifecycle scripts (start/stop/status, install hooks)
config/                  privilege / resource (run-as user, shared folder)
app/ui/                  desktop entry and icons
src/main.go              Go backend (HTTP API + yt-dlp orchestration)
src/web/index.html       web UI
src/build_fpk.py         assembles the fpk with explicit 0755 modes
scripts/build.ps1        one-command build
docs/FNOS.md             install, ports, troubleshooting, signing, ARM notes
```

## Maintenance

YouTube changes its player JavaScript every few months. Typical symptoms:

- `n challenge solving failed`
- `Only images are available`
- `Requested format is not available`

These are not bugs in this project — **update yt-dlp** (see section 8 of `docs/FNOS.md`; the fastest way is replacing the `server/yt-dlp` binary).

## Dependencies and licensing

Project code is MIT licensed. Bundled third-party components keep their own licenses:

- [yt-dlp](https://github.com/yt-dlp/yt-dlp): Unlicense
- [FFmpeg](https://ffmpeg.org/) (BtbN static build): GPL v3 — **redistributing the fpk must comply with the GPL**
- [Deno](https://deno.com/): MIT

## Disclaimer

Only download content you have the right to access and that is permitted by copyright. Respect the target site's terms of service; do not use this for bulk scraping or redistribution.
