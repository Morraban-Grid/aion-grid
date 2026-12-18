"""What is done with Pillow: open and check, orient, resize and write without metadata."""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path

from PIL import Image, ImageOps

from aion_worker.handlers.image_resize.geometry import Plan
from aion_worker.sdk import PermanentError

MAX_PIXELS = 40_000_000
_FORMATS = {"JPEG": "jpeg", "MPO": "jpeg", "PNG": "png", "WEBP": "webp"}


@dataclass
class Picture:
    image: Image.Image  # RGB or RGBA, already the right way up
    format: str
    icc: bytes | None


def _too_big(what: str) -> PermanentError:
    return PermanentError(f"{what}: the image has more than {MAX_PIXELS} pixels")


def check_size(size: tuple[int, int], what: str) -> None:
    if size[0] * size[1] > MAX_PIXELS:
        raise _too_big(what)


def load(path: Path) -> Picture:
    """Read a JPEG, PNG or WebP by its content. Its size is checked before the pixels are decoded."""
    try:
        with Image.open(path, formats=("JPEG", "PNG", "WEBP")) as image:
            found = _FORMATS[image.format or ""]
            check_size(image.size, "input")
            # An MPO is a photo with several pictures, not an animation: the first one is used.
            if image.format != "MPO" and getattr(image, "is_animated", False):
                raise PermanentError("input: animated images are not supported")
            image.load()
            icc = image.info.get("icc_profile") if image.mode in ("RGB", "RGBA", "P") else None
            return Picture(_plain(ImageOps.exif_transpose(image)), found, icc)
    except PermanentError, MemoryError:
        raise
    except Image.DecompressionBombError:
        raise _too_big("input") from None
    except Exception:  # Pillow raises many kinds of errors for a broken file
        raise PermanentError("input: is not a readable JPEG, PNG or WebP image") from None


def _plain(image: Image.Image) -> Image.Image:
    """RGBA when there is transparency, otherwise RGB."""
    if image.mode.startswith("I"):  # 16 bits of gray: a plain conversion would clip them
        image = image.convert("I").point(lambda value: value / 256).convert("L")
    alpha = image.mode in ("RGBA", "LA", "PA") or "transparency" in image.info
    return image.convert("RGBA" if alpha else "RGB")


def resize(image: Image.Image, plan: Plan) -> Image.Image:
    return image.resize(plan.size, Image.Resampling.LANCZOS, box=plan.box)


def save(image: Image.Image, path: Path, kind: str, quality: int, icc: bytes | None) -> None:
    if kind == "jpeg" and image.mode == "RGBA":
        white = Image.new("RGB", image.size, "white")
        white.paste(image, mask=image.getchannel("A"))
        image = white
    image.info = {}  # Pillow copies EXIF and comments from here into the new file
    options: dict[str, object] = {"icc_profile": icc}
    if kind != "png":
        options["quality"] = quality
    image.save(path, kind.upper(), **options)
