import copy
import json
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

import builder
from builder import build, normalize
from server import BrokerError, Service

JOB = "10000000-0000-4000-8000-000000000001"
UPLOAD = "20000000-0000-4000-8000-000000000001"
CATALOG = {"models": [{"name": "Krea2/krea2Turbo.safetensors", "text_encoder": "qwen3vl_4b_bf16.safetensors", "vae": "krea2.vae.safetensors"}], "loras": ["Krea2/test.safetensors"]}
IMAGE = {"id": UPLOAD, "name": "harness-ultra/"+UPLOAD+".png", "width": 3024, "height": 4032}
PNG = b"\x89PNG\r\n\x1a\nfixture"
RELAY_CATALOG = {**CATALOG, "capabilities": {"relay_vsr": {"available": True, "ready_scales": [2, 4]}}}
def fixture_options():
    return builder.supported_options()


class V29Fixtures(unittest.TestCase):
    def setUp(self):
        self.assertIn("4102", {item["id"] for item in builder.load_options()})


class BuilderTests(V29Fixtures):
    def test_every_full_mode_has_only_reachable_dependencies(self):
        for mode, count in (("text", 0), ("references", 1), ("references", 2), ("references", 3), ("references", 4), ("identity", 1), ("identity", 2), ("control", 1), ("inpaint", 2), ("outpaint", 1)):
            with self.subTest(mode=mode, count=count):
                images = [IMAGE] * count
                p = normalize({"prompt": "A ceramic vase", "mode": mode, "width": 512, "height": 512}, images, CATALOG)
                graph = build(p, images, JOB)
                self.assertEqual(graph["4071"]["inputs"]["path"], "harness-ultra/"+JOB)
                self.assertEqual(graph["3014"]["inputs"]["cfg_1"], 2)
                self.assertEqual(p["upscaler"], "none")
                self.assertNotIn("4047", graph)
                self.assertFalse(any(n["class_type"] in ("LCVOSRUpscalePipe", "LCRelayVSRUpscale") for n in graph.values()))
                self.assertEqual(graph["3857"]["inputs"]["torch_compile"], "off")
                self.assertFalse(any(x["class_type"] in ("LCVision", "LCSmartInpaintPipe") for x in graph.values()))
                for node in graph.values():
                    for value in node["inputs"].values():
                        if isinstance(value, list) and len(value) == 2:
                            self.assertIn(value[0], graph)

    def test_source_ratio_uses_requested_megapixels(self):
        p = normalize({"prompt": "A vase", "megapixels": 1.9}, [IMAGE], CATALOG)
        self.assertLess(abs(p["width"]/p["height"]-0.75), .02)
        self.assertLess(abs(p["width"]*p["height"]-1.9*1024*1024), 60000)
        self.assertEqual(p["width"] % 16, 0)

    def test_loras_and_negative_are_not_silently_dropped(self):
        p = normalize({"prompt": "A vase", "negative_prompt": "blurry", "loras": [{"name": CATALOG["loras"][0], "strength": .6}]}, [], CATALOG)
        graph = build(p, [], JOB)
        self.assertEqual(graph["2910"]["inputs"]["negative"], "blurry")
        self.assertEqual(graph["9000"]["inputs"]["strength_model"], .6)

    def test_lora_strength_is_explicit_and_duplicate_stacks_are_rejected(self):
        for loras in ([{"name": CATALOG["loras"][0]}],
                      [{"name": CATALOG["loras"][0], "strength": .5}] * 2):
            with self.subTest(loras=loras), self.assertRaises(ValueError):
                normalize({"prompt": "A vase", "loras": loras}, [], CATALOG)

    def test_bad_requests_fail_before_execution(self):
        bad = [{"width": 8000, "height": 8000}, {"width": 512}, {"settings": {"nodes": {"4071": {"path": "/host"}}}},
               {"model": "Qwen/other.gguf"}, {"steps": 3}, {"mode": "identity"}, {"megapixels": float("nan")}, {"speed_boost": "false"}]
        for changes in bad:
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                normalize({"prompt": "A vase", **changes}, [], CATALOG)

    def test_outpaint_budget_is_enforced(self):
        p = normalize({"prompt": "A vase", "mode": "outpaint", "width": 2048, "height": 2048}, [IMAGE], CATALOG)
        with self.assertRaises(ValueError):
            build(p, [IMAGE], JOB)

    def test_original_size_bypasses_vosr_instead_of_requesting_unsupported_1x(self):
        p = normalize({"prompt": "A vase", "upscale": 1}, [], CATALOG)
        graph = build(p, [], JOB)
        self.assertEqual(graph["4046"]["class_type"], "GatewayKreaProBypass")
        self.assertNotIn("4047", graph)
        self.assertFalse(any(n["class_type"] == "LCVOSRUpscalePipe" for n in graph.values()))

    def test_upscalers_are_exclusive_and_save_the_selected_final_output(self):
        for kind, factor in (("none", 1), ("relay", 2), ("relay", 4)):
            with self.subTest(kind=kind, factor=factor):
                scale = {"relay_scale" if kind == "relay" else "upscale": factor}
                p = normalize({"prompt": "A vase", "width": 512, "height": 512, "upscaler": kind, **scale}, [], RELAY_CATALOG)
                graph = build(p, [], JOB)
                self.assertEqual(graph["4071"]["inputs"]["images"], ["4150", 0])
                classes = {item["class_type"] for item in graph.values()}
                self.assertNotIn("LCVOSRUpscalePipe", classes)
                self.assertEqual("LCRelayVSRUpscale" in classes, kind == "relay")
                if kind == "relay":
                    self.assertEqual(graph["4150"]["inputs"]["image"], ["3621", 0])
                    self.assertEqual(graph["4150"]["inputs"]["seed"], p["seed"])

    def test_relay_requires_positive_core_and_asset_readiness(self):
        for capability in (None, False, {}, {"available": True}, {"available": True, "ready_scales": [2]}):
            catalog = {**CATALOG, "capabilities": {"relay_vsr": capability}}
            with self.subTest(capability=capability), self.assertRaisesRegex(ValueError, "readiness"):
                normalize({"prompt": "A vase", "upscaler": "relay", "relay_scale": 4}, [], catalog)

    def test_skinmaster_mask_is_not_an_image_when_disabled(self):
        for enabled in (False, True):
            p = normalize({"prompt": "A vase", "settings": {"enabled": {"4096": enabled, "3645": True}}}, [], CATALOG)
            graph = build(p, [], JOB)
            self.assertEqual("skin_mask" in graph["3645"]["inputs"], enabled)
            if enabled:
                self.assertEqual(graph["4096"]["class_type"], "LCSkinMaster")

    def test_explicit_inpaint_mask_replaces_touchmask_and_drops_cached_selections(self):
        p = normalize({"prompt": "A vase", "mode": "inpaint"}, [IMAGE, IMAGE], CATALOG)
        graph = build(p, [IMAGE, IMAGE], JOB)
        self.assertEqual(graph["3878"]["inputs"]["mask"], ["9502", 0])
        self.assertNotIn("4089", graph)
        self.assertFalse(any(item["class_type"] == "LCTouchMask" for item in graph.values()))

    def test_reference_boost_panels_do_not_enable_mask_as_reference(self):
        p = normalize({"prompt": "A vase", "mode": "identity"}, [IMAGE, IMAGE], CATALOG)
        graph = build(p, [IMAGE, IMAGE], JOB)
        if "4106" in graph:
            self.assertTrue(json.loads(graph["4106"]["inputs"]["rows"])[0]["value"])
        self.assertEqual(graph["3481"]["inputs"]["resolution_source"], False)

    def test_old_exports_fail_closed_before_execution(self):
        with patch("builder.load_graph", return_value={}):
            with self.assertRaisesRegex(ValueError, "V29.0.1 graph export"):
                build(normalize({"prompt": "A vase"}, [], CATALOG), [], JOB)

    def test_conflicting_engines_and_removed_controls_are_rejected(self):
        for changes in ({"upscaler": "relay", "settings": {"enabled": {"4046": True}}},
                        {"upscaler": "vosr", "settings": {"enabled": {"4150": True}}},
                        {"settings": {"nodes": {"3657": {"blend": .5}}}},
                        {"settings": {"enabled": {"3839": True}}}):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                normalize({"prompt": "A vase", **changes}, [], RELAY_CATALOG)

    def test_outpaint_relay_budget_is_checked_after_expansion(self):
        p = normalize({"prompt": "A vase", "mode": "outpaint", "width": 1536, "height": 1536,
                       "upscaler": "relay", "relay_scale": 4}, [IMAGE], RELAY_CATALOG)
        with self.assertRaisesRegex(ValueError, "upscaled output"):
            build(p, [IMAGE], JOB)


class FakeBroker:
    def __init__(self):
        self.calls = []
        self.state = {"state": "running", "settled": False, "outputs": []}
        self.dispatch_error = None
        self.lora_compatibility = "verified_krea2"
    def call(self, path, data=None, **kwargs):
        self.calls.append((path, data))
        if path == "/catalog":
            return copy.deepcopy(CATALOG)
        if path == "/validate":
            return {"valid": True, "gpu_acquired": False}
        if path == "/loras":
            return {"items": [{"name": name, "compatibility": self.lora_compatibility, "excluded": False} for name in data.get("names", [])]}
        if path.endswith("/dispatch"):
            if self.dispatch_error:
                raise self.dispatch_error
            return {"state": "running"}
        if path.endswith("/cancel"):
            self.state = {"state": "cancelled", "settled": True}
            return {"ok": True}
        if "/outputs/" in path:
            return PNG
        return self.state
    def download(self, path, target):
        target.write_bytes(PNG)
        return len(PNG)


class ServiceTests(unittest.TestCase):
    def setUp(self):
        V29Fixtures.setUp(self)
        self.tmp = tempfile.TemporaryDirectory(dir=Path(__file__).parent)
        self.addCleanup(self.tmp.cleanup)
        self.broker = FakeBroker()
        self.service = Service(self.tmp.name, self.broker)
        self.document = {"id": JOB, "request": {"prompt": "A ceramic vase", "width": 512, "height": 512}}

    def row(self):
        with self.service.db() as db:
            return db.execute("SELECT * FROM jobs WHERE id=?", (JOB,)).fetchone()

    def test_idempotency_does_not_queue_twice(self):
        first = self.service.create(self.document)
        second = self.service.create(self.document)
        self.assertEqual(first["id"], second["id"])
        with self.assertRaises(BrokerError):
            self.service.create({"id": JOB, "request": {"prompt": "Different"}})
        self.service.sync(self.row())
        self.service.sync(self.row())
        self.assertEqual(sum(path.endswith("/dispatch") for path, _ in self.broker.calls), 1)

    def test_unsupported_relay_never_creates_or_dispatches_a_job(self):
        self.document["request"].update(upscaler="relay", relay_scale=4)
        with self.assertRaisesRegex(ValueError, "readiness"):
            self.service.create(self.document)
        self.assertIsNone(self.row())
        self.assertEqual([path for path, _ in self.broker.calls], ["/catalog"])

    def test_legacy_upscale_rejected_before_new_jobs_or_plan_validation(self):
        for selection in ({"upscaler": "vosr"}, {"upscaler": "vosr", "upscale": 1},
                          {"upscale": 1.5}, {"upscale": 2}, {"upscale": 3},
                          {"upscale": 1, "settings": {"enabled": {"4046": True}}},
                          {"upscaler": "relay", "settings": {"nodes": {"4046": {"tile_size": 512}}}}):
            request = {**self.document["request"], **selection}
            with self.subTest(selection=selection):
                with self.assertRaisesRegex(ValueError, "VOSR2.*upscaler=relay"):
                    self.service.create({**self.document, "request": request})
                with self.assertRaisesRegex(ValueError, "VOSR2.*upscaler=relay"):
                    self.service.preview(request)
                if "settings" not in selection:
                    with self.assertRaisesRegex(ValueError, "VOSR2.*upscaler=relay"):
                        self.service.resolution(selection)
                self.assertIsNone(self.row())
        self.assertTrue(all(path == "/catalog" for path, _ in self.broker.calls))

    def test_relay_cannot_be_selected_by_toggle_alone(self):
        with self.assertRaisesRegex(ValueError, "upscaler=relay"):
            normalize({"prompt": "A vase", "settings": {"enabled": {"4150": True}}}, [], RELAY_CATALOG)

    def test_lora_compatibility_is_checked_before_the_job_is_persisted(self):
        self.document["request"]["loras"] = [{"name": CATALOG["loras"][0], "strength": .65, "clip_strength": 0}]
        for compatibility in ("unknown", "incompatible"):
            self.broker.lora_compatibility = compatibility
            with self.assertRaises(ValueError):
                self.service.create(self.document)
            self.assertIsNone(self.row())
            self.assertFalse(any(path.endswith("/dispatch") for path, _ in self.broker.calls))
        self.broker.lora_compatibility = "verified_krea2"
        self.service.create(self.document)
        graph = json.loads(self.row()["plan"])
        self.assertEqual(graph["9000"]["inputs"]["strength_model"], .65)
        self.assertEqual(graph["9000"]["inputs"]["strength_clip"], 0)

    def test_lora_lookup_is_read_only_and_validates_its_input(self):
        self.service.loras({"q": "studio", "page": 1})
        self.assertEqual(self.broker.calls[-1][0], "/loras")
        self.assertIsNone(self.row())
        for query in ({"names": []}, {"names": ["a"], "q": "b"}, {"page": True}, {"host_path": "C:/secret"}):
            with self.subTest(query=query), self.assertRaises(ValueError):
                self.service.loras(query)

    def test_confirmed_output_is_available_without_settling_gpu(self):
        self.service.create(self.document)
        self.broker.state = {"state": "completed", "settled": False, "outputs": [{}]}
        with patch.object(self.broker, "download", wraps=self.broker.download) as download:
            self.service.sync(self.row())
            self.assertEqual(self.service.get(JOB)["state"], "finalizing")
            self.assertNotEqual(self.service.get(JOB)["stage"], "settled")
            self.assertEqual(self.service.output(JOB, 0).read_bytes(), PNG)
            self.service = Service(self.tmp.name, self.broker)
            self.service.sync(self.row())
            self.assertEqual(self.service.output(JOB, 0).read_bytes(), PNG)
            self.broker.state["settled"] = True
            self.service.sync(self.row())
            download.assert_called_once()
        self.assertEqual(self.service.get(JOB)["state"], "completed")
        self.assertEqual(self.service.output(JOB, 0).read_bytes(), PNG)
        self.assertEqual(sum(path.endswith("/dispatch") for path, _ in self.broker.calls), 1)

    def test_unconfirmed_or_cancelled_output_is_not_available(self):
        self.service.create(self.document)
        self.service.sync(self.row())
        with self.assertRaises(BrokerError):
            self.service.output(JOB, 0)
        self.broker.state = {"state": "completed", "settled": False, "outputs": [{}]}
        self.service.sync(self.row())
        self.service.update(JOB, cancel=1)
        with self.assertRaises(BrokerError):
            self.service.output(JOB, 0)

    def test_execution_failure_is_visible_while_gpu_release_is_pending(self):
        self.service.create(self.document)
        self.service.sync(self.row())
        self.service.update(JOB, error="executor reconciliation pending")
        self.broker.state = {"state": "failed", "settled": False, "message": "ComfyUI execution error"}
        self.service.sync(self.row())
        self.assertEqual(self.service.get(JOB)["state"], "finalizing_failed")
        self.assertEqual(self.service.get(JOB)["error"], "ComfyUI execution error")
        self.broker.state["settled"] = True
        self.service.sync(self.row())
        self.assertEqual(self.service.get(JOB)["state"], "failed")
        self.assertEqual(self.service.get(JOB)["error"], "ComfyUI execution error")
        self.assertEqual(sum(path.endswith("/dispatch") for path, _ in self.broker.calls), 1)

    def test_restart_and_lost_ack_never_replay_dispatch(self):
        self.service.create(self.document)
        self.broker.dispatch_error = OSError("lost acknowledgement")
        self.service.sync(self.row())
        self.service = Service(self.tmp.name, self.broker)
        self.service.sync(self.row())
        self.assertEqual(sum(path.endswith("/dispatch") for path, _ in self.broker.calls), 1)

    def test_only_explicit_pre_dispatch_wait_is_retryable(self):
        self.service.create(self.document)
        self.broker.dispatch_error = BrokerError(409, '{"state":"waiting_gpu"}')
        self.service.sync(self.row())
        self.assertEqual(self.service.get(JOB)["stage"], "waiting_gpu")
        self.broker.dispatch_error = None
        self.service.sync(self.row())
        self.assertEqual(sum(path.endswith("/dispatch") for path, _ in self.broker.calls), 2)

    def test_cancel_waiting_job_never_dispatches(self):
        self.service.create(self.document)
        self.service.cancel(JOB)
        self.service.sync(self.row())
        self.assertEqual(self.service.get(JOB)["state"], "cancelled")
        self.assertFalse(any(path.endswith("/dispatch") for path, _ in self.broker.calls))

    def test_unknown_cancel_is_a_tombstone_for_late_creation(self):
        self.assertEqual(self.service.cancel(JOB)["state"], "cancelled")
        with self.assertRaises(BrokerError):
            self.service.create(self.document)

    def test_unknown_cancel_persists_when_broker_is_unavailable(self):
        with patch.object(self.broker, "call", side_effect=OSError("broker unavailable")):
            with self.assertRaises(OSError):
                self.service.cancel(JOB)
        self.assertEqual(self.service.get(JOB)["state"], "cancelled")
        with self.assertRaises(BrokerError):
            self.service.create(self.document)
        self.assertFalse(any(path.endswith("/dispatch") for path, _ in self.broker.calls))

    def test_recovered_output_clears_transient_reconciliation_error(self):
        self.service.create(self.document)
        self.service.update(JOB, error="executor reconciliation pending")
        self.broker.state = {"state": "completed", "settled": True, "outputs": [{}]}
        self.service.sync(self.row())
        self.assertEqual(self.service.get(JOB)["error"], "")
        elapsed = self.service.get(JOB)["elapsed_seconds"]
        with patch("server.time.time", return_value=self.service.get(JOB)["updated"]+1000):
            self.assertEqual(self.service.get(JOB)["elapsed_seconds"], elapsed)


if __name__ == "__main__":
    unittest.main()
