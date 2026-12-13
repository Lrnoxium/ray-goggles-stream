#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Optional Store logos for Partner Center: 1:1 box art, 2:3 poster art, 1:1 tile icon."""
import sys
from pathlib import Path
from PIL import Image, ImageDraw, ImageFilter, ImageFont

FONT = "/usr/share/fonts/opentype/inter/Inter-Bold.otf"
SUB = "/usr/share/fonts/opentype/inter/Inter-Regular.otf"


def mark(size):
    s = 8
    n = size * s
    img = Image.new("RGBA", (n, n), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    u = n / 100
    d.rounded_rectangle([0, 0, n - 1, n - 1], radius=int(22 * u), fill=(22, 23, 29, 255))
    d.polygon([(33 * u, 28 * u), (33 * u, 72 * u), (63 * u, 50 * u)], fill=(46, 134, 242, 255))
    h = 7 * u
    for x0, yc, x1 in [(66, 33, 84), (66, 50, 84), (66, 67, 78)]:
        d.rounded_rectangle([x0 * u, yc * u - h / 2, x1 * u, yc * u + h / 2], radius=h / 2, fill=(74, 163, 245, 255))
    return img.resize((size, size), Image.LANCZOS)


def ground(w, h):
    bg = Image.new("RGB", (w, h))
    d = ImageDraw.Draw(bg)
    for y in range(h):
        t = y / h
        d.line([(0, y), (w, y)], fill=(int(12 + 8 * t), int(15 + 12 * t), int(21 + 20 * t)))
    glow = Image.new("RGB", (w, h), (0, 0, 0))
    ImageDraw.Draw(glow).ellipse([w * 0.1, h * 0.15, w * 0.9, h * 0.75], fill=(25, 85, 170))
    glow = glow.filter(ImageFilter.GaussianBlur(min(w, h) // 5))
    return Image.blend(bg, glow, 0.45).convert("RGBA")


def art(w, h, out, sub=None):
    img = ground(w, h)
    m = mark(int(min(w, h) * 0.42))
    my = int(h * (0.30 if sub else 0.33)) - m.height // 2 + (int(h * 0.06) if h > w else 0)
    img.alpha_composite(m, ((w - m.width) // 2, my))
    d = ImageDraw.Draw(img)
    f = ImageFont.truetype(FONT, int(min(w, h) * 0.16))
    ty = my + m.height + int(min(w, h) * 0.12)
    d.text((w / 2, ty), "Ray", font=f, fill=(255, 255, 255), anchor="mm")
    if sub:
        fs = ImageFont.truetype(SUB, int(min(w, h) * 0.045))
        d.text((w / 2, ty + int(min(w, h) * 0.13)), sub, font=fs, fill=(170, 180, 192), anchor="mm")
    img.convert("RGB").save(out, optimize=True)


if __name__ == "__main__":
    out = Path(sys.argv[1] if len(sys.argv) > 1 else "storeart")
    out.mkdir(parents=True, exist_ok=True)
    art(1080, 1080, out / "box-art-1080x1080.png", "PC → FPV goggles")
    art(720, 1080, out / "poster-art-720x1080.png", "PC → FPV goggles")
    art(1440, 2160, out / "poster-art-1440x2160.png", "PC → FPV goggles")
    for n in (300, 150, 71):
        mark(n).save(out / f"app-tile-icon-{n}x{n}.png")
