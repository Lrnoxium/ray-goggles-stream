#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Builds Ray's MSIX package for the Microsoft Store.

  python3 store/build_store.py           Store package: needs the Partner Center values in release.json
  python3 store/build_store.py --test    test package: unsigned, for Add-AppxPackage -AllowUnsigned

The Store signs the package itself when it is published, so the Store package is not signed here.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import xml.sax.saxutils as sx
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
MAKEMSIX = Path(os.environ.get("MAKEMSIX", "/home/claude/tools/msix-packaging/.vs/bin/makemsix"))
# Windows 11 installs packages with this publisher unsigned (Add-AppxPackage -AllowUnsigned)
TEST_PUBLISHER = "CN=Ray Test, OID.2.25.311729368913984317654407730594956997722=1"

sys.path.insert(0, str(HERE))
import make_assets  # noqa: E402


def die(msg):
    sys.exit("build_store: " + msg)


def run(cmd, **kw):
    r = subprocess.run(cmd, capture_output=True, text=True, **kw)
    if r.returncode != 0:
        die("%s failed:\n%s%s" % (cmd[0], r.stdout, r.stderr))
    return r.stdout


def main():
    test = "--test" in sys.argv
    cfg = json.loads((HERE / "release.json").read_text(encoding="utf-8"))
    if test:
        cfg.update(identityName="RayTest.RayPC", publisher=TEST_PUBLISHER,
                   publisherDisplayName="Ray Test", displayName=cfg["displayName"] + " (Test)")
    else:
        missing = [k for k in ("identityName", "publisher", "publisherDisplayName") if not cfg.get(k, "").strip()]
        if missing:
            die("release.json: fill in %s from Partner Center > Product identity" % ", ".join(missing))

    version = cfg["version"]
    if not re.fullmatch(r"\d+\.\d+\.\d+\.0", version):
        die("version must look like 1.2.3.0 (the Store needs the last part to be 0)")
    app_version = version.rsplit(".", 1)[0]
    main_go = (ROOT / "main.go").read_text(encoding="utf-8")
    if 'appVersion  = "%s"' % app_version not in main_go:
        die("appVersion in main.go is not %s" % app_version)

    out = HERE / "out"
    layout = out / ("layout-test" if test else "layout")
    shutil.rmtree(layout, ignore_errors=True)
    layout.mkdir(parents=True)

    ldflags = ["-H windowsgui", "-s", "-w"]
    env = dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0")
    run(["go", "build", "-trimpath", "-ldflags", " ".join(ldflags), "-o", str(layout / "raywin.exe"), "."], cwd=ROOT, env=env)

    shutil.copy2(ROOT / "res" / "ffmpeg.exe", layout / "ffmpeg.exe")
    shutil.copy2(ROOT / "res" / "WebView2Loader.dll", layout / "WebView2Loader.dll")
    shutil.copytree(HERE / "LICENSES", layout / "LICENSES")
    make_assets.main(layout / "Assets")

    def attr(v):
        return sx.escape(v, {'"': "&quot;"})
    manifest = (HERE / "AppxManifest.template.xml").read_text(encoding="utf-8")
    for k in ("identityName", "publisher", "publisherDisplayName", "displayName", "version"):
        manifest = manifest.replace("{%s}" % k, attr(cfg[k]))
    if "{" in re.sub(r"<!--.*?-->", "", manifest, flags=re.S):
        die("unfilled placeholder in AppxManifest.xml")
    (layout / "AppxManifest.xml").write_text(manifest, encoding="utf-8")

    name = "Ray_%s_x64%s.msix" % (version, "_test" if test else "")
    pkg = out / name
    if pkg.exists():
        pkg.unlink()
    lib = MAKEMSIX.parent.parent / "lib"
    menv = dict(os.environ, LD_LIBRARY_PATH=str(lib))
    run([str(MAKEMSIX), "pack", "-d", str(layout), "-p", str(pkg)], env=menv)

    # unpack again: makemsix validates the manifest against the schemas and checks the block map
    check = out / "check"
    shutil.rmtree(check, ignore_errors=True)
    run([str(MAKEMSIX), "unpack", "-ss", "-d", str(check), "-p", str(pkg)], env=menv)
    want = sorted(str(p.relative_to(layout)) for p in layout.rglob("*") if p.is_file())
    got = sorted(str(p.relative_to(check)) for p in check.rglob("*") if p.is_file()
                 and p.name not in ("AppxBlockMap.xml", "[Content_Types].xml"))
    if want != got:
        die("package contents differ:\n%s\n%s" % (want, got))
    shutil.rmtree(check)
    print("%s  %.1f MB" % (pkg, pkg.stat().st_size / 1e6))


if __name__ == "__main__":
    main()
