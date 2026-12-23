"""Draws our leaf: seven veins, one for each path. Writes leaf.json (path data for the apps) and preview.png."""
import json, math, sys
from PIL import Image, ImageDraw
CX, BY = 100, 134                       # where the veins meet, in a 200 x 200 box
V = [(0, 117), (38, 110), (77, 95), (117, 49)]      # angle from straight up, length (right half; the left is mirrored)
def pol(a, r): a = math.radians(a); return (math.sin(a) * r, math.cos(a) * r)
# right half of the outline, from the top tip down to the stem: (angle, radius, corner radius)
R = [(0, 117, 2), (8, 91, 3), (15.5, 92, 2.5), (13.5, 64, 6),              # middle lobe with one tooth
     (26, 83, 2.5), (30.5, 84, 3), (38, 110, 2), (44.5, 86, 3), (52, 87, 2.5), (60, 44, 6),   # upper side lobe
     (65.5, 71, 2.5), (69.5, 72, 3), (77, 95, 2), (84, 72, 3), (92, 70, 2.5), (101, 33, 5),   # lower side lobe
     (117, 49, 2), (133, 27, 3), (150, 9, 4)]
def xy(p, s=1): return (CX + s * p[0], BY - p[1])
right = [(xy(pol(a, r)), c) for a, r, c in R]
left = [(xy(pol(a, r), -1), c) for a, r, c in R[1:]][::-1]
stem = [((CX + 2.6, BY + 10), 2), ((CX + 4.2, 190), 2), ((CX - 4.2, 190), 2), ((CX - 2.6, BY + 10), 2)]
pts = right + stem + left
def outline(pts):
    out = []; n = len(pts)
    for i, (v, r) in enumerate(pts):
        p, q = pts[i - 1][0], pts[(i + 1) % n][0]
        def toward(t):
            d = math.dist(v, t); k = min(r, d * .45) / d; return (v[0] + (t[0] - v[0]) * k, v[1] + (t[1] - v[1]) * k)
        a, b = toward(p), toward(q)
        out.append(("M" if i == 0 else "L") + "%.1f,%.1f" % a); out.append("Q%.1f,%.1f %.1f,%.1f" % (*v, *b))
    return " ".join(out) + " Z"
def vein(a, r, s):                      # a gentle bend, like a real one
    r *= .86; e = pol(a, r); m = pol(a * .9 + (4 if a else 0), r * .5)
    return "M%d,%d Q%.1f,%.1f %.1f,%.1f" % (CX, BY, *xy(m, s), *xy(e, s))
veins = [vein(*V[0], 1), vein(*V[1], 1), vein(*V[1], -1), vein(*V[2], 1), vein(*V[2], -1), vein(*V[3], 1), vein(*V[3], -1)]
stemline = "M%d,%d L%d,%d" % (CX, BY, CX, 186)
json.dump({"box": 200, "leaf": outline(pts), "veins": veins, "stem": stemline}, open("leaf.json", "w"), indent=1)

# preview without any SVG library
import re
def flat(d):
    pts = []; cur = None
    for c, args in re.findall(r"([MLQZ])([^MLQZ]*)", d):
        n = [float(x) for x in re.findall(r"-?[\d.]+", args)]
        if c in "ML": cur = (n[0], n[1]); pts.append(cur)
        elif c == "Q":
            a, b, e = cur, (n[0], n[1]), (n[2], n[3])
            for i in range(1, 13): t = i / 12; pts.append(tuple((1-t)**2*a[k] + 2*(1-t)*t*b[k] + t*t*e[k] for k in (0, 1)))
            cur = e
    return pts
def card(bg, body, idle, live, active, S=6):
    im = Image.new("RGB", (240 * S, 240 * S), bg); d = ImageDraw.Draw(im); f = lambda p: ((p[0] + 20) * S, (p[1] + 20) * S)
    d.polygon([f(p) for p in flat(outline(pts))], fill=body)
    for i, v in enumerate(veins + [stemline]):
        on = i == active or (i == 7 and active is not None); c = live if on else idle; w = (4.6 if on else 2.6) * S; q = [f(p) for p in flat(v)]
        d.line(q, fill=c, width=int(w), joint="curve")
        for e in (q[0], q[-1]): d.ellipse([e[0] - w / 2, e[1] - w / 2, e[0] + w / 2, e[1] + w / 2], fill=c)
    return im.resize((360, 360), Image.LANCZOS)
if __name__ == "__main__":
    cards = [card("#E9EDEE", "#B5432F", "#CF7360", "#fff", None), card("#F2B33D", "#DB9720", "#EBAF45", "#FFF4D6", 1), card("#0C7C74", "#1B9389", "#43ABA2", "#FFD98A", 2), card("#172124", "#A8402E", "#C4695A", "#fff", None)]
    im = Image.new("RGB", (360 * 4, 360))
    for i, c in enumerate(cards): im.paste(c, (360 * i, 0))
    im.save(sys.argv[1] if len(sys.argv) > 1 else "preview.png")
