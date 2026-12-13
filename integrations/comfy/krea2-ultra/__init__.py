import comfy.samplers
from comfy_extras.nodes_custom_sampler import CFGGuider, SamplerCustomAdvanced


def _sampling_classes():
    import nodes
    names = ("LCSigmas", "LCDetailDaemon", "LCSpeedBoost")
    if all(name in nodes.NODE_CLASS_MAPPINGS for name in names):
        return tuple(nodes.NODE_CLASS_MAPPINGS[name] for name in names)
    # Defer the fallback until execution: importing it during startup alongside
    # the full LC pack would register duplicate sigma-preview HTTP routes.
    from .vendor.lc_sigmas import LCSigmas
    from .vendor.lc_detail_daemon import LCDetailDaemon
    from .vendor.lc_speed_boost import LCSpeedBoost
    return LCSigmas, LCDetailDaemon, LCSpeedBoost


def _result(output):
    if hasattr(output, "result"):
        return output.result
    if isinstance(output, dict):
        return output["result"]
    return output


class GatewayKreaUltraSampler:
    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {
            "model": ("MODEL",), "positive": ("CONDITIONING",), "negative": ("CONDITIONING",),
            "latent_image": ("LATENT",),
            "seed": ("INT", {"default": 0, "min": 0, "max": 0xFFFFFFFFFFFFFFFF}),
            "steps": ("INT", {"default": 10, "min": 4, "max": 40}),
            "step_swap": ("INT", {"default": 6, "min": 1, "max": 39}),
            "cfg_high": ("FLOAT", {"default": 2.0, "min": 1.0, "max": 5.0}),
            "cfg_low": ("FLOAT", {"default": 1.0, "min": 1.0, "max": 3.0}),
            "detail_amount": ("FLOAT", {"default": 0.34, "min": 0.0, "max": 2.0}),
            "sampler_name": (comfy.samplers.KSampler.SAMPLERS,),
            "scheduler": (["simple", "beta", "beta57"],),
            "speed_boost": ("BOOLEAN", {"default": False}),
            "grow_at_step": ("INT", {"default": 4, "min": 1, "max": 39}),
        }}

    RETURN_TYPES = ("LATENT",)
    FUNCTION = "sample"
    CATEGORY = "AI Gateway/Krea2"

    def sample(self, model, positive, negative, latent_image, seed, steps, step_swap,
               cfg_high, cfg_low, detail_amount, sampler_name, scheduler, speed_boost, grow_at_step):
        if not 0 < step_swap < steps:
            raise ValueError("Krea2 Ultra: step_swap must be inside the sampling schedule")
        if speed_boost and grow_at_step >= step_swap:
            raise ValueError("Krea2 Ultra: grow_at_step must be before step_swap")
        LCSigmas, LCDetailDaemon, LCSpeedBoost = _sampling_classes()
        schedule = _result(LCSigmas().build(
            model=model, sampler=sampler_name, sigma_curve_presets="base", base_scheduler=scheduler,
            steps=steps, step_swap=step_swap, denoise=0.95, denoise_steps="at step swap",
            low_pass="continue noise schedule", scheduler_shape_2="same as first", first_pass_resample=1.15,
            sigma_shift="use model default", custom_shift=1.15, edit_mode="smooth", smooth_radius=1.5,
            curve_edit="", seed=seed, image_size_latent=latent_image,
        ))
        high_sigmas, low_sigmas, high_noise, low_noise, _, _, sampler = schedule
        high_sampler = _result(LCSpeedBoost().go(sampler, False, grow_at_step))[0] if speed_boost else sampler
        low_sampler = _result(LCDetailDaemon().go(sampler, detail_amount, 0.15, 0.85, 0.0, 0.0,
                                                 "look only", low_sigmas))[0] if detail_amount > 0 else sampler
        high_guider = _result(CFGGuider().get_guider(model, positive, negative, cfg_high))[0]
        low_guider = _result(CFGGuider().get_guider(model, positive, negative, cfg_low))[0]
        high = _result(SamplerCustomAdvanced().sample(high_noise, high_guider, high_sampler,
                                                     high_sigmas, latent_image))[0]
        low = _result(SamplerCustomAdvanced().sample(low_noise, low_guider, low_sampler,
                                                    low_sigmas, high))[0]
        return (low,)


NODE_CLASS_MAPPINGS = {"GatewayKreaUltraSampler": GatewayKreaUltraSampler}
NODE_DISPLAY_NAME_MAPPINGS = {"GatewayKreaUltraSampler": "AI Gateway Krea2 Ultra (Lonecat core)"}
