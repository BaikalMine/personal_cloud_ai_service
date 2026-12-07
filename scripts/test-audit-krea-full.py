import copy
import importlib.util
import json
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("krea_full_audit", Path(__file__).with_name("audit-krea-full.py"))
audit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(audit)


class CoverageTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.document = json.loads(audit.SOURCE.read_text(encoding="utf-8"))
        cls.live = json.loads((audit.OUTPUT / "live-object-info.json").read_text(encoding="utf-8-sig"))
        cls.staged = json.loads((audit.OUTPUT / "staged-schemas.json").read_text(encoding="utf-8"))

    def report(self, doc=None):
        return audit.audit(doc or self.document, self.live, self.staged["schemas"], self.staged["packs"])

    def test_all_332_nodes_and_428_links_preserved(self):
        result = self.report()
        self.assertEqual(result["source_nodes"], 332)
        self.assertEqual(result["source_links"], 428)
        self.assertEqual(result["categories"], {"virtual": 53, "backend": 219, "ui": 60})
        self.assertEqual(result["structural_problems"], [])
        self.assertEqual(result["missing_backend_types"], [])
        self.assertEqual({r["id"] for r in result["nodes"]}, {n["id"] for n in self.document["nodes"]})

    def test_cpu_registration_is_not_claimed_as_service_integration(self):
        result = self.report()
        self.assertFalse(result["fully_integrated_in_gateway"])
        self.assertEqual(result["gpu_requests_sent"], 0)

    def test_duplicate_ids_rejected(self):
        doc = copy.deepcopy(self.document)
        doc["nodes"].append(doc["nodes"][0])
        with self.assertRaisesRegex(ValueError, "Duplicate node"):
            self.report(doc)

    def test_dangling_link_reported(self):
        doc = copy.deepcopy(self.document)
        doc["links"] = [edge for edge in doc["links"] if edge[0] != 44289]
        self.assertIn("missing_input_link", {p["error"] for p in self.report(doc)["structural_problems"]})

    def test_author_widgets_and_bypasses_preserved(self):
        rows = {r["id"]: r for r in self.report()["nodes"]}
        for node in self.document["nodes"]:
            row = rows[node["id"]]
            self.assertEqual(row["widget_values"], node.get("widgets_values", []))
            self.assertEqual(row["mode"], node.get("mode", 0))
            self.assertEqual(row["properties"], node.get("properties", {}))


if __name__ == "__main__":
    unittest.main()
