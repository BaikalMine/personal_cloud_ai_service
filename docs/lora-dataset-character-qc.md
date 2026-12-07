# Character dataset QC

The dataset editor requests face checks only for character training frames. OpenCV's
frontal Haar cascade runs locally on a grayscale preview (long edge at most 640 px).
Profiles, occlusion, small faces and illustrated characters can be missed. A zero
count is not proof that a person is absent. This check does not match identities.

The editor reports the count and approximate short side of the largest detection
in original pixels. A short side below 96 px or low Laplacian variance (<12) on
the resized face crop is a cue for manual review. No face locations, crops or
embeddings are saved. Derived numbers use the existing encrypted asset QC cache.
Missing dependencies, contention and detector failures leave visual and caption
checks usable; another explicit check retries the unavailable face result.
Caption comparisons run on current editor text, not through a model or service.

## Linux packaging

The regular Dockerfile target `gateway` and the baseline binary-overlay target
`gateway-prebuilt` both inherit `gateway-runtime`. That stage installs Alpine's
`py3-opencv`, NumPy, Python and the `opencv` package containing the XML cascade.
The build must detect zero, one and two **drawn** faces as the unprivileged runtime
user. Models are never downloaded at request time. System installations without
`cv2.data` use the packaged XML under `/usr/share/opencv4/haarcascades` or
`/usr/share/opencv/haarcascades` (on Debian the data package is `opencv-data`).

For a baseline overlay, prepare a clean context containing only the Dockerfile,
the verified Linux binary named `gateway`, `internal/gateway/lora_dataset_face.py`
and `internal/gateway/testdata/test_local_face.py` from that binary's source.
Verify the local baseline tag's image ID against its receipt first. Then:

```sh
docker build --target gateway-prebuilt --build-arg GATEWAY_RUNTIME_BASE=<verified-alpine-baseline> -t <local-candidate> <clean-context>
```

To verify dependencies without replacing the binary use `--target gateway-runtime`.
That target alone is **not** an updated Gateway. A binary-only overlay directly
on a pre-QC baseline does not supply a detector.
