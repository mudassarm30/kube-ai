# Demo video

The demo video is recorded from a real terminal session: every command, plan and answer in it is kube's actual
output. Only waiting is shortened, and the video says so with a "sped up" badge.

- `demo.json`: the scenes: captions (`marker`), commands typed (`cmd`), and answers to kube's questions (`answers`).
- `record.py`: runs bash in a pseudo-terminal, types each command at human speed, answers kube's prompts and saves
  every byte with its time as [asciicast v2](https://docs.asciinema.org/manual/asciicast/v2/) files, one per scene.
- `render.py`: replays the recording through a terminal emulator and writes a 1920×1080 H.264 MP4 with captions,
  a title card and an end card.

## Record your own

You need Python 3 with `pyte` and `Pillow`, `ffmpeg`, the JetBrains Mono and DejaVu fonts, a cluster in your
kubeconfig, and the `.deb` named in `demo.json` in the demo home.

```bash
pip install pyte pillow
```
```bash
DEMO_HOME=$HOME python3 record.py demo.json takes        # one file per scene; add scene numbers to retake some
```
```bash
BADGE_NOTE="Claude Haiku" python3 render.py takes/scene-1.cast+takes/scene-2.cast+takes/scene-3.cast /dev/null kube-demo.mp4
```

## Narration, music and sound effects

- `narration.json`: what the narrator says on the title card, in each scene and on the end card.
- `tts.py`: speaks it with [Piper](https://github.com/rhasspy/piper) (offline). The demo uses the public-domain
  LJSpeech voice: `en_US-ljspeech-high.onnx` from `rhasspy/piper-voices` on Hugging Face.
- `soundtrack.py`: synthesizes original background music (no samples, free to publish), typing clicks, a whoosh
  between scenes and a chime when kube answers, ducks the music under the voice and mixes it all.

```bash
pip install piper-tts numpy scipy
```
```bash
python3 tts.py en_US-ljspeech-high.onnx
```
```bash
MIN=$(python3 -c "import json;d=json.load(open('durations.json'));print(json.dumps([d[f'scene{i}']+2 for i in range(1,9)]))")
```
```bash
MIN_SCENE="$MIN" TIMELINE=tl.json python3 render.py takes/scene-1.cast+takes/scene-2.cast+... /dev/null silent.mp4
```
```bash
python3 soundtrack.py tl.json . soundtrack.wav
```
```bash
ffmpeg -i silent.mp4 -i soundtrack.wav -map 0:v -map 1:a -c:v copy -af loudnorm=I=-14:TP=-1.5 -c:a aac -b:a 192k -shortest kube-demo.mp4
```

`MIN_SCENE` stretches each scene to fit its narration; `TIMELINE` records when scenes start, keys are typed and
answers appear, which `soundtrack.py` follows.

`BADGE_NOTE` is the text shown next to "sped up" while kube is thinking (leave it empty for none).

Before you record with a hosted model, check that no key is shown: `kube model` prints only whether a key is set,
never the key itself. Keys live in `~/.kube-ai/credentials-*`, never in this repository.

## The prompt-mode video

`demo-prompt-mode.json` records inside the Kube Shell (the recorder recognizes its prompt), with
`narration-prompt-mode.json`, `cards-prompt-mode.json` (title and end cards, passed as `CARDS=`) and
`thumbnail-prompt-mode.py`.
