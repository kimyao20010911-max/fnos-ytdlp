# -*- coding: utf-8 -*-
"""
按飞牛 fnOS 的 fpk 结构手工组装安装包（等价于 fnpack build 的产物布局）：

    manifest            # INI 元数据，含 app.tgz 的 md5
    app.tgz             # 应用载荷（app/ 目录内容），保留 Unix 权限位
    cmd/                # 生命周期脚本（0755）
    config/             # privilege / resource
    wizard/             # 向导目录（可为空）
    ui/                 # 桌面入口（可选，desktop_uidir 指向载荷内的 ui 时不需要）
    ICON.PNG / ICON_256.PNG

在 Windows 上手工 tar 会丢失 0755，这里用 tarfile 显式设置 mode。

用法：
    python build_fpk.py <app_src_dir> [out_dir]
"""

from __future__ import annotations

import hashlib
import io
import os
import sys
import tarfile
import time
from pathlib import Path

EXEC_NAMES = {"ytdlp-server", "yt-dlp", "ffmpeg", "ffprobe", "deno"}
EXEC_DIRS = {"cmd"}


def add_file(tar: tarfile.TarFile, src: Path, arcname: str, mode: int) -> None:
    info = tar.gettarinfo(str(src), arcname)
    info.mode = mode
    info.uid = 0
    info.gid = 0
    info.uname = "root"
    info.gname = "root"
    info.mtime = int(time.time())
    with src.open("rb") as fh:
        tar.addfile(info, fh)


def add_dir(tar: tarfile.TarFile, arcname: str, mode: int = 0o755) -> None:
    info = tarfile.TarInfo(arcname)
    info.type = tarfile.DIRTYPE
    info.mode = mode
    info.uid = 0
    info.gid = 0
    info.uname = "root"
    info.gname = "root"
    info.mtime = int(time.time())
    tar.addfile(info)


def build_app_tgz(app_dir: Path, out: Path) -> None:
    """把 app/ 目录打成一个 tar.gz，执行位按文件名补上。"""
    with tarfile.open(out, "w:gz", compresslevel=6) as tar:
        for root, dirs, files in os.walk(app_dir):
            dirs.sort()
            rel = Path(root).relative_to(app_dir)
            if rel.parts:
                add_dir(tar, rel.as_posix())
            for name in sorted(files):
                src = Path(root) / name
                arc = (rel / name).as_posix() if rel.parts else name
                mode = 0o755 if name in EXEC_NAMES else 0o644
                add_file(tar, src, arc, mode)


def md5sum(path: Path) -> str:
    h = hashlib.md5()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def patch_manifest(src: Path, checksum: str) -> bytes:
    lines = src.read_text(encoding="utf-8").splitlines()
    out = []
    replaced = False
    for line in lines:
        if line.split("=")[0].strip().lower() == "checksum":
            out.append(f"checksum              = {checksum}")
            replaced = True
        else:
            out.append(line)
    if not replaced:
        out.append(f"checksum              = {checksum}")
    return ("\n".join(out).rstrip() + "\n").encode("utf-8")


def main() -> int:
    try:
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    except Exception:
        pass
    if len(sys.argv) < 2:
        print(__doc__)
        return 2
    app_src = Path(sys.argv[1]).resolve()
    out_dir = Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else app_src

    manifest_src = app_src / "manifest"
    cmd_dir = app_src / "cmd"
    config_dir = app_src / "config"
    wizard_dir = app_src / "wizard"
    payload_dir = app_src / "app"
    for need in (manifest_src, cmd_dir, config_dir, payload_dir):
        if not need.exists():
            print(f"缺少必要路径：{need}")
            return 1

    appname = "app"
    version = "1.0.0"
    for line in manifest_src.read_text(encoding="utf-8").splitlines():
        if "=" not in line:
            continue
        k, v = line.split("=", 1)
        k, v = k.strip().lower(), v.strip()
        if k == "appname":
            appname = v
        elif k == "version":
            version = v

    staged = out_dir / f".{appname}-stage"
    if staged.exists():
        import shutil

        shutil.rmtree(staged)
    staged.mkdir(parents=True)

    print("[1/4] 打包载荷 app.tgz …")
    app_tgz = staged / "app.tgz"
    build_app_tgz(payload_dir, app_tgz)
    checksum = md5sum(app_tgz)
    print(f"      app.tgz = {app_tgz.stat().st_size / (1024*1024):.1f} MB  md5={checksum}")

    print("[2/4] 写入 manifest / config / cmd / wizard / icons …")
    (staged / "manifest").write_bytes(patch_manifest(manifest_src, checksum))
    for name in ("ICON.PNG", "ICON_256.PNG"):
        if (app_src / name).exists():
            (staged / name).write_bytes((app_src / name).read_bytes())

    print("[3/4] 组装 fpk（tar.gz）…")
    fpk = out_dir / f"{appname}_{version}_x86.fpk"

    def add_tree(root_dir: Path, root_arc: str, file_mode: int) -> None:
        for root, dirs, files in os.walk(root_dir):
            dirs.sort()
            rel = Path(root).relative_to(root_dir)
            base = root_arc if not rel.parts else f"{root_arc}/{rel.as_posix()}"
            add_dir(tar, base)
            for name in sorted(files):
                add_file(tar, Path(root) / name, f"{base}/{name}", file_mode)

    with tarfile.open(fpk, "w:gz", compresslevel=6) as tar:
        add_file(tar, staged / "manifest", "manifest", 0o644)
        add_file(tar, staged / "app.tgz", "app.tgz", 0o644)
        for name in ("ICON.PNG", "ICON_256.PNG"):
            p = staged / name
            if p.exists():
                add_file(tar, p, name, 0o644)
        add_tree(config_dir, "config", 0o644)
        add_tree(cmd_dir, "cmd", 0o755)
        add_dir(tar, "wizard")

    print("[4/4] 校验 …")
    with tarfile.open(fpk, "r:gz") as tar:
        names = tar.getnames()
        modes = {m.name: oct(m.mode) for m in tar.getmembers() if m.isfile()}
    need = {"manifest", "app.tgz", "cmd/main", "config/privilege", "config/resource"}
    missing = need - set(names)
    if missing:
        print(f"      [!!] 缺少：{missing}")
        return 1
    print(f"      [OK] {fpk.name}  {fpk.stat().st_size / (1024*1024):.1f} MB")
    print(f"      [OK] cmd/main mode = {modes.get('cmd/main')}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
