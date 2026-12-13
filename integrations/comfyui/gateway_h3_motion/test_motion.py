import os
from pathlib import Path
import sys
import unittest

import numpy as np
import torch

from motion import masked_depth, replace_qwen_video, split_reference, wholebody_frames


COMFY_ROOT = os.getenv("COMFYUI_H3_TEST_ROOT")


class MotionControlTests(unittest.TestCase):
    def test_wholebody_keeps_missing_frames_and_reorders_hands(self):
        calls = []

        def estimator(image, boxes):
            calls.append(boxes)
            return np.arange(266, dtype=np.float32).reshape((1, 133, 2)), np.ones((1, 133), dtype=np.float32)

        image = torch.zeros((2, 12, 16, 3))
        points, scores, height, width = wholebody_frames(estimator, image, [[], [{"x": 1, "y": 2, "width": 8, "height": 9}]])
        self.assertEqual((height, width), (12, 16))
        self.assertEqual(calls, [[[1, 2, 9, 11]]])
        self.assertEqual(points[0].shape, (0, 133, 2))
        self.assertEqual(scores[0].shape, (0, 133))
        self.assertEqual((points[1][0, 91, 0], points[1][0, 112, 0]), (224, 182))

    def test_masked_depth_preserves_timeline(self):
        depth = torch.ones((2, 4, 4, 3))
        mask = torch.zeros((2, 2, 2))
        mask[1, 0, 0] = 1
        result = masked_depth(depth, mask)
        self.assertEqual(result.shape, depth.shape)
        self.assertEqual(result[0].count_nonzero().item(), 0)
        self.assertEqual(result[1, 0, 0, 0].item(), 1)
        self.assertEqual(result[1, -1, -1, 0].item(), 0)
        with self.assertRaises(ValueError):
            masked_depth(depth, mask[:1])

    def test_split_reference_preserves_background_and_samples_qwen_timestamps(self):
        video = torch.full((24, 2, 2, 3), 0.25)
        mask = torch.zeros((24, 2, 2))
        mask[:, 0, 0] = 1
        vae, qwen = split_reference(video, mask)
        self.assertEqual(vae[0, 0, 0, 0].item(), 0.75)
        self.assertEqual(qwen[0, 0, 0, 0].item(), 1)
        self.assertTrue(torch.equal(vae[:, 1], video[:, 1]))
        self.assertTrue(torch.equal(qwen[:, 1], video[:, 1]))
        image = {"type": "image", "data": video[:1]}
        native = {"type": "video", "data": vae[:2], "timestamps": [0, 0.5]}
        alternate = torch.arange(24)[:, None, None, None].expand_as(qwen)
        items = replace_qwen_video([image, native], alternate, lambda data, _shape: data)
        self.assertIs(items[0], image)
        self.assertEqual(items[1]["timestamps"], [0, 0.5])
        self.assertEqual(items[1]["data"][:, 0, 0, 0].tolist(), [0, 12])
        with self.assertRaises(ValueError):
            replace_qwen_video([native], alternate[:5], lambda data, _shape: data)

    @unittest.skipUnless(COMFY_ROOT, "set COMFYUI_H3_TEST_ROOT for the native API contract test")
    def test_native_h3_split_reference_contract(self):
        sys.path[:0] = [COMFY_ROOT, str(Path(__file__).resolve().parent.parent)]
        original_args = sys.argv[:]
        try:
            sys.argv[:] = [sys.argv[0], "--cpu", "--disable-all-custom-nodes"]
            import comfy.options

            comfy.options.enable_args_parsing()
            from comfy_extras.nodes_minimax_h3 import MiniMaxH3ReferenceToVideo
            from gateway_h3_motion import QwenMotionVideo, SplitReference
        finally:
            sys.argv[:] = original_args
            del sys.path[:2]

        class RecordingClip:
            def tokenize(self, text, *, minimax_ref_items):
                self.items = minimax_ref_items
                return text

            def encode_from_tokens_scheduled(self, tokens):
                return [[torch.zeros(1), {}]]

        class RecordingVAE:
            def __init__(self):
                self.batches = []

            def encode(self, image):
                self.batches.append(image)
                return torch.zeros(1, 4, 1, image.shape[1] // 16, image.shape[2] // 16)

        video = torch.full((22, 64, 64, 3), 0.25)
        mask = torch.zeros((22, 64, 64))
        mask[:, :32, :32] = 1
        vae_video, qwen_video = SplitReference().split(video, mask)
        clip, vae = RecordingClip(), RecordingVAE()
        wrapped, = QwenMotionVideo().wrap(clip, qwen_video)
        MiniMaxH3ReferenceToVideo.execute(
            wrapped, "Sample", 64, 64, 22, vae=vae,
            ref_images={"ref_image_1": video[:1]}, ref_videos={"ref_video_1": vae_video},
        )
        self.assertEqual(len(vae.batches), 2)
        self.assertEqual(vae.batches[1].shape[0], 22)
        self.assertEqual(clip.items[0]["type"], "image")
        self.assertEqual(clip.items[1]["timestamps"], [0, 0.5])
        for pixels, level in (
            (vae.batches[1][:, 5, 5], 0.75),
            (vae.batches[1][:, -5, -5], 0.25),
            (clip.items[1]["data"][:, 5, 5], 1),
            (clip.items[1]["data"][:, -5, -5], 0.25),
        ):
            torch.testing.assert_close(pixels, torch.full_like(pixels, level), rtol=0, atol=0.005)


if __name__ == "__main__":
    unittest.main()
