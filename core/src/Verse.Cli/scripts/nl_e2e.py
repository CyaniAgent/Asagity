#!/usr/bin/env python3
"""End-to-end pty walkthrough for the Termity natural-language CLI.

Run after building the binary:

    go build -o bin/versetool ./cmd/verse
    python3 scripts/nl_e2e.py

Only read-only commands are sent (status, help, /lang, ambiguity). No service
is started, stopped or destroyed. Exit code 0 means every check passed.
"""

import os
import pty
import select
import sys
import time

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", "..", ".."))
BIN = os.environ.get(
    "VERSETOOL_BIN", os.path.join(ROOT, "core", "src", "Verse.Cli", "bin", "versetool")
)

if not os.path.exists(BIN):
    print("missing binary:", BIN, file=sys.stderr)
    sys.exit(2)

pid, fd = pty.fork()
if pid == 0:
    os.chdir(ROOT)
    os.execv(BIN, [BIN])

out = b""


def drain(seconds):
    global out
    end = time.time() + seconds
    while time.time() < end:
        readable, _, _ = select.select([fd], [], [], 0.1)
        if readable:
            try:
                out += os.read(fd, 65536)
            except OSError:
                return


def send_until(line, expect, timeout=30):
    """Send a command and wait for its visible result, not just a TUI redraw."""
    start = len(out)
    os.write(fd, (line + "\r").encode("utf-8"))
    end = time.time() + timeout
    needle = expect.encode("utf-8")
    while time.time() < end:
        drain(0.15)
        if needle in out[start:]:
            return
    raise AssertionError("no result %r after command %r" % (expect, line))


def has(text):
    return text.encode("utf-8") in out


try:
    time.sleep(0.4)
    drain(0.4)

    send_until("看状态", "核心引擎")
    assert has("→ /status"), "Chinese status did not echo the canonical command"
    assert has("服务"), "Chinese status header missing"

    send_until("启动服务", "多种可能")

    send_until("status", "SERVICE")

    send_until("/deps install bogus", "/deps [install|verify]")

    send_until("ステータスを確認", "コアエンジン")

    send_until("/db install", "Install database")
    # Esc cancels the provider selection; nothing is installed.
    start = len(out)
    os.write(fd, b"\x1b")
    deadline = time.time() + 10
    while time.time() < deadline:
        drain(0.15)
        if b"aborted" in out[start:]:
            break
    else:
        raise AssertionError("db install flow did not abort on esc")

    send_until("/lang zh", "回复语言")

    # The last status is checked from the new output slice only, so an
    # earlier Chinese table cannot satisfy this assertion.
    start = len(out)
    send_until("status", "服务")
    assert "服务" in out[start:].decode("utf-8", "replace")
finally:
    try:
        os.write(fd, "/exit\r".encode("utf-8"))
        drain(1.0)
    except OSError:
        pass
    os.close(fd)
    try:
        os.waitpid(pid, 0)
    except ChildProcessError:
        pass

print("natural-language pty walkthrough: PASS")
