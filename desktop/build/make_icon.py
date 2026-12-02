"""Draw the ProxyStudio app icon and embed it into a Go .syso resource file.

Outputs:
  build/appicon.png           1024px source (also used by `wails build`)
  build/windows/icon.ico      multi-size ICO
  rsrc_windows_amd64.syso     COFF resource object picked up by `go build`
                              (icon group ID 3 = the ID Wails loads for the window/taskbar)
"""
import io
import os
import struct

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))
DESKTOP = os.path.dirname(HERE)
S = 1024


def draw() -> Image.Image:
    # Blue rounded square with a vertical gradient.
    grad = Image.new("RGBA", (S, S))
    top, bottom = (59, 130, 246), (29, 78, 216)
    gd = ImageDraw.Draw(grad)
    for y in range(S):
        t = y / (S - 1)
        gd.line([(0, y), (S, y)], fill=tuple(int(a + (b - a) * t) for a, b in zip(top, bottom)) + (255,))
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([40, 40, S - 40, S - 40], radius=220, fill=255)
    img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    img.paste(grad, (0, 0), mask)

    # White "network" glyph: one node on top, two below, joined by a bus.
    d = ImageDraw.Draw(img)
    w = (255, 255, 255, 255)
    node, r, line = 200, 44, 60
    cx = S // 2
    ty, by = 220, 604
    lx, rx = 300, S - 300
    d.rounded_rectangle([cx - node // 2, ty, cx + node // 2, ty + node], radius=r, fill=w)
    d.rounded_rectangle([lx - node // 2, by, lx + node // 2, by + node], radius=r, fill=w)
    d.rounded_rectangle([rx - node // 2, by, rx + node // 2, by + node], radius=r, fill=w)
    mid = (ty + node + by) // 2
    d.rectangle([cx - line // 2, ty + node - 10, cx + line // 2, mid + line // 2], fill=w)
    d.rectangle([lx - line // 2, mid - line // 2, rx + line // 2, mid + line // 2], fill=w)
    d.rectangle([lx - line // 2, mid - line // 2, lx + line // 2, by + 10], fill=w)
    d.rectangle([rx - line // 2, mid - line // 2, rx + line // 2, by + 10], fill=w)
    return img


def ico_bytes(img: Image.Image) -> bytes:
    sizes = [(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (24, 24), (16, 16)]
    buf = io.BytesIO()
    img.save(buf, format="ICO", sizes=sizes, bitmap_format="bmp")
    return buf.getvalue()


def parse_ico(data: bytes):
    _, _, count = struct.unpack_from("<HHH", data, 0)
    entries = []
    for i in range(count):
        w, h, colors, res, planes, bpp, size, offset = struct.unpack_from("<BBBBHHII", data, 6 + i * 16)
        entries.append(((w, h, colors, res, planes, bpp, size), data[offset:offset + size]))
    return entries


def syso(entries, group_id=3) -> bytes:
    RT_ICON, RT_GROUP_ICON = 3, 14
    icons = [(i + 1, blob) for i, (_, blob) in enumerate(entries)]
    group = struct.pack("<HHH", 0, 1, len(entries)) + b"".join(
        struct.pack("<BBBBHHIH", *hdr, i + 1) for i, (hdr, _) in enumerate(entries))
    # resources: list of (type, id, data), sorted by type then id
    res = [(RT_ICON, i, b) for i, b in icons] + [(RT_GROUP_ICON, group_id, group)]
    types = sorted({t for t, _, _ in res})

    def dir_size(n):
        return 16 + 8 * n

    # Layout: root dir, type dirs, name dirs (one lang each), data entries, then blobs.
    off = dir_size(len(types))
    type_off = {}
    for t in types:
        type_off[t] = off
        off += dir_size(sum(1 for r in res if r[0] == t))
    name_off = {}
    for t, i, _ in res:
        name_off[(t, i)] = off
        off += dir_size(1)
    entry_off = {}
    for t, i, _ in res:
        entry_off[(t, i)] = off
        off += 16
    blob_off = {}
    for t, i, b in res:
        off = (off + 7) & ~7
        blob_off[(t, i)] = off
        off += len(b)
    total = (off + 7) & ~7

    raw = bytearray(total)

    def put_dir(at, items):  # items: list of (id, offset, is_dir)
        struct.pack_into("<IIHHHH", raw, at, 0, 0, 0, 0, 0, len(items))
        for k, (ident, o, is_dir) in enumerate(items):
            struct.pack_into("<II", raw, at + 16 + k * 8, ident, o | (0x80000000 if is_dir else 0))

    put_dir(0, [(t, type_off[t], True) for t in types])
    for t in types:
        put_dir(type_off[t], [(i, name_off[(t, i)], True) for tt, i, _ in res if tt == t])
    relocs = []
    for t, i, b in res:
        put_dir(name_off[(t, i)], [(0x0409, entry_off[(t, i)], False)])
        eo = entry_off[(t, i)]
        struct.pack_into("<IIII", raw, eo, blob_off[(t, i)], len(b), 0, 0)
        relocs.append(eo)  # OffsetToData must become an RVA
        raw[blob_off[(t, i)]:blob_off[(t, i)] + len(b)] = b

    header_size, section_size = 20, 40
    raw_ptr = header_size + section_size
    reloc_ptr = raw_ptr + total
    sym_ptr = reloc_ptr + 10 * len(relocs)
    out = bytearray()
    out += struct.pack("<HHIIIHH", 0x8664, 1, 0, sym_ptr, 1, 0, 0)
    out += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, total, raw_ptr, reloc_ptr, 0, len(relocs), 0, 0x40000040)
    out += raw
    for r in relocs:
        out += struct.pack("<IIH", r, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB against symbol 0 (.rsrc)
    out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)  # static section symbol
    out += struct.pack("<I", 4)  # empty string table
    return bytes(out)


def main():
    img = draw()
    os.makedirs(os.path.join(HERE, "windows"), exist_ok=True)
    img.save(os.path.join(HERE, "appicon.png"))
    ico = ico_bytes(img)
    with open(os.path.join(HERE, "windows", "icon.ico"), "wb") as f:
        f.write(ico)
    with open(os.path.join(DESKTOP, "rsrc_windows_amd64.syso"), "wb") as f:
        f.write(syso(parse_ico(ico)))
    img.resize((256, 256), Image.LANCZOS).save(os.path.join(HERE, "icon-preview.png"))
    print("ok")


if __name__ == "__main__":
    main()
