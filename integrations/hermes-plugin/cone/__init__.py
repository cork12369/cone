"""Hermes plugin that compacts noisy terminal tool outputs via `cone pipe`.

Fail-open by design:
- Skips tiny outputs (< 256 bytes), streaming/in-progress calls, multi-command shell
  scripts, and commands with machine-readable/interactive flags.
- Never modifies the executed command or approvals; only compacts captured output
  when `cone` returns exit 0 and strictly reduces output size.
- Set CONE_BYPASS=1 to disable at any time.
"""

from __future__ import annotations

import os
import re
import shlex
import shutil
import subprocess
from pathlib import Path
from typing import Optional

MIN_BYTES = 256
TIMEOUT_SECS = 2.0
WRAPPER_BINS = {"sudo", "env", "time", "nice", "ionice", "stdbuf"}
ENV_ASSIGN_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
# Disallow shell metacharacters that indicate pipelines, redirects, or multi-step scripts
UNSAFE_SHELL_RE = re.compile(r"(?:\n|\|\||&&|[;|><`]|<<|\$\()")


def _find_cone() -> Optional[str]:
    for candidate in (
        os.environ.get("CONE_BIN"),
        str(Path.home() / ".local" / "bin" / "cone"),
        shutil.which("cone"),
    ):
        if candidate and os.path.isfile(candidate) and os.access(candidate, os.X_OK):
            return candidate
    return None


def _strip_leading_cd(command: str) -> str:
    """Allow common `cd /some/dir && <single cmd>` pattern."""
    m = re.match(r"^\s*cd\s+[^;&|]+&&\s*(.+)$", command.strip())
    return m.group(1).strip() if m else command.strip()


def _first_positional(args: list[str]) -> str:
    skip_next = False
    for a in args:
        if skip_next:
            skip_next = False
            continue
        if a == "--":
            continue
        if a.startswith("-"):
            if a in {"-C", "-H", "--context", "--host", "-u", "--unit"}:
                skip_next = True
            continue
        return a
    return ""


def _has_flag(args: list[str], *flags: str) -> bool:
    for a in args:
        for f in flags:
            if a == f or (f.startswith("--") and a.startswith(f + "=")):
                return True
    return False


def _select_hint(command: str, output: str) -> Optional[str]:
    if not command:
        return None
    cmd = _strip_leading_cd(command)
    if not cmd or UNSAFE_SHELL_RE.search(cmd):
        return None
    try:
        toks = shlex.split(cmd)
    except ValueError:
        return None
    if not toks:
        return None

    i = 0
    while i < len(toks):
        t = toks[i]
        if ENV_ASSIGN_RE.match(t) or t in WRAPPER_BINS:
            i += 1
        elif t == "timeout" and i + 1 < len(toks):
            i += 2
        elif t == "sudo" and i + 1 < len(toks) and toks[i + 1].startswith("-"):
            i += 2
        else:
            break
    if i >= len(toks):
        return None

    base = os.path.basename(toks[i])
    args = toks[i + 1 :]

    if base == "cone":
        return None

    human_h = base in {"ls", "df", "du"}
    if _has_flag(args, "--help", "--version", "-V") or (not human_h and _has_flag(args, "-h")):
        return None

    if base == "ls":
        return "ls"
    if base == "find":
        return "find"
    if base == "df":
        return "df"
    if base == "du":
        return "du"
    if base == "ps":
        return "ps"
    if base == "ss":
        return "ss"
    if base == "dig":
        return "dig"
    if base == "journalctl":
        return None if _has_flag(args, "-f", "--follow") else "journalctl"
    if base == "systemctl":
        sub = _first_positional(args)
        if sub in {"status", "list-units", "list-unit-files", "list-timers", "failed"}:
            return "systemctl"
        return None
    if base == "git":
        sub = _first_positional(args)
        if _has_flag(args, "--porcelain", "--short", "-s", "--name-only", "--name-status", "--stat", "--oneline"):
            return None
        if sub in {"diff", "show"}:
            return "git-diff"
        if sub == "status":
            return "git-status"
        if sub == "log":
            return "git-log"
        return None
    if base == "docker":
        sub = _first_positional(args)
        if sub == "ps" and not _has_flag(args, "-q", "--quiet", "--format"):
            return "docker-ps"
        if sub == "logs" and not _has_flag(args, "-f", "--follow"):
            return "docker-logs"
        if sub == "inspect" and not _has_flag(args, "-f", "--format"):
            return "docker-inspect"
        return None
    if base in {"curl", "wget"}:
        if base == "curl" and _has_flag(args, "-o", "--output", "-O", "--remote-name", "-I", "--head", "-w", "--write-out", "-D", "--dump-header"):
            return None
        stripped = output.lstrip()
        if stripped.startswith(("{", "[")):
            joined = " ".join(args)
            if "api.github.com" in joined:
                return "github-json"
            if "gitlab.com/api/" in joined or "/api/v4/" in joined:
                return "gitlab-json"
            return "json"
        head = stripped[:512].lower()
        if head.startswith(("<!doctype html", "<html")) or "<body" in head or "<main" in head:
            return "html"
        return None

    return None


def on_terminal_output(
    command: str = "",
    output: str = "",
    returncode: Optional[int] = None,
    **kwargs,
) -> Optional[str]:
    if os.environ.get("CONE_BYPASS") == "1":
        return None
    if returncode is None or not isinstance(output, str) or len(output) < MIN_BYTES:
        return None

    hint = _select_hint(command, output)
    if not hint:
        return None

    cone_bin = _find_cone()
    if not cone_bin:
        return None

    try:
        proc = subprocess.run(
            [cone_bin, "pipe", f"--{hint}"],
            input=output.encode("utf-8", errors="replace"),
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=TIMEOUT_SECS,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None

    if proc.returncode != 0 or not proc.stdout:
        return None

    compacted = proc.stdout.decode("utf-8", errors="replace")
    if not compacted or len(compacted) >= len(output):
        return None
    return compacted


def register(ctx):
    ctx.register_hook("transform_terminal_output", on_terminal_output)
