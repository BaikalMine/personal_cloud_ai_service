"""Remove only verified, expired Harness-generated image copies; preserve job history."""
import hashlib
import json
import os
import re
import sqlite3
import stat
import time
import uuid
from pathlib import Path

LIFETIME = 3 * 24 * 60 * 60
PNG = re.compile(r"(?:(?P<stem>[\w-]{1,80})--)?(?P<index>[1-9][0-9]?)\.png")


def workspace_output_index(filename):
    match = PNG.fullmatch(filename)
    if not match or (match["stem"] is not None and len(match["stem"].encode("utf-8")) > 80):
        return None
    index = int(match["index"])
    return index - 1 if 1 <= index <= 64 else None


def is_job_id(value):
    try:
        return str(uuid.UUID(value, version=4)) == value
    except (ValueError, TypeError, AttributeError):
        return False


def digest_at(directory, filename):
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0)
    fd = os.open(filename, flags, dir_fd=directory)
    try:
        before = os.fstat(fd)
        if not stat.S_ISREG(before.st_mode) or before.st_nlink != 1:
            raise ValueError("not a private regular file")
        digest = hashlib.sha256()
        with os.fdopen(fd, "rb", closefd=False) as source:
            for chunk in iter(lambda: source.read(1024 * 1024), b""):
                digest.update(chunk)
        after = os.fstat(fd)
        if (before.st_ino, before.st_dev, before.st_size, before.st_mtime_ns) != (after.st_ino, after.st_dev, after.st_size, after.st_mtime_ns):
            raise ValueError("file changed while reading")
        return digest.digest(), after
    finally:
        os.close(fd)


def unlink_verified(directory, filename, expected, dry_run):
    actual, opened = digest_at(directory, filename)
    if actual not in expected:
        return False
    current = os.stat(filename, dir_fd=directory, follow_symlinks=False)
    if (opened.st_dev, opened.st_ino, opened.st_size, opened.st_mtime_ns, opened.st_nlink) != (current.st_dev, current.st_ino, current.st_size, current.st_mtime_ns, current.st_nlink):
        return False
    if not dry_run:
        os.unlink(filename, dir_fd=directory)
    return True


def cleanup(data, workspace, comfy, now=None, dry_run=False):
    now = time.time() if now is None else now
    data, workspace, comfy = map(Path, (data, workspace, comfy))
    with sqlite3.connect(f"file:{data / 'jobs.sqlite3'}?mode=ro", uri=True) as db:
        rows = db.execute("SELECT id,updated,outputs FROM jobs WHERE state='completed' AND stage='settled' AND updated<=?", (now - LIFETIME,)).fetchall()
    with sqlite3.connect(':memory:' if dry_run else data / 'retention.sqlite3') as ledger:
        ledger.execute('CREATE TABLE IF NOT EXISTS image_hashes(job TEXT NOT NULL, updated REAL NOT NULL, idx INTEGER NOT NULL, hash BLOB NOT NULL, PRIMARY KEY(job,updated,idx))')
        return cleanup_rows(rows, ledger, data, workspace, comfy, dry_run)


def cleanup_rows(rows, ledger, data, workspace, comfy, dry_run):
    candidates = {}
    for job_id, updated, outputs in rows:
        if not is_job_id(job_id):
            continue
        try:
            entries = json.loads(outputs)
            if not isinstance(entries, list) or not entries:
                continue
            directory = data / 'outputs' / job_id
            if directory.is_symlink() or (data / 'outputs').is_symlink():
                continue
            try:
                fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY | getattr(os, 'O_NOFOLLOW', 0))
            except FileNotFoundError:
                fd = None
            try:
                hashes = {}
                for entry in entries:
                    index = entry['index']
                    if type(index) is not int or not 0 <= index <= 63 or index in hashes:
                        raise ValueError('invalid output index')
                    record = ledger.execute('SELECT hash FROM image_hashes WHERE job=? AND updated=? AND idx=?', (job_id, updated, index)).fetchone()
                    try:
                        if fd is None:
                            raise FileNotFoundError()
                        current = digest_at(fd, f'{index}.png')[0]
                    except FileNotFoundError:
                        if not record:
                            raise
                        current = record[0]
                    if record and current != record[0]:
                        raise ValueError('service result changed')
                    hashes[index] = current
            finally:
                if fd is not None:
                    os.close(fd)
            for index, digest in hashes.items():
                ledger.execute('INSERT OR IGNORE INTO image_hashes VALUES(?,?,?,?)', (job_id, updated, index, digest))
            ledger.commit()
            candidates[job_id] = (updated, hashes)
        except (OSError, ValueError, TypeError, KeyError, json.JSONDecodeError):
            continue

    counts = {'jobs': len(candidates), 'workspace': 0, 'comfy': 0, 'service': 0, 'errors': 0}
    empty_directories = []
    failed = set()
    for root in (workspace, comfy, data):
        if root.is_symlink() or not root.is_dir():
            raise ValueError('retention root unavailable')
    host_outputs = comfy / 'harness-ultra'
    if host_outputs.is_symlink():
        raise ValueError('Comfy output root is a symlink')
    def fail_walk(error):
        raise error
    for root, kind in ((workspace, 'workspace'), (host_outputs, 'comfy')):
        if not root.exists():
            continue
        for path, dirs, files, fd in os.fwalk(root, follow_symlinks=False, onerror=fail_walk):
            rel = os.path.relpath(path, root).split(os.sep)
            if kind == 'workspace':
                dirs[:] = [name for name in dirs if name not in {'.git', '.venv', 'node_modules', 'services'}]
                matched = len(rel) >= 3 and rel[-3] == 'generated' and rel[-2] in ('krea-ultra', 'moss-image')
            else:
                matched = len(rel) == 1 and rel[0] != '.'
            if not matched or rel[-1] not in candidates:
                continue
            job_id = rel[-1]
            hashes = candidates[job_id][1]
            for filename in files:
                if kind == 'workspace':
                    index = workspace_output_index(filename)
                    if index is None:
                        continue
                    expected = {hashes[index]} if index in hashes else set()
                else:
                    if not filename.lower().endswith('.png'):
                        continue
                    expected = set(hashes.values())
                try:
                    if unlink_verified(fd, filename, expected, dry_run):
                        counts[kind] += 1
                except (OSError, ValueError):
                    counts['errors'] += 1
                    failed.add(job_id)
            empty_directories.append((Path(path), job_id))

    for job_id, (updated, hashes) in candidates.items():
        if job_id in failed:
            continue
        try:
            with sqlite3.connect(f"file:{data / 'jobs.sqlite3'}?mode=ro", uri=True) as db:
                row = db.execute("SELECT state,stage,updated FROM jobs WHERE id=?", (job_id,)).fetchone()
            if row != ('completed', 'settled', updated):
                failed.add(job_id)
                continue
            try:
                fd = os.open(data / 'outputs' / job_id, os.O_RDONLY | os.O_DIRECTORY | getattr(os, 'O_NOFOLLOW', 0))
            except FileNotFoundError:
                continue
            try:
                for index, digest in hashes.items():
                    try:
                        if unlink_verified(fd, f'{index}.png', {digest}, dry_run):
                            counts['service'] += 1
                    except FileNotFoundError:
                        pass
            finally:
                os.close(fd)
            empty_directories.append((data / 'outputs' / job_id, job_id))
        except (OSError, ValueError):
            counts['errors'] += 1
            failed.add(job_id)
    if not dry_run:
        for directory, job_id in empty_directories:
            if job_id in failed:
                continue
            try:
                directory.rmdir()
            except OSError:
                # Nonempty, replaced, or inaccessible directories are left intact.
                pass
    return counts


if __name__ == '__main__':
    while True:
        try:
            print(json.dumps(cleanup('/data', '/workspace', '/comfy-output', dry_run=os.environ.get('RETENTION_DRY_RUN') == '1')), flush=True)
        except Exception as error:
            print(json.dumps({'error': type(error).__name__}), flush=True)
            if os.environ.get('RETENTION_ONCE') == '1':
                raise
        if os.environ.get('RETENTION_ONCE') == '1':
            break
        time.sleep(3600)
