import ctypes
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import sqlite3
import stat
import sys
import tarfile
import tempfile
import time


ROOTS = {"admin": Path("/admin"), "users": Path("/users")}
ARCHIVE = Path("/backup/harness-db.tar.gz")


class Buffer(ctypes.Structure):
    _fields_ = (("data", ctypes.c_void_p), ("size", ctypes.c_size_t), ("position", ctypes.c_size_t))


def check_zstd(path):
    lib = ctypes.CDLL("libzstd.so.1")
    lib.ZSTD_createDStream.restype = ctypes.c_void_p
    lib.ZSTD_freeDStream.argtypes = [ctypes.c_void_p]
    lib.ZSTD_initDStream.argtypes = [ctypes.c_void_p]
    lib.ZSTD_initDStream.restype = ctypes.c_size_t
    lib.ZSTD_decompressStream.argtypes = [ctypes.c_void_p, ctypes.POINTER(Buffer), ctypes.POINTER(Buffer)]
    lib.ZSTD_decompressStream.restype = ctypes.c_size_t
    lib.ZSTD_isError.argtypes = [ctypes.c_size_t]
    lib.ZSTD_isError.restype = ctypes.c_uint
    stream = lib.ZSTD_createDStream()
    if not stream:
        raise RuntimeError("Cannot initialize Zstandard")
    try:
        remaining = lib.ZSTD_initDStream(stream)
        if lib.ZSTD_isError(remaining):
            raise RuntimeError("Cannot initialize Zstandard")
        out = ctypes.create_string_buffer(1024 * 1024)
        total = 0
        with path.open("rb") as f:
            while data := f.read(256 * 1024):
                buff = ctypes.create_string_buffer(data)
                chunk = Buffer(ctypes.addressof(buff), len(data), 0)
                while chunk.position < chunk.size:
                    old = chunk.position
                    dest = Buffer(ctypes.addressof(out), len(out), 0)
                    remaining = lib.ZSTD_decompressStream(stream, ctypes.byref(dest), ctypes.byref(chunk))
                    if lib.ZSTD_isError(remaining) or (chunk.position == old and dest.position == 0):
                        raise RuntimeError("Restored Zstandard chat validation failed")
                    total += dest.position
        if remaining or not total:
            raise RuntimeError("Restored Zstandard chat has an incomplete final frame")
    finally:
        lib.ZSTD_freeDStream(stream)


def sqlite_file(path):
    with path.open("rb") as f:
        return f.read(16) == b"SQLite format 3\0"


def signature(path):
    s = path.lstat()
    if not stat.S_ISREG(s.st_mode):
        raise RuntimeError("Non-regular storage entry")
    return s.st_dev, s.st_ino, s.st_size, s.st_mtime_ns, s.st_ctime_ns


def walk(root):
    if not root.exists():
        return
    if root.is_symlink() or not root.is_dir():
        raise RuntimeError("Unsafe storage root")
    for folder, dirs, names in os.walk(root, followlinks=False):
        if any((Path(folder) / d).is_symlink() for d in dirs):
            raise RuntimeError("Symlink in database tree")
        for name in sorted(names):
            path = Path(folder) / name
            signature(path)
            yield path


def selected():
    result = {}

    def add(role, path, kind):
        if kind == "sqlite" and not sqlite_file(path):
            raise RuntimeError("Unexpected database format")
        result[role + "/" + path.relative_to(ROOTS[role]).as_posix()] = (path, kind)

    def profile(role, directory):
        for group in ("sessions", "archive-delete", "storages", "chat-memory", "mnemon"):
            for path in walk(directory / group):
                if path.name.endswith((".lock", "-wal", "-shm", "-journal")):
                    continue
                if group in ("sessions", "archive-delete"):
                    if path.suffix not in (".zstd", ".jsonl", ".log", ".json"):
                        raise RuntimeError("Unknown format in a chat history tree")
                    add(role, path, "zstd" if path.suffix == ".zstd" else "chat")
                elif group == "storages":
                    if path.suffix != ".json":
                        raise RuntimeError("Unknown session index format")
                    add(role, path, "index")
                elif path.suffix in (".sqlite", ".sqlite3", ".db"):
                    add(role, path, "sqlite")
                elif path.suffix in (".json", ".jsonl"):
                    add(role, path, "memory-index")

    profile("admin", ROOTS["admin"] / "dsh")
    profile("users", ROOTS["users"] / "dsh")
    for user in (ROOTS["users"] / "users").iterdir():
        if not re.fullmatch(r"u[1-9][0-9]*", user.name):
            raise RuntimeError("Unknown tenant storage layout")
        if user.is_symlink() or not user.is_dir() or (user / "dsh").is_symlink():
            raise RuntimeError("Unsafe tenant storage layout")
        profile("users", user / "dsh")
    for path in walk(ROOTS["users"] / "manager"):
        if path.suffix in (".sqlite", ".sqlite3", ".db"):
            add("users", path, "sqlite")
    if any(not any(n.startswith(role + "/") and k in ("zstd", "chat") for n, (_, k) in result.items())
           for role in ROOTS):
        raise RuntimeError("Expected persisted chat history for both roles")
    return result


def sqlite_backup(source, target, mode):
    with sqlite3.connect(source.as_uri() + "?mode=" + mode, uri=True, timeout=5) as conn:
        with sqlite3.connect(target, timeout=5) as dest:
            conn.backup(dest)


def sqlite_snapshot(source, target, stopped=False):
    if not stopped:
        sqlite_backup(source, target, "ro")
        return
    # A quiesced WAL database may need to create its shared-memory sidecar even
    # for a read. Let SQLite do any recovery in scratch, never on a live volume.
    with tempfile.TemporaryDirectory(prefix="sqlite-read-", dir=target.parent) as temp:
        clone = Path(temp) / "source.sqlite3"
        candidates = ["", "-wal", "-journal"]
        def files():
            return {suffix: signature(path) for suffix in candidates
                    if (path := Path(str(source) + suffix)).exists()}
        baseline = files()
        for suffix in baseline:
            shutil.copyfile(str(source) + suffix, str(clone) + suffix)
        if not baseline or files() != baseline:
            raise RuntimeError("Stopped SQLite database changed during snapshot")
        sqlite_backup(clone, target, "rw")


def check_sqlite(path):
    with sqlite3.connect(path.as_uri() + "?mode=ro&immutable=1", uri=True) as db:
        if db.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
            raise RuntimeError("SQLite integrity check failed")


def snapshot(folder, stopped=False):
    for _ in range(4):
        files = selected()
        baseline = {n: signature(p) for n, (p, k) in files.items() if k != "sqlite"}
        try:
            for name, (source, kind) in files.items():
                dest = folder / name
                dest.parent.mkdir(parents=True, exist_ok=True)
                if kind == "sqlite":
                    sqlite_snapshot(source, dest, stopped)
                else:
                    with source.open("rb") as src, dest.open("wb") as out:
                        shutil.copyfileobj(src, out, length=1024 * 1024)
            current = selected()
            if set(current) == set(files) and baseline == {
                n: signature(p) for n, (p, k) in current.items() if k != "sqlite"
            }:
                return files
        except FileNotFoundError:
            pass
        time.sleep(1)
    raise RuntimeError("Chat history changed during the copy; retry when idle")


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def archive_entries(file):
    with tarfile.open(file, "r:gz") as tar:
        with tar.extractfile("MANIFEST.json") as receipt:
            entries = json.load(receipt)
        if [m.name for m in tar] != ["MANIFEST.json", *entries] or any(not m.isfile() for m in tar):
            raise RuntimeError("Unexpected archive members")
        for name, row in entries.items():
            path = PurePosixPath(name)
            if path.parts[0] not in ROOTS or path.is_absolute() or ".." in path.parts or "\\" in name:
                raise RuntimeError("Invalid archive path")
            if row["type"] not in ("sqlite", "zstd", "chat", "index", "memory-index"):
                raise RuntimeError("Invalid archive data category")
        return entries


def main():
    os.umask(0o077)
    pending = ARCHIVE.with_suffix(".pending")
    resume = sys.argv[1:] == ["--verify-pending"]
    replace = len(sys.argv) == 3 and sys.argv[1] == "--replace-verified"
    if not (len(sys.argv) == 1 or resume or replace):
        raise RuntimeError("Invalid backup action")
    if replace:
        previous = sys.argv[2]
        if (not re.fullmatch(r"[0-9a-f]{64}", previous) or ARCHIVE.is_symlink()
                or not ARCHIVE.is_file() or digest(ARCHIVE) != previous):
            raise RuntimeError("Existing backup did not match the verified SHA-256")
    if (ARCHIVE.exists() and not replace) or pending.exists() != resume:
        raise RuntimeError("Backup already exists")
    with tempfile.TemporaryDirectory() as working:
        source = Path(working) / "snapshot"
        restored = Path(working) / "restored"
        if not resume:
            files = snapshot(source, stopped=replace)
            entries = {
                n: {"type": kind, "bytes": (source / n).stat().st_size, "sha256": digest(source / n)}
                for n, (_, kind) in sorted(files.items())
            }
            receipt = source / "MANIFEST.json"
            receipt.write_text(json.dumps(entries, indent=2) + "\n", encoding="utf-8")
            with tarfile.open(pending, "x:gz", compresslevel=3) as tar:
                for name in ["MANIFEST.json", *entries]:
                    tar.add(source / name, arcname=name, recursive=False)
        entries = archive_entries(pending)
        with tarfile.open(pending, "r:gz") as tar:
            tar.extractall(restored, filter="data")
        if json.loads((restored / "MANIFEST.json").read_bytes()) != entries:
            raise RuntimeError("Archived manifest mismatch")
        for name, recorded in entries.items():
            path = restored / name
            if digest(path) != recorded["sha256"] or path.stat().st_size != recorded["bytes"]:
                raise RuntimeError("Restored file hash mismatch")
            if recorded["type"] == "sqlite":
                check_sqlite(path)
            elif recorded["type"] == "zstd":
                check_zstd(path)
        if replace and (ARCHIVE.is_symlink() or digest(ARCHIVE) != previous):
            raise RuntimeError("Existing backup changed during verification")
        os.replace(pending, ARCHIVE)
        for role in ROOTS:
            own = [entry for name, entry in entries.items() if name.startswith(role + "/")]
            print(role, "chat journals:", sum(e["type"] in ("chat", "zstd") for e in own),
                  "SQLite:", sum(e["type"] == "sqlite" for e in own), "all files:", len(own))
        print("Verified archive SHA-256:", digest(ARCHIVE), "bytes:", ARCHIVE.stat().st_size)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        detail = getattr(error, "sqlite_errorname", None) or getattr(error, "errno", None)
        print("Backup failed:", str(error) if isinstance(error, RuntimeError) else type(error).__name__, detail or "")
        raise SystemExit(1)
