"""Validate normalized delivery stems without rewriting immutable requests."""
import re

RESERVED = re.compile(r"(?:CON|PRN|AUX|NUL|COM[1-9\u00b9\u00b2\u00b3]|LPT[1-9\u00b9\u00b2\u00b3])", re.IGNORECASE)


def validate_output_name(value):
    if (not isinstance(value, str) or not value
            or any(not (char.isalnum() or char in "_-") for char in value)
            or len(value.encode("utf-8")) > 80 or RESERVED.fullmatch(value)):
        raise ValueError("output_name must be a nonreserved basename stem of 1-80 UTF-8 bytes using letters, numbers, _ or -")
    return value
