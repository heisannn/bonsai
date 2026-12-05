#!/usr/bin/env python3
"""Install/restore the macOS osu!stable compatibility patches.

Two fixes are applied:

1. osu!auth.dll is replaced with a small stand-in (auth_stub.dll).  The real
   module rejects the Darwin Wine host before it can initialise; the stand-in
   exports the same Load / Unload entry points and returns success.

2. osu!.exe is rewritten with dnlib:
   - the two string notification overloads drop the
     "Score submission is disabled ..." message;
   - the updater entry points return NoUpdate/false, so the updater cannot
     replace the patched exe or the auth stand-in from _pending on the next
     launch.

Usage:
    ./build.sh                 # build auth_stub.dll (mingw-w64)
    python3 fix.py install     # close osu! first
    python3 fix.py status
    python3 fix.py restore

Backups and state live in
~/Library/Application Support/Bonsai/osu-auth-backup/.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import time
from pathlib import Path

DEFAULT_GAME = (
    Path.home()
    / "Applications/Sikarugir/osu-stable.app/Contents/SharedSupport/prefix"
    / "drive_c/users/Sikarugir/AppData/Local/osu!"
)
BACKUP_ROOT = Path.home() / "Library/Application Support/Bonsai/osu-auth-backup"
STATE_FILE = BACKUP_ROOT / "state.json"

# Tested against osu! 1.3.3.8 / osu!auth 1.1.2.0.
KNOWN_ORIGINAL_AUTH_MD5 = "91a87eb1f50ff450c3a0723947175d30"
KNOWN_ORIGINAL_EXE_MD5 = "f9ad3034924a5ff73a0c1a8d662741fd"

STUB = Path(__file__).resolve().with_name("auth_stub.dll")
ILPATCH_DIR = Path(__file__).resolve().with_name("ilpatch")
PATCHER_DLL = ILPATCH_DIR / "bin/Release/net9.0/patcher.dll"


def md5_file(path: Path) -> str:
    h = hashlib.md5()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def is_running() -> bool:
    try:
        return subprocess.run(
            ["pgrep", "-f", "osu!.exe"], capture_output=True
        ).returncode == 0
    except OSError:
        return False


def load_state() -> dict | None:
    if not STATE_FILE.exists():
        return None
    try:
        return json.loads(STATE_FILE.read_text())
    except (OSError, json.JSONDecodeError):
        return None


def save_state(state: dict) -> None:
    STATE_FILE.parent.mkdir(parents=True, exist_ok=True)
    STATE_FILE.write_text(json.dumps(state, indent=2) + "\n")


def cfg_pattern(key: str) -> re.Pattern[bytes]:
    return re.compile(rb"(?m)^(" + re.escape(key.encode()) + rb" = )([0-9a-f]{32})(\r?)$")


def read_cfg_hash(cfg: Path, key: str) -> str | None:
    m = cfg_pattern(key).search(cfg.read_bytes())
    return m.group(2).decode() if m else None


def write_cfg_hash(cfg: Path, key: str, value: str) -> None:
    data = cfg.read_bytes()
    new, count = cfg_pattern(key).subn(
        lambda m: m.group(1) + value.encode() + m.group(3), data
    )
    if count != 1:
        raise SystemExit(f"could not find {key} in {cfg}")
    cfg.write_bytes(new)


def run_checked(args: list[str], cwd: Path | None = None) -> subprocess.CompletedProcess:
    result = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    if result.returncode != 0:
        if result.stdout:
            print(result.stdout, file=sys.stderr)
        if result.stderr:
            print(result.stderr, file=sys.stderr)
        raise SystemExit(f"command failed: {' '.join(args)}")
    return result


def build_patcher() -> str:
    dotnet = shutil.which("dotnet")
    if not dotnet:
        raise SystemExit("dotnet not found; install the .NET SDK to use the IL patcher")
    if not (ILPATCH_DIR / "patcher.csproj").is_file():
        raise SystemExit(f"missing {ILPATCH_DIR / 'patcher.csproj'}")
    run_checked([dotnet, "build", "-c", "Release", "--nologo", "-v:q"], cwd=ILPATCH_DIR)
    dll = PATCHER_DLL
    if not dll.is_file():
        candidates = sorted(ILPATCH_DIR.glob("bin/Release/*/patcher.dll"))
        if not candidates:
            raise SystemExit("patcher build produced no patcher.dll")
        dll = candidates[-1]
    return dotnet


def patch_exe(original: Path, output: Path) -> None:
    dotnet = build_patcher()
    output.parent.mkdir(parents=True, exist_ok=True)
    run_checked(
        [dotnet, str(PATCHER_DLL), str(original), str(output), "--apply", "--updater"]
    )
    if not output.is_file() or output.read_bytes()[:2] != b"MZ":
        raise SystemExit(f"patcher did not produce a PE file: {output}")


def find_original(
    game: Path,
    state: dict | None,
    filename: str,
    known_md5: str,
    explicit: str | None,
) -> tuple[Path, str]:
    def use(path: Path) -> tuple[Path, str] | None:
        if path.is_file() and md5_file(path) == known_md5:
            return path.resolve(), known_md5
        return None

    if explicit:
        p = Path(explicit).expanduser()
        found = use(p)
        if not found:
            raise SystemExit(f"{p} is not the expected original {filename} ({known_md5})")
        return found

    if state:
        found = use(Path(state.get("backup_dir", "")) / filename)
        if found:
            return found

    if BACKUP_ROOT.exists():
        for d in sorted(BACKUP_ROOT.iterdir(), key=lambda p: p.name, reverse=True):
            found = use(d / filename)
            if found:
                return found

    found = use(game / filename)
    if found:
        return found

    raise SystemExit(
        f"could not locate the original {filename} (md5 {known_md5}).\n"
        f"Pass --original-{'auth' if filename.endswith('auth.dll') else 'exe'} PATH "
        "or restore a clean client."
    )


def move_aside(src: Path, dst: Path) -> None:
    if not src.exists():
        return
    dst.parent.mkdir(parents=True, exist_ok=True)
    if dst.exists():
        if dst.is_dir():
            shutil.rmtree(dst)
        else:
            dst.unlink()
    shutil.move(str(src), str(dst))


def cleanup(game: Path, backup_dir: Path) -> None:
    stamp = time.strftime("%H%M%S")
    for name in ("_pending", ".require_update", "Logs/auth_state.log"):
        src = game / name
        if src.exists():
            move_aside(src, backup_dir / f"{src.name}.{stamp}")


def install(game: Path, args: argparse.Namespace) -> int:
    if not STUB.is_file():
        raise SystemExit(f"missing {STUB}; run ./build.sh first")
    if not (game / "osu!.exe").is_file():
        raise SystemExit(f"not an osu! folder: {game}")
    if is_running() and not args.force:
        raise SystemExit("osu! is running; close it first (or pass --force)")

    auth = game / "osu!auth.dll"
    exe = game / "osu!.exe"
    cfg = game / "osu!.cfg"
    for p in (auth, exe, cfg):
        if not p.is_file():
            raise SystemExit(f"missing {p}")

    stub_hash = md5_file(STUB)
    state = load_state()

    if (
        state
        and state.get("game_dir") == str(game)
        and md5_file(auth) == state.get("installed_stub_md5")
        and md5_file(exe) == state.get("patched_exe_md5")
    ):
        cleanup(game, Path(state["backup_dir"]))
        write_cfg_hash(cfg, "h_osu!auth.dll", stub_hash)
        write_cfg_hash(cfg, "h_osu!.exe", md5_file(exe))
        print(f"already installed in {game}")
        print(f"  osu!auth.dll {stub_hash}")
        print(f"  osu!.exe     {md5_file(exe)}")
        return 0

    original_auth, original_auth_md5 = find_original(
        game, state, "osu!auth.dll", KNOWN_ORIGINAL_AUTH_MD5, args.original_auth
    )
    original_exe, original_exe_md5 = find_original(
        game, state, "osu!.exe", KNOWN_ORIGINAL_EXE_MD5, args.original_exe
    )
    cfg_auth_hash = read_cfg_hash(cfg, "h_osu!auth.dll")
    cfg_exe_hash = read_cfg_hash(cfg, "h_osu!.exe")

    stamp = time.strftime("%Y%m%d-%H%M%S")
    backup_dir = BACKUP_ROOT / stamp
    backup_dir.mkdir(parents=True, exist_ok=False)

    shutil.copy2(original_auth, backup_dir / "osu!auth.dll")
    shutil.copy2(original_exe, backup_dir / "osu!.exe")
    shutil.copy2(cfg, backup_dir / "osu!.cfg")

    patched_exe = backup_dir / "osu!.patched.exe"
    print("building IL patcher...")
    patch_exe(original_exe, patched_exe)
    shutil.copy2(patched_exe, exe)
    shutil.copy2(STUB, auth)

    # The updater is disabled by the IL patch; keep the cached hashes in
    # sync with the files that are actually installed.
    write_cfg_hash(cfg, "h_osu!auth.dll", stub_hash)
    write_cfg_hash(cfg, "h_osu!.exe", md5_file(exe))

    cleanup(game, backup_dir)

    state = {
        "game_dir": str(game),
        "backup_dir": str(backup_dir),
        "original_auth_md5": original_auth_md5,
        "original_exe_md5": original_exe_md5,
        "original_cfg_auth_hash": cfg_auth_hash,
        "original_cfg_exe_hash": cfg_exe_hash,
        "installed_stub_md5": stub_hash,
        "patched_exe_md5": md5_file(exe),
        "installed_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
    }
    save_state(state)

    print(f"installed into {game}")
    print(f"  backup        {backup_dir}")
    print(f"  osu!auth.dll  {stub_hash}")
    print(f"  osu!.exe      {state['patched_exe_md5']}")
    print("  updater       disabled (NoUpdate)")
    print("  restore       python3 fix.py restore")
    return 0


def restore(game: Path, force: bool) -> int:
    if is_running() and not force:
        raise SystemExit("osu! is running; close it first (or pass --force)")

    state = load_state()
    if not state:
        raise SystemExit(f"no install state at {STATE_FILE}")
    if Path(state.get("game_dir")) != game:
        raise SystemExit(
            f"state belongs to {state.get('game_dir')}, not {game}; "
            "pass the matching --game-dir"
        )

    backup_dir = Path(state["backup_dir"])
    for name, target in (
        ("osu!auth.dll", game / "osu!auth.dll"),
        ("osu!.exe", game / "osu!.exe"),
        ("osu!.cfg", game / "osu!.cfg"),
    ):
        src = backup_dir / name
        if not src.is_file():
            raise SystemExit(f"backup is missing {src}")
        shutil.copy2(src, target)

    # Restore the updater's staged copy and state marker only if the game
    # has not created new ones in the meantime.
    for src_name, dst in (
        ("_pending", game / "_pending"),
        ("auth_state.log", game / "Logs/auth_state.log"),
    ):
        src = backup_dir / src_name
        if src.exists() and not dst.exists():
            move_aside(src, dst)

    print(f"restored {game}")
    print(f"  osu!auth.dll {md5_file(game / 'osu!auth.dll')}")
    print(f"  osu!.exe     {md5_file(game / 'osu!.exe')}")
    print("  backups are kept in", backup_dir)
    return 0


def status(game: Path) -> int:
    auth = game / "osu!auth.dll"
    exe = game / "osu!.exe"
    cfg = game / "osu!.cfg"
    state = load_state()

    print(f"game     {game}")
    print(f"running  {'yes' if is_running() else 'no'}")
    print(f"stub     {md5_file(STUB) if STUB.is_file() else 'missing'}  {STUB}")
    print(f"auth     {md5_file(auth) if auth.is_file() else 'missing'}")
    print(f"exe      {md5_file(exe) if exe.is_file() else 'missing'}")
    if cfg.is_file():
        print(f"cfg auth {read_cfg_hash(cfg, 'h_osu!auth.dll')}")
        print(f"cfg exe  {read_cfg_hash(cfg, 'h_osu!.exe')}")
    if state:
        print(f"state    {STATE_FILE}")
        for key in ("backup_dir", "original_auth_md5", "original_exe_md5",
                    "installed_stub_md5", "patched_exe_md5", "installed_at"):
            print(f"  {key:18s} {state.get(key)}")
    else:
        print("state    none")

    for name in ("_pending", ".require_update", "Logs/auth_state.log", "auth_stub.log"):
        p = game / name
        if p.exists():
            print(f"present  {name}{'/' if p.is_dir() else f' ({p.stat().st_size} bytes)'}")
        else:
            print(f"absent   {name}")

    for log_name in ("Logs/update_success.log", "Logs/update.log"):
        log = game / log_name
        if log.is_file():
            print(f"{log_name} (tail):")
            for line in log.read_text(errors="replace").splitlines()[-15:]:
                print(" ", line)
            break

    log = game / "auth_stub.log"
    if log.is_file():
        print("auth_stub.log (tail):")
        for line in log.read_text(errors="replace").splitlines()[-12:]:
            print(" ", line)
    return 0


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "command", choices=("install", "restore", "status"), nargs="?", default="status"
    )
    parser.add_argument(
        "--game-dir",
        default=os.environ.get("OSU_DIR", str(DEFAULT_GAME)),
        help="osu! folder (default: %(default)s)",
    )
    parser.add_argument("--original-auth", help="original osu!auth.dll")
    parser.add_argument("--original-exe", help="original osu!.exe")
    parser.add_argument("--force", action="store_true", help="proceed even if osu! is running")
    args = parser.parse_args(argv)

    game = Path(args.game_dir).expanduser().resolve()
    if args.command == "install":
        return install(game, args)
    if args.command == "restore":
        return restore(game, args.force)
    return status(game)


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
