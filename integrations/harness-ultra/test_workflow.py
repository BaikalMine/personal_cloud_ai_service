import copy
import hashlib
import json
import io
import tempfile
import unittest
from contextlib import redirect_stdout

from builder import ROOT, normalize, build
from test_service import CATALOG, IMAGE, JOB, RELAY_CATALOG, V29Fixtures, fixture_options as load_options
import test_service
from workflow import documentation, report, SECTIONS
from check_parity import compare, fixture_prompt, differing_nodes
from check_modes_parity import compare_case


class WorkflowTests(V29Fixtures):
    def test_output_name_is_optional_unicode_metadata_and_does_not_change_graph(self):
        request = {"prompt": "A ceramic vase", "width": 512, "height": 512, "seed": 42}
        baseline = normalize(request, [], CATALOG)
        self.assertNotIn("output_name", baseline)
        for name in ("garden_portrait-02", "Портрет_Анны-02", "猫_肖像-02", "é" * 40, "_CON"):
            with self.subTest(name=name):
                supplied = {**request, "output_name": name}
                plan = normalize(supplied, [], CATALOG)
                self.assertEqual(plan["output_name"], name)
                self.assertEqual(build(plan, [], JOB), build(baseline, [], JOB))
                self.assertEqual(supplied["output_name"], name)

    def test_output_name_rejects_unsafe_or_unnormalized_stems(self):
        invalid = (None, True, 7, {}, [], "", "a" * 81, "é" * 41, "one name", "image.png",
                   ".", "..", "../image", "a/b", "a\\b", "a:b", "a\0b", "a\nb",
                   "a\u202eb", "a\u200db", "CON", "nul", "COM1", "LPT\u00b3")
        for name in invalid:
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "output_name"):
                normalize({"prompt": "A vase", "output_name": name}, [], CATALOG)

    def test_bypassed_encoders_cannot_feed_clip_to_conditioning_switch(self):
        for mode, encoder, count in (("text", "3537", 0), ("references", "3538", 1),
                                     ("identity", "3539", 1), ("control", "3537", 1),
                                     ("inpaint", "3537", 2), ("outpaint", "3537", 1)):
            with self.subTest(mode=mode):
                images = [dict(IMAGE) for _ in range(count)]
                plan = normalize({"prompt": "A ceramic vase", "mode": mode, "upscaler": "none"}, images, CATALOG)
                graph = build(plan, images, JOB)
                inputs = graph["3541"]["inputs"]
                self.assertEqual(inputs["any_01"], [encoder, 0])
                self.assertFalse(any(key.startswith("any_") and key != "any_01" for key in inputs))
                self.assertIn(graph[encoder]["class_type"], ("LCPromptToConditioning", "Krea2EncodeRebalance", "Krea2EditGroundedEncode"))

    def test_agent_manual_matches_current_execution_contract(self):
        manual = (ROOT / 'WORKFLOW.md').read_text(encoding='utf-8')
        self.assertIn('action=prepare', manual)
        self.assertIn('generate` сам', manual)
        self.assertIn('automatically_presented=true', manual)
        self.assertIn('не вызывать `present` повторно', manual)
        self.assertIn('три дня', manual)

    def test_native_and_relay_keep_same_sampling_inputs(self):
        base = {"prompt": "A neutral ceramic vase on a table", "negative_prompt": "blur",
                "width": 512, "height": 512, "seed": 42, "preset": "website"}
        native = build(normalize({**base, "upscale": 1}, [], CATALOG), [], JOB)
        relay = build(normalize({**base, "upscaler": "relay"}, [], RELAY_CATALOG), [], JOB)
        for node in ("4105", "2910", "3761", "3481", "3014", "3907", "3981", "4114"):
            self.assertEqual(native[node], relay[node], f"base sampling differs at node {node}")
        self.assertFalse(any(row["class_type"] == "LCVOSRUpscalePipe" for row in native.values()))
        self.assertFalse(any(row["class_type"] == "LCVOSRUpscalePipe" for row in relay.values()))

    def test_author_export_is_intact_and_only_supported_controls_are_advertised(self):
        original = (ROOT / "reference/Lonecat-v29.0.1.workflow.json").read_bytes()
        self.assertEqual(len(json.loads(original)["nodes"]), 334)
        version = json.loads((ROOT / "graphs/workflow-version.json").read_text(encoding="utf-8-sig"))
        self.assertEqual(version["version"], "29.0.1")
        self.assertEqual(version["source_nodes"], 334)
        self.assertEqual(version["sha256"], hashlib.sha256(original).hexdigest())
        all_options = documentation({"section": "all"})
        self.assertEqual(all_options["workflow"], "Lonecat Krea2 Pro Grade v29.0.1")
        self.assertEqual(all_options["settings_blocks"], len(load_options()))
        self.assertEqual(all_options["settings_blocks"], 49)
        self.assertEqual(all_options["typed_controls"], 345)
        with self.assertRaises(ValueError):
            documentation({"node_ids": ["4046"]})
        self.assertEqual({x["id"] for x in all_options["blocks"]}, {key for ids in SECTIONS.values() for key in ids})
        for section, ids in SECTIONS.items():
            self.assertEqual({x["id"] for x in documentation({"section": section})["blocks"]}, set(ids))

    def test_website_and_author_presets_are_explicit_and_steps_keep_a_useful_split(self):
        for preset, denoise, boost in (("website", 1, False), ("author", .95, True)):
            p = normalize({"prompt": "A vase", "preset": preset}, [], CATALOG)
            g = build(p, [], JOB)
            self.assertEqual(g["3014"]["inputs"]["denoise"], denoise)
            self.assertEqual(g["3981"]["inputs"]["auto"], boost)
            self.assertEqual(g["3981"]["inputs"]["grow_at_step"], 4 if boost else 0)
        for steps in (4, 10, 24, 40):
            p = normalize({"prompt": "A vase", "steps": steps}, [], CATALOG)
            self.assertLess(p["step_swap"], p["steps"])
            self.assertEqual(p["step_swap"], round(steps * .6))

    def test_companions_are_selectable_only_from_the_compatible_installed_catalog(self):
        catalog = copy.deepcopy(CATALOG)
        catalog["companions"] = {"text_encoders": ["heretic.safetensors"], "vaes": ["qwen_image_vae.safetensors"]}
        request = {"prompt": "A vase", "text_encoder": "heretic.safetensors", "vae": "qwen_image_vae.safetensors"}
        p = normalize(request, [], catalog)
        self.assertEqual(build(p, [], JOB)["3857"]["inputs"]["vae"], request["vae"])
        self.assertNotEqual(p["assets"], catalog["models"][0])
        for bad in ({"vae": "flux.vae"}, {"optimizer": {"torch_compile": "on"}}, {"settings": {"enabled": []}}):
            with self.assertRaises(ValueError):
                normalize({"prompt": "A vase", **bad}, [], catalog)

    def test_node_detail_override_is_not_silently_lost(self):
        request = {"prompt": "A vase", "settings": {"nodes": {"3907": {"amount": .1}}}}
        p = normalize(request, [], CATALOG)
        self.assertEqual(build(p, [], JOB)["3907"]["inputs"]["amount"], .1)
        p = normalize({**request, "detail": 0}, [], CATALOG)
        self.assertEqual(build(p, [], JOB)["3907"]["inputs"]["amount"], 0)

    def test_detailer_loras_are_separate_reachable_and_require_a_detailer(self):
        request = {"prompt": "A vase", "detailer_loras": [{"name": CATALOG["loras"][0], "strength": .3}],
                   "settings": {"enabled": {"4013": True}}}
        p = normalize(request, [], CATALOG)
        graph = build(p, [], JOB)
        self.assertEqual(graph["9100"]["inputs"]["strength_model"], .3)
        self.assertEqual(graph["4020"]["inputs"]["model"], ["9100", 0])
        self.assertEqual(graph["3760"]["inputs"]["model"], ["4102", 0])
        with self.assertRaises(ValueError):
            normalize({**request, "settings": {}}, [], CATALOG)

    def test_reports_show_real_branches_and_warn_about_high_detail_not_change_it(self):
        p = normalize({"prompt": "A vase", "steps": 24, "step_swap": 6, "detail": .6,
                       "upscale": 1, "settings": {"nodes": {"3870": {"left": 20}}}}, [], CATALOG)
        result = report(p, build(p, [], JOB))
        self.assertFalse(result["gpu_acquired"])
        self.assertEqual(result["sampling"]["detail"], .6)
        self.assertTrue(any("not active" in x for x in result["warnings"]))
        self.assertTrue(any("explicit split" in x for x in result["warnings"]))
        self.assertEqual(result["upscale"], 1)
        self.assertNotIn("4046", {x["id"] for x in result["bypassed_blocks"]})
        self.assertNotIn("4046", {x["id"] for x in result["active_blocks"]})

    def test_each_optional_processing_branch_is_actually_reachable(self):
        for option in load_options():
            if not option["toggle"]:
                continue
            with self.subTest(node=option["id"]):
                images = [IMAGE] * 4
                selection = {"upscaler": "relay"} if option["id"] == "4150" else {}
                p = normalize({"prompt": "A vase", "mode": "references", "settings": {"enabled": {option["id"]: True}}, **selection}, images, RELAY_CATALOG)
                graph = build(p, images, JOB)
                self.assertIn(option["id"], graph)
                self.assertNotEqual(graph[option["id"]]["class_type"], "GatewayKreaProBypass")

    def test_relay_reporting_and_user_prompt_do_not_leak_author_cached_text(self):
        p = normalize({"prompt": "A blue ceramic bowl", "upscaler": "relay", "relay_scale": 4, "width": 512, "height": 512}, [], RELAY_CATALOG)
        graph = build(p, [], JOB)
        self.assertNotIn("last_in", graph["4114"]["inputs"])
        self.assertEqual(graph["4114"]["inputs"]["text"], p["prompt"])
        result = report(p, graph)
        self.assertEqual(result["upscaler"], "relay")
        self.assertEqual(result["expected_output"]["width"], 2048)
        self.assertTrue(any("synthesized detail" in warning for warning in result["warnings"]))


class PlanningTests(unittest.TestCase):
    setUp = test_service.ServiceTests.setUp
    row = test_service.ServiceTests.row

    def test_preview_never_persists_a_job_or_dispatches_gpu_work(self):
        result = self.service.preview(self.document["request"])
        self.assertEqual(result["state"], "planned")
        self.assertFalse(result["gpu_acquired"])
        self.assertIsNone(self.row())
        self.assertTrue(result["executor_validated"])
        self.assertEqual([path for path, _ in self.broker.calls], ["/catalog", "/validate"])


class ParityTests(V29Fixtures):
    def test_modes_fixture_accepts_relay_and_preserves_boolean_settings(self):
        for kind, factor in (("none", 1), ("relay", 2), ("relay", 4)):
            settings = {"enabled": {"4096": True}, "nodes": {"4096": {"delicate_skin": False}}}
            request = {"prompt": "A vase", "width": 512, "height": 512, "upscaler": kind, "settings": settings}
            if kind == "relay":
                request["relay_scale"] = factor
            graph = build(normalize(request, [], RELAY_CATALOG), [], JOB)
            case = {"mode": "text", "images": 0, "upscaler": kind, "relay_scale": factor,
                    "settings": json.dumps(settings), "graph": graph}
            self.assertTrue(compare_case(case)["equal"])
            graph["4096"]["inputs"]["delicate_skin"] = 0
            self.assertEqual(compare_case(case)["differing_nodes"], ["4096"])

    def test_panel_json_formatting_is_not_a_boolean_setting_difference(self):
        a = {"4071": {"class_type": "LCSaveImage", "inputs": {}},
             "panel": {"class_type": "LCControlPanel", "inputs": {"rows": '[{"value":true,"cast":"BOOLEAN"}]'}}}
        b = copy.deepcopy(a)
        b["panel"]["inputs"]["rows"] = '[{ "cast": "BOOLEAN", "value": true }]'
        self.assertEqual(differing_nodes(a, b), [])
        b["panel"]["inputs"]["rows"] = '[{"value":1,"cast":"BOOLEAN"}]'
        self.assertEqual(differing_nodes(a, b), ["panel"])

    def test_prompt_lookup_accepts_v29_and_legacy_without_translating_graphs(self):
        for key in ("4105", "1302"):
            self.assertEqual(fixture_prompt({key: {"inputs": {"text": "A neutral ceramic vase"}}}), "A neutral ceramic vase")
        for graph in ({}, {"4105": {"inputs": {"text": ["another-node", 0]}}}):
            with self.assertRaisesRegex(ValueError, "literal prompt"):
                fixture_prompt(graph)

    def test_real_v29_graph_comparison_still_detects_pixel_affecting_deltas(self):
        request = {"prompt": "A neutral ceramic vase", "negative_prompt": "blur", "width": 512,
                   "height": 512, "seed": 42, "preset": "website"}
        graph = build(normalize(request, [], CATALOG), [], JOB)
        with tempfile.TemporaryDirectory(dir=ROOT) as directory:
            path = ROOT / directory / "synthetic-parity.json"
            path.write_text(json.dumps(graph), encoding="utf-8")
            with redirect_stdout(io.StringIO()) as output:
                compare(path)
            self.assertTrue(json.loads(output.getvalue())["pixel_graphs_equal"])
            graph["3927"]["inputs"]["sigma_curve_presets"] = "base"
            path.write_text(json.dumps(graph), encoding="utf-8")
            with self.assertRaisesRegex(AssertionError, "3927"):
                compare(path)


if __name__ == "__main__":
    unittest.main()
