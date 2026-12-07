import json
import struct
import unittest
from pathlib import Path

from builder import normalize, build
from resolution import resolve, preview, MAX_PIXELS, MEGAPIXEL_PIXELS, documentation
from test_service import CATALOG, IMAGE, JOB, UPLOAD, V29Fixtures
import test_service
from workflow import report


class ResolutionTests(V29Fixtures):
    def test_megapixels_and_ratios_match_the_website_go_calculator(self):
        fixtures = json.loads((Path(__file__).parent / "resolution-cases.json").read_text())
        self.assertEqual(fixtures["maximum_pixels"], MAX_PIXELS)
        self.assertEqual(fixtures["megapixel_pixels"], MEGAPIXEL_PIXELS)
        self.assertEqual(len(fixtures["cases"]), 24)
        for case in fixtures["cases"]:
            with self.subTest(case=case):
                size = resolve({"megapixels": case["megapixels"], "aspect_ratio": case["aspect_ratio"]}, [])
                self.assertEqual((size["base"]["width"], size["base"]["height"]), (case["width"], case["height"]))
                p = normalize({"prompt": "A ceramic vase", "megapixels": case["megapixels"], "aspect_ratio": case["aspect_ratio"]}, [], CATALOG)
                graph = build(p, [], JOB)
                self.assertEqual(graph["3481"]["inputs"]["custom_width"], case["width"])
                self.assertEqual(graph["3481"]["inputs"]["custom_height"], case["height"])

    def test_default_is_website_portrait_and_reference_shape_is_preserved(self):
        default = resolve({}, [])
        self.assertEqual(default["aspect_ratio"], "3:4")
        source = resolve({}, [IMAGE])
        self.assertEqual(source["mode"], "source")
        self.assertEqual(source["base"], default["base"])
        landscape = resolve({"aspect_ratio": "16:9"}, [IMAGE])
        self.assertFalse(landscape["match_source"])
        self.assertGreater(landscape["base"]["width"], landscape["base"]["height"])
        self.assertEqual(resolve({"match_source": False}, [IMAGE])["aspect_ratio"], "3:4")
        self.assertEqual(resolve({"aspect_ratio": "1.5:1"}, [])["aspect_ratio"], "3:2")

    def test_exact_pixels_are_preserved_and_upscale_is_not_megapixels(self):
        for selection, upscale in (({}, 1), ({"upscaler": "relay"}, 2), ({"upscaler": "relay", "relay_scale": 4}, 4)):
            result = preview({"width": 1024, "height": 1536, **selection}, [])
            self.assertEqual(result["base"]["megapixels"], 1.5)
            self.assertEqual(result["expected_output"]["width"], 1024 * upscale)
            self.assertEqual(result["expected_output"]["height"], 1536 * upscale)
            self.assertEqual(result["expected_output"]["megapixels"], 1.5 * upscale**2)
            self.assertFalse(result["gpu_acquired"])

    def test_conflicting_invalid_and_oversized_requests_are_not_silently_corrected(self):
        for request in ({"aspect_ratio": "source"}, {"aspect_ratio": "custom"}, {"aspect_ratio": "16:9", "match_source": True},
                        {"aspect_ratio": "source", "match_source": False}, {"width": 1024}, {"width": 1080, "height": 1920},
                        {"width": 2048, "height": 2208}, {"width": 512, "height": 512, "megapixels": 1.9},
                        {"width": 512, "height": 512, "aspect_ratio": "1:1"}, {"width": 512, "height": 512, "match_source": True},
                        {"megapixels": float("nan")}, {"megapixels": True}, {"megapixels": "1,9"}, {"megapixels": 4.28},
                        {"aspect_ratio": "1:0"}, {"aspect_ratio": "-1:2"}, {"aspect_ratio": "nan:1"}, {"aspect_ratio": "1:100"},
                        {"aspect_ratio": []}, {"aspect_ratio": None}, {"match_source": "false"}, {"megapixels": .25, "aspect_ratio": "16:1"}):
            with self.subTest(request=request), self.assertRaises(ValueError):
                resolve(request, [])
        for value in (0, 4, True, 1.5):
            with self.subTest(upscale=value), self.assertRaises(ValueError):
                preview({"upscale": value}, [])

    def test_explicit_upscalers_check_factors_and_final_pixel_budget(self):
        for kind, factor in (("none", 1), ("relay", 2), ("relay", 4)):
            scale = {"relay_scale" if kind == "relay" else "upscale": factor}
            result = preview({"width": 512, "height": 512, "upscaler": kind, **scale}, [])
            self.assertEqual(result["expected_output"]["width"], 512 * factor)
            self.assertEqual(result["upscaler"], kind)
        for request in ({"upscaler": "relay", "relay_scale": 3}, {"upscaler": "none", "upscale": 2},
                        {"upscaler": "vosr", "upscale": 4}, {"upscaler": "relay", "relay_detail": float("nan")},
                        {"upscaler": "relay", "relay_scale": 4, "width": 2048, "height": 2048},
                        {"upscaler": "relay", "relay_scale": 4, "width": 4096, "height": 256},
                        {"upscaler": "relay", "upscale": 2}, {"relay_scale": 2}):
            with self.subTest(request=request), self.assertRaises(ValueError):
                preview(request, [])

    def test_plan_honors_disabled_upscale_and_does_not_guess_after_cropping(self):
        for changes, factor in (({}, 1), ({"upscale": 1}, 1), ({"settings": {"enabled": {"4046": False}}}, 1)):
            p = normalize({"prompt": "A vase", "aspect_ratio": "9:16", "megapixels": 1.9, **changes}, [], CATALOG)
            result = report(p, build(p, [], JOB))
            self.assertEqual(result["expected_output"]["width"], result["base"]["width"] * factor)
        p = normalize({"prompt": "A vase", "settings": {"enabled": {"3623": True}}}, [], CATALOG)
        result = report(p, build(p, [], JOB))
        self.assertIsNone(result["expected_output"])
        self.assertTrue(any("saved PNG" in warning for warning in result["warnings"]))
        self.assertEqual(documentation()["maximum_base_pixels"], MAX_PIXELS)


class ResolutionServiceTests(unittest.TestCase):
    setUp = test_service.ServiceTests.setUp
    row = test_service.ServiceTests.row

    def test_resolution_does_not_need_a_prompt_model_or_gpu_or_create_a_job(self):
        request = {"megapixels": 4.27, "aspect_ratio": "16:9", "upscale": 1}
        result = self.service.resolution(request)
        self.assertEqual(result["state"], "resolved")
        self.assertFalse(result["gpu_acquired"])
        self.assertGreater(result["base"]["width"] * result["base"]["height"], 4_270_000)
        self.assertIsNone(self.row())
        self.assertEqual(self.broker.calls, [])
        with self.service.db() as db:
            db.execute("INSERT INTO uploads VALUES(?,?)", (UPLOAD, json.dumps(IMAGE)))
        source = self.service.resolution({"images": [UPLOAD], "aspect_ratio": "source"})
        self.assertEqual(source["mode"], "source")
        self.assertEqual(self.broker.calls, [])
        with self.assertRaises(ValueError):
            self.service.resolution({"prompt": "not a size field"})

    def test_saved_output_reports_actual_png_size_and_original_request(self):
        self.document["request"] = {"prompt": "A vase", "megapixels": .5, "aspect_ratio": "9:16", "upscaler": "none"}
        self.service.create(self.document)
        directory = self.service.root / "outputs" / JOB
        directory.mkdir(parents=True)
        header = b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + b"IHDR" + struct.pack(">II", 1056, 1920)
        (directory / "0.png").write_bytes(header)
        self.service.update(JOB, state="completed", stage="settled", outputs=json.dumps([{"index": 0}]))
        result = self.service.get(JOB)
        self.assertEqual((result["outputs"][0]["width"], result["outputs"][0]["height"]), (1056, 1920))
        self.assertEqual(result["parameters"]["requested_size"], {"megapixels": .5, "aspect_ratio": "9:16"})
        self.assertEqual(result["outputs"][0]["megapixels"], round(1056 * 1920 / MEGAPIXEL_PIXELS, 6))


if __name__ == "__main__":
    unittest.main()
