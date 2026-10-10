#!/usr/bin/env python3
"""Preflight and exec a host-installed Ops Platform backend safely.

This launcher deliberately does not import /proc/<pid>/environ. The Go
application loads backend/.env itself from its working directory.
"""

from __future__ import annotations

import argparse
import hashlib
import ipaddress
import os
import re
import stat
import sys
from pathlib import Path
from urllib.parse import urlsplit


SAFE_ENV_KEYS = ("HOME", "LANG", "LC_ALL", "TZ")
DEFAULT_PATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
DOTENV_KEY = re.compile(rb"^[A-Za-z_][A-Za-z0-9_]*$")
VERSION_RE = re.compile(r"^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$")
COMMIT_RE = re.compile(r"^[0-9a-fA-F]{40}$")
REQUIRED_DOTENV_KEYS = frozenset({"POSTGRES_DSN", "JWT_SECRET"})


class PreflightError(Exception):
    pass


def make_child_env(source: dict[str, str], cwd: Path) -> dict[str, str]:
    """Create a small deterministic environment; never replay the old process."""
    env = {"PATH": source.get("PATH") or DEFAULT_PATH, "PWD": str(cwd)}
    for key in SAFE_ENV_KEYS:
        if key in source:
            env[key] = source[key]
    validate_env(env)
    return env


def validate_env(env: dict[str, str]) -> None:
    for key, value in env.items():
        if not key or "=" in key or "\0" in key:
            raise PreflightError(f"invalid environment key: {key!r}")
        if "\0" in value:
            raise PreflightError(f"environment value contains NUL: {key}")


def validate_argv(argv: list[str]) -> None:
    for index, value in enumerate(argv):
        if "\0" in value:
            raise PreflightError(f"argument {index} contains NUL")


def inspect_dotenv(path: Path) -> tuple[str, ...]:
    try:
        raw = path.read_bytes()
    except OSError as exc:
        raise PreflightError(f"cannot read backend environment file: {path} ({exc.strerror})") from None

    names: set[str] = set()
    for line_number, line in enumerate(raw.splitlines(), start=1):
        if b"\0" in line:
            candidate = line.split(b"=", 1)[0].strip()
            if candidate.startswith(b"export "):
                candidate = candidate[7:].strip()
            name = candidate.decode("ascii", errors="ignore")
            label = name if DOTENV_KEY.fullmatch(candidate) else f"<unparsed line {line_number}>"
            raise PreflightError(f"backend environment file contains NUL in {label}")

        stripped = line.strip()
        if not stripped or stripped.startswith(b"#"):
            continue
        candidate = stripped
        if candidate.startswith(b"export "):
            candidate = candidate[7:].lstrip()
        key = candidate.split(b"=", 1)[0].strip()
        if b"=" in candidate and DOTENV_KEY.fullmatch(key):
            names.add(key.decode("ascii"))

    missing = sorted(REQUIRED_DOTENV_KEYS - names)
    if missing:
        raise PreflightError(
            "backend environment file is missing required key(s): " + ", ".join(missing)
        )
    return tuple(sorted(names))


def validate_health_url(value: str) -> None:
    parsed = urlsplit(value)
    if parsed.scheme != "http" or parsed.path != "/health" or parsed.query or parsed.fragment:
        raise PreflightError("health probe must be a plain HTTP /health URL")
    if parsed.username or parsed.password or not parsed.hostname:
        raise PreflightError("health probe URL must not contain credentials and needs a host")
    host = parsed.hostname.lower()
    try:
        loopback = ipaddress.ip_address(host).is_loopback
    except ValueError:
        loopback = host == "localhost"
    if not loopback:
        raise PreflightError("health probe must target loopback, not a proxy or public host")
    try:
        port = parsed.port
    except ValueError:
        raise PreflightError("health probe has an invalid port") from None
    if port is None or not 1 <= port <= 65535:
        raise PreflightError("health probe must specify a valid port")


def validate_release_identity(version: str, commit: str) -> None:
    if not VERSION_RE.fullmatch(version):
        raise PreflightError("expected version must use vMAJOR.MINOR.PATCH format")
    if not COMMIT_RE.fullmatch(commit):
        raise PreflightError("expected commit must be a 40-character hexadecimal Git SHA")


def prepare_log(path: Path) -> Path:
    parent = path.parent.resolve(strict=True)
    if not parent.is_dir():
        raise PreflightError(f"log parent is not a directory: {parent}")
    target = parent / path.name
    if target.exists() or target.is_symlink():
        info = target.lstat()
        if not stat.S_ISREG(info.st_mode):
            raise PreflightError(f"log target is not a regular file: {target}")
        if info.st_mode & 0o077:
            raise PreflightError(f"existing log file permissions are too broad: {target}")
        if not os.access(target, os.W_OK):
            raise PreflightError(f"log file is not writable: {target}")
        return target

    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    flags |= getattr(os, "O_NOFOLLOW", 0)
    try:
        fd = os.open(target, flags, 0o600)
    except OSError as exc:
        raise PreflightError(f"cannot prepare log file: {target} ({exc.strerror})") from None
    else:
        os.close(fd)
    return target


def preflight(args: argparse.Namespace, source_env: dict[str, str] | None = None) -> dict[str, object]:
    try:
        cwd = Path(args.cwd).resolve(strict=True)
        binary = Path(args.binary).resolve(strict=True)
    except OSError as exc:
        raise PreflightError(f"binary or working directory does not exist ({exc.strerror})") from None
    if not cwd.is_dir():
        raise PreflightError(f"working directory is not a directory: {cwd}")
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise PreflightError(f"backend executable is missing or not executable: {binary}")

    try:
        if os.statvfs(binary).f_flag & getattr(os, "ST_NOEXEC", 0):
            raise PreflightError(f"backend filesystem is mounted noexec: {binary}")
    except OSError as exc:
        raise PreflightError(f"cannot inspect backend filesystem ({exc.strerror})") from None

    env_file = Path(args.env_file) if args.env_file else cwd / ".env"
    try:
        env_file = env_file.resolve(strict=True)
    except OSError as exc:
        raise PreflightError(f"backend environment file does not exist ({exc.strerror})") from None
    try:
        app_env_file = (cwd / ".env").resolve(strict=True)
    except OSError as exc:
        raise PreflightError(f"backend working directory has no .env file ({exc.strerror})") from None
    if env_file != app_env_file:
        raise PreflightError("env file must be cwd/.env, the file loaded by the backend")
    if not env_file.is_file() or not os.access(env_file, os.R_OK):
        raise PreflightError(f"backend environment file is not readable: {env_file}")
    dotenv_keys = inspect_dotenv(env_file)

    argv = [f"./{binary.name}", *getattr(args, "program_args", [])]
    validate_argv(argv)
    inherited = os.environ if source_env is None else source_env
    env = make_child_env(dict(inherited), cwd)
    validate_env(env)
    validate_health_url(args.health_url)
    validate_release_identity(args.expected_version, args.expected_commit)

    log = prepare_log(Path(args.log))
    digest_hash = hashlib.sha256()
    with binary.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest_hash.update(chunk)
    digest = digest_hash.hexdigest()
    if args.expected_sha256 and digest.lower() != args.expected_sha256.lower():
        raise PreflightError("backend SHA256 does not match expected release digest")
    info = binary.stat()
    return {
        "binary": str(binary),
        "binary_sha256": digest,
        "binary_mode": oct(stat.S_IMODE(info.st_mode)),
        "binary_inode": info.st_ino,
        "cwd": str(cwd),
        "env_file": str(env_file),
        "env_keys_from_file": dotenv_keys,
        "child_env_keys": tuple(sorted(env)),
        "argv": tuple(argv),
        "log": str(log),
        "health_url": args.health_url,
        "expected_version": args.expected_version,
        "expected_commit": args.expected_commit,
        "status": "PRE-EXEC VALIDATION: PASS",
    }


def make_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="command", required=True)
    for command in ("preflight", "exec"):
        sub = subparsers.add_parser(command)
        sub.add_argument("--binary", required=True)
        sub.add_argument("--cwd", required=True)
        sub.add_argument("--log", required=True)
        sub.add_argument("--env-file")
        sub.add_argument("--health-url", required=True)
        sub.add_argument("--expected-version", required=True)
        sub.add_argument("--expected-commit", required=True)
        sub.add_argument("--expected-sha256")
        if command == "exec":
            sub.add_argument("program_args", nargs=argparse.REMAINDER)
    return parser


def record_exec_preflight_failure(args: argparse.Namespace, message: str) -> bool:
    """Keep post-stop launcher failures in the attempt log when it is safe."""
    try:
        path = Path(args.log)
        info = path.lstat()
        if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077:
            return False
        fd = os.open(path, os.O_WRONLY | os.O_APPEND | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "a", encoding="utf-8") as stream:
            stream.write(f"PRE-EXEC VALIDATION: FAIL: {message}\n")
        return True
    except OSError:
        return False


def main(argv: list[str] | None = None) -> int:
    args = make_parser().parse_args(argv)
    if getattr(args, "program_args", None) and args.program_args[0] == "--":
        args.program_args = args.program_args[1:]
    try:
        report = preflight(args)
    except PreflightError as exc:
        message = str(exc)
        recorded = args.command == "exec" and record_exec_preflight_failure(args, message)
        if not recorded:
            print(f"PRE-EXEC VALIDATION: FAIL: {message}", file=sys.stderr)
        return 2

    if args.command == "preflight":
        for key, value in report.items():
            print(f"{key}={value}")
        return 0

    log_path = Path(str(report["log"]))
    try:
        fd = os.open(log_path, os.O_WRONLY | os.O_APPEND | getattr(os, "O_NOFOLLOW", 0))
        os.dup2(fd, 1)
        os.dup2(fd, 2)
        if fd > 2:
            os.close(fd)
        print("PRE-EXEC VALIDATION: PASS", flush=True)
        print(f"expected version={report['expected_version']} commit={report['expected_commit']}", flush=True)
        os.chdir(str(report["cwd"]))
        binary = str(report["binary"])
        child_argv = list(report["argv"])
        child_env = make_child_env(dict(os.environ), Path(str(report["cwd"])))
        validate_argv(child_argv)
        validate_env(child_env)
        os.execve(binary, child_argv, child_env)
    except (OSError, ValueError) as exc:
        print(f"exec failed: {type(exc).__name__}: {getattr(exc, 'strerror', None) or 'validated exec operation failed'}", file=sys.stderr, flush=True)
        return 1
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
