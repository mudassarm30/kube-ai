# Generates the Kube Shell icon in every format the installers need: PNG (Linux), ICO (Windows), ICNS (macOS).
# Usage: python3 -I packaging/assets/make-icons.py packaging/assets
import sys
from pathlib import Path
from PIL import Image, ImageDraw, ImageFont

out = Path(sys.argv[1])
S = 1024
img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
d = ImageDraw.Draw(img)
d.rounded_rectangle([40, 40, S - 40, S - 40], radius=200, fill=(18, 24, 38, 255))
d.rounded_rectangle([40, 40, S - 40, 300], radius=200, fill=(38, 99, 235, 255))
d.rectangle([40, 200, S - 40, 300], fill=(38, 99, 235, 255))
for i, x in enumerate((150, 250, 350)):
    d.ellipse([x - 35, 135, x + 35, 205], fill=(255, 255, 255, 200 - i * 50))
font = ImageFont.load_default(size=330)
d.text((150, 380), ">_", font=font, fill=(110, 231, 183, 255))
d.text((560, 380), "k", font=font, fill=(255, 255, 255, 255))
img.save(out / "kube-shell.png")
img.resize((256, 256), Image.LANCZOS).save(out / "kube-shell-256.png")
img.save(out / "kube-shell.ico", sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])
img.save(out / "kube-shell.icns")
print("icons written to", out)
