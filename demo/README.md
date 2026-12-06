# Demo video

The demo video is recorded from a real terminal session: every command, plan and answer in it is kube's actual
output. Only waiting is shortened, and the video says so with a "sped up" badge.

- `demo.json`: the scenes: captions (`marker`), commands typed (`cmd`), and answers to kube's questions (`answers`).
- `record.py`: runs bash in a pseudo-terminal, types each command at human speed, answers kube's prompts and saves
  every byte with its time as an [asciicast v2](https://docs.asciinema.org/manual/asciicast/v2/) file.
- `render.py`: replays the recording through a terminal emulator and writes a 1920×1080 H.264 MP4 with captions,
  a title card and an end card.

## Record your own

You need Python 3 with `pyte` and `Pillow`, `ffmpeg`, the JetBrains Mono and DejaVu fonts, a cluster in your
kubeconfig, and the `.deb` named in `demo.json` in the demo home.

```bash
pip install pyte pillow
```
```bash
DEMO_HOME=$HOME python3 record.py demo.json session.cast
```
```bash
BADGE_NOTE="Claude Haiku" python3 render.py session.cast /dev/null kube-demo.mp4
```

`BADGE_NOTE` is the text shown next to "sped up" while kube is thinking (leave it empty for none).

Before you record with a hosted model, check that no key is shown: `kube model` prints only whether a key is set,
never the key itself. Keys live in `~/.kube-ai/credentials-*`, never in this repository.
