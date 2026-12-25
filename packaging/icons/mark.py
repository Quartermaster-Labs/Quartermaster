#!/usr/bin/env python3
"""The quartermaster mark, as geometry.

The mark is one loop of rope that crosses over itself and reads as a Q. It exists
in three forms, and which one a surface gets is a property of the surface, not a
style choice:

  naked   transparent, no ground. For surfaces that already have one and are
          small: the in-app title bar, the browser tab.
  plated  on a dark rounded box with a slight diagonal gradient. For surfaces
          that sit on somebody else's background: taskbar, desktop, installer.
  symbolic  one flat colour, which the Linux panel replaces with its own.

One weight at every size. A thicker drawing without the gap was tried for 16px and
turned down: the mark should be the same shape everywhere.

The line is declared once, as how sharply it bends along its length, and walked
once into points. Both the PNGs and the SVGs are made from the outline around
those, so the two agree. Bend is what is declared, not
points or control handles, because a line whose bend changes gradually has no
visible joints, and that is what makes it look like rope.
"""
import math

S = 256                       # the design grid; every number below is on it

O_BRAND = "#FF6A2B"           # the site accent, for a mark in one flat colour
O_FROM, O_TO = "#FF8848", "#F4560F"           # rope gradient, top to bottom
PLATE_FROM, PLATE_TO = "#262A31", "#141519"   # plate gradient, top-left to bottom-right
PLATE_RADIUS = 0.22           # corner radius, as a fraction of the side

STEP = 0.25                   # distance between two points on the line
RING_R = 67.0                 # the Q's bowl, a true circle
START = 172.0                 # where the line begins on it, in degrees
# After the bowl: (length, bend at its end). Tighter, held, eased through into the
# opposite bend, and let out.
CURL = ((46.14, 0.04175), (31.90, 0.04175), (84.06, -0.01564), (57.79, -0.00860))

WIDTH, GAP, FILL = 20.0, 7.0, 0.68            # rope, air beside the crossing, share of the plate
SYMBOLIC_FILL = 0.74          # 16 in 22, like the icons next to it


def _line():
    """The rope as (x, y, heading), a point every STEP."""
    a = math.radians(START)
    x, y, th = RING_R * math.cos(a), RING_R * math.sin(a), a + math.pi / 2
    bends = [1 / RING_R] * int(RING_R * math.radians(450 - START) / STEP)
    k0 = 1 / RING_R
    for length, k1 in CURL:
        n = int(length / STEP)
        for i in range(n):
            u = i / n
            bends.append(k0 + (k1 - k0) * u * u * (3 - 2 * u))
        k0 = k1
    pts = []
    for k in bends:
        pts.append((x, y, th))
        th += k * STEP
        x += math.cos(th) * STEP
        y += math.sin(th) * STEP
    return pts


LINE = _line()


def _crossing():
    """Where the tail passes over the bowl: (index on the bowl, index on the tail)."""
    bowl = int(RING_R * math.radians(450 - START) / STEP)
    return min(((i, j) for j in range(bowl + 400, len(LINE), 2) for i in range(0, bowl, 2)),
               key=lambda c: math.dist(LINE[c[0]][:2], LINE[c[1]][:2]))


def _at(i, side):
    """The point beside the line at index i: side -1 to 1 spans the rope."""
    x, y, a = LINE[i]
    return x - side * WIDTH / 2 * math.sin(a), y + side * WIDTH / 2 * math.cos(a)


def _cut(step):
    """Where the bowl stops to let the tail pass, walking from the crossing.

    The stop differs across the rope's width, because the tail crosses at a slant.
    """
    under, over = _crossing()
    tail = [p[:2] for p in LINE[over - 200:over + 200]]
    edge = []
    for side in (1, 0.75, 0.5, 0.25, 0, -0.25, -0.5, -0.75, -1):
        i = under
        while min(math.dist(_at(i, side), q) for q in tail) < WIDTH / 2 + GAP:
            i += step
        edge.append((i, side))
    return edge


BEFORE, AFTER = _cut(-1), _cut(1)       # the two sides of the gap
LAST = len(LINE) - 1


def _fit(fill):
    """Scale and offset that centre the rope, filling this share of the canvas."""
    xs, ys = [p[0] for p in LINE], [p[1] for p in LINE]
    k = S * fill / (max(max(xs) - min(xs), max(ys) - min(ys)) + WIDTH)
    return k, S / 2 - k * (max(xs) + min(xs)) / 2, S / 2 - k * (max(ys) + min(ys)) / 2


def _rgb(h):
    return tuple(int(h[i:i + 2], 16) for i in (1, 3, 5))


# ------------------------------------------------------------------ raster
def _draw(size, fill):
    from PIL import Image, ImageDraw

    ss = 8 if size <= 64 else 4
    n = size * ss
    k, ox, oy = _fit(fill)
    f = n / S

    mask = Image.new("L", (n, n), 0)
    d = ImageDraw.Draw(mask)

    def at(i, side):
        x, y = _at(i, side)
        return (x * k + ox) * f, (y * k + oy) * f

    def side(i, j, which):
        return [at(m, which) for m in range(i, j, 4 if j > i else -4)]

    d.polygon(side(0, BEFORE[0][0], 1) + [at(*e) for e in BEFORE] + side(BEFORE[-1][0], 0, -1), fill=255)
    d.polygon(side(AFTER[0][0], LAST, 1) + side(LAST, AFTER[-1][0], -1) + [at(*e) for e in reversed(AFTER)], fill=255)
    r = WIDTH * k * f / 2
    for i in (0, LAST):
        x, y = at(i, 0)
        d.ellipse([x - r, y - r, x + r, y + r], fill=255)
    mask = mask.resize((size, size), Image.LANCZOS)

    ys = [p[1] * k + oy for p in LINE]
    top, bottom = (min(ys) - WIDTH * k / 2) * size / S, (max(ys) + WIDTH * k / 2) * size / S
    a, b = _rgb(O_FROM), _rgb(O_TO)
    ink = Image.new("RGB", (1, size))
    for y in range(size):
        t = min(max((y + 0.5 - top) / (bottom - top), 0), 1)
        ink.putpixel((0, y), tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(3)))
    img = ink.resize((size, size)).convert("RGBA")
    img.putalpha(mask)
    return img


def render(size):
    """The naked mark, as an RGBA image on transparency."""
    return _draw(size, 1.0)


def render_plated(size, fill=FILL):
    """The mark on its dark rounded plate, filling this share of it."""
    from PIL import Image, ImageDraw

    a, b = _rgb(PLATE_FROM), _rgb(PLATE_TO)
    grad = Image.new("RGB", (size, size))
    px = grad.load()
    span = 2 * (size - 1) or 1
    for y in range(size):
        for x in range(size):
            t = (x + y) / span
            px[x, y] = tuple(int(a[i] + (b[i] - a[i]) * t) for i in range(3))

    k = 4                                 # the corners need antialiasing
    mask = Image.new("L", (size * k, size * k), 0)
    ImageDraw.Draw(mask).rounded_rectangle(
        [0, 0, size * k - 1, size * k - 1], radius=int(size * k * PLATE_RADIUS), fill=255)

    out = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    out.paste(grad, (0, 0), mask.resize((size, size), Image.LANCZOS))
    out.alpha_composite(_draw(size, fill))
    return out


# --------------------------------------------------------------------- svg
def _outline(k, ox, oy):
    """The rope as two filled shapes, either side of the gap.

    Filled, not stroked: GNOME recolours a symbolic icon's fills only.
    """
    def xy(x, y):
        return f"{x * k + ox:.2f} {y * k + oy:.2f}"

    def side(i, j, which):
        """Cubics along one side. The headings are known, so each handle is exact."""
        n = max(round(abs(j - i) / 64), 1)
        idx = [i + (j - i) * m // n for m in range(n + 1)]
        d = ""
        for a, b in zip(idx, idx[1:]):
            (x0, y0), (x1, y1), t0, t1 = _at(a, which), _at(b, which), LINE[a][2], LINE[b][2]
            h = ((b - a) * STEP - which * WIDTH / 2 * (t1 - t0)) / 3
            d += (f"C{xy(x0 + h * math.cos(t0), y0 + h * math.sin(t0))} "
                  f"{xy(x1 - h * math.cos(t1), y1 - h * math.sin(t1))} {xy(x1, y1)}")
        return d

    def across(edge):
        return "".join("L" + xy(*_at(*e)) for e in edge)

    def end(i, which):
        r = f"{WIDTH * k / 2:.2f}"
        return f"A{r} {r} 0 0 0 {xy(*_at(i, which))}"

    return ("M" + xy(*_at(0, 1)) + side(0, BEFORE[0][0], 1) + across(BEFORE[1:])
            + side(BEFORE[-1][0], 0, -1) + end(0, 1) + "z"
            + "M" + xy(*_at(*AFTER[0])) + side(AFTER[0][0], LAST, 1) + end(LAST, -1)
            + side(LAST, AFTER[-1][0], -1) + across(AFTER[-2:0:-1]) + "z")


def _body(fill):
    """The rope in its gradient: (defs, markup)."""
    fit = _fit(fill)
    r = WIDTH * fit[0] / 2
    ys = [p[1] * fit[0] + fit[2] for p in LINE]
    return (f'<linearGradient id="rope" gradientUnits="userSpaceOnUse" x1="0" y1="{min(ys) - r:.2f}" '
            f'x2="0" y2="{max(ys) + r:.2f}"><stop offset="0" stop-color="{O_FROM}"/>'
            f'<stop offset="1" stop-color="{O_TO}"/></linearGradient>',
            f'<path d="{_outline(*fit)}" fill="url(#rope)"/>')


def _open(size, attrs=""):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {S} {S}" '
            f'width="{size}" height="{size}"{attrs}>')


def svg():
    """The naked mark."""
    defs, body = _body(1.0)
    return f"{_open(S)}\n<defs>{defs}</defs>\n{body}\n</svg>\n"


def svg_plated():
    """The mark on its plate."""
    defs, body = _body(FILL)
    return (f'{_open(S)}\n<defs><linearGradient id="plate" x1="0%" y1="0%" x2="100%" y2="100%">'
            f'<stop offset="0" stop-color="{PLATE_FROM}"/><stop offset="1" stop-color="{PLATE_TO}"/>'
            f'</linearGradient>{defs}</defs>\n'
            f'<rect width="{S}" height="{S}" rx="{S * PLATE_RADIUS:g}" fill="url(#plate)"/>\n'
            f'{body}\n</svg>\n')


def svg_inline(size, attrs=""):
    """One line, for pasting into a page's markup: the site header's brand mark.

    Drawn in currentColor, so the light theme's deliberately darker orange applies
    to it too instead of the app's bright one washing out on cream.
    """
    return (_open(size, " " + attrs.strip() if attrs else "")
            + f'<path d="{_outline(*_fit(1.0))}" fill="currentColor"/></svg>')


def svg_symbolic():
    """The Linux tray icon, which the desktop paints in its panel's text colour.

    KDE does that by the style's id and class, GNOME by the "-symbolic" in the
    file name. The colour below is only what a program that does neither shows.
    """
    return (f'{_open(22)}\n<style type="text/css" id="current-color-scheme">'
            f'.ColorScheme-Text {{ color: #232629; }}</style>\n'
            f'<path class="ColorScheme-Text" fill="currentColor" d="{_outline(*_fit(SYMBOLIC_FILL))}"/>\n</svg>\n')
