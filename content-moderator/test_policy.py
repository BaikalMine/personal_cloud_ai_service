import unittest

from policy import classifier_confidence, decision


class PolicyTests(unittest.TestCase):
    def test_local_detection_overrides_low_global_score(self):
        result = decision(0.001, [{"class": "FEMALE_BREAST_EXPOSED", "score": 0.7}])
        self.assertTrue(result["sensitive"])
        self.assertEqual(result["nsfw_score"], 0.001)

    def test_body_parts_and_covered_clothes_are_not_automatic_nudity(self):
        for label in ["FACE_FEMALE", "FACE_MALE", "BELLY_EXPOSED", "FEET_EXPOSED", "MALE_BREAST_EXPOSED", "FEMALE_BREAST_COVERED"]:
            with self.subTest(label=label):
                self.assertFalse(decision(0.001, [{"class": label, "score": 0.99}])["sensitive"])

    def test_context_classifier_still_protects(self):
        self.assertTrue(decision(0.025, [])["sensitive"])
        self.assertFalse(decision(0.0249, [])["sensitive"])

    def test_detector_boundary(self):
        for value, expected in [(0.349, False), (0.35, True)]:
            self.assertEqual(decision(0, [{"class": "BUTTOCKS_EXPOSED", "score": value}])["sensitive"], expected)

    def test_invalid_scores_do_not_become_safe(self):
        for value in [None, True, "0", -0.1, 1.1, float("nan"), float("inf")]:
            with self.assertRaises(ValueError):
                decision(value, [])

    def test_missing_predictions_fail_closed(self):
        for predictions in [[], [[]], [[{"label": "normal", "score": 1}]]]:
            with self.assertRaises(ValueError):
                classifier_confidence(predictions)

    def test_maximum_over_views(self):
        self.assertEqual(classifier_confidence([[{"label": "nsfw", "score": 0.1}], [{"label": "nsfw", "score": 0.6}]]), 0.6)


if __name__ == '__main__':
    unittest.main()
