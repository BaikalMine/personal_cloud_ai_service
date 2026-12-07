import copy
import json
import os
import tempfile
import threading
import unittest
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

import history
import moss
from server import Service, handler, BrokerError
from test_service import FakeBroker, JOB

CATALOG = {"models": [{"name": "MOSSImage/pornmasterMoss_v1.safetensors", "text_encoder": "MOSSImage/qwen3.5_9b_int8_convrot.safetensors", "vae": "flux2-vae.safetensors"}],
           "loras": ["MOSSImage/style.safetensors"], "samplers": ["euler", "heun"], "schedulers": ["simple", "beta"], "seedvr2_available": True}
REQUEST = {"pipeline": "moss", "model": CATALOG["models"][0]["name"], "prompt": "A blue ceramic teapot on a wooden table, natural window light", "negative_prompt": "watermark, blurry", "seed": 42}


class MossTests(unittest.TestCase):
    def test_output_name_is_validated_without_affecting_graph(self):
        baseline = moss.build(moss.normalize(REQUEST, [], CATALOG), [], JOB)
        for name in ("blue_teapot-02", "\u0427\u0430\u0439\u043d\u0438\u043a-02", "\u732b_\u8096\u50cf", "\u00e9" * 40):
            with self.subTest(name=name):
                plan = moss.normalize({**REQUEST, "output_name": name}, [], CATALOG)
                self.assertEqual(plan["output_name"], name)
                self.assertEqual(moss.build(plan, [], JOB), baseline)
        for name in (None, False, [], "", "image.png", "../image", "one name", "NUL", "\u00e9" * 41):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "output_name"):
                moss.normalize({**REQUEST, "output_name": name}, [], CATALOG)

    def test_defaults_and_graph_match_website(self):
        plan = moss.normalize(REQUEST, [], CATALOG)
        graph = moss.build(plan, [], JOB)
        self.assertEqual((plan["width"], plan["height"], plan["steps"], plan["cfg"]), (1024, 1024, 30, 3))
        self.assertEqual(graph["126"]["class_type"], "EmptyFlux2LatentImage")
        self.assertEqual(graph["34"]["inputs"]["type"], "moss_image")
        self.assertEqual(graph["3"]["inputs"]["text"], REQUEST["negative_prompt"])
        self.assertEqual(graph["4071"]["inputs"]["filename_prefix"], "harness-ultra/"+JOB+"/Harness-MOSS")
        self.assertNotIn("50", graph)
        if path := os.environ.get("HARNESS_MOSS_GRAPH"):
            self.assertEqual(graph, json.loads(Path(path).read_text(encoding="utf-8-sig")))

    def test_aspects_and_canvas_budget(self):
        for ratio in ("1:1", "3:4", "4:3", "16:9", "9:16", "21:9"):
            for mp in (.25, 1, 1.9, 4):
                with self.subTest(ratio=ratio, mp=mp):
                    resolved = moss.resolution({"megapixels": mp, "aspect_ratio": ratio})
                    self.assertLessEqual(resolved["base"]["width"]*resolved["base"]["height"], 4*1024*1024)
                    self.assertEqual(resolved["base"]["width"] % 16, 0)
                    self.assertFalse(resolved["gpu_acquired"])
        self.assertEqual(moss.resolution({"width": 1024, "height": 1536})["base"]["height"], 1536)

    def test_seedvr2_and_model_only_loras(self):
        plan = moss.normalize({**REQUEST, "seedvr2": True, "upscale_resolution": 1536, "loras": [{"name": CATALOG["loras"][0], "strength": .65}]}, [], CATALOG)
        graph = moss.build(plan, [], JOB)
        self.assertEqual(graph["moss_lora_1"]["class_type"], "LoraLoaderModelOnly")
        self.assertEqual(graph["4071"]["inputs"]["images"], ["50", 0])
        self.assertEqual(graph["50"]["inputs"]["resolution"], 1536)
        self.assertFalse(graph["56"]["inputs"]["cache_model"])
        self.assertEqual(graph["56"]["inputs"]["model"], moss.UPSCALE_MODEL)
        self.assertIsNone(plan["resolution"]["expected_output"])

    def test_conflicts_krea_fields_and_foreign_assets_fail_before_dispatch(self):
        changes = [{"mode": "inpaint"}, {"model": "Krea2/model.safetensors"}, {"step_swap": 6}, {"upscale": 2}, {"denoise": .5},
                   {"megapixels": 4.27}, {"width": 4096, "height": 4096}, {"width": 1024}, {"megapixels": 1, "width": 1024, "height": 1024},
                   {"aspect_ratio": "source"}, {"steps": True}, {"cfg": float("nan")}, {"seedvr2": "false"}, {"pipeline": "other"},
                   {"upscale_resolution": 1500}, {"images": [JOB]},
                   {"loras": [{"name": CATALOG["loras"][0], "strength": .6, "clip_strength": .6}]},
                   {"loras": [{"name": CATALOG["loras"][0]}]}]
        for change in changes:
            with self.subTest(change=change), self.assertRaises(ValueError):
                moss.normalize({**REQUEST, **change}, [], CATALOG)
        with self.assertRaises(ValueError):
            moss.normalize({**REQUEST, "seedvr2": True}, [], {**CATALOG, "seedvr2_available": False})


class MossBroker(FakeBroker):
    def call(self, path, data=None, **kwargs):
        if path.startswith("/moss/"):
            self.calls.append((path, data))
            if path == "/moss/catalog":
                return copy.deepcopy(CATALOG)
            if path == "/moss/loras":
                return {"items": [{"name": name, "compatibility": "verified_moss", "excluded": False} for name in data.get("names", [])]}
            if path == "/moss/prompt-guide":
                return {"source": "promptassistant.EnhancementInstruction", "cfg": 3, "instruction": "MOSS caption guide"}
        return super().call(path, data, **kwargs)


class MossServiceTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.broker = MossBroker()
        self.service = Service(self.tmp.name, self.broker)

    def test_output_name_survives_status_history_restart_and_immutable_retry(self):
        request = {**REQUEST, "output_name": "\u0427\u0430\u0439\u043d\u0438\u043a-02"}
        created = self.service.create({"id": JOB, "request": request})
        self.assertEqual(created["parameters"]["output_name"], request["output_name"])
        restarted = Service(self.tmp.name, self.broker)
        detail = restarted.history_detail(JOB)
        self.assertEqual(detail["request"]["output_name"], request["output_name"])
        self.assertEqual(detail["parameters"]["output_name"], request["output_name"])
        self.assertEqual(restarted.get(JOB)["parameters"]["output_name"], request["output_name"])
        with self.assertRaises(BrokerError):
            restarted.create({"id": JOB, "request": {**request, "output_name": "other"}})
        self.assertEqual(restarted.get(JOB)["parameters"]["output_name"], request["output_name"])

    def test_plan_is_read_only_and_create_is_idempotent_in_separate_history(self):
        report = self.service.preview(REQUEST)
        self.assertTrue(report["executor_validated"])
        self.assertEqual(report["workflow"], "moss-image")
        self.assertFalse(any(path.endswith("/dispatch") for path, _ in self.broker.calls))
        first = self.service.create({"id": JOB, "request": REQUEST})
        self.assertEqual(first["parameters"]["workflow"], "moss-image")
        self.assertEqual(first["parameters"]["steps"], 30)
        self.assertEqual(first["parameters"]["width"], 1024)
        self.assertEqual(first["id"], self.service.create({"id": JOB, "request": REQUEST})["id"])
        found = history.listing(self.service, {"q": ["pornmasterMoss"]}, lambda value: value == JOB)
        self.assertEqual(found["counts"]["total"], 1)
        self.assertEqual(found["items"][0]["parameters"]["workflow"], "moss-image")

    def test_loras_use_moss_metadata_only(self):
        report = self.service.preview({**REQUEST, "loras": [{"name": CATALOG["loras"][0], "strength": .5}]})
        self.assertEqual(len(report["loras"]), 1)
        self.assertTrue(any(path == "/moss/loras" for path, _ in self.broker.calls))
        self.assertFalse(any(path == "/loras" for path, _ in self.broker.calls))

    def test_private_moss_routes_keep_history_key_read_only(self):
        http = ThreadingHTTPServer(("127.0.0.1", 0), handler(self.service, "a"*32, "b"*32))
        thread = threading.Thread(target=http.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(http.server_close)
        self.addCleanup(http.shutdown)
        def call(path, body=None, key="a"*32):
            data = json.dumps(body).encode() if body is not None else None
            with urlopen(Request(f"http://127.0.0.1:{http.server_port}"+path, data=data, headers={"Authorization": "Bearer "+key, "Content-Type": "application/json"})) as response:
                return json.load(response)
        self.assertEqual(call("/v1/moss/catalog")["models"], CATALOG["models"])
        self.assertEqual(call("/v1/moss/workflow", {})["workflow"], "moss-image")
        self.assertEqual(call("/v1/moss/plan", REQUEST)["steps"], 30)
        self.assertEqual(call("/v1/moss/resolution", {"megapixels": 1, "aspect_ratio": "3:4"})["state"], "resolved")
        self.assertEqual(call("/v1/moss/prompt-guide", {})["cfg"], 3)
        with self.assertRaises(HTTPError) as error:
            call("/v1/moss/catalog", key="b"*32)
        self.assertEqual(error.exception.code, 404)


if __name__ == "__main__":
    unittest.main()
