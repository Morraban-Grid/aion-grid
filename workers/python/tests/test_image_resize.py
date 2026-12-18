import importlib
import io
import json
import threading
from pathlib import Path
from typing import Any

import pytest
from PIL import Image, ImageCms, PngImagePlugin

from aion_worker import Cancelled, Context, HandlerRegistry, PermanentError, Task, default_registry
from aion_worker.handlers import image_resize
from aion_worker.handlers.image_resize.geometry import plan
from aion_worker.handlers.image_resize.handler import process
from aion_worker.handlers.image_resize.spec import parse
from aion_worker.handlers.storage_hook import StorageHook
from aion_worker.storage import Store

TASK = "01890000-0000-7000-8000-000000000001"
S3 = {"AION_S3_ENDPOINT": "http://h:1", "AION_S3_ACCESS_KEY": "a", "AION_S3_SECRET_KEY": "s"}
RED, BLUE = (255, 0, 0), (0, 0, 255)


class Memory:
    def __init__(self, content: bytes) -> None:
        self.content = content
        self.output: bytes | None = None
        self.name = self.content_type = ""

    def download(self, reference: str, path: Path) -> None:
        path.write_bytes(self.content)

    def put(self, task_id: str, name: str, content_type: str, path: Path) -> str:
        self.name, self.content_type, self.output = name, content_type, path.read_bytes()
        return f"s3://aion-files/{task_id}/{name}"


def encode(image: Image.Image, kind: str = "PNG", **options: Any) -> bytes:
    buffer = io.BytesIO()
    image.save(buffer, kind, **options)
    return buffer.getvalue()


def rgba(image: Image.Image, xy: tuple[int, int]) -> tuple[int, ...]:
    pixel = image.convert("RGBA").getpixel(xy)
    assert isinstance(pixel, tuple)
    return pixel


def picture(
    size: tuple[int, int] = (200, 100), kind: str = "PNG", mode: str = "RGB", **options: Any
) -> bytes:
    return encode(Image.new(mode, size, RED if mode.startswith("RGB") else 0), kind, **options)


def task(**payload: Any) -> Task:
    return Task(TASK, "image.resize", {"input": "s3://aion-files/in", **payload}, 1)


def run(content: bytes, max_file: int = 1 << 24, **payload: Any) -> tuple[Any, Image.Image, Memory]:
    store = Memory(content)
    result = process(task(**payload), Context(threading.Event()), store, max_file)
    assert store.output is not None
    assert result.refs == (f"s3://aion-files/{TASK}/{store.name}",)
    assert result.json["file"] == result.refs[0]
    assert result.json["size"] == len(store.output)
    out = Image.open(io.BytesIO(store.output))
    out.load()
    assert (result.json["width"], result.json["height"]) == out.size
    return result.json, out, store


def fails(content: bytes, max_file: int = 1 << 24, **payload: Any) -> str:
    store = Memory(content)
    with pytest.raises(PermanentError) as error:
        process(task(**payload), Context(threading.Event()), store, max_file)
    assert store.output is None
    return str(error.value)


# AC-039-03
@pytest.mark.parametrize(
    ("field", "payload"),
    [
        ("payload", {"width": 1, "extra": 1}),
        ("input", {"width": 1, "input": "http://x"}),
        ("width", {}),
        ("width", {"width": 0}),
        ("width", {"width": True}),
        ("width", {"width": 1.5}),
        ("width", {"width": None}),
        ("height", {"height": 10001}),
        ("height", {"width": 1, "mode": "fill"}),
        ("width", {"height": 1, "mode": "stretch"}),
        ("mode", {"width": 1, "mode": "crop"}),
        ("format", {"width": 1, "format": "gif"}),
        ("quality", {"width": 1, "quality": 101}),
        ("allow_upscale", {"width": 1, "allow_upscale": "yes"}),
    ],
)
def test_ac_039_03_a_payload_that_is_wrong_names_the_field(field: str, payload: dict[str, Any]) -> None:
    assert fails(picture(), **payload).startswith(f"{field}: ")


# AC-039-03
def test_ac_039_03_a_payload_that_is_not_an_object_is_permanent() -> None:
    with pytest.raises(PermanentError):
        parse([1])


# AC-039-06, AC-039-07
@pytest.mark.parametrize(
    ("source", "payload", "size"),
    [
        ((200, 100), {"width": 50}, (50, 25)),
        ((200, 100), {"height": 50}, (100, 50)),
        ((200, 100), {"width": 50, "height": 50}, (50, 25)),
        ((1000, 2), {"width": 10}, (10, 1)),
        ((200, 100), {"width": 400}, (200, 100)),
        ((200, 100), {"width": 400, "allow_upscale": True}, (400, 200)),
        ((200, 100), {"width": 50, "height": 50, "mode": "fill"}, (50, 50)),
        ((200, 100), {"width": 400, "height": 400, "mode": "fill"}, (100, 100)),
        ((200, 100), {"width": 400, "height": 400, "mode": "fill", "allow_upscale": True}, (400, 400)),
        ((200, 100), {"width": 30, "height": 90, "mode": "stretch"}, (30, 90)),
        ((200, 100), {"width": 300, "height": 90, "mode": "stretch"}, (200, 90)),
        ((200, 100), {"width": 300, "height": 300, "mode": "stretch", "allow_upscale": True}, (300, 300)),
    ],
)
def test_ac_039_06_07_the_size_follows_the_mode(
    source: tuple[int, int], payload: dict[str, Any], size: tuple[int, int]
) -> None:
    result, out, _ = run(picture(source), **payload)
    assert out.size == size
    assert (result["source_width"], result["source_height"]) == source


# AC-039-06
def test_ac_039_06_fill_cuts_the_center() -> None:
    image = Image.new("RGB", (300, 100), RED)
    image.paste(BLUE, (100, 0, 200, 100))
    _, out, _ = run(encode(image), width=100, height=100, mode="fill")
    assert out.getpixel((2, 50)) == BLUE
    assert out.getpixel((97, 50)) == BLUE


# AC-039-07
@pytest.mark.parametrize("payload", [{"width": 10000}, {"width": 10000, "height": 10000, "mode": "stretch"}])
def test_ac_039_07_an_output_of_more_than_40_million_pixels_is_permanent(payload: dict[str, Any]) -> None:
    assert "40000000" in fails(picture((100, 100)), allow_upscale=True, **payload)
    assert plan((100, 100), parse({"input": "s3://b/k", **payload})).size == (100, 100)


# AC-039-05
@pytest.mark.parametrize(
    "content",
    [
        b"",
        b"not an image",
        picture()[:60],
        picture(kind="JPEG")[:200],
        picture(kind="GIF", mode="L"),
        picture(kind="BMP"),
    ],
)
def test_ac_039_05_what_is_not_a_whole_image_of_the_three_formats_is_permanent(content: bytes) -> None:
    assert fails(content, width=10).startswith("input: ")


# AC-039-05
@pytest.mark.parametrize("kind", ["PNG", "WEBP"])
def test_ac_039_05_an_animation_is_permanent(kind: str) -> None:
    frames = [Image.new("RGB", (10, 10), color) for color in (RED, BLUE)]
    content = encode(frames[0], kind, save_all=True, append_images=frames[1:])
    assert "animated" in fails(content, width=5)


# AC-039-05
@pytest.mark.parametrize("side", [6400, 14000])
def test_ac_039_05_too_many_pixels_are_refused_before_they_are_decoded(side: int) -> None:
    header = bytearray(picture((1, 1)))
    header[16:24] = side.to_bytes(4, "big") * 2  # the sizes of the IHDR chunk
    header[29:33] = __import__("zlib").crc32(header[12:29]).to_bytes(4, "big")
    assert "40000000" in fails(bytes(header), width=10)


# AC-039-05
def test_ac_039_05_a_jpeg_with_several_pictures_uses_the_first() -> None:
    frames = [Image.new("RGB", (20, 10), color) for color in (RED, BLUE)]
    content = encode(frames[0], "MPO", save_all=True, append_images=frames[1:])
    _, out, _ = run(content, width=10)
    red, _, blue, _ = rgba(out, (5, 2))
    assert red > 200 and blue < 60
    assert out.format == "JPEG"


# AC-039-08
@pytest.mark.parametrize(
    ("kind", "wanted", "name", "content_type"),
    [
        ("JPEG", None, "result.jpg", "image/jpeg"),
        ("PNG", None, "result.png", "image/png"),
        ("WEBP", None, "result.webp", "image/webp"),
        ("PNG", "jpeg", "result.jpg", "image/jpeg"),
        ("JPEG", "webp", "result.webp", "image/webp"),
        ("WEBP", "png", "result.png", "image/png"),
    ],
)
def test_ac_039_08_the_format_is_the_one_asked_or_the_one_of_the_input(
    kind: str, wanted: str | None, name: str, content_type: str
) -> None:
    extra: dict[str, Any] = {"format": wanted} if wanted else {}
    result, out, store = run(picture(kind=kind), width=50, **extra)
    assert (store.name, store.content_type) == (name, content_type)
    assert out.format is not None and result["format"] == out.format.lower()


# AC-039-08
@pytest.mark.parametrize("kind", ["jpeg", "webp"])
def test_ac_039_08_quality_changes_the_size(kind: str) -> None:
    content = encode(Image.effect_noise((200, 200), 80).convert("RGB"))
    low = run(content, width=200, format=kind, quality=5)[0]["size"]
    high = run(content, width=200, format=kind, quality=100)[0]["size"]
    assert low < high


# AC-039-08
def test_ac_039_08_transparency_is_kept_or_put_on_white() -> None:
    content = encode(Image.new("RGBA", (20, 20), (255, 0, 0, 0)))
    for kind in ("png", "webp"):
        assert rgba(run(content, width=10, format=kind)[1], (5, 5))[3] == 0
    assert run(content, width=10, format="jpeg")[1].getpixel((5, 5)) == (255, 255, 255)


# AC-039-08
def test_ac_039_08_palette_gray_cmyk_and_16_bit_inputs_work() -> None:
    palette = Image.new("RGB", (20, 20), BLUE).convert("P")
    assert run(encode(palette), width=10)[1].convert("RGB").getpixel((5, 5)) == BLUE
    transparent = encode(palette, transparency=palette.getpixel((0, 0)))
    assert rgba(run(transparent, width=10)[1], (5, 5))[3] == 0
    assert (
        run(encode(Image.new("L", (20, 20), 128)), width=10)[1].convert("RGB").getpixel((5, 5)) == (128,) * 3
    )
    deep = encode(Image.new("I;16", (20, 20), 32768))
    assert run(deep, width=10)[1].convert("RGB").getpixel((5, 5)) == (128,) * 3
    cmyk = encode(Image.new("CMYK", (20, 20), (0, 0, 0, 0)), "JPEG")
    assert run(cmyk, width=10)[1].convert("RGB").getpixel((5, 5)) == (255, 255, 255)


# AC-039-09
@pytest.mark.parametrize("kind", ["JPEG", "PNG", "WEBP"])
def test_ac_039_09_the_orientation_is_applied_and_the_metadata_removed(kind: str) -> None:
    exif = Image.Exif()
    exif[0x0112] = 6  # turn 90 degrees
    exif[0x010E] = "secret-place"
    info = PngImagePlugin.PngInfo()
    info.add_text("comment", "secret-place")
    options: dict[str, Any] = {"exif": exif.tobytes()}
    if kind == "PNG":
        options["pnginfo"] = info
    else:
        options |= {"comment": b"secret-place", "xmp": b"<x>secret-place</x>"}
    content = picture(kind=kind, **options)
    assert b"secret-place" in content
    for wanted in ("jpeg", "png", "webp"):
        result, out, store = run(content, width=50, format=wanted)
        assert out.size == (50, 100)
        assert (result["source_width"], result["source_height"]) == (100, 200)
        assert store.output is not None and b"secret-place" not in store.output
        assert not out.getexif()


# AC-039-09
def test_ac_039_09_the_color_profile_of_an_rgb_image_is_kept() -> None:
    profile = ImageCms.ImageCmsProfile(ImageCms.createProfile("sRGB")).tobytes()
    for wanted in ("jpeg", "png", "webp"):
        assert run(picture(icc_profile=profile), width=10, format=wanted)[1].info["icc_profile"] == profile
    gray = encode(Image.new("L", (20, 20)), icc_profile=profile)
    assert "icc_profile" not in run(gray, width=10)[1].info


# AC-039-10
def test_ac_039_10_an_output_above_the_limit_is_permanent() -> None:
    assert "bytes" in fails(picture(), max_file=10, width=50)


class Counting(threading.Event):
    def __init__(self, after: int) -> None:
        super().__init__()
        self.calls, self.after = 0, after

    def is_set(self) -> bool:
        self.calls += 1
        return self.calls > self.after


# AC-039-11
@pytest.mark.parametrize("step", range(5))
def test_ac_039_11_a_cancel_stops_at_the_next_step_and_stores_nothing(step: int) -> None:
    store = Memory(picture())
    with pytest.raises(Cancelled):
        process(task(width=10), Context(Counting(after=step)), store, 1 << 20)
    assert store.output is None


# AC-039-12
def test_ac_039_12_the_module_registers_the_type_and_shares_the_storage() -> None:
    registry = HandlerRegistry()
    made: list[Any] = []

    def make(settings: Any) -> Store:
        made.append(settings)
        return Memory(picture())

    image_resize.install(registry, StorageHook(registry, make))
    assert registry.types() == ["image.resize"]
    registry.start(S3)
    function = registry.get("image.resize")
    assert function is not None and len(made) == 1
    assert function(task(width=10), Context(threading.Event())).json["width"] == 10


# AC-039-12
def test_ac_039_12_the_default_handlers_are_both_types_with_one_storage() -> None:
    importlib.import_module("aion_worker.handlers")
    assert default_registry.types() == ["csv.process", "image.resize"]


# AC-039-13
def test_ac_039_13_the_log_has_sizes_and_nothing_of_the_image() -> None:
    entries: list[tuple[str, dict[str, Any]]] = []
    context = Context(threading.Event(), log=lambda msg, **fields: entries.append((msg, fields)))
    process(task(width=50, input="s3://aion-files/private-name"), context, Memory(picture()), 1 << 20)
    assert entries == [
        (
            "image resized",
            {"source_width": 200, "source_height": 100, "width": 50, "height": 25, "format": "png"},
        )
    ]
    assert "private-name" not in json.dumps(entries)
