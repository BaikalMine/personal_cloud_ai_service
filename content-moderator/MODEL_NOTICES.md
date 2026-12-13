# Moderation Model Notices

## Falconsai

- Source: https://huggingface.co/Falconsai/nsfw_image_detection
- Revision: `96cb0d0342c7afb80cab76ecc58b265fa44da256`.
- Model card license: Apache-2.0.
- Safetensors weights only; remote Python code is disabled.

## NudeNet 640m

- Source: https://github.com/notAI-tech/NudeNet/releases/tag/v3.4-weights
- Release asset ID: `176832019` (`640m.onnx`, 103538690 bytes).
- SHA-256: `04fe3d77980780c1f8297dc6d7f942fd5b3abe6942a188f742a85241e4f634eb`.
- Architecture: YOLOv8m, 640-pixel input.
- The ONNX model metadata identifies its license as AGPL-3.0
  (https://ultralytics.com/license). Do not assume the Python package's MIT
  metadata licenses these weights or establishes terms for the whole service.
- Upstream repository: https://github.com/notAI-tech/NudeNet

## Runtime

Both models run locally on CPU. No user media are sent to external inference
services. Model downloads happen during image build, not classification.
The worker uses an ephemeral subprocess; an invalid response or timeout must
leave media pending behind the existing privacy curtain.

The decision is a blur hint, not a generation ban or an age-verification result.
This detector does not establish a person's age. Video sampling is approximately
one frame per second plus the final frame; very brief scenes can still be missed.
