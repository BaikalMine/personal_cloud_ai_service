import runpy
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import numpy as np


MEASURE = runpy.run_path(str(Path(__file__).with_name("measure-h3-motion.py")))


class MotionMeasurementTest(unittest.TestCase):
    def test_padded_video_rows_are_packed_before_pose_detection(self):
        pixels = np.arange(2 * 8 * 3, dtype=np.uint8).reshape(2, 8, 3)[:, :5]
        self.assertFalse(pixels.flags.c_contiguous)
        decoded = MagicMock()
        decoded.time, decoded.width, decoded.height = 0, 5, 2
        decoded.to_ndarray.return_value = pixels
        stream = SimpleNamespace(width=5, height=2, average_rate=1)
        media = MagicMock()
        media.__enter__.return_value.streams.video = [stream]
        media.__enter__.return_value.decode.return_value = [decoded]
        tracker = MagicMock()
        detect = tracker.__enter__.return_value.detect_for_video
        detect.return_value.pose_landmarks = []
        with (
            patch.object(MEASURE["av"], "open", return_value=media),
            patch.object(MEASURE["mp"].tasks.vision.PoseLandmarker, "create_from_options", return_value=tracker),
        ):
            MEASURE["extract"]("clip", "model", 1, 1)
        image = detect.call_args.args[0].numpy_view()
        np.testing.assert_array_equal(image, pixels)

    def test_timing_not_hidden_by_poor_foot_coverage(self):
        src = np.random.default_rng(42).normal(size=(60, len(MEASURE["EDGES"])))
        src[:46, MEASURE["BODY_SEGMENTS"]:] = np.nan
        exact = MEASURE["compare"](src, src, 12)
        self.assertEqual(exact["speed_correlation_same_time"], 1)
        self.assertEqual(exact["arms"]["median_angle_error_deg"], 0)
        self.assertIsNone(exact["feet"]["median_angle_error_deg"])
        delayed = np.full_like(src, np.nan)
        delayed[3:] = src[:-3]
        self.assertEqual(MEASURE["compare"](src, delayed, 12)["best_speed_offset_ms"], 250)

    def test_scene_similarity_has_shifted_control_and_missing_coverage(self):
        frames = np.random.default_rng(59).random((60, 16, 9), dtype=np.float32)
        report = MEASURE["scene_similarity"](frames, frames, 12)
        self.assertEqual(report["median_ssim_same_time"], 1)
        self.assertLess(report["median_ssim_plus_1s_control"], .3)
        empty = MEASURE["scene_similarity"](frames, [None] * len(frames), 12)
        self.assertIsNone(empty["median_ssim_same_time"])

    def test_per_region_timing_distinguishes_wrong_direction_and_frozen_legs(self):
        rng = np.random.default_rng(73)
        src = np.cumsum(rng.uniform(0.1, 0.4, size=(60, len(MEASURE["EDGES"]))), axis=0)
        dst = src.copy()
        dst[:, :4] *= -1
        dst[:, 4:8] = 0
        timing = MEASURE["compare"](src, dst, 12)["timing_by_region"]
        self.assertEqual(timing["arms"]["speed_correlation_same_time"], 1)
        self.assertEqual(timing["arms"]["active_motion_coverage_pct"], 100)
        self.assertEqual(timing["arms"]["direction_agreement_pct"], 0)
        self.assertEqual(timing["legs"]["active_motion_coverage_pct"], 0)
        self.assertIsNone(timing["legs"]["direction_agreement_pct"])
        self.assertIsNone(timing["legs"]["speed_correlation_same_time"])
        self.assertEqual(timing["torso"]["direction_agreement_pct"], 100)

    def test_timeline_localizes_pose_error_without_claiming_an_occluded_result(self):
        src = np.zeros((30, len(MEASURE["EDGES"])))
        dst = src.copy()
        dst[12:24, :4] = np.pi / 2
        dst[12:24, 4:8] = np.nan
        result = MEASURE["timeline"](src, dst, 12, 1)
        self.assertEqual([(w["from_s"], w["to_s"]) for w in result], [(0, 1), (1, 2), (2, 2.5)])
        self.assertEqual([w["arms"]["median_angle_error_deg"] for w in result], [0, 90, 0])
        self.assertEqual(result[1]["legs"], {"matched_segments_pct": 0, "median_angle_error_deg": None})

    def test_continuity_compares_the_actual_join_to_nearby_changes(self):
        frames = []
        for index in range(60):
            pixels = np.full((4, 4), index + (40 if index >= 30 else 0), dtype=np.uint8)
            frames.append(SimpleNamespace(to_ndarray=lambda format, image=pixels: image))
        with patch.object(MEASURE["av"], "open") as opener:
            video = opener.return_value.__enter__.return_value
            video.streams.video = [SimpleNamespace(average_rate=24)]
            video.decode.return_value = frames
            [transition] = MEASURE["continuity_report"]("clip", [30], 6)
        self.assertEqual(transition["seconds"], 1.25)
        self.assertEqual(transition["boundary_delta"], 41)
        self.assertEqual(transition["neighbor_median"], 1)
        self.assertEqual(transition["peak_ratio"], 41)


if __name__ == "__main__":
    unittest.main()
