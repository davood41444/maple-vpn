"""Tray icons: the leaf in the colour of the connection. Run after design/leaf.py."""
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__)); sys.path.insert(0, os.path.join(here, "..", "design"))
import leaf
from PIL import Image, ImageDraw
L = json.load(open(os.path.join(here, "..", "design", "leaf.json")))
def draw(px, color, S=8):
    n = px * S; im = Image.new("RGBA", (n, n), (0, 0, 0, 0)); d = ImageDraw.Draw(im); k = n / 188
    pts = [(n / 2 + (x - 100) * k, n / 2 + (y - 103.5) * k) for x, y in leaf.flat(L["leaf"])]
    d.polygon(pts, fill=color)
    if px <= 20:                                     # thin parts vanish at this size: a little weight helps
        d.line(pts + pts[:1], fill=color, width=S // 2, joint="curve")
    return im.resize((px, px), Image.LANCZOS)
for name, color in (("off", "#8C989D"), ("wait", "#E9A21F"), ("on", "#17A398")):
    sizes = [16, 20, 24, 32, 40, 48]
    frames = [draw(s, color) for s in sizes]
    frames[-1].save(os.path.join(here, "app", "tray-%s.ico" % name), format="ICO", sizes=[(s, s) for s in sizes], append_images=frames[:-1])
