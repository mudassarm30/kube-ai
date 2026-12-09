#!/usr/bin/env python3
"""LinkedIn thumbnail for the kube demo video (1920x1080). Terminal lines are verbatim from the recording."""
import sys
from PIL import Image, ImageDraw, ImageFilter, ImageFont

W, H = 1920, 1080
OUT = sys.argv[1]  # e.g. kube-prompt-mode-thumbnail.jpg
FD = "/usr/share/fonts/truetype/"


def sans(size, bold=True):
    return ImageFont.truetype(FD + ("dejavu/DejaVuSans-Bold.ttf" if bold else "dejavu/DejaVuSans.ttf"), size)


def mono(size, bold=False):
    return ImageFont.truetype(FD + ("jetbrains-mono/JetBrainsMono-Bold.ttf" if bold else "jetbrains-mono/JetBrainsMono-Regular.ttf"), size)


SYM = ImageFont.truetype(FD + "dejavu/DejaVuSansMono.ttf", 27)

# background: deep navy gradient with a blue glow behind the terminal
img = Image.new("RGB", (W, H))
d = ImageDraw.Draw(img)
for y in range(H):
    a = y / H
    d.line([(0, y), (W, y)], fill=(int(14 * (1 - a) + 6 * a), int(22 * (1 - a) + 10 * a), int(48 * (1 - a) + 24 * a)))
glow = Image.new("RGB", (W, H))
ImageDraw.Draw(glow).ellipse([1000, 80, 1950, 1000], fill=(40, 90, 210))
glow = glow.filter(ImageFilter.GaussianBlur(190))
img = Image.blend(img, Image.composite(glow, img, Image.new("L", (W, H), 120)), 0.75)
d = ImageDraw.Draw(img)

# ---- left: the message
X = 110
pill = sans(30)
txt = "NEW IN KUBE 0.1.15"
pw = pill.getlength(txt) + 48
d.rounded_rectangle([X, 120, X + pw, 176], 28, fill=(96, 165, 250))
d.text((X + 24, 130), txt, font=pill, fill=(8, 16, 36))

d.text((X - 6, 210), "Prompt mode", font=sans(104), fill=(255, 255, 255))
head = sans(78)
d.text((X, 400), "Just type what", font=head, fill=(235, 241, 252))
d.text((X, 495), "you want", font=head, fill=(250, 204, 21))

sub = sans(36, bold=False)
for i, line in enumerate(["Plain English by default.", "! runs a command, like in Claude Code."]):
    d.text((X, 680 + i * 52), line, font=sub, fill=(165, 182, 212))

d.text((X, 900), "github.com/mudassarm30/kube-ai", font=sans(38), fill=(140, 190, 255))

# ---- right: a terminal card (verbatim lines from the recorded demo)
TX, TY, TW, TH = 1010, 210, 830, 560
shadow = Image.new("RGBA", (W, H), (0, 0, 0, 0))
ImageDraw.Draw(shadow).rounded_rectangle([TX + 10, TY + 24, TX + TW + 10, TY + TH + 24], 24, fill=(0, 0, 0, 170))
shadow = shadow.filter(ImageFilter.GaussianBlur(26))
img.paste(shadow, (0, 0), shadow)
d = ImageDraw.Draw(img)
d.rounded_rectangle([TX, TY, TX + TW, TY + TH], 22, fill=(13, 17, 23), outline=(55, 62, 72), width=2)
d.rounded_rectangle([TX, TY, TX + TW, TY + 52], 22, fill=(30, 36, 44))
d.rectangle([TX, TY + 30, TX + TW, TY + 52], fill=(30, 36, 44))
for n, c in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
    d.ellipse([TX + 24 + n * 32, TY + 17, TX + 42 + n * 32, TY + 35], fill=c)

M, MB = mono(27), mono(27, True)
GREEN, BLUE, FG, DIM, AMBER, BRANDC = (63, 185, 80), (88, 166, 255), (226, 230, 235), (125, 133, 144), (227, 179, 65), (96, 165, 250)
cw = M.getbbox("M")[2]


def run(y, parts):
    x = TX + 34
    for text, col, bold in parts:
        f = MB if bold else M
        for ch in text:
            if ord(ch) > 0x2000:
                d.text((x, y + 1), ch, font=SYM, fill=col)
            else:
                d.text((x, y), ch, font=f, fill=col)
            x += cw


y = TY + 84
L = 44
P = [("⎈ kube", BRANDC, True), (" · demo ~ ", DIM, False)]
run(y, P + [("❯ ", GREEN, True), ("scale web to 3 replicas", FG, False)]); y += L + 10
run(y, [("  1 ", DIM, False), ("[change] ", AMBER, False), ("kubectl scale deployment", FG, True)]); y += L
run(y, [("    web --replicas=3 -n default --timeout=120s", FG, True)]); y += L
run(y, [("Run it on demo? ", FG, True), ("[y/N] ", DIM, False), ("y", FG, False)]); y += L
run(y, [("● ", GREEN, False), ("The deployment 'web' in the 'default'", FG, False)]); y += L
run(y, [("  namespace has been scaled to 3 replicas.", FG, False)]); y += L + 20
run(y, P + [("❯ ", GREEN, True), ("!kubectl get deployments", FG, False)]); y += L
run(y, [("NAME    READY   UP-TO-DATE   AVAILABLE", DIM, False)]); y += L
run(y, [("web     3/3     3            3", FG, False)]); y += L

# caption under the card
cap = sans(30, bold=False)
t = "! alone switches to shell mode, and back"
d.text((TX + TW // 2 - cap.getlength(t) // 2, TY + TH + 46), t, font=cap, fill=(165, 182, 212))

img.save(OUT, quality=92)
print("saved", OUT)
