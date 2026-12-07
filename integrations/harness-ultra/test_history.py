import base64
import json
import tempfile
import threading
import unittest
from http.server import ThreadingHTTPServer
from urllib.error import HTTPError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

from history import listing
from server import Service, handler, identity, BrokerError
from test_service import FakeBroker, JOB


class HistoryTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.broker = FakeBroker()
        self.service = Service(self.tmp.name, self.broker)
        self.service.create({"id": JOB, "request": {"prompt": "A vase / ВАЗА", "negative_prompt": "blurry", "width": 512, "height": 512}})
        self.broker.calls.clear()

    def test_output_name_comes_from_immutable_request_and_survives_restart(self):
        job_id = JOB[:-1] + "8"
        request = {"prompt": "A garden portrait", "width": 512, "height": 512, "output_name": "Портрет_в_саду-02"}
        created = self.service.create({"id": job_id, "request": request})
        self.assertEqual(created["parameters"]["output_name"], request["output_name"])
        restarted = Service(self.tmp.name, self.broker)
        detail = restarted.history_detail(job_id)
        self.assertEqual(detail["request"], request)
        self.assertEqual(detail["parameters"]["output_name"], request["output_name"])
        self.assertEqual(restarted.get(job_id)["parameters"]["output_name"], request["output_name"])
        self.assertNotIn("output_name", restarted.get(JOB)["parameters"])
        with self.assertRaises(BrokerError):
            restarted.create({"id": job_id, "request": {**request, "output_name": "other"}})
        self.assertEqual(restarted.history_detail(job_id)["parameters"]["output_name"], request["output_name"])

    def test_detail_preserves_prompts_and_resolved_defaults_without_graph_or_lease(self):
        detail = self.service.history_detail(JOB)
        self.assertEqual(detail["request"]["negative_prompt"], "blurry")
        self.assertEqual(detail["parameters"]["seed"], 42)
        self.assertEqual(detail["parameters"]["width"], 512)
        self.assertIn("krea2Turbo", detail["parameters"]["model"])
        self.assertNotIn("lease", detail)
        self.assertNotIn("plan", detail)
        self.assertEqual(self.broker.calls, [])

    def test_stable_keyset_pagination_and_search(self):
        for i in (2, 3):
            job_id = JOB[:-1]+str(i)
            self.service.create({"id": job_id, "request": {"prompt": "A vase", "width": 512, "height": 512}})
            self.service.update(job_id, created=100, state="completed" if i == 2 else "failed")
        self.service.update(JOB, created=100)
        first = listing(self.service, {"limit": ["2"]}, identity)
        second = listing(self.service, {"limit": ["2"], "cursor": [first["next_cursor"]]}, identity)
        self.assertEqual(len({x["id"] for x in first["items"]+second["items"]}), 3)
        self.assertFalse(second["next_cursor"])
        self.assertEqual(first["counts"], {"total": 3, "active": 1, "completed": 1, "failed": 1, "cancelled": 0})
        found = listing(self.service, {"q": ["ваза"], "state": ["active"]}, identity)
        self.assertEqual([x["id"] for x in found["items"]], [JOB])
        self.assertEqual(self.broker.calls[-1][0], "/catalog")  # Only create calls, never history.

    def test_invalid_queries_are_rejected(self):
        for query in ({"limit": ["0"]}, {"limit": ["51"]}, {"state": ["bogus"]}, {"cursor": ["bad"]},
                      {"q": ["x"*201]}, {"q": ["one", "two"]}, {"foreign": ["1"]}):
            with self.subTest(query=query), self.assertRaises(ValueError):
                listing(self.service, query, identity)

    def test_history_survives_service_restart(self):
        restarted = Service(self.tmp.name, self.broker)
        self.assertEqual(restarted.history_detail(JOB)["request"]["prompt"], "A vase / ВАЗА")
        self.assertEqual(self.broker.calls, [])

    def test_missing_or_truncated_output_does_not_hide_the_job(self):
        self.service.update(JOB, state="completed", outputs=json.dumps([{"index": 0, "bytes": 8}]))
        self.assertTrue(self.service.history_detail(JOB)["outputs"][0]["missing"])
        path = self.service.output(JOB, 0)
        path.parent.mkdir(parents=True)
        path.write_bytes(b"\x89PNG\r\n\x1a\n")
        detail = self.service.history_detail(JOB)
        self.assertTrue(detail["outputs"][0]["missing"])
        self.assertEqual(detail["state"], "completed")
        self.assertEqual(self.broker.calls, [])

    def test_http_read_key_cannot_mutate_or_access_broker(self):
        # A completed pre-migration job is read directly, never replanned.
        request = {**self.service.history_detail(JOB)["request"], "upscaler": "vosr", "upscale": 2}
        with self.service.db() as db:
            graph = json.loads(db.execute("SELECT plan FROM jobs WHERE id=?", (JOB,)).fetchone()["plan"])
        graph["4046"] = {"class_type": "LCVOSRUpscalePipe", "inputs": {"upscale": ["4047", 0]}}
        graph["4047"] = {"class_type": "PrimitiveString", "inputs": {"value": "2x"}}
        png = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a2ioAAAAASUVORK5CYII=")
        output = self.service.root / "outputs" / JOB / "0.png"
        output.parent.mkdir(parents=True)
        output.write_bytes(png)
        self.service.update(JOB, state="completed", stage="settled", request=json.dumps(request),
                            plan=json.dumps(graph), outputs=json.dumps([{"index": 0, "bytes": len(png)}]))
        server = ThreadingHTTPServer(("127.0.0.1", 0), handler(self.service, "a"*64, "h"*64))
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        origin = "http://127.0.0.1:"+str(server.server_port)
        def read(path, key="h"*64, data=None):
            return urlopen(Request(origin+path, data=data, headers={"Authorization": "Bearer "+key}), timeout=3)
        with read("/v1/history?"+urlencode({"q": "ваза"})) as response:
            self.assertEqual(json.load(response)["counts"]["total"], 1)
            self.assertEqual(response.headers["Cache-Control"], "no-store")
        with read("/v1/history/"+JOB) as response:
            detail = json.load(response)
            self.assertEqual(detail["id"], JOB)
            self.assertEqual(detail["request"], request)
            self.assertIn("4046", {block["id"] for block in detail["parameters"]["active_blocks"]})
            self.assertEqual(detail["outputs"][0]["width"], 1)
        for path, key in (("/v1/history/", "h"*64), ("/v1/jobs/", "a"*64)):
            with read(path+JOB+"/outputs/0", key) as response:
                self.assertEqual(response.headers["Content-Type"], "image/png")
                self.assertEqual(response.read(), png)
        for path, key, data in (("/v1/catalog", "h"*64, None), ("/v1/resolution", "h"*64, b"{}"), ("/v1/loras", "h"*64, b"{}"), ("/v1/prompt-guide", "h"*64, b"{}"), ("/v1/jobs", "h"*64, b"{}"),
                                ("/v1/jobs/"+JOB+"/cancel", "h"*64, b"{}"), ("/v1/history", "wrong", None)):
            with self.subTest(path=path), self.assertRaises(HTTPError) as error:
                read(path, key, data)
            self.assertEqual(error.exception.code, 404)
        self.assertEqual(self.broker.calls, [])


if __name__ == "__main__":
    unittest.main()
