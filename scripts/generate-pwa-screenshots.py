#!/usr/bin/env python3
"""Gera as screenshots da PWA (manifest `screenshots`) a partir dos assets de marca.

As imagens são telas de apresentação da marca (splash), não capturas da UI:
não existe captura real da interface no repo e fabricar uma seria enganoso.
Saídas em core/ui/webapp/static/web/, copiadas para web/ e dist-go/web/
pelo build (cmd/web/vercelbuild). Regenerar com:

    python3 scripts/generate-pwa-screenshots.py

Dependência: Pillow (pip install pillow).
"""
import os
import sys

from PIL import Image, ImageDraw, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(ROOT, "core", "ui", "webapp", "static", "web", "icon-512.png")
OUT = os.path.join(ROOT, "core", "ui", "webapp", "static", "web")

NAVY = (11, 45, 78)
NAVY_LIGHT = (18, 66, 108)
YELLOW = (250, 204, 21)
WHITE = (255, 255, 255)
MUTED = (203, 213, 225)


def font(name, size):
    for path in (
        f"/usr/share/fonts/truetype/dejavu/{name}",
        "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
    ):
        try:
            return ImageFont.truetype(path, size)
        except OSError:
            continue
    return ImageFont.load_default()


def compose(width, height, logo_size, title_size):
    img = Image.new("RGB", (width, height), NAVY)
    draw = ImageDraw.Draw(img, "RGB")
    draw.ellipse([-width // 4, -height // 4, width // 2, height // 2], fill=NAVY_LIGHT)
    logo = Image.open(SRC).convert("RGBA").resize((logo_size, logo_size), Image.LANCZOS)
    lx = (width - logo_size) // 2
    ly = height // 2 - logo_size - 40
    img.paste(logo, (lx, ly), logo)
    y = ly + logo_size + 30
    for text, f, color in (
        ("InovarApp", font("DejaVuSans-Bold.ttf", title_size), WHITE),
        ("INOVAR REFRIGERAÇÃO", font("DejaVuSans-Bold.ttf", title_size // 3), YELLOW),
        ("Gestão de clientes, aparelhos,", font("DejaVuSans.ttf", title_size // 3), MUTED),
        ("serviços e orçamentos.", font("DejaVuSans.ttf", title_size // 3), MUTED),
    ):
        bbox = draw.textbbox((0, 0), text, font=f)
        tw = bbox[2] - bbox[0]
        draw.text(((width - tw) // 2, y), text, font=f, fill=color)
        y += (bbox[3] - bbox[1]) + 14
    return img


def main():
    if not os.path.exists(SRC):
        print(f"fonte ausente: {SRC}", file=sys.stderr)
        return 1
    for name, size in (("screenshot-narrow.png", (540, 720)), ("screenshot-wide.png", (1280, 720))):
        img = compose(size[0], size[1], 300 if size[0] < 1000 else 260, 64 if size[0] < 1000 else 72)
        path = os.path.join(OUT, name)
        img.save(path, "PNG", optimize=True)
        print(f"{path}: {img.size} {os.path.getsize(path)} bytes")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
