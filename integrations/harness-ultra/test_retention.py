import json
import os
import sqlite3
import tempfile
import unittest
import uuid
from pathlib import Path
from retention import cleanup, LIFETIME, workspace_output_index


class FilenameTests(unittest.TestCase):
    def test_numeric_and_named_indices_are_strictly_one_through_64(self):
        for prefix in ("", "garden_portrait--", "\u041f\u043e\u0440\u0442\u0440\u0435\u0442--", "\u00e9" * 40 + "--"):
            for index in (1, 9, 10, 63, 64):
                self.assertEqual(workspace_output_index(f"{prefix}{index}.png"), index - 1)
        for name in ("0.png", "01.png", "65.png", "100.png", "name--0.png", "name--01.png", "name--65.png",
                     "name--\u0661.png", "name--1.png.bak", "name--1.PNG", "one name--1.png", "a.b--1.png",
                     "../name--1.png", "name\\other--1.png", "\u00e9" * 41 + "--1.png"):
            with self.subTest(name=name):
                self.assertIsNone(workspace_output_index(name))


class RetentionTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.data, self.workspace, self.comfy = (self.root / n for n in ('data', 'workspace', 'comfy'))
        for path in (self.data, self.workspace, self.comfy):
            path.mkdir()
        self.db = sqlite3.connect(self.data / 'jobs.sqlite3')
        self.addCleanup(self.db.close)
        self.db.execute('CREATE TABLE jobs(id TEXT PRIMARY KEY,updated REAL,outputs TEXT,state TEXT,stage TEXT)')
        self.now = 2000000

    def job(self, age, state='completed', stage='settled', filename='1.png', pipeline='krea-ultra'):
        job = str(uuid.uuid4())
        self.db.execute('INSERT INTO jobs VALUES(?,?,?,?,?)', (job, self.now-age, json.dumps([{'index': 0}]), state, stage))
        self.db.commit()
        service = self.data / 'outputs' / job / '0.png'
        workspace = self.workspace / 'my-project' / 'generated' / pipeline / job / filename
        comfy = self.comfy / 'harness-ultra' / job / 'Harness-Ultra_1.png'
        for path in (service, workspace, comfy):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b'generated-result')
        return job, service, workspace, comfy

    def run_cleanup(self, dry=False):
        return cleanup(self.data, self.workspace, self.comfy, now=self.now, dry_run=dry)

    def test_named_unicode_copies_use_same_ttl_for_both_pipelines(self):
        expired, fresh = [], []
        for pipeline in ('krea-ultra', 'moss-image'):
            _, *old = self.job(LIFETIME + 1, filename='\u041f\u043e\u0440\u0442\u0440\u0435\u0442_02--1.png', pipeline=pipeline)
            _, *new = self.job(LIFETIME - 1, filename='\u732b_\u8096\u50cf--1.png', pipeline=pipeline)
            expired.extend(old)
            fresh.extend(new)
        self.assertEqual(self.run_cleanup(True)['workspace'], 2)
        self.assertTrue(all(path.exists() for path in expired))
        self.assertEqual(self.run_cleanup()['workspace'], 2)
        self.assertTrue(all(not path.exists() for path in expired))
        self.assertTrue(all(path.exists() for path in fresh))

    def test_named_modified_and_invalid_index_copies_are_preserved(self):
        _, _, workspace, _ = self.job(LIFETIME + 1, filename='garden_portrait--1.png')
        workspace.write_bytes(b'user modified portrait')
        keep = []
        for name in ('other--2.png', 'other--0.png', 'other--01.png', 'other--65.png', 'a.b--1.png', '\u00e9' * 41 + '--1.png'):
            path = workspace.parent / name
            path.write_bytes(b'generated-result')
            keep.append(path)
        self.assertEqual(self.run_cleanup()['workspace'], 0)
        self.assertEqual(workspace.read_bytes(), b'user modified portrait')
        self.assertTrue(all(path.exists() for path in keep))

    def test_named_index_64_uses_only_its_own_output_hash(self):
        job, service, workspace, _ = self.job(LIFETIME + 1, filename='first--1.png')
        self.db.execute('UPDATE jobs SET outputs=? WHERE id=?', (json.dumps([{'index': 0}, {'index': 63}]), job))
        self.db.commit()
        last = service.parent / '63.png'
        last.write_bytes(b'last-generated-result')
        named = workspace.parent / 'last--64.png'
        named.write_bytes(last.read_bytes())
        wrong = workspace.parent / 'wrong--64.png'
        wrong.write_bytes(service.read_bytes())
        self.assertEqual(self.run_cleanup()['workspace'], 2)
        self.assertFalse(workspace.exists())
        self.assertFalse(named.exists())
        self.assertTrue(wrong.exists())

    def test_removes_only_expired_terminal_matching_copies_and_preserves_history(self):
        job, *old = self.job(LIFETIME+1)
        _, *fresh = self.job(LIFETIME-1)
        _, *running = self.job(LIFETIME+1, state='running')
        _, *unsettled = self.job(LIFETIME+1, stage='dispatching')
        unrelated = self.workspace / 'elsewhere.png'; unrelated.write_bytes(b'generated-result')
        self.assertEqual(self.run_cleanup(True), {'jobs': 1, 'workspace': 1, 'comfy': 1, 'service': 1, 'errors': 0})
        self.assertTrue(all(path.exists() for path in old))
        self.assertEqual(self.run_cleanup(), {'jobs': 1, 'workspace': 1, 'comfy': 1, 'service': 1, 'errors': 0})
        self.assertTrue(all(not path.exists() for path in old))
        self.assertTrue(all(not path.parent.exists() for path in old))
        self.assertTrue(all(path.exists() for path in fresh+running+unsettled))
        self.assertTrue(unrelated.exists())
        self.assertEqual(self.db.execute('SELECT count(*) FROM jobs WHERE id=?', (job,)).fetchone()[0], 1)

    def test_preserves_user_modified_and_hardlinked_files(self):
        _, service, workspace, comfy = self.job(LIFETIME+1)
        workspace.write_bytes(b'user modified')
        copy = self.workspace / 'kept-copy.png'; os.link(comfy, copy)
        self.run_cleanup()
        self.assertEqual(workspace.read_bytes(), b'user modified')
        self.assertTrue(comfy.exists()); self.assertTrue(copy.exists())
        self.assertTrue(service.exists())

    def test_cleanup_retries_after_service_copy_is_gone(self):
        _, service, workspace, comfy = self.job(LIFETIME+1)
        self.run_cleanup()
        self.assertFalse(service.exists())
        workspace.parent.mkdir(parents=True)
        workspace.write_bytes(b'generated-result')
        result = self.run_cleanup()
        self.assertEqual(result['workspace'], 1)
        self.assertFalse(workspace.exists())
        self.assertFalse(workspace.parent.exists())

    def test_preserves_nonempty_and_unrelated_directories(self):
        _, service, workspace, comfy = self.job(LIFETIME+1)
        keep = workspace.parent / 'notes.txt'
        keep.write_text('keep')
        unrelated = self.workspace / 'generated' / 'krea-ultra' / str(uuid.uuid4())
        unrelated.mkdir(parents=True)
        self.run_cleanup()
        self.assertTrue(keep.exists())
        self.assertTrue(unrelated.is_dir())
        self.assertFalse(service.parent.exists())
        self.assertFalse(comfy.parent.exists())

    def test_removes_previously_emptied_job_directories(self):
        _, service, workspace, comfy = self.job(LIFETIME+1)
        self.run_cleanup()
        for path in (service, workspace, comfy):
            path.parent.mkdir(parents=True)
        self.run_cleanup()
        self.assertTrue(all(not path.parent.exists() for path in (service, workspace, comfy)))

    def test_rejects_symlinked_roots_and_missing_original(self):
        _, service, workspace, comfy = self.job(LIFETIME+1)
        service.unlink()
        self.assertEqual(self.run_cleanup()['jobs'], 0)
        self.assertTrue(workspace.exists()); self.assertTrue(comfy.exists())
        self.workspace.rename(self.root / 'actual')
        self.workspace.symlink_to(self.root / 'actual', target_is_directory=True)
        with self.assertRaises(ValueError): self.run_cleanup()


if __name__ == '__main__': unittest.main()
