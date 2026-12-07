"""Gateway's local, optional frontal-face detector. Input: bounded raw gray pixels on stdin."""
import json
import os
import sys

import cv2
import numpy as np

cv2.setNumThreads(1)
cv2.ocl.setUseOpenCL(False)
w, h = map(int, sys.argv[1:])
if not (0 < w <= 640 and 0 < h <= 640):
    sys.exit(1)
pixels = np.frombuffer(sys.stdin.buffer.read(w * h), dtype=np.uint8).reshape(h, w)
wheel_dir = getattr(getattr(cv2, "data", None), "haarcascades", None)
for directory in (wheel_dir, "/usr/share/opencv4/haarcascades", "/usr/share/opencv/haarcascades"):
    if not directory:
        continue
    path = os.path.join(directory, "haarcascade_frontalface_default.xml")
    if os.path.isfile(path):
        cascade = cv2.CascadeClassifier(path)
        if not cascade.empty():
            break
else:
    sys.exit(1)
faces = cascade.detectMultiScale(cv2.equalizeHist(pixels), scaleFactor=1.1, minNeighbors=5, minSize=(24, 24))
box = max(faces, key=lambda r: int(r[2]) * int(r[3])) if len(faces) else (0, 0, 0, 0)
print(json.dumps({"count": len(faces), "box": list(map(int, box))}))
