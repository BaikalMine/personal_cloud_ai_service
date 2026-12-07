import sys
import json
import hashlib
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
import torch

ROOT = Path(__file__).resolve().parents[1]
EXPORT_SCHEMA = "--schema" in sys.argv
sys.path[:0] = [str(ROOT / "integrations/comfyui"), "C:/Work/ComfyUI"]
sys.argv = ["test", "--cpu"]
TEMP = ROOT / "artifacts/minimax-long-research-20261016/test-temp"
TEMP.mkdir(parents=True, exist_ok=True)
tempfile.tempdir = str(TEMP)

from gateway_minimax_long import GatewayMiniMaxH3LongReferenceSampler, MiniMaxH3LongReferenceSampler
from gateway_minimax_long.vendor import nodes, timeline
from gateway_minimax_long.vendor import seams


class LongVideoTests(unittest.TestCase):
    def test_output_schema(self):
        schema = GatewayMiniMaxH3LongReferenceSampler.define_schema()
        self.assertTrue(schema.is_output_node)
        self.assertEqual(schema.node_id, "MiniMaxH3LongReferenceSampler")

    def test_exact_delivered_windows(self):
        for parts in (2, 6, 20):
            for context in (22, 39):
                plan = timeline.plan_segments(parts * 360, context, False, 362)
                self.assertEqual(len(plan), parts)
                self.assertEqual(sum(item.output_frames for item in plan), parts * 360)
                self.assertTrue(all(item.output_frames == 360 for item in plan))
                self.assertTrue(all(item.context_frames == context for item in plan[1:]))

    def test_guide_ends_at_visible_boundary_not_hidden_padding(self):
        for index in (0, 1, 2):
            segment = timeline.plan_segments(1080, 39, False, 362)[index]
            images = torch.arange(segment.raw_frames, dtype=torch.float32).reshape(-1, 1, 1, 1).repeat(1, 1, 1, 3)
            audio = torch.arange(segment.raw_frames, dtype=torch.float32).reshape(1, 1, -1).repeat(1, 2, 1)
            tail, sound = seams.visible_tail(images, audio, segment, 39, 24)
            end = segment.context_frames + 360
            self.assertEqual(tail.shape[0], 39)
            self.assertEqual(tail[-1, 0, 0, 0].item(), end - 1)
            self.assertEqual(sound[0, 0, -1].item(), end - 1)
            self.assertLess(end - 1, segment.raw_frames - 1)

    def test_aligned_blend_preserves_count_and_rejects_wrong_shot(self):
        old = torch.full((6, 4, 4, 3), 0.2)
        guided = old + 0.02
        blended, used = seams.blend_video_tail(old, guided)
        self.assertTrue(used)
        self.assertEqual(blended.shape, old.shape)
        self.assertTrue(torch.equal(blended[0], old[0]))
        self.assertTrue(torch.equal(blended[-1], guided[-1]))
        result, used = seams.blend_video_tail(old, torch.ones_like(old))
        self.assertFalse(used)
        self.assertTrue(torch.equal(result, old))
        waveform = torch.full((2, 640), 0.2)
        sound = seams.blend_audio_tail(waveform, waveform + 0.01)
        self.assertEqual(sound.shape, waveform.shape)
        self.assertAlmostEqual(sound[0, -1].item(), 0.21, places=5)

    def test_cinema_guide_keeps_audio_without_pinning_old_camera(self):
        previous = {"samples": nodes.comfy.nested_tensor.NestedTensor([
            torch.zeros(1, 24, 12, 2, 2), torch.zeros(1, 32, 2, 65)])}
        conditioning = [(torch.zeros(1), {})]
        continuous = nodes._add_continuation_guide(conditioning, previous, 39)
        cinema = nodes._add_continuation_guide(conditioning, previous, 39, False)
        self.assertIn("latent", continuous[0][1]["minimax_keyframes"][-1])
        self.assertNotIn("latent", cinema[0][1]["minimax_keyframes"][-1])
        self.assertIn("audio_latent", cinema[0][1]["minimax_keyframes"][-1])
        prompt = seams.cinematic_prompt("subject_definitions:\nA potter.\nretention_analysis:\nN/A\ndetailed_description:\n[Shot 1] New camera view.", 2)
        self.assertIn("<Video 2>", prompt)
        self.assertIn("first delivered frame", prompt)

    def test_stitched_file_keeps_exact_video_and_audio_duration(self):
        import av
        from types import SimpleNamespace
        plan = timeline.plan_segments(720, 39, False, 362)
        for mode in ("continuous", "cinematic"):
            with tempfile.TemporaryDirectory() as directory:
                master = Path(directory) / "master.mp4"

                def decode(vae, audio_vae, latent, raw_frames):
                    images = torch.full((raw_frames, 32, 32, 3), 0.2 if raw_frames == 362 else 0.22)
                    sound = torch.zeros(1, 2, round(raw_frames / 24 * 32000))
                    return images, {"waveform": sound, "sample_rate": 32000}

                used = []

                def blend(old, guided):
                    result, matched = seams.blend_video_tail(old, guided)
                    used.append(matched)
                    return result, matched

                with patch.object(nodes, "_load_segment", return_value=({}, {})), patch.object(nodes, "_decode_segment", side_effect=decode), patch.object(nodes, "blend_video_tail", side_effect=blend):
                    nodes._write_master(master, [Path("one"), Path("two")], plan, None, SimpleNamespace(audio_sample_rate_output=32000), 32, 32, 19, mode)
                self.assertEqual(used, [True], "Matching lead-in must align in both continuous and cinematic modes")
                with av.open(master) as result:
                    self.assertAlmostEqual(result.duration / av.time_base, 30.0, places=2)
                    self.assertEqual(sum(1 for _ in result.decode(video=0)), 720)

    def test_local_timeline_does_not_replay_first_action(self):
        prompt = "[Shot 1] Lift a blue cup.\n[Shot 2] At 00:15.000, Place the lifted cup down.\n[Global Instructions]\nSame adult potter, navy jacket, static camera."
        local = timeline.slice_prompt(prompt, 15, 30, 39 / 24, 1, 2, 30)
        self.assertNotIn("Lift a blue cup", local)
        self.assertIn("Place the lifted cup down", local)
        self.assertIn("Same adult potter", local)
        self.assertIn("without repeating", local)

    def test_master_encodes_rec709_pixels_and_metadata_across_parts(self):
        import av
        from av.video.reformatter import ColorPrimaries, ColorRange, Colorspace, ColorTrc
        from types import SimpleNamespace

        colors = [(248, 28, 32), (32, 220, 80), (28, 44, 228), (128, 128, 128)]
        frame = torch.empty((32, 64, 3))
        for index, color in enumerate(colors):
            frame[:, index * 16:(index + 1) * 16] = torch.tensor(color) / 255

        def decode(vae, audio_vae, latent, raw_frames):
            audio = torch.zeros(1, 2, round(raw_frames / 24 * 32000))
            return frame.expand(raw_frames, -1, -1, -1), {"waveform": audio, "sample_rate": 32000}

        with tempfile.TemporaryDirectory() as directory:
            master = Path(directory) / "colors.mp4"
            plan = timeline.plan_segments(720, 39, False, 362)
            with patch.object(nodes, "_load_segment", return_value=({}, {})), patch.object(nodes, "_decode_segment", side_effect=decode):
                nodes._write_master(master, [Path("one"), Path("two")], plan, None,
                                    SimpleNamespace(audio_sample_rate_output=32000), 64, 32, 19, "continuous")
            with av.open(master) as result:
                stream = result.streams.video[0]
                codec = stream.codec_context
                self.assertEqual((codec.colorspace, codec.color_range, codec.color_primaries, codec.color_trc),
                                 (Colorspace.ITU709, ColorRange.MPEG, ColorPrimaries.BT709, ColorTrc.BT709))
                for index, decoded in enumerate(result.decode(stream)):
                    if index not in (0, 359, 360, 719):
                        continue
                    luma = bytes(decoded.planes[0])
                    line_size = decoded.planes[0].line_size
                    for patch_index, (red, green, blue) in enumerate(colors):
                        measured = luma[16 * line_size + patch_index * 16 + 8]
                        expected = 16 + 219 * (0.2126 * red + 0.7152 * green + 0.0722 * blue) / 255
                        self.assertLessEqual(abs(measured - expected), 3, (index, patch_index))

    def test_reject_unowned_or_unbounded_input(self):
        for change in ({"cache_name": "../elsewhere"}, {"length": 719}, {"length": 7560}, {"resume": True}):
            kwargs = dict(cache_name="gateway-minimax-long/" + "a" * 24, length=720, width=256, height=352)
            kwargs.update(change)
            with self.assertRaises(ValueError):
                GatewayMiniMaxH3LongReferenceSampler.execute(**kwargs)

    def test_clean_temporary_data_on_success_and_cancel(self):
        for cancelled in (False, True):
            with tempfile.TemporaryDirectory() as directory:
                project = Path(directory) / "gateway-minimax-long" / ("a" * 24)

                def execute(**kwargs):
                    (project / "latents").mkdir(parents=True)
                    (project / "prompts").mkdir()
                    (project / "latents/segment_0000.safetensors").write_bytes(b"test")
                    (project / "prompts/segment_0000.txt").write_text("own fixture")
                    (project / "manifest.json").write_text("{}")
                    if cancelled:
                        raise RuntimeError("cancelled")
                    (project / "master.mp4").write_bytes(b"test")
                    return "result"

                with patch.object(nodes.folder_paths, "get_output_directory", return_value=directory), patch.object(MiniMaxH3LongReferenceSampler, "execute", side_effect=execute):
                    kwargs = dict(cache_name="gateway-minimax-long/" + "a" * 24, length=720, width=256, height=352)
                    if cancelled:
                        with self.assertRaisesRegex(RuntimeError, "cancelled"):
                            GatewayMiniMaxH3LongReferenceSampler.execute(**kwargs)
                        self.assertFalse(project.exists())
                    else:
                        self.assertEqual(GatewayMiniMaxH3LongReferenceSampler.execute(**kwargs), "result")
                        self.assertEqual([path.name for path in project.iterdir()], ["master.mp4"])

    def test_encoding_is_interruptible_and_does_not_publish_partial_mp4(self):
        with tempfile.TemporaryDirectory() as directory:
            master = Path(directory) / "master.mp4"
            plan = timeline.plan_segments(720, 39, False, 362)
            with patch.object(nodes.comfy.model_management, "throw_exception_if_processing_interrupted", side_effect=RuntimeError("cancelled")):
                with self.assertRaisesRegex(RuntimeError, "cancelled"):
                    nodes._write_master(master, [Path("unused")] * 2, plan, None, None, 256, 352, 19)
            self.assertFalse(master.exists())
            self.assertFalse(list(Path(directory).glob("*.mp4")))


if __name__ == "__main__":
    if EXPORT_SCHEMA:
        node = GatewayMiniMaxH3LongReferenceSampler.GET_NODE_INFO_V1()
        fingerprint = hashlib.sha256(json.dumps(node, sort_keys=True).encode()).hexdigest()
        print(json.dumps({"schema_version": 1, "family": "minimax-long", "source_fingerprint": fingerprint,
                          "nodes": {"MiniMaxH3LongReferenceSampler": node}}))
    else:
        unittest.main(argv=["test"])
