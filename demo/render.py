#!/usr/bin/env python3
"""Render an asciicast into a LinkedIn-ready MP4 (1920x1080, H.264).

Long waits while kube's status line spins are compressed and labelled with a
"sped up" badge; everything else plays in real time (idle gaps capped).
usage: render.py session.cast <unused> out.mp4
"""
import json, math, re, subprocess, sys
import pyte
from PIL import Image, ImageDraw, ImageFilter, ImageFont

import os
CAST, SCENES, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
# what the speed-up badge says about the waiting, e.g. "local 7B model, CPU only"
BADGE_NOTE = os.environ.get("BADGE_NOTE", "")
W, H, FPS = 1920, 1080, 30

FONT_DIR = "/usr/share/fonts/truetype/"
F_REG = ImageFont.truetype(FONT_DIR + "jetbrains-mono/JetBrainsMono-Regular.ttf", 24)
F_BOLD = ImageFont.truetype(FONT_DIR + "jetbrains-mono/JetBrainsMono-Bold.ttf", 24)
F_SYM = ImageFont.truetype(FONT_DIR + "dejavu/DejaVuSansMono.ttf", 23)
F_SYMB = ImageFont.truetype(FONT_DIR + "dejavu/DejaVuSansMono-Bold.ttf", 23)
SANS_B = FONT_DIR + "dejavu/DejaVuSans-Bold.ttf"
SANS = FONT_DIR + "dejavu/DejaVuSans.ttf"


def sans(size, bold=False):
    return ImageFont.truetype(SANS_B if bold else SANS, size)


CW = F_REG.getbbox("M")[2]  # cell width
LH = 30                     # line height

# colours
BG_TOP, BG_BOT = (16, 24, 48), (8, 12, 26)
TERM_BG = (13, 17, 23)
FG = (225, 228, 232)
DIM = (125, 133, 144)
BRAND = (96, 165, 250)
NAMED = {
    "black": (60, 60, 60), "red": (248, 81, 73), "green": (63, 185, 80), "brown": (210, 153, 34),
    "yellow": (210, 153, 34), "blue": (88, 166, 255), "magenta": (188, 140, 255), "cyan": (57, 197, 207),
    "white": (230, 230, 230), "brightblack": (110, 118, 129), "brightred": (255, 123, 114),
    "brightgreen": (86, 211, 100), "brightyellow": (227, 179, 65), "brightblue": (121, 192, 255),
    "brightmagenta": (210, 168, 255), "brightcyan": (86, 212, 221), "brightwhite": (255, 255, 255),
}


class DimScreen(pyte.Screen):
    """pyte has no 'faint' attribute; kube dims details, so map SGR 2 onto italics."""

    def select_graphic_rendition(self, *attrs, private=False):
        out = []
        for a in attrs:
            if a == 2:
                out.append(3)
            elif a == 22:
                out += [22, 23]
            else:
                out.append(a)
        super().select_graphic_rendition(*out)


def colour(name, default):
    if name == "default":
        return default
    if name in NAMED:
        return NAMED[name]
    if re.fullmatch(r"[0-9a-fA-F]{6}", name):
        return tuple(int(name[i:i + 2], 16) for i in (0, 2, 4))
    return default


# ---- read the cast
# CAST may name several recordings joined with "+": they play in order, each on a clear screen
events = []
offset = 0.0
for n, path in enumerate(CAST.split("+")):
    lines = open(path).read().splitlines()
    hdr = json.loads(lines[0])
    COLS, ROWS = hdr["width"], hdr["height"]
    evs = [json.loads(l) for l in lines[1:]]
    if n:
        events.append([offset, "o", "\x1b[2J\x1b[H", "scene"])
        offset += 0.01
    for e in evs:
        events.append([e[0] + offset, e[1], e[2]])
    offset = events[-1][0] + 0.5

BUSY_RE = re.compile(r"^[·✢✳✶✻✽] .+…")


def busy(screen):
    row = screen.display[screen.cursor.y]
    return bool(BUSY_RE.match(row.strip()))


# ---- pass 1: real time -> video time
scr = DimScreen(COLS, ROWS)
st = pyte.Stream(scr)
out_events = [e for e in events if e[1] == "o"]
flags = []
for e in out_events:
    st.feed(e[2])
    flags.append(busy(scr))

# busy runs: consecutive events while the status line spins
vt = []          # video time of each output event
speed_at = []    # speed-up factor shown at each event (1 = real time)
IDLE_CAP, BUSY_MAX = 2.2, 3.2
HOLD, HOLD_LONG = 5.0, 8.0  # seconds a scene's final screen stays up (long: a scene with lots to read)


def hold_for(k):
    """How long to hold the scene that ends before event k: longer when it printed a lot."""
    j = k - 1
    printed = 0
    while j >= 0 and len(out_events[j]) <= 3:
        printed += out_events[j][2].count("\n")
        j -= 1
    return HOLD_LONG if printed > 35 else HOLD

# MIN_SCENE: a JSON list of the least seconds each scene lasts (to fit its narration)
MIN_SCENE = json.loads(os.environ.get("MIN_SCENE", "[]"))
scene_no, scene_start = 0, 1.0


def min_scene(n):
    return MIN_SCENE[n] if n < len(MIN_SCENE) else 0.0


t_real_prev, t_vid = None, 1.0
i = 0
runs = {}
while i < len(out_events):
    if flags[i]:
        j = i
        while j + 1 < len(out_events) and flags[j + 1]:
            j += 1
        runs[i] = j
        i = j + 1
    else:
        i += 1
run_of = {}
for a, b in runs.items():
    for k in range(a, b + 1):
        run_of[k] = (a, b)

for k, e in enumerate(out_events):
    t = e[0]
    if t_real_prev is None:
        dt = 0
    else:
        dt = t - t_real_prev
    f = 1.0
    if (k - 1) in run_of:  # the gap before this event was spent spinning
        a, b = run_of[k - 1]
        span = out_events[min(b + 1, len(out_events) - 1)][0] - out_events[a][0]
        if span > BUSY_MAX:
            f = span / BUSY_MAX
        dt = dt / f
    else:
        dt = min(dt, IDLE_CAP)
    if len(e) > 3:  # a new scene: hold the last one so its answer can be read
        dt = max(hold_for(k), min_scene(scene_no) - (t_vid - scene_start))
        scene_no += 1
        scene_start = t_vid + dt
    t_vid += dt
    vt.append(t_vid)
    speed_at.append(f)
    t_real_prev = t

# markers -> captions at video time
markers = []
for e in events:
    if e[1] == "m":
        # first output event at/after the marker
        idx = next((k for k, o in enumerate(out_events) if o[0] >= e[0]), len(out_events) - 1)
        markers.append((vt[idx] - 0.3, e[2]))
TERM_END = max(vt[-1] + HOLD_LONG, scene_start + min_scene(scene_no))  # the last result stays up

# TIMELINE: write when things happen (video seconds), for the soundtrack
TITLE_S, END_S = 4.0, 6.0
if os.environ.get("TIMELINE"):
    starts = [1.0] + [vt[k] for k, e in enumerate(out_events) if len(e) > 3]
    keys, enters, answers = [], [], []
    for k, e in enumerate(out_events):
        d = e[2]
        if "●" in d or "✓" in d:
            answers.append(TITLE_S + vt[k])
        if (k - 1) in run_of and speed_at[k] > 1.5:
            continue
        if len(d) == 1 and d.isprintable():
            keys.append(TITLE_S + vt[k])
        elif d.startswith("\r\n") and k and len(out_events[k - 1][2]) == 1:
            enters.append(TITLE_S + vt[k])
    json.dump({
        "title": [0, TITLE_S],
        "scenes": [[TITLE_S + a, TITLE_S + b] for a, b in zip(starts, starts[1:] + [TERM_END])],
        "keys": keys, "enters": enters, "answers": answers,
        "end": [TITLE_S + TERM_END, TITLE_S + TERM_END + END_S],
        "total": TITLE_S + TERM_END + END_S,
    }, open(os.environ["TIMELINE"], "w"), indent=1)

if os.environ.get("TIMELINE_ONLY"):
    sys.exit(0)

# ---- static layers
def background():
    img = Image.new("RGB", (W, H))
    d = ImageDraw.Draw(img)
    for y in range(H):
        a = y / H
        d.line([(0, y), (W, y)], fill=tuple(int(BG_TOP[c] * (1 - a) + BG_BOT[c] * a) for c in range(3)))
    # soft glow
    glow = Image.new("RGB", (W, H), (0, 0, 0))
    gd = ImageDraw.Draw(glow)
    gd.ellipse([W * 0.55, -300, W * 1.25, 500], fill=(40, 70, 160))
    glow = glow.filter(ImageFilter.GaussianBlur(160))
    return Image.blend(img, Image.composite(glow, img, Image.new("L", (W, H), 90)), 0.6)


BG = background()
TW, TH = COLS * CW + 56, ROWS * LH + 40 + 30
TX, TY = (W - TW) // 2, 112


def window_base():
    img = BG.copy()
    sh = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    ImageDraw.Draw(sh).rounded_rectangle([TX + 6, TY + 14, TX + TW + 6, TY + TH + 14], 18, fill=(0, 0, 0, 150))
    sh = sh.filter(ImageFilter.GaussianBlur(18))
    img.paste(sh, (0, 0), sh)
    d = ImageDraw.Draw(img)
    d.rounded_rectangle([TX, TY, TX + TW, TY + TH], 16, fill=TERM_BG, outline=(48, 54, 61), width=2)
    d.rounded_rectangle([TX, TY, TX + TW, TY + 40], 16, fill=(30, 36, 44))
    d.rectangle([TX, TY + 24, TX + TW, TY + 40], fill=(30, 36, 44))
    for n, c in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
        d.ellipse([TX + 20 + n * 26, TY + 13, TX + 34 + n * 26, TY + 27], fill=c)
    t = "demo@ubuntu: ~"
    f = sans(18)
    d.text((TX + TW // 2 - f.getlength(t) // 2, TY + 9), t, font=f, fill=(150, 158, 168))
    return img


WIN = window_base()
CAP_FONT, CAP_SMALL = sans(40, True), sans(24)
BRAND_F = sans(24, True)


def draw_terminal(screen, show_cursor):
    img = WIN.copy()
    d = ImageDraw.Draw(img)
    ox, oy = TX + 28, TY + 40 + 16
    for y in range(ROWS):
        row = screen.buffer[y]
        for x in range(COLS):
            ch = row[x]
            c = ch.data
            fg = colour(ch.fg, FG)
            bg = colour(ch.bg, None)
            if ch.reverse:
                fg, bg = (bg or TERM_BG), fg
            if ch.italics:  # faint
                fg = DIM if ch.fg == "default" else tuple(int(v * 0.62) for v in fg)
            px, py = ox + x * CW, oy + y * LH
            if bg:
                d.rectangle([px, py, px + CW, py + LH], fill=bg)
            if c and c != " ":
                if ord(c[0]) < 0x2000 or c in "─…":
                    font = F_BOLD if ch.bold else F_REG
                    d.text((px, py + 3), c, font=font, fill=fg)
                else:
                    font = F_SYMB if ch.bold else F_SYM
                    d.text((px, py + 4), c, font=font, fill=fg)
    if show_cursor:
        cx, cy = screen.cursor.x, screen.cursor.y
        d.rectangle([ox + cx * CW, oy + cy * LH + 4, ox + cx * CW + CW - 2, oy + cy * LH + LH - 2], fill=(200, 205, 210))
    return img


def caption(img, text, alpha=1.0):
    if not text:
        return img
    d = ImageDraw.Draw(img)
    num, _, rest = text.partition("|")
    title, _, sub = rest.partition("~")
    x = TX
    # step number pill
    pill_w = CAP_FONT.getlength(num) + 36
    d.rounded_rectangle([x, 30, x + pill_w, 88], 29, fill=BRAND)
    d.text((x + 18, 34), num, font=CAP_FONT, fill=(10, 16, 32))
    d.text((x + pill_w + 22, 34), title, font=CAP_FONT, fill=(240, 244, 250))
    if sub:
        d.text((x + pill_w + 26 + CAP_FONT.getlength(title) + 18, 47), sub, font=CAP_SMALL, fill=(160, 175, 200))
    # brand mark top right
    b = "kube · Kubernetes in plain English"
    d.text((TX + TW - BRAND_F.getlength(b), 48), b, font=BRAND_F, fill=(140, 170, 230))
    return img


def badge(img, factor):
    d = ImageDraw.Draw(img)
    txt = f"»  sped up {int(round(factor))}×" + (f"  ({BADGE_NOTE})" if BADGE_NOTE else "")
    f = sans(22, True)
    w = f.getlength(txt) + 36
    x, y = TX + TW - w - 20, TY + TH - 56
    d.rounded_rectangle([x, y, x + w, y + 40], 20, fill=(250, 204, 21))
    d.text((x + 18, y + 7), txt, font=f, fill=(30, 25, 0))
    return img


# ---- title / end cards
def card(lines_spec, sub=None):
    img = BG.copy()
    d = ImageDraw.Draw(img)
    total = sum(s for _, s, _, _ in lines_spec) + 30 * len(lines_spec)
    y = (H - total) // 2 - 40
    for text, size, bold, col in lines_spec:
        f = sans(size, bold)
        d.text(((W - f.getlength(text)) // 2, y), text, font=f, fill=col)
        y += size + 30
    return img


# CARDS: a JSON file with "title" and "end" lists of [text, size, bold, [r, g, b]] to replace the cards below
_cards = json.load(open(os.environ["CARDS"])) if os.environ.get("CARDS") else {}
TITLE = card([(t, s, b, tuple(c)) for t, s, b, c in _cards["title"]]) if "title" in _cards else card([
    ("$ kube \"what is a configmap?\"", 40, False, (150, 200, 255)),
    ("kube", 150, True, (255, 255, 255)),
    ("Kubernetes in plain English — an open-source CLI", 48, False, (220, 230, 245)),
    ("Ask questions · run tasks safely · write YAML that the cluster accepts", 34, False, (150, 170, 205)),
])
END = card([(t, s, b, tuple(c)) for t, s, b, c in _cards["end"]]) if "end" in _cards else card([
    ("Open source · built in Go · runs on Linux, macOS and Windows", 36, False, (170, 190, 220)),
    ("github.com/mudassarm30/kube-ai", 72, True, (255, 255, 255)),
    ("Contributions welcome: providers · safety checks · YAML · packaging · docs", 34, False, (150, 200, 255)),
    ("★  Star it, try it, open an issue or a PR", 44, True, (250, 204, 21)),
])


def fade(img, a):
    if a >= 1:
        return img
    return Image.blend(Image.new("RGB", (W, H), (0, 0, 0)), img, max(0.0, a))


# ---- pass 2: frames
ff = subprocess.Popen(["ffmpeg", "-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgb24",
                       "-s", f"{W}x{H}", "-r", str(FPS), "-i", "-", "-c:v", "libx264", "-preset", "medium",
                       "-crf", "19", "-pix_fmt", "yuv420p", "-movflags", "+faststart", OUT], stdin=subprocess.PIPE)


def emit(img, n=1):
    b = img.tobytes()
    for _ in range(n):
        ff.stdin.write(b)


for k in range(int(TITLE_S * FPS)):
    t = k / FPS
    emit(fade(TITLE, min(1, t / 0.6, (TITLE_S - t) / 0.4)))

scr = DimScreen(COLS, ROWS)
st = pyte.Stream(scr)
ei = 0
last_key, last_img = None, None
nframes = int(TERM_END * FPS)
for fr in range(nframes):
    t = fr / FPS
    while ei < len(out_events) and vt[ei] <= t:
        st.feed(out_events[ei][2])
        ei += 1
    cap = ""
    for mt, text in markers:
        if mt <= t:
            cap = text
    sp = speed_at[ei] if ei < len(speed_at) else 1.0
    spinning = ei > 0 and (ei - 1) in run_of and sp > 1.5
    cursor_on = (int(t * 2) % 2 == 0) and not spinning
    key = (ei, cap, cursor_on, spinning and int(sp))
    if key != last_key:
        img = draw_terminal(scr, cursor_on)
        caption(img, cap)
        if spinning:
            badge(img, sp)
        last_img, last_key = img, key
    a = min(1.0, t / 0.4, (TERM_END - t) / 0.4)
    emit(fade(last_img, a))
    if fr % 300 == 0:
        print(f"frame {fr}/{nframes}", file=sys.stderr, flush=True)

for k in range(int(END_S * FPS)):
    t = k / FPS
    emit(fade(END, min(1, t / 0.6, (END_S - t) / 0.6)))
ff.stdin.close()
ff.wait()
print(f"video length {TITLE_S + TERM_END + END_S:.1f}s", file=sys.stderr)
