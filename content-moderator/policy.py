import math

POLICY_VERSION = "falcons-nudenet640-v1"
CLASSIFIER_THRESHOLD = 0.025
EXPOSED_THRESHOLD = 0.35
EXPOSED_CLASSES = frozenset({
    "FEMALE_BREAST_EXPOSED", "FEMALE_GENITALIA_EXPOSED",
    "MALE_GENITALIA_EXPOSED", "BUTTOCKS_EXPOSED", "ANUS_EXPOSED",
})


def score(value):
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise ValueError("invalid confidence")
    result = float(value)
    if not math.isfinite(result) or not 0 <= result <= 1:
        raise ValueError("invalid confidence")
    return result


def decision(classifier_score, detections):
    confidence = score(classifier_score)
    exposed = {}
    for detection in detections:
        value = score(detection["score"])
        label = detection["class"]
        if label in EXPOSED_CLASSES and value >= EXPOSED_THRESHOLD:
            exposed[label] = max(exposed.get(label, 0), value)
    return {
        "nsfw_score": confidence,
        "sensitive": confidence >= CLASSIFIER_THRESHOLD or bool(exposed),
        "policy": POLICY_VERSION,
        "detected_classes": exposed,
    }


def classifier_confidence(predictions):
    values = []
    for prediction in predictions:
        matching = [item for item in prediction if item.get("label", "").lower() == "nsfw"]
        if len(matching) != 1:
            raise ValueError("classifier omitted the NSFW label")
        values.append(score(matching[0]["score"]))
    if not values:
        raise ValueError("classifier returned no predictions")
    return max(values)
