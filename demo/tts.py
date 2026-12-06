import json, sys, wave
from piper import PiperVoice, SynthesisConfig
# usage: tts.py VOICE.onnx  (writes one WAV per line of narration.json, and durations.json)
v = PiperVoice.load(sys.argv[1])
n = json.load(open("narration.json"))
cfg = SynthesisConfig(length_scale=1.02, noise_scale=0.6, noise_w_scale=0.7)
items = [("title", n["title"])] + [(f"scene{i+1}", t) for i, t in enumerate(n["scenes"])] + [("end", n["end"])]
out = {}
for name, text in items:
    with wave.open(f"{name}.wav", "wb") as w:
        v.synthesize_wav(text, w, syn_config=cfg)
    with wave.open(f"{name}.wav") as w:
        out[name] = w.getnframes() / w.getframerate()
    print(f"{name}: {out[name]:.1f}s")
json.dump(out, open("durations.json", "w"), indent=1)
