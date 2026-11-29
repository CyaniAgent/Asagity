#!/usr/bin/env python3
"""Asagity sound asset tool: format check / conversion / integrity verification.

Uses only the Python standard library. The sole external dependency is ffmpeg
(with libopus) at conversion time.

Common commands (run from the repository root)::

    python scripts/audio_assets.py check                         # Check formats and code references
    python scripts/audio_assets.py manifest                      # Generate the SHA-256 manifest
    python scripts/audio_assets.py convert                       # Preview the conversion plan
    python scripts/audio_assets.py convert --apply               # Convert WAV/MP3 to WebM/Opus (192k stereo)
    python scripts/audio_assets.py convert --apply --bitrate original
    python scripts/audio_assets.py convert --apply --nometa      # Same, but skip the manifest refresh
    python scripts/audio_assets.py verify                        # Verify formats, references and manifest

Conversion rules (fixed when --apply is used):
  - Recursively discover every .wav and .mp3 under web/public/sounds/; no whitelist.
    MusicTest.mp3 is excluded because the music player streams it directly.
  - Encode to a sibling .webm file with Opus stereo. Bitrate defaults to 192k;
    `--bitrate original` omits -b:a and lets libopus pick its default rate.
  - Validate the output header, then rewrite .wav/.mp3 paths in soundRegistry to .webm.
  - Delete source files only after confirming no code still references them.
  - Refresh the SHA-256 manifest (skipped with --nometa; all other steps still run).

Exit codes: 0 = OK; 1 = ERROR found; 2 = environment/usage error (e.g. missing ffmpeg).
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import shutil
import struct
import subprocess
import sys
from dataclasses import dataclass, field
from pathlib import Path
from typing import Iterable

SCRIPT_DIR = Path(__file__).resolve().parent
DEFAULT_ROOT = SCRIPT_DIR.parent
SOUNDS_REL = Path("web/public/sounds")
SRC_REL = Path("web/src")
REGISTRY_REL = Path("web/src/stores/soundManager.ts")
MANIFEST_REL = Path("scripts/audio-assets.manifest.json")

AUDIO_EXTS = {".wav", ".mp3", ".webm", ".ogg", ".oga", ".m4a", ".aac", ".flac", ".opus"}
SOURCE_EXTS = {".ts", ".tsx", ".js", ".jsx"}
REF_RE = re.compile(r"""["'`](/sounds/[^"'`\s<>]+)["'`]""")
CONVERT_EXTS = {".wav", ".mp3"}
EXCLUDED_SOURCES = {"MusicTest.mp3"}  # Matched by filename anywhere; music test asset is excluded
DEFAULT_BITRATE = "192k"
BITRATE_RE = re.compile(r"^\d+k$")
ORPHAN_MARKER = "orphan resource"


# --------------------------------------------------------------------------- #
# Data models
# --------------------------------------------------------------------------- #
@dataclass
class FileInfo:
    path: Path
    rel: str
    kind: str
    size: int
    details: dict[str, object] = field(default_factory=dict)
    errors: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)

    @property
    def ok(self) -> bool:
        return not self.errors


@dataclass
class Ref:
    url: str
    source: str
    line: int


# --------------------------------------------------------------------------- #
# Basic helpers
# --------------------------------------------------------------------------- #
def ok(msg: str) -> None:
    print(f"[ OK ] {msg}")


def warn(msg: str) -> None:
    print(f"[WARN ] {msg}")


def fail(msg: str) -> None:
    print(f"[FAIL ] {msg}")


def note(msg: str) -> None:
    print(f"       {msg}")


def human_size(n: int) -> str:
    return f"{n / 1024:.1f}KB" if n < 1024 * 1024 else f"{n / 1024 / 1024:.2f}MB"


def sha256_of(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def parse_bitrate(value: str) -> str | None:
    """Return a bitrate string, or None for 'original' (let libopus decide)."""
    if value.lower() == "original":
        return None
    if BITRATE_RE.match(value):
        return value.lower()
    raise argparse.ArgumentTypeError(
        f"invalid bitrate '{value}': use a value like 192k or the word 'original'"
    )


# --------------------------------------------------------------------------- #
# Header probing
# --------------------------------------------------------------------------- #
def probe_wav(path: Path) -> FileInfo:
    info = FileInfo(path=path, rel="", kind="wav", size=path.stat().st_size)
    data = path.read_bytes()
    info.rel = path.name

    if len(data) < 12 or data[:4] != b"RIFF" or data[8:12] != b"WAVE":
        info.errors.append("not a valid RIFF/WAVE file")
        return info

    pos = 12
    fmt: tuple[int, int, int, int, int] | None = None  # format, channels, rate, byte_rate, bits
    data_size: int | None = None
    while pos + 8 <= len(data):
        chunk_id = data[pos : pos + 4]
        chunk_size = struct.unpack_from("<I", data, pos + 4)[0]
        body = pos + 8
        if chunk_id == b"fmt " and chunk_size >= 16:
            audio_format, channels, rate = struct.unpack_from("<HHI", data, body)
            byte_rate = struct.unpack_from("<I", data, body + 8)[0]
            bits = struct.unpack_from("<H", data, body + 14)[0]
            fmt = (audio_format, channels, rate, byte_rate, bits)
        elif chunk_id == b"data":
            data_size = chunk_size
            break
        pos = body + chunk_size + (chunk_size & 1)

    if fmt is None:
        info.errors.append("missing fmt chunk")
        return info
    audio_format, channels, rate, byte_rate, bits = fmt

    if audio_format != 1:
        info.errors.append(f"non-PCM encoding (audio_format={audio_format})")
    if data_size is None:
        info.errors.append("missing data chunk")
    elif data_size <= 0:
        info.errors.append("empty data chunk")
    elif body + chunk_size > len(data) + 1:
        info.errors.append("truncated data chunk")

    duration = (data_size / byte_rate) if (data_size and byte_rate) else 0.0
    info.details = {
        "rate": rate,
        "bits": bits,
        "channels": channels,
        "duration": duration,
        "codec": "PCM" if audio_format == 1 else str(audio_format),
    }
    if rate not in (44100, 48000):
        info.warnings.append(f"unusual sample rate {rate}Hz")
    if bits != 16:
        info.warnings.append(f"unusual bit depth {bits}bit")
    if channels not in (1, 2):
        info.warnings.append(f"unusual channel count {channels}")
    return info


def probe_webm(path: Path) -> FileInfo:
    info = FileInfo(path=path, rel="", kind="webm", size=path.stat().st_size)
    head = path.read_bytes()[:8192]
    info.rel = path.name
    if not head.startswith(b"\x1a\x45\xdf\xa3"):
        info.errors.append("missing EBML header, not a WebM file")
    if b"OpusHead" not in head:
        info.errors.append("missing OpusHead, not an Opus track")
    # Do not check for OpusTags: ffmpeg with -map_metadata -1 may omit the tags
    # page, and valid WebM/Opus files do not always contain that literal.
    if info.size < 100:
        info.errors.append("file too small, likely empty or truncated")
    info.details = {"codec": "Opus", "duration": None}
    return info


def probe_mp3(path: Path) -> FileInfo:
    info = FileInfo(path=path, rel="", kind="mp3", size=path.stat().st_size)
    head = path.read_bytes()[:8192]
    info.rel = path.name
    if head[:3] != b"ID3" and not (len(head) >= 2 and head[0] == 0xFF and (head[1] & 0xE0) == 0xE0):
        info.errors.append("no ID3 header or MPEG frame sync, not an MP3 file")
    if info.size < 100:
        info.errors.append("file too small, likely empty or truncated")
    info.details = {"codec": "MP3", "duration": None}
    return info


def probe_file(path: Path, root: Path) -> FileInfo:
    suffix = path.suffix.lower()
    if suffix == ".wav":
        info = probe_wav(path)
    elif suffix in (".webm", ".opus"):
        info = probe_webm(path)
    elif suffix == ".mp3":
        info = probe_mp3(path)
    else:
        info = FileInfo(path=path, rel="", kind=suffix.lstrip("."), size=path.stat().st_size)
        info.warnings.append("unknown format, size recorded only")
    info.rel = path.relative_to(root).as_posix()
    return info


# --------------------------------------------------------------------------- #
# Scanning and reference parsing
# --------------------------------------------------------------------------- #
def collect_files(root: Path) -> list[Path]:
    base = root / SOUNDS_REL
    if not base.is_dir():
        return []
    return sorted(p for p in base.rglob("*") if p.is_file() and p.suffix.lower() in AUDIO_EXTS)


def collect_refs(root: Path) -> list[Ref]:
    refs: list[Ref] = []
    src_dir = root / SRC_REL
    if not src_dir.is_dir():
        return refs
    for source in sorted(p for p in src_dir.rglob("*") if p.is_file() and p.suffix.lower() in SOURCE_EXTS):
        text = source.read_bytes().decode("utf-8", errors="replace")
        for lineno, line in enumerate(text.splitlines(), start=1):
            for match in REF_RE.finditer(line):
                refs.append(Ref(url=match.group(1), source=source.relative_to(root).as_posix(), line=lineno))
    return refs


def ref_to_path(root: Path, url: str) -> Path:
    return root / SOUNDS_REL / Path(url[len("/sounds/") :])


def check_integrity(root: Path, files: Iterable[Path], refs: Iterable[Ref]) -> tuple[list[str], list[str]]:
    errors: list[str] = []
    warnings: list[str] = []
    existing = {p.relative_to(root / SOUNDS_REL).as_posix(): p for p in files}

    grouped: dict[str, list[Ref]] = {}
    for ref in refs:
        grouped.setdefault(ref.url, []).append(ref)

    for url, places in sorted(grouped.items()):
        key = url[len("/sounds/") :]
        if key not in existing:
            where = ", ".join(f"{r.source}:{r.line}" for r in places[:3])
            errors.append(f"referenced file does not exist: {url}  ({where})")
        elif len(places) > 1:
            warnings.append(f"resource referenced {len(places)} times: {url}")

    referenced = {r.url[len("/sounds/") :] for r in refs}
    for key in sorted(set(existing) - referenced):
        warnings.append(f"orphan resource (no code reference): /sounds/{key}")

    return errors, warnings


# --------------------------------------------------------------------------- #
# Manifest
# --------------------------------------------------------------------------- #
def build_manifest(root: Path, files: Iterable[Path]) -> dict:
    entries = {}
    for path in files:
        entries[path.relative_to(root / SOUNDS_REL).as_posix()] = {
            "sha256": sha256_of(path),
            "bytes": path.stat().st_size,
        }
    return {"schema": 1, "files": dict(sorted(entries.items()))}


def load_manifest(root: Path) -> dict | None:
    path = root / MANIFEST_REL
    if not path.is_file():
        return None
    try:
        data = json.loads(path.read_bytes().decode("utf-8"))
        if data.get("schema") != 1 or not isinstance(data.get("files"), dict):
            raise ValueError("schema mismatch")
        return data
    except (ValueError, OSError) as exc:
        warn(f"could not read manifest, ignoring: {path} ({exc})")
        return None


# --------------------------------------------------------------------------- #
# Subcommand: check
# --------------------------------------------------------------------------- #
def report_integrity(
    errors: list[str], warnings: list[str], show_all_orphans: bool
) -> None:
    """Print integrity results; list only the first 5 orphan entries by default."""
    orphans = [w for w in warnings if ORPHAN_MARKER in w]
    rest = [w for w in warnings if ORPHAN_MARKER not in w]
    for msg in rest:
        warn(msg)
    if orphans:
        limit = len(orphans) if show_all_orphans else 5
        for msg in orphans[:limit]:
            warn(msg)
        if len(orphans) > limit:
            note(f"... and {len(orphans) - limit} more orphan resource(s) (use --show-orphans to list all)")
    for msg in errors:
        fail(msg)
    if not errors and not warnings:
        ok("all references resolve and there are no orphan resources")


def cmd_check(args: argparse.Namespace, root: Path) -> int:
    files = collect_files(root)
    refs = collect_refs(root)
    infos = [probe_file(p, root) for p in files]

    print("=" * 88)
    print(f"Format check — {len(infos)} audio file(s), {len(refs)} code reference(s)")
    print("=" * 88)
    for info in infos:
        if info.kind == "wav":
            d = info.details
            if not d:
                desc = "WAVE (unparseable header)"
            else:
                desc = (
                    f"WAVE {d.get('codec', '?')} {d.get('rate', '?')}Hz/"
                    f"{d.get('bits', '?')}bit/{d.get('channels', '?')}ch "
                    f"{float(d.get('duration') or 0):.1f}s"
                )
        else:
            desc = f"{info.kind.upper()} ({info.details.get('codec', '?')})"
        print(f"{'[ OK ]' if info.ok else '[FAIL ]'} {info.rel:<48} {human_size(info.size):>9}  {desc}")
        for msg in info.warnings:
            note(f"WARN: {msg}")
        for msg in info.errors:
            fail(f"{info.rel}: {msg}")

    print("-" * 88)
    integrity_errors, integrity_warnings = check_integrity(root, files, refs)
    print("Resource integrity:")
    report_integrity(integrity_errors, integrity_warnings, args.show_orphans)

    n_errors = sum(len(i.errors) for i in infos) + len(integrity_errors)
    n_warns = sum(len(i.warnings) for i in infos) + len(integrity_warnings)
    print("-" * 88)
    print(f"Result: {n_errors} ERROR, {n_warns} WARN")
    return 1 if n_errors else 0


# --------------------------------------------------------------------------- #
# Subcommand: manifest
# --------------------------------------------------------------------------- #
def cmd_manifest(args: argparse.Namespace, root: Path) -> int:
    files = collect_files(root)
    if not files:
        fail("no audio files found")
        return 1
    manifest = build_manifest(root, files)
    out = root / MANIFEST_REL
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_bytes(json.dumps(manifest, ensure_ascii=False, indent=2, sort_keys=True).encode("utf-8") + b"\n")
    total = sum(item["bytes"] for item in manifest["files"].values())
    ok(f"wrote {out.relative_to(root)} — {len(manifest['files'])} file(s), total {human_size(total)}")
    return 0


# --------------------------------------------------------------------------- #
# Subcommand: convert
# --------------------------------------------------------------------------- #
def ffmpeg_bin() -> str | None:
    return shutil.which("ffmpeg")


def has_libopus(ffmpeg: str) -> bool:
    try:
        out = subprocess.run(
            [ffmpeg, "-hide_banner", "-encoders"], capture_output=True, text=True, timeout=30
        ).stdout
        return "libopus" in out
    except (OSError, subprocess.SubprocessError):
        return False


def convert_one(
    ffmpeg: str, src: Path, dst: Path, bitrate: str | None, frame_duration: str
) -> tuple[bool, str]:
    cmd = [
        ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
        "-i", str(src),
        "-map_metadata", "-1",
        "-c:a", "libopus",
    ]
    if bitrate is not None:
        cmd += ["-b:a", bitrate]
    cmd += [
        "-vbr", "on",
        "-compression_level", "10",
        "-frame_duration", frame_duration,
        str(dst),
    ]
    try:
        result = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
    except (OSError, subprocess.SubprocessError) as exc:
        return False, f"ffmpeg execution failed: {exc}"
    if result.returncode != 0:
        return False, f"ffmpeg exited with {result.returncode}: {result.stderr.strip()[:300]}"
    if not dst.is_file() or dst.stat().st_size < 100:
        return False, "output file missing or too small"
    info = probe_webm(dst)
    if not info.ok:
        dst.unlink(missing_ok=True)
        return False, "output is not valid WebM/Opus: " + "; ".join(info.errors)
    return True, ""


def rewrite_registry(root: Path, pairs: list[tuple[Path, Path]]) -> None:
    """Rewrite matching .wav/.mp3 paths in soundRegistry to .webm. Text only."""
    registry = root / REGISTRY_REL
    if not registry.is_file():
        note(f"registry not found, skipping path rewrite: {REGISTRY_REL}")
        return
    text = registry.read_bytes().decode("utf-8")
    changed = 0
    for src, dst in pairs:
        old = "/sounds/" + src.relative_to(root / SOUNDS_REL).as_posix()
        new = "/sounds/" + dst.relative_to(root / SOUNDS_REL).as_posix()
        if f'"{old}"' in text:
            text = text.replace(f'"{old}"', f'"{new}"')
            changed += 1
    if changed:
        registry.write_bytes(text.encode("utf-8"))
        ok(f"updated {changed} path(s) in {registry.relative_to(root)}")
    else:
        note("no registry paths matched (sources may all be orphan files)")


def cmd_convert(args: argparse.Namespace, root: Path) -> int:
    ffmpeg: str | None = None
    if args.apply:
        ffmpeg = ffmpeg_bin()
        if ffmpeg is None:
            fail("ffmpeg not found. Install a build with libopus, e.g. winget install Gyan.FFmpeg")
            return 2
        if not has_libopus(ffmpeg):
            fail("current ffmpeg build has no libopus encoder")
            return 2
    else:
        note("DRY RUN — preview only, no files will be written. Add --apply to convert.")

    sources = sorted(
        p for p in collect_files(root)
        if p.suffix.lower() in CONVERT_EXTS
        and p.name not in EXCLUDED_SOURCES
    )
    if not sources:
        warn("no WAV or MP3 source files found")
        return 0

    bitrate_desc = args.bitrate if args.bitrate is not None else "libopus default (original)"
    print("=" * 88)
    print(f"Conversion plan — recursively found {len(sources)} source file(s) (WAV/MP3) -> WebM/Opus")
    print(f"  bitrate: {bitrate_desc} | stereo | excluded: {', '.join(sorted(EXCLUDED_SOURCES))}")
    print("=" * 88)

    pairs: list[tuple[Path, Path]] = []
    for src in sources:
        dst = src.with_suffix(".webm")
        if dst.exists() and not args.overwrite:
            warn(f"skipped (target exists): {dst.relative_to(root)}  use --overwrite to replace")
            continue
        pairs.append((src, dst))
        if not args.apply:
            note(f"{src.relative_to(root)}  ->  {dst.relative_to(root)}")

    if not args.apply:
        note(f"{len(pairs)} file(s) queued. Dry run does not require ffmpeg.")
        return 0

    ok(f"{len(pairs)} file(s) queued for conversion")
    done: list[tuple[Path, Path]] = []
    errors: list[str] = []
    saved = 0
    for idx, (src, dst) in enumerate(pairs, start=1):
        success, msg = convert_one(ffmpeg, src, dst, args.bitrate, args.frame_duration)
        label = src.relative_to(root).as_posix()
        if success:
            saved += src.stat().st_size - dst.stat().st_size
            done.append((src, dst))
            print(
                f"[{idx:>3}/{len(pairs)}] [ OK ] {label:<48} "
                f"{human_size(src.stat().st_size):>9} -> {human_size(dst.stat().st_size):>9}"
            )
        else:
            errors.append(f"{label}: {msg}")
            fail(f"[{idx}/{len(pairs)}] {label}: {msg}")

    if done:
        # Strict order: rewrite registry first, verify no stale references, then delete sources.
        rewrite_registry(root, done)

        if args.remove_wav:
            pending = {src.resolve(): src for src, _ in done}
            blocked: dict[Path, list[Ref]] = {}
            for ref in collect_refs(root):
                if ref.url.lower().endswith((".wav", ".mp3")):
                    target = ref_to_path(root, ref.url).resolve()
                    if target in pending:
                        blocked.setdefault(pending[target], []).append(ref)
            for src, refs in blocked.items():
                where = ", ".join(f"{r.source}:{r.line}" for r in refs[:2])
                errors.append(f"refusing to delete still-referenced source: {src.relative_to(root)} ({where})")
                fail(errors[-1])

            deleted = 0
            for src, _ in done:
                if src in blocked:
                    continue
                try:
                    src.unlink()
                    deleted += 1
                except OSError as exc:
                    errors.append(f"could not delete {src.relative_to(root)}: {exc}")
                    fail(errors[-1])
            note(f"deleted {deleted} source file(s)")
        else:
            note("source files kept (--keep-wav)")

    # Source set changed; refresh the manifest by default to avoid false 'missing file' warnings.
    # --nometa skips only this step; registry, safety checks and deletion still run.
    if args.nometa:
        note("SHA-256 manifest refresh skipped (--nometa); run `manifest` separately when needed")
    else:
        cmd_manifest(argparse.Namespace(), root)

    print("-" * 88)
    ok(f"succeeded: {len(done)}, failed: {len(errors)}, space saved: {human_size(max(saved, 0))}")
    return 1 if errors else 0


# --------------------------------------------------------------------------- #
# Subcommand: verify
# --------------------------------------------------------------------------- #
def cmd_verify(args: argparse.Namespace, root: Path) -> int:
    files = collect_files(root)
    refs = collect_refs(root)
    infos = [probe_file(p, root) for p in files]
    integrity_errors, integrity_warnings = check_integrity(root, files, refs)

    print("=" * 88)
    print(f"Integrity verification — {len(infos)} audio file(s), {len(refs)} code reference(s)")
    print("=" * 88)

    errors: list[str] = []
    warnings: list[str] = []

    for info in infos:
        errors.extend(f"{info.rel}: {m}" for m in info.errors)
        warnings.extend(f"{info.rel}: {m}" for m in info.warnings)
    errors.extend(integrity_errors)
    warnings.extend(integrity_warnings)

    manifest = load_manifest(root)
    if manifest is None:
        warn("no manifest found, skipping SHA-256 comparison (run `manifest` first)")
    else:
        current = {
            p.relative_to(root / SOUNDS_REL).as_posix(): p for p in files
        }
        recorded = manifest["files"]
        missing = sorted(set(recorded) - set(current))
        added = sorted(set(current) - set(recorded))
        modified: list[str] = []
        for key in sorted(set(recorded) & set(current)):
            entry = recorded[key]
            if sha256_of(current[key]) != entry["sha256"] or current[key].stat().st_size != entry["bytes"]:
                modified.append(key)
        for key in missing:
            errors.append(f"manifest entry missing on disk: /sounds/{key}")
        for key in added:
            warnings.append(f"file not recorded in manifest: /sounds/{key}")
        for key in modified:
            errors.append(f"content changed (hash or size mismatch): /sounds/{key}")
        if not (missing or added or modified):
            ok(f"SHA-256 manifest matches ({len(recorded)} file(s))")
        else:
            note(f"manifest diff: missing {len(missing)}, added {len(added)}, changed {len(modified)}")

    webms = {p for p in files if p.suffix.lower() == ".webm"}
    stale = [
        ref for ref in refs
        if ref.url.lower().endswith((".wav", ".mp3"))
        and ref_to_path(root, ref.url).with_suffix(".webm") in webms
    ]
    for ref in stale:
        warnings.append(f"still references WAV/MP3 while a same-named WebM exists: {ref.url} ({ref.source}:{ref.line})")

    print("-" * 88)
    print("Verification details:")
    report_integrity(errors, warnings, args.show_orphans)
    print("-" * 88)
    print(f"Result: {len(errors)} ERROR, {len(warnings)} WARN")
    return 1 if errors else 0


# --------------------------------------------------------------------------- #
# CLI
# --------------------------------------------------------------------------- #
def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Asagity sound assets: format check / WAV+MP3 to WebM/Opus conversion / integrity verification",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=__doc__,
    )
    parser.add_argument("--root", type=Path, default=DEFAULT_ROOT, help=f"project root (default: {DEFAULT_ROOT})")
    sub = parser.add_subparsers(dest="command", required=True)

    chk = sub.add_parser("check", help="check all audio formats and code reference integrity")
    chk.add_argument("--show-orphans", action="store_true", help="list all orphan resources (default: first 5 only)")
    sub.add_parser("manifest", help="generate/refresh the SHA-256 asset manifest")

    conv = sub.add_parser("convert", help="recursively convert WAV/MP3 to WebM/Opus (default: dry run)")
    conv.add_argument("--apply", action="store_true", help="actually run the conversion (default: preview only)")
    conv.add_argument(
        "--bitrate", type=parse_bitrate, default=DEFAULT_BITRATE,
        help=f"target bitrate, e.g. 192k (default: {DEFAULT_BITRATE}); 'original' omits -b:a and uses the libopus default",
    )
    conv.add_argument("--frame-duration", "--frame_duration", dest="frame_duration", default="20", help="Opus frame duration in ms: 2.5/5/10/20 (default: 20)")
    conv.add_argument("--no-overwrite", dest="overwrite", action="store_false", default=True, help="do not overwrite an existing .webm (default: overwrite)")
    conv.add_argument("--keep-wav", dest="remove_wav", action="store_false", default=True, help="keep source WAV/MP3 files (default: delete after validation)")
    conv.add_argument("--nometa", action="store_true", help="skip the SHA-256 manifest refresh (all other steps still run)")

    ver = sub.add_parser("verify", help="verify formats, references, manifest and migration leftovers")
    ver.add_argument("--show-orphans", action="store_true", help="list all orphan resources (default: first 5 only)")

    # --root is accepted before or after the subcommand; SUPPRESS prevents an
    # omitted subcommand value from overriding the top-level one.
    for subparser in sub.choices.values():
        subparser.add_argument(
            "--root", type=Path, default=argparse.SUPPRESS,
            help="project root (also accepted before the subcommand)",
        )
    return parser


def main(argv: list[str] | None = None) -> int:
    # Windows consoles default to GBK, which mangles non-ASCII output.
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")
        except (AttributeError, OSError):
            pass
    args = build_parser().parse_args(argv)
    root = args.root.resolve()
    if not (root / SOUNDS_REL).is_dir():
        fail(f"sound directory not found: {root / SOUNDS_REL}")
        return 2
    handlers = {
        "check": cmd_check,
        "manifest": cmd_manifest,
        "convert": cmd_convert,
        "verify": cmd_verify,
    }
    return handlers[args.command](args, root)


if __name__ == "__main__":
    sys.exit(main())
