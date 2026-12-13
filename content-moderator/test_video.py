from io import BytesIO
import sys
import unittest
from unittest.mock import patch

import av
import numpy as np

from policy import decision
from worker import classify_video


def fixture(colors):
    output = BytesIO()
    with av.open(output, mode="w", format="mp4") as container:
        stream = container.add_stream("libx264", rate=2)
        stream.width = stream.height = 64
        stream.pix_fmt = "yuv420p"
        for color in colors:
            pixels = np.zeros((64, 64, 3), dtype=np.uint8)
            pixels[:, :] = color
            frame = av.VideoFrame.from_ndarray(pixels, format="rgb24")
            for packet in stream.encode(frame):
                container.mux(packet)
        for packet in stream.encode():
            container.mux(packet)
    return output.getvalue()


class VideoTests(unittest.TestCase):
    def test_later_frames_and_tail_are_checked(self):
        seen = []
        def classify(image, crops):
            self.assertFalse(crops)
            red, green, _ = image.getpixel((32, 32))
            seen.append(red > green)
            return decision(0.8 if red > green else 0, [])
        # Last red frame at 2.5s is not on the one-second sample grid.
        payload = fixture([(0, 200, 0)] * 5 + [(200, 0, 0)])
        with patch.object(sys, "argv", ["worker.py", "video/mp4"]):
            result = classify_video(payload, classify)
        self.assertTrue(result["sensitive"])
        self.assertEqual(seen, [False, False, False, True])
        self.assertEqual(result["sampled_frames"], 4)

    def test_safe_video_is_fully_traversed(self):
        with patch.object(sys, "argv", ["worker.py", "video/mp4"]):
            result = classify_video(fixture([(0, 200, 0)] * 8), lambda image, crops: decision(0, []))
        self.assertFalse(result["sensitive"])
        self.assertEqual(result["sampled_frames"], 5)


if __name__ == '__main__':
    unittest.main()
