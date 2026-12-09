import copy
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import offline_overlay as o


class OfflineOverlayTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.base = self.root/"base"
        self.tree = self.root/"export"
        b = self.base/"blobs/sha256"
        b.mkdir(parents=True)
        self.files = {"chat-memory-review-scan.mjs":b"// fixture one", "chat-memory-store.mjs":b"// fixture two"}
        for n, data in self.files.items():
            f = self.tree/"integrations/harness/ui"/n
            f.parent.mkdir(parents=True, exist_ok=True)
            f.write_bytes(data)
        u = self.tree/"integrations/harness-ultra/server.py"
        u.parent.mkdir(parents=True)
        u.write_bytes(b"# synthetic")
        self.enterContext(patch.object(o, "MEMORY", {n:o.digest(v)[7:] for n,v in self.files.items()}))
        self.enterContext(patch.object(o, "ULTRA", o.digest(u.read_bytes())[7:]))
        self.base_config = {"architecture":"amd64","os":"linux","config":{"User":"1000:1000","Cmd":["placeholder"]},
                            "rootfs":{"type":"layers","diff_ids":[o.digest(b"absent inherited fixture")]}}
        cb=o.json_bytes(self.base_config)
        self.base_id=o.digest(cb)[7:]
        m={"schemaVersion":2,"layers":[o.desc(b"absent inherited fixture",o.LAYER)],"config":o.desc(cb,o.CONFIG)}
        mb=o.json_bytes(m)
        for data in [cb,mb]:
            (b/o.digest(data)[7:]).write_bytes(data)
        (self.base/"index.json").write_bytes(o.json_bytes({"schemaVersion":2,"manifests":[o.desc(mb,o.MANIFEST)]}))
        (self.base/"oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')

    def test_all_variants_reproducible_without_copying_base_layers(self):
        for v in o.BASE:
            with self.subTest(v=v):
                out=self.root/v
                result=o.assemble(v,self.tree,self.base,out,self.base_id)
                self.assertEqual(result,o.assemble(v,self.tree,self.base,self.root/(v+"-repeat"),self.base_id))
                self.assertEqual(result,o.receipt(v,self.tree,self.base,out,self.base_id))
                _, m, c=o.metadata(out)
                self.assertEqual(c["config"],self.base_config["config"])
                self.assertFalse((out/"blobs/sha256"/m["layers"][0]["digest"][7:]).exists())
                with tarfile.open(fileobj=io.BytesIO(o.read_blob(out,m["layers"][-1],o.LAYER))) as tar:
                    for member in tar:
                        self.assertTrue(member.isfile())
                        self.assertEqual((member.uid,member.gid,member.mode,member.mtime),(1000,1000,0o644,0))

    def test_pin_mismatch(self):
        with self.assertRaisesRegex(ValueError,"wrong base"):
            o.assemble("normal",self.tree,self.base,self.root/"out","f"*64)

    def test_modified_export(self):
        (self.tree/"integrations/harness-ultra/server.py").write_bytes(b"other")
        with self.assertRaisesRegex(ValueError,"source differs"):
            o.make_layer("ultra",self.tree)

    def test_modified_output_layer(self):
        out=self.root/"out"; o.assemble("ultra",self.tree,self.base,out,self.base_id)
        _,m,_=o.metadata(out)
        (out/"blobs/sha256"/m["layers"][-1]["digest"][7:]).write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError,"blob mismatch"):
            o.receipt("ultra",self.tree,self.base,out,self.base_id)

    def test_mutated_runtime_config_rejected_even_with_rehashed_descriptors(self):
        out=self.root/"out"; o.assemble("normal",self.tree,self.base,out,self.base_id)
        _,m,c=o.metadata(out); c=copy.deepcopy(c); c["config"]["Cmd"]=["changed"]
        cb=o.json_bytes(c); m["config"]=o.desc(cb,o.CONFIG); mb=o.json_bytes(m)
        for data in [cb,mb]:
            (out/"blobs/sha256"/o.digest(data)[7:]).write_bytes(data)
        (out/"index.json").write_bytes(o.json_bytes({"schemaVersion":2,"manifests":[o.desc(mb,o.MANIFEST)]}))
        with self.assertRaisesRegex(ValueError,"unexpected image"):
            o.receipt("normal",self.tree,self.base,out,self.base_id)

    def test_linked_source_refused(self):
        f=self.tree/"integrations/harness-ultra/server.py"
        target=self.root/"outside"; f.rename(target); f.symlink_to(target)
        with self.assertRaisesRegex(ValueError,"symlink"):
            o.make_layer("ultra",self.tree)
