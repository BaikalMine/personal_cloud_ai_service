"""Real cascade smoke test using only drawn shapes (no photos or downloaded data)."""
import json
from pathlib import Path
import subprocess
import sys
import unittest

try:
    import cv2
    import numpy as np
except ImportError:
    cv2 = None


@unittest.skipUnless(cv2, "requires local OpenCV and its frontal face cascade")
class LocalCascadeTest(unittest.TestCase):
    def test_counts(self):
        face = np.full((240, 240), 190, np.uint8)
        cv2.ellipse(face, (120, 120), (63, 86), 0, 0, 360, 225, -1)
        for x in (95, 145):
            cv2.ellipse(face, (x, 85), (6, 6), 0, 0, 360, 85, -1)
            cv2.circle(face, (x, 85), 3, 40, -1)
            cv2.line(face, (x-6, 72), (x+6, 70), 100, 3)
        cv2.line(face, (121, 91), (114, 138), 160, 2)
        cv2.line(face, (114, 138), (127, 138), 110, 2)
        cv2.ellipse(face, (120, 148), (21, 12), 0, 10, 170, 80, 3)
        script = Path(__file__).resolve().parents[1] / "lora_dataset_face.py"
        for count, pixels in enumerate((np.zeros_like(face), face, np.hstack((face, face)))):
            with self.subTest(count=count):
                h, w = pixels.shape
                result = subprocess.run([sys.executable, "-I", "-B", str(script), str(w), str(h)],
                                        input=pixels.tobytes(), capture_output=True, check=True, timeout=5)
                self.assertEqual(json.loads(result.stdout)["count"], count)


if __name__ == "__main__":
    unittest.main()
