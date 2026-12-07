#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Store logo images for the MSIX package, drawn like Ray's app icon (play mark + three rays).

The package has no resources.pri, so each logo is a single image at the size Windows expects
for scale 100 (44x44, 150x150, 310x150, 50x50), drawn supersampled for clean edges.
"""
import sys
from pathlib import Path

from PIL import Image, ImageDraw

BG = (22, 23, 29, 255)
TRI = (46, 134, 242)
BAR = (74, 163, 245)
SS = 8  # supersampling


def glyph(d, ox, oy, u):
    """The play triangle and three bars inside a 100u x 100u box at (ox, oy)."""
    d.polygon([(ox + 33 * u, oy + 28 * u), (ox + 33 * u, oy + 72 * u), (ox + 63 * u, oy + 50 * u)], fill=TRI + (255,))
    h = 7 * u
    for x0, yc, x1 in [(66, 33, 84), (66, 50, 84), (66, 67, 78)]:
        d.rounded_rectangle([ox + x0 * u, oy + yc * u - h / 2, ox + x1 * u, oy + yc * u + h / 2], radius=h / 2, fill=BAR + (255,))


def square(px, rounded=True):
    n = px * SS
    img = Image.new("RGBA", (n, n), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    u = n / 100.0
    if rounded:
        d.rounded_rectangle([0, 0, n - 1, n - 1], radius=int(22 * u), fill=BG)
    else:
        d.rectangle([0, 0, n - 1, n - 1], fill=BG)
    glyph(d, 0, 0, u)
    return img.resize((px, px), Image.LANCZOS)


def wide(w, h):
    W, H = w * SS, h * SS
    img = Image.new("RGBA", (W, H), BG)
    d = ImageDraw.Draw(img)
    u = H / 100.0 * 0.9
    glyph(d, (W - 100 * u) / 2, (H - 100 * u) / 2, u)
    return img.resize((w, h), Image.LANCZOS)


def main(out):
    out = Path(out)
    out.mkdir(parents=True, exist_ok=True)
    square(44).save(out / "Square44x44Logo.png")
    square(150).save(out / "Square150x150Logo.png")
    square(50).save(out / "StoreLogo.png")
    wide(310, 150).save(out / "Wide310x150Logo.png")


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "Assets")
