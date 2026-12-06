#!/usr/bin/env python3
"""Build the demo's soundtrack: original synthesized music, sound effects and narration.

Everything here is generated from scratch (no samples), so it is free to publish.
usage: soundtrack.py timeline.json narration_dir out.wav
"""
import json, sys, wave
import numpy as np
from scipy.signal import butter, lfilter, resample_poly

TL = json.load(open(sys.argv[1]))
NDIR, OUT = sys.argv[2], sys.argv[3]
SR = 48000
TOTAL = TL["total"] + 0.5
N = int(TOTAL * SR)
rng = np.random.default_rng(7)


def t_(dur):
    return np.arange(int(dur * SR)) / SR


def lp(x, hz, order=2):
    b, a = butter(order, hz / (SR / 2), "low")
    return lfilter(b, a, x)


def hp(x, hz, order=2):
    b, a = butter(order, hz / (SR / 2), "high")
    return lfilter(b, a, x)


def bp(x, lo, hi, order=2):
    b, a = butter(order, [lo / (SR / 2), hi / (SR / 2)], "band")
    return lfilter(b, a, x)


def add(buf, sig, at, gain=1.0):
    i = int(at * SR)
    if i >= len(buf):
        return
    j = min(len(buf), i + len(sig))
    buf[i:j] += sig[: j - i] * gain


def note(midi):
    return 440.0 * 2 ** ((midi - 69) / 12)


# ---------------------------------------------------------------- music
BPM = 96
BEAT = 60 / BPM
BAR = 4 * BEAT
# A minor: Am – F – C – G, two bars each
CHORDS = [(57, [57, 60, 64]), (53, [53, 57, 60]), (48, [55, 60, 64]), (55, [55, 59, 62])]
music_L = np.zeros(N)
music_R = np.zeros(N)
title_end = TL["title"][1]
end_start = TL["end"][0]


def pad(freqs, dur):
    t = t_(dur)
    sig = np.zeros_like(t)
    for f in freqs:
        for det in (-0.12, 0.0, 0.12):  # slight detune: a wide, soft pad
            ff = f * 2 ** (det / 12)
            # band-limited-ish saw from a few harmonics
            for h in range(1, 7):
                sig += np.sin(2 * np.pi * ff * h * t + rng.uniform(0, 6.28)) / h
    env = np.minimum(1, t / 0.8) * np.minimum(1, (dur - t) / 0.8)
    return lp(sig * env, 1400) / (len(freqs) * 9)


def pluck(f, dur=0.6):
    t = t_(dur)
    sig = (np.sin(2 * np.pi * f * t) + 0.35 * np.sin(2 * np.pi * 2 * f * t) + 0.12 * np.sin(2 * np.pi * 3 * f * t))
    return sig * np.exp(-t * 7) * np.minimum(1, t / 0.004)


def bass(f, dur):
    t = t_(dur)
    sig = np.sin(2 * np.pi * f * t) + 0.25 * np.sin(2 * np.pi * 2 * f * t)
    return sig * np.exp(-t * 2.2) * np.minimum(1, t / 0.01)


def kick():
    t = t_(0.35)
    f = 50 + 90 * np.exp(-t * 28)
    return np.sin(2 * np.pi * np.cumsum(f) / SR) * np.exp(-t * 9)


def hat():
    t = t_(0.06)
    return hp(rng.standard_normal(len(t)), 7000) * np.exp(-t * 70)


def clap():
    t = t_(0.18)
    return bp(rng.standard_normal(len(t)), 900, 2600) * np.exp(-t * 22)


bar_i = 0
t0 = 0.0
while t0 < TOTAL:
    root, ch = CHORDS[(bar_i // 2) % 4]
    in_main = title_end - 0.2 <= t0 < end_start
    p = pad([note(m) for m in ch], BAR + 0.8)
    add(music_L, p, t0, 0.9)
    add(music_R, p, t0 + 0.012, 0.9)  # tiny offset: stereo width
    if t0 >= title_end - 0.2 - BAR:
        for b in range(4):
            add(music_L, bass(note(root - 12), BEAT * 0.95), t0 + b * BEAT, 0.33)
            add(music_R, bass(note(root - 12), BEAT * 0.95), t0 + b * BEAT, 0.33)
    # arpeggio in 8ths, panned left/right alternately
    arp = [ch[0] + 12, ch[1] + 12, ch[2] + 12, ch[1] + 12, ch[0] + 24, ch[2] + 12, ch[1] + 12, ch[2] + 12]
    if in_main or t0 >= end_start:
        for k, m in enumerate(arp):
            pl = pluck(note(m))
            at = t0 + k * BEAT / 2
            g = 0.09
            add(music_L, pl, at, g * (0.8 if k % 2 else 0.45))
            add(music_R, pl, at, g * (0.45 if k % 2 else 0.8))
            # a soft echo (dotted 8th) for space
            add(music_L, pl, at + BEAT * 0.75, g * 0.25)
            add(music_R, pl, at + BEAT * 0.75, g * 0.3)
    if in_main:
        for b in range(4):
            add(music_L, kick(), t0 + b * BEAT, 0.42 if b in (0, 2) else 0.0)
            add(music_R, kick(), t0 + b * BEAT, 0.42 if b in (0, 2) else 0.0)
            if b in (1, 3):
                add(music_L, clap(), t0 + b * BEAT, 0.07)
                add(music_R, clap(), t0 + b * BEAT, 0.07)
            for h in (0.5,):
                add(music_L, hat(), t0 + (b + h) * BEAT, 0.05)
                add(music_R, hat(), t0 + (b + h) * BEAT, 0.07)
    t0 += BAR
    bar_i += 1

# fade in and out
tt = np.arange(N) / SR
fade = np.minimum(1, tt / 1.5) * np.clip((TOTAL - 0.3 - tt) / 3.0, 0, 1)
music_L *= fade
music_R *= fade

# ---------------------------------------------------------------- narration
voice = np.zeros(N)
spans = []


def load(path):
    with wave.open(path) as w:
        sr = w.getframerate()
        x = np.frombuffer(w.readframes(w.getnframes()), dtype=np.int16).astype(np.float64) / 32768
    return resample_poly(x, SR, sr)


def place(name, at):
    x = load(f"{NDIR}/{name}.wav")
    x = hp(x, 90)
    x = x / np.sqrt((x[np.abs(x) > 0.01] ** 2).mean()) * 10 ** (-16 / 20)  # every line at the same level
    add(voice, x, at, 1.0)
    spans.append((at, at + len(x) / SR))


place("title", 0.6)
for i, (a, b) in enumerate(TL["scenes"]):
    place(f"scene{i + 1}", a + 0.6)
place("end", TL["end"][0] + 0.4)

# duck the music under the voice (-10 dB, 0.25 s ramps)
duck = np.ones(N)
for a, b in spans:
    i, j = int((a - 0.25) * SR), int((b + 0.35) * SR)
    duck[max(0, i):min(N, j)] = 0.4
k = int(0.25 * SR)
duck = np.convolve(duck, np.ones(k) / k, mode="same")
music_L *= duck
music_R *= duck

# ---------------------------------------------------------------- sound effects
sfx = np.zeros(N)


def click():
    t = t_(0.025)
    n = bp(rng.standard_normal(len(t)), 1800 + rng.uniform(-300, 600), 6000)
    tick = np.sin(2 * np.pi * rng.uniform(2200, 3200) * t) * 0.4
    return (n + tick) * np.exp(-t * 260)


def thunk():
    t = t_(0.06)
    n = bp(rng.standard_normal(len(t)), 300, 2500)
    return (n * 0.8 + np.sin(2 * np.pi * 140 * t)) * np.exp(-t * 90)


def whoosh(dur=0.7):
    t = t_(dur)
    x = rng.standard_normal(len(t))
    out = np.zeros_like(x)
    # a band sweeping upward then down: filter in short blocks
    blk = 1024
    for s in range(0, len(x), blk):
        ph = s / len(x)
        c = 400 + 3200 * np.sin(np.pi * ph)
        out[s:s + blk] = bp(x[max(0, s - 2048):s + blk], c * 0.7, c * 1.3)[-len(x[s:s + blk]):]
    env = np.sin(np.pi * t / dur) ** 2
    return out * env


def chime():
    t = t_(1.2)
    sig = np.zeros_like(t)
    for f, g in ((note(88), 1.0), (note(95), 0.6), (note(100), 0.25)):
        sig += g * np.sin(2 * np.pi * f * t)
    return sig * np.exp(-t * 4.5) * np.minimum(1, t / 0.003)


for k in TL["keys"]:
    add(sfx, click(), k, 0.12)
for e in TL["enters"]:
    add(sfx, thunk(), e, 0.22)
for a, _ in TL["scenes"][1:]:
    add(sfx, whoosh(), a - 0.35, 0.12)
add(sfx, whoosh(), TL["title"][1] - 0.35, 0.12)
add(sfx, whoosh(0.9), TL["end"][0] - 0.45, 0.14)
last = -9
for a in TL["answers"]:
    if a - last > 1.2:
        add(sfx, chime(), a, 0.10)
        last = a

# ---------------------------------------------------------------- mix
def level(x, mask=None):
    x = x if mask is None else x[mask]
    return 20 * np.log10(np.sqrt((x ** 2).mean()) + 1e-12)


# music bed ~ -24 dBFS unducked (about -36 under the voice); the voice ~ -16 dBFS
talking = np.zeros(N, bool)
for a, b in spans:
    talking[int(a * SR):int(b * SR)] = True
mus = (music_L + music_R) / 2
g = 10 ** ((-24 - level(mus, ~talking & (tt > 2))) / 20)
music_L *= g
music_R *= g
print(f"voice {level(voice, talking & (np.abs(voice) > 0.01)):.1f} dB | music under voice {level(mus * g, talking):.1f} dB | "
      f"music alone {level(mus * g, ~talking & (tt > 2)):.1f} dB | sfx peaks {20*np.log10(np.abs(sfx).max()):.1f} dB")
L = music_L + voice + sfx
R = music_R + voice + sfx
peak = max(np.abs(L).max(), np.abs(R).max())
if peak > 0.89:
    L, R = L / peak * 0.89, R / peak * 0.89
pcm = (np.stack([L, R], 1) * 32767).astype(np.int16)
with wave.open(OUT, "wb") as w:
    w.setnchannels(2)
    w.setsampwidth(2)
    w.setframerate(SR)
    w.writeframes(pcm.tobytes())
print(f"wrote {OUT}: {TOTAL:.1f}s, narration spans {len(spans)}")
