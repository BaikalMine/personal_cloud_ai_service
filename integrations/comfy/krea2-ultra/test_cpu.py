import importlib.util
import json
import sys
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, "C:/Work/ComfyUI")
sys.argv = [sys.argv[0], "--cpu"]
spec = importlib.util.spec_from_file_location("gateway_krea_ultra_test", ROOT / "__init__.py",
                                           submodule_search_locations=[str(ROOT)])
addon = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = addon
spec.loader.exec_module(addon)
import torch
from comfy.model_sampling import ModelSamplingFlux


class Model:
    def __init__(self):
        self.model = SimpleNamespace(model_config=SimpleNamespace())
        self.sampling = ModelSamplingFlux()

    def get_model_object(self, name):
        assert name == "model_sampling"
        return self.sampling


class UltraTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.sigmas, cls.detail, cls.boost = addon._sampling_classes()

    def args(self):
        return dict(model=Model(), positive=[], negative=[], latent_image={"samples": torch.zeros(1, 16, 16, 16)},
                    seed=424242, steps=10, step_swap=6, cfg_high=2, cfg_low=1, detail_amount=0.34,
                    sampler_name="euler", scheduler="simple", speed_boost=False, grow_at_step=4)

    def test_real_schedule_and_low_pass_handoff(self):
        calls = []

        def sample(noise, guider, sampler, sigmas, latent):
            self.assertTrue(torch.isfinite(sigmas).all())
            self.assertTrue(torch.all(sigmas[:-1] >= sigmas[1:]))
            result = {**latent, "samples": latent["samples"] + 1}
            calls.append((noise, sigmas.clone(), latent, result))
            return (result, result)

        with patch.object(addon.CFGGuider, "get_guider", return_value=(object(),)), \
             patch.object(addon.SamplerCustomAdvanced, "sample", side_effect=sample):
            result = addon.GatewayKreaUltraSampler().sample(**self.args())[0]
        self.assertEqual(len(calls), 2)
        self.assertIs(calls[1][2], calls[0][3])
        self.assertEqual(float(calls[0][1][-1]), float(calls[1][1][0]))
        self.assertEqual(float(calls[1][1][-1]), 0)
        self.assertEqual(calls[1][0].__class__.__name__, "Noise_EmptyNoise")
        self.assertTrue(torch.equal(result["samples"], torch.full((1, 16, 16, 16), 2.0)))

    def test_speed_boost_is_opt_in_and_only_wraps_high_pass(self):
        args = self.args()
        sentinel = object()
        calls = []
        with patch.object(self.boost, "go", return_value=(sentinel,)) as boost, \
             patch.object(addon.CFGGuider, "get_guider", return_value=(object(),)), \
             patch.object(addon.SamplerCustomAdvanced, "sample", side_effect=lambda n, g, s, sig, lat: (calls.append(s) or lat, lat)):
            addon.GatewayKreaUltraSampler().sample(**args)
            boost.assert_not_called()
            calls.clear()
            args["speed_boost"] = True
            addon.GatewayKreaUltraSampler().sample(**args)
            boost.assert_called_once()
            self.assertIs(calls[0], sentinel)
            self.assertIsNot(calls[1], sentinel)

    def test_invalid_split_rejected_before_sampling(self):
        args = self.args()
        args["step_swap"] = 10
        with self.assertRaisesRegex(ValueError, "step_swap"):
            addon.GatewayKreaUltraSampler().sample(**args)
        args["step_swap"] = 4
        args["speed_boost"] = True
        with self.assertRaisesRegex(ValueError, "grow_at_step"):
            addon.GatewayKreaUltraSampler().sample(**args)

    def test_schema_has_exactly_the_gateway_inputs(self):
        self.assertEqual(set(self.args()), set(addon.GatewayKreaUltraSampler.INPUT_TYPES()["required"]))
        self.assertEqual(set(addon.NODE_CLASS_MAPPINGS), {"GatewayKreaUltraSampler"})

    def test_full_pack_registry_is_used_without_loading_vendor_twice(self):
        import nodes
        registry = {name: object() for name in ("LCSigmas", "LCDetailDaemon", "LCSpeedBoost")}
        with patch.dict(nodes.NODE_CLASS_MAPPINGS, registry):
            self.assertEqual(addon._sampling_classes(), tuple(registry.values()))


if __name__ == "__main__":
    result = unittest.TextTestRunner(verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(UltraTests))
    if result.wasSuccessful():
        schema = {"input": addon.GatewayKreaUltraSampler.INPUT_TYPES(), "output": ["LATENT"]}
        (ROOT / "cpu-schema.json").write_text(json.dumps(schema), encoding="utf-8")
        fixture = {"schema_version": 1, "family": "krea2-ultra", "captured_at": "2026-10-13T00:00:00Z",
                   "source_fingerprint": "3ffa2d3c752892f95b2b586bccdf9fa8dd6ffe16d7a0809d7991bd075512c018",
                   "nodes": {"GatewayKreaUltraSampler": schema}}
        (ROOT.parents[2] / "internal/gateway/testdata/object_info/krea2-ultra.json").write_text(json.dumps(fixture, indent=2), encoding="utf-8")
    raise SystemExit(0 if result.wasSuccessful() else 1)
