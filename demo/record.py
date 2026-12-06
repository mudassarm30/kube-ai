#!/usr/bin/env python3
"""Record a real terminal session as an asciicast v2 file.

usage: DEMO_HOME=/home/demo record.py demo.json session.cast

Runs bash in a pseudo-terminal, types each command at human speed, answers kube's
confirm prompts, and records every byte with its time. Markers ("m" events) name
the scene for the captions. Nothing is faked: the renderer only compresses waiting.
"""
import fcntl, json, os, pty, re, select, struct, sys, termios, time

COLS, ROWS = 120, 28
PS1_MARK = "demo@ubuntu"
SCRIPT = json.load(open(sys.argv[1]))
OUT = sys.argv[2]

HOME = os.environ.get("DEMO_HOME", "/home/demo")  # a clean home for the recording
env = {
    "HOME": HOME, "USER": "demo", "LOGNAME": "demo", "SHELL": "/bin/bash",
    "TERM": "xterm-256color", "LANG": "C.UTF-8", "LC_ALL": "C.UTF-8",
    "PATH": os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"),
    "COLUMNS": str(COLS), "LINES": str(ROWS),
    "PS1": "\\[\\e[1;32m\\]demo@ubuntu\\[\\e[0m\\]:\\[\\e[1;34m\\]\\w\\[\\e[0m\\]$ ",
    "HTTPS_PROXY": os.environ.get("HTTPS_PROXY", ""), "HTTP_PROXY": os.environ.get("HTTP_PROXY", ""),
    "NO_PROXY": os.environ.get("NO_PROXY", ""), "SSL_CERT_FILE": os.environ.get("SSL_CERT_FILE", "/root/.ccr/ca-bundle.crt"),
}
# recording as root (a sandbox): `sudo` just runs the command
rc = os.path.join(HOME, ".demo-bashrc")
open(rc, "w").write("[ \"$(id -u)\" = 0 ] && sudo() { \"$@\"; }\ncd ~\nPS1='" + env["PS1"] + "'\nPROMPT_COMMAND=\nbind 'set enable-bracketed-paste off' 2>/dev/null\n")

pid, fd = pty.fork()
if pid == 0:
    os.chdir(HOME)
    os.execvpe("bash", ["bash", "--noprofile", "--rcfile", rc, "-i"], env)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))

start = time.time()
events = []
buf = ""  # output since the last command was sent


def now():
    return round(time.time() - start, 4)


def pump(timeout):
    global buf
    r, _, _ = select.select([fd], [], [], timeout)
    if not r:
        return False
    try:
        data = os.read(fd, 65536)
    except OSError:
        return False
    s = data.decode("utf-8", "replace")
    events.append([now(), "o", s])
    buf += s
    return True


def wait_quiet(secs):
    end = time.time() + secs
    while time.time() < end:
        pump(max(0.0, end - time.time()))


def type_text(text, cps=16):
    for ch in text:
        os.write(fd, ch.encode())
        wait_quiet(1.0 / cps * (1.6 if ch == " " else 1.0))


def prompt_shown():
    tail = re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", buf[-300:])
    return tail.rstrip().endswith("$") and PS1_MARK in tail.splitlines()[-1] if tail.strip() else False


ANSWER_RE = re.compile(r"\[(Y/n|y/N)\]\s*$|Type .*yes.* to continue: ?$")


def run_until_prompt(answers, limit):
    """Pump output until the shell prompt is back, answering kube's questions."""
    global buf
    answers = list(answers)
    deadline = time.time() + limit
    while time.time() < deadline:
        pump(0.2)
        plain = re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", buf[-400:])
        if ANSWER_RE.search(plain.rstrip("\n")) or ANSWER_RE.search(plain):
            reply = answers.pop(0) if answers else "y"
            wait_quiet(1.2)
            type_text(reply, cps=6)
            os.write(fd, b"\r")
            buf = ""
            continue
        if prompt_shown():
            return
    print("timed out waiting for the prompt", file=sys.stderr)


wait_quiet(1.0)
for step in SCRIPT:
    if "marker" in step:
        events.append([now(), "m", step["marker"]])
        continue
    if "pause" in step:
        wait_quiet(step["pause"])
        continue
    buf = ""
    type_text(step["cmd"])
    wait_quiet(0.5)
    os.write(fd, b"\r")
    # an interactive program (the Kube Shell): wait for its prompt text, then type into it
    for inner in step.get("inside", []):
        deadline = time.time() + inner.get("limit", 900)
        while time.time() < deadline:
            pump(0.2)
            plain = re.sub(r"\x1b\[[0-9;?]*[a-zA-Z]", "", buf[-300:])
            if re.search(inner["wait"], plain):
                break
        wait_quiet(inner.get("pause", 1.5))
        buf = ""
        type_text(inner["type"])
        wait_quiet(0.5)
        os.write(fd, b"\r")
    run_until_prompt(step.get("answers", []), step.get("limit", 1500))
    wait_quiet(step.get("after", 2.5))
    print(f"[{now():7.1f}s] done: {step['cmd']}", file=sys.stderr, flush=True)

with open(OUT, "w") as f:
    f.write(json.dumps({"version": 2, "width": COLS, "height": ROWS, "timestamp": int(start),
                        "env": {"TERM": "xterm-256color"}}) + "\n")
    for e in events:
        f.write(json.dumps(e) + "\n")
os.kill(pid, 9)
