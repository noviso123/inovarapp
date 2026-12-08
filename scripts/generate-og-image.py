#!/usr/bin/env python3
"""Gera a imagem Open Graph do InovarApp (1200x630) a partir dos assets de marca.

Fonte única: core/ui/webapp/static/web/icon-512.png (floco amarelo, fundo
transparente). Saída: core/ui/webapp/static/web/og-image.png, copiada para
web/ e dist-go/web/ pelo build (cmd/web/vercelbuild). Regenerar com:

    python3 scripts/generate-og-image.py

Dependência: Pillow (pip install pillow). Nenhum asset novo foi desenhado;
só a composição 1200x630 exigida por og:image / twitter:card.
"""
import os
import sys

from PIL import Image, ImageDraw, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(ROOT, "core", "ui", "webapp", "static", "web", "icon-512.png")
DST = os.path.join(ROOT, "core", "ui", "webapp", "static", "web", "og-image.png")

W, H = 1200, 630
NAVY = (11, 45, 78)
NAVY_LIGHT = (18, 66, 108)
YELLOW = (250, 204, 21)
WHITE = (255, 255, 255)
MUTED = (203, 213, 225)


def font(name, size):
    for path in (
        f"/usr/share/fonts/truetype/dejavu/{name}",
        f"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
    ):
        try:
            return ImageFont.truetype(path, size)
        except OSError:
            continue
    return ImageFont.load_default()


def main():
    if not os.path.exists(SRC):
        print(f"fonte ausente: {SRC}", file=sys.stderr)
        return 1
    img = Image.new("RGB", (W, H), NAVY)
    draw = ImageDraw.Draw(img, "RGB")
    # Faixa decorativa: círculo de tom mais claro atrás do logo.
    draw.ellipse([-140, -140, 560, 560], fill=NAVY_LIGHT)
    logo = Image.open(SRC).convert("RGBA").resize((400, 400), Image.LANCZOS)
    img.paste(logo, (95, 115), logo)

    x = 560
    draw.text((x, 150), "InovarApp", font=font("DejaVuSans-Bold.ttf", 96), fill=WHITE)
    draw.text((x, 268), "INOVAR REFRIGERAÇÃO", font=font("DejaVuSans-Bold.ttf", 34), fill=YELLOW)
    draw.text((x, 340), "Gestão de clientes, aparelhos,", font=font("DejaVuSans.ttf", 32), fill=MUTED)
    draw.text((x, 384), "serviços e orçamentos.", font=font("DejaVuSans.ttf", 32), fill=MUTED)
    draw.rectangle([x, 470, x + 120, 478], fill=YELLOW)
    img.save(DST, "PNG", optimize=True)
    print(f"{DST}: {img.size} {os.path.getsize(DST)} bytes")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
