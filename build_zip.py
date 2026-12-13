#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Builds the ready-to-run Ray PC zip (Ray-PC-<version>.zip) that is published on GitHub Releases.

Needs Go and res/ffmpeg.exe (FFmpeg 64-bit Windows build, not part of this repository).
Usage: python3 build_zip.py [output folder]
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

SRC = Path(__file__).resolve().parent
OUT = Path(sys.argv[1] if len(sys.argv) > 1 else SRC / "dist")
OUT.mkdir(parents=True, exist_ok=True)

version = re.search(r'appVersion\s*=\s*"([^"]+)"', (SRC / "main.go").read_text()).group(1)
ffmpeg = SRC / "res" / "ffmpeg.exe"
if not ffmpeg.exists():
    sys.exit("res/ffmpeg.exe is missing: put a 64-bit Windows FFmpeg build there first")

with tempfile.TemporaryDirectory() as tmp:
    stage = Path(tmp) / "Ray-PC"
    (stage / "LICENSES").mkdir(parents=True)
    env = dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0")
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-H windowsgui -s -w",
                    "-o", str(stage / "raywin.exe"), "."], cwd=SRC, env=env, check=True)
    shutil.copy(ffmpeg, stage)
    shutil.copy(SRC / "OKU.txt", stage)
    for f in (SRC / "store" / "LICENSES").iterdir():
        shutil.copy(f, stage / "LICENSES")

    zpath = OUT / f"Ray-PC-{version}.zip"
    zpath.unlink(missing_ok=True)
    with zipfile.ZipFile(zpath, "w", zipfile.ZIP_DEFLATED) as z:
        for f in sorted(stage.rglob("*")):
            z.write(f, f.relative_to(stage.parent))
    print(zpath, f"{zpath.stat().st_size / 1e6:.1f} MB")
