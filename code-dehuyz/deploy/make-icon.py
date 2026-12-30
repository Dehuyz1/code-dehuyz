"""Draws the app icon and wraps it for the Go linker. Needs Pillow; run only when the icon changes:
python deploy/make-icon.py  ->  deploy/dehuyz.ico, web/icon.png, rsrc_windows_amd64.syso"""
import io, os, struct
from PIL import Image, ImageDraw

os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
SIZES = (16, 20, 24, 32, 40, 48, 64, 128, 256)


def draw(n):
    k = 16  # supersampling
    s = n * k
    small = n <= 24  # tray and title bar: bold, no border, and green so it shows on dark taskbars
    im = Image.new("RGBA", (s, s))
    d = ImageDraw.Draw(im)
    u = lambda v: v * s
    d.rounded_rectangle((0, 0, s - 1, s - 1), u(0.22), fill="#4ade80")
    if not small:
        b = u(0.045)
        d.rounded_rectangle((b, b, s - 1 - b, s - 1 - b), u(0.18), fill="#16181a")
    ink, dash = ("#0b2414", "#0b2414") if small else ("#f4f4f5", "#4ade80")
    w = u(0.17 if small else 0.105)
    pts = [(u(0.27), u(0.28)), (u(0.5), u(0.5)), (u(0.27), u(0.72))]
    d.line(pts, fill=ink, width=int(w))
    for x, y in pts:
        d.ellipse((x - w / 2, y - w / 2, x + w / 2, y + w / 2), fill=ink)
    d.rounded_rectangle((u(0.55), u(0.72) - w / 2, u(0.82), u(0.72) + w / 2), w / 2, fill=dash)
    return im.resize((n, n), Image.LANCZOS)


def png(im):
    b = io.BytesIO()
    im.save(b, "PNG")
    return b.getvalue()


images = [(n, png(draw(n))) for n in SIZES]

# .ico
off, head, body = 6 + 16 * len(images), struct.pack("<HHH", 0, 1, len(images)), b""
for n, data in images:
    head += struct.pack("<BBBBHHII", n % 256, n % 256, 0, 0, 1, 32, len(data), off + len(body))
    body += data
open("deploy/dehuyz.ico", "wb").write(head + body)
open("web/icon.png", "wb").write(images[-1][1])

# COFF object with one .rsrc section: type -> id -> language -> data
RT_ICON, RT_GROUP_ICON = 3, 14
group = struct.pack("<HHH", 0, 1, len(images))
for i, (n, data) in enumerate(images):
    group += struct.pack("<BBBBHHIH", n % 256, n % 256, 0, 0, 1, 32, len(data), i + 1)
tree = {RT_ICON: {i + 1: data for i, (_, data) in enumerate(images)}, RT_GROUP_ICON: {1: group}}

leaves = [(t, i, tree[t][i]) for t in sorted(tree) for i in sorted(tree[t])]
D, E = 16, 8  # directory and entry sizes
id_dirs = D + E * len(tree)
lang_dirs = id_dirs + sum(D + E * len(v) for v in tree.values())
entries = lang_dirs + (D + E) * len(leaves)
data_at = entries + 16 * len(leaves)
directory = lambda count: struct.pack("<IIHHHH", 0, 0, 0, 0, 0, count)
SUB = 0x80000000
root, ids, langs, ents, blob, relocs = directory(len(tree)), b"", b"", b"", b"", b""
leaf = 0
for t in sorted(tree):
    root += struct.pack("<II", t, SUB | (id_dirs + len(ids)))
    ids += directory(len(tree[t]))
    for i in sorted(tree[t]):
        data = tree[t][i]
        ids += struct.pack("<II", i, SUB | (lang_dirs + (D + E) * leaf))
        langs += directory(1) + struct.pack("<II", 0x409, entries + 16 * leaf)
        relocs += struct.pack("<IIH", entries + 16 * leaf, 0, 3)  # IMAGE_REL_AMD64_ADDR32NB
        ents += struct.pack("<IIII", data_at + len(blob), len(data), 0, 0)
        blob += data + b"\0" * (-len(data) % 8)
        leaf += 1
sec = root + ids + langs + ents + blob
raw = 20 + 40
coff = struct.pack("<HHIIIHH", 0x8664, 1, 0, raw + len(sec) + len(relocs), 1, 0, 0)
coff += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(sec), raw, raw + len(sec), 0, leaf, 0, 0x40000040)
coff += sec + relocs + struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0) + struct.pack("<I", 4)
open("rsrc_windows_amd64.syso", "wb").write(coff)
print("ok", len(head + body), len(coff))
