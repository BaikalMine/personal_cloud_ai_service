import importlib.util
from pathlib import Path

import folder_paths

from .motion import masked_depth, replace_qwen_video, split_reference, wholebody_frames


MODEL_FOLDER = "gateway_h3_pose"
MODEL_NAME = "rtmw-384x288.onnx"
DEPTH_NAME = "depth_anything_v2_vits.pth"
DEPTH_LABEL = "Depth Anything V2 Small (Apache-2.0)"
folder_paths.add_model_folder_path(MODEL_FOLDER, str(Path(folder_paths.models_dir) / "rtmw"))
folder_paths.folder_names_and_paths[MODEL_FOLDER][1].add(".onnx")


class RTMWPose:
    @classmethod
    def INPUT_TYPES(cls):
        installed = all(importlib.util.find_spec(module) for module in ("onnxruntime", "rtmlib"))
        files = [MODEL_NAME] if installed and MODEL_NAME in folder_paths.get_filename_list(MODEL_FOLDER) else []
        return {"required": {"model_name": (files,), "image": ("IMAGE",), "bboxes": ("BOUNDING_BOX",)}}

    RETURN_TYPES = ("POSE_KEYPOINT",)
    FUNCTION = "estimate"
    CATEGORY = "Gateway/H3 Motion"

    def estimate(self, model_name, image, bboxes):
        import onnxruntime as ort
        from rtmlib import RTMPose
        from comfy_extras.nodes_sdpose import _to_openpose_frames

        if model_name != MODEL_NAME:
            raise ValueError("Select the configured RTMW WholeBody model")
        path = folder_paths.get_full_path_or_raise(MODEL_FOLDER, MODEL_NAME)
        estimator = RTMPose(path, model_input_size=(288, 384), to_openpose=False, device="cpu")
        if not isinstance(estimator.session, ort.InferenceSession) or estimator.session.get_providers() != ["CPUExecutionProvider"]:
            raise RuntimeError("RTMW must use its CPU runtime")
        return (_to_openpose_frames(*wholebody_frames(estimator, image, bboxes)),)


class MaskDepth:
    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {"depth": ("IMAGE",), "person_mask": ("MASK",)}}

    RETURN_TYPES = ("IMAGE",)
    FUNCTION = "apply"
    CATEGORY = "Gateway/H3 Motion"

    def apply(self, depth, person_mask):
        return (masked_depth(depth, person_mask),)


class LocalDepth:
    @staticmethod
    def _locally_ready():
        import nodes

        return nodes.NODE_CLASS_MAPPINGS.get("LCDepthAnythingV2"), (Path(folder_paths.models_dir) / "depthanything" / DEPTH_NAME).is_file()

    @classmethod
    def INPUT_TYPES(cls):
        node, weights = cls._locally_ready()
        return {"required": {"image": ("IMAGE",), "model_name": ([DEPTH_NAME] if node and weights else [],)}}

    RETURN_TYPES = ("IMAGE",)
    FUNCTION = "estimate"
    CATEGORY = "Gateway/H3 Motion"

    def estimate(self, image, model_name):
        node, weights = self._locally_ready()
        if model_name != DEPTH_NAME or not node or not weights:
            raise ValueError("Depth Anything V2 Small and LC MaskMaker must already be installed locally")
        return (node().run(image, DEPTH_LABEL, resolution=518, invert=False)[0],)


class SplitReference:
    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {"image": ("IMAGE",), "person_mask": ("MASK",)}}

    RETURN_TYPES = ("IMAGE", "IMAGE")
    RETURN_NAMES = ("vae_video", "qwen_video")
    FUNCTION = "split"
    CATEGORY = "Gateway/H3 Motion"

    def split(self, image, person_mask):
        return split_reference(image, person_mask)


class _H3CLIPVideo:
    def __init__(self, clip, qwen_video):
        self._clip = clip
        self._qwen_video = qwen_video

    def __getattr__(self, name):
        return getattr(self._clip, name)

    def _comfy_cache_tensors(self):
        return (self._qwen_video,)

    def tokenize(self, text, *, minimax_ref_items=None, **kwargs):
        from comfy.utils import common_upscale

        def resize(image, shape):
            h, w = shape
            if image.shape[1:3] == shape:
                return image
            return common_upscale(image.movedim(-1, 1), w, h, "lanczos", "disabled").movedim(1, -1)

        items = replace_qwen_video(minimax_ref_items or (), self._qwen_video, resize)
        return self._clip.tokenize(text, minimax_ref_items=items, **kwargs)


class QwenMotionVideo:
    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {"clip": ("CLIP",), "qwen_video": ("IMAGE",)}}

    RETURN_TYPES = ("CLIP",)
    FUNCTION = "wrap"
    CATEGORY = "Gateway/H3 Motion"

    def wrap(self, clip, qwen_video):
        return (_H3CLIPVideo(clip, qwen_video),)


NODE_CLASS_MAPPINGS = {
    "GatewayH3RTMWPose": RTMWPose,
    "GatewayH3LocalDepth": LocalDepth,
    "GatewayH3MaskDepth": MaskDepth,
    "GatewayH3SplitReference": SplitReference,
    "GatewayH3QwenMotionVideo": QwenMotionVideo,
}
