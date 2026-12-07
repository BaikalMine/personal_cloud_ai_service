import importlib.util
import unittest
from pathlib import Path


def load_comparer():
    spec = importlib.util.spec_from_file_location("pose_tracks", Path(__file__).with_name("compare-h3-pose-tracks.py"))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


COMPARE = load_comparer().compare


class PoseComparisonTests(unittest.TestCase):
    def setUp(self):
        points = [0] * 54
        points[9:12] = (50, 75, .9)  # Right elbow in OpenPose.
        maxine_points, scores = [[0, 0] for _ in range(77)], [0] * 77
        maxine_points[41], scores[41] = [100, 150], .8
        self.sd = {2: {"canvas_width": 200, "canvas_height": 400, "people": [{"pose_keypoints_2d": points}]}}
        self.maxine = {2: {"detections": [{"tracking_id": 1, "keypoints_2d": maxine_points,
                                           "keypoints_confidence": scores}]}}

    def test_normalizes_pixels_and_does_not_count_missing_joints(self):
        result = COMPARE(self.sd, self.maxine, 400, 800, .51, .6)
        self.assertEqual(result["joints"]["right_elbow"],
                         {"sdpose": 1, "maxine": 1, "paired": 1, "median_distance_pct_height": 0.0})
        self.assertEqual(result["joints"]["left_elbow"]["paired"], 0)

    def test_does_not_silently_realign_frames(self):
        with self.assertRaisesRegex(ValueError, "committed output"):
            COMPARE(self.sd, {3: self.maxine[2]}, 400, 800, .51, .6)

    def test_rejects_implicit_track_switch(self):
        self.maxine[3] = {"detections": [{"tracking_id": 33}]}
        with self.assertRaisesRegex(ValueError, "single stable"):
            COMPARE(self.sd, self.maxine, 400, 800, .51, .6)
        self.assertEqual(COMPARE(self.sd, self.maxine, 400, 800, .51, .6, 1)["maxine_track_id"], 1)
