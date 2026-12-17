#!/usr/bin/env python3
# Writes ONISM's icons (python3 android/tools/make-icons.py): the launcher
# icons to choose from (Android vectors + adaptive icons), their previews for
# Settings, and the app's own mark (web icons, notification and widget marks).
#
# One family, one pattern: a guardian's face in the shape of a shield, two
# eyes, and a keyhole where the mouth would be: it keeps your secrets. Only
# the top of the head (ears, horns, a crest) and the colour change. Paths are
# on a 24 grid and drawn at half size in the middle of the 108dp launcher
# layer, inside every mask's safe zone.
#
# A new icon also needs an <activity-alias> in AndroidManifest.xml and its
# name in NativeBridge.ICONS and in APP_ICONS (app.js).
import os, subprocess, sys
ROOT = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
RES = ROOT + "/android/res"; WEBI = ROOT + "/internal/serve/web/icons"; WEB = WEBI + "/app"
os.makedirs(WEB, exist_ok=True)

# The shared face: from the top right corner down, round the shield's point, and up.
JAW = "V13.2C19 17.2 15.9 19.9 12 21.2C8.1 19.9 5 17.2 5 13.2Z"
EYES = "M7.750 12.200a1.350 1.350 0 1 0 2.700 0a1.350 1.350 0 1 0-2.700 0ZM13.550 12.200a1.350 1.350 0 1 0 2.700 0a1.350 1.350 0 1 0-2.700 0Z"
KEYHOLE = "M12 14.650a0.950 0.950 0 0 1 0.500 1.760l0.450 1.690h-1.900l0.450-1.690a0.950 0.950 0 0 1 0.500-1.760Z"
ROUND_TOP = "M5 9.200Q5 7 7.600 7H16.400Q19 7 19 9.200"
def face(top, eyes=EYES, extra=""): return top + JAW + eyes + KEYHOLE + extra

CAT = face("M5 3.800L9.400 7.400Q12 6.800 14.600 7.400L19 3.800")
OWL = face("M5 4.400Q5.800 7.300 8.600 7.400Q12 6.700 15.400 7.400Q18.200 7.300 19 4.400",
           "M6.700 12.100a2.300 2.300 0 1 0 4.600 0a2.300 2.300 0 1 0-4.600 0ZM8 12.100a1 1 0 1 0 2 0a1 1 0 1 0-2 0Z"
           "M12.700 12.100a2.300 2.300 0 1 0 4.600 0a2.300 2.300 0 1 0-4.600 0ZM14 12.100a1 1 0 1 0 2 0a1 1 0 1 0-2 0Z")
FOX = face("M5 2.900L9.600 7.600Q12 7 14.400 7.600L19 2.900", extra="M6.100 5.600L8 7.500L6.100 8.200ZM17.900 5.600L16 7.500L17.900 8.200Z")
PLAIN = face(ROUND_TOP)
ONI = face(ROUND_TOP, "M7.500 11.100L10.800 12.400V13a1 1 0 0 1-1 1H8.500a1 1 0 0 1-1-1ZM16.500 11.100L13.200 12.400V13a1 1 0 0 0 1 1H15.500a1 1 0 0 0 1-1Z")
KNIGHT = face("M5 10.400C5 8 7.600 7 12 7C16.400 7 19 8 19 10.400", "M7.600 11.300h8.800v1.700H7.600Z")
BEAR_EARS = ("M4.100 6.400a2.500 2.500 0 1 0 5 0a2.500 2.500 0 1 0-5 0ZM5.500 6.400a1.100 1.100 0 1 0 2.200 0a1.100 1.100 0 1 0-2.200 0Z"
             "M14.900 6.400a2.500 2.500 0 1 0 5 0a2.500 2.500 0 1 0-5 0ZM16.300 6.400a1.100 1.100 0 1 0 2.200 0a1.100 1.100 0 1 0-2.200 0Z")
DOG_EARS = "M5.800 7.300C3 7.300 2.300 10 2.800 13.600C3 14.900 4.500 15 5 13.900ZM18.200 7.300C21 7.300 21.700 10 21.200 13.600C21 14.900 19.500 15 19 13.900Z"
ONI_HORNS = "M6.900 7.600Q5.500 5 6.500 2.500Q8.500 4.500 10.100 7.200ZM17.100 7.600Q18.500 5 17.500 2.500Q15.500 4.500 13.900 7.200Z"
ROBOT_BITS = "M11.400 4.400h1.200v2.800h-1.200ZM10.700 3.500a1.300 1.300 0 1 0 2.600 0a1.300 1.300 0 1 0-2.600 0ZM3.200 10.400h1.300v3.200H3.200ZM19.500 10.400h1.300v3.200h-1.300Z"
PLUME = "M8.800 7.300C8.800 4.400 10.900 2.700 14 2.700C15.700 2.700 16.800 3.500 17.200 4.600C15.200 4.400 14.300 5.500 14.300 7.300Z"
SHIELD = "M12 2.5L19.2 5.1Q19.6 5.25 19.6 5.7V11.2C19.6 16 16.5 19.9 12 21.5C7.5 19.9 4.4 16 4.4 11.2V5.7Q4.4 5.25 4.8 5.1ZM9.136 7.264L13.173 11.300L9.136 15.336L7.864 14.064L10.627 11.300L7.864 8.536ZM13.2 13.6h3.5v1.8h-3.5z"

W = "#FFFFFF"
# name, (background from, to), layers of (path, colour); the first one is the app's own.
ICONS = [
    ("oni", ("#FF5D6C", "#8E1538"), [(ONI_HORNS, "#FFD98A"), (ONI, W)]),
    ("cat", ("#4C97FF", "#1D5CE0"), [(CAT, W)]),
    ("sunset", ("#FFB84D", "#F0508A"), [(CAT, W)]),
    ("owl", ("#8B7BFF", "#4B2FD6"), [(OWL, W)]),
    ("fox", ("#FF9A3D", "#E0352B"), [(FOX, W)]),
    ("bear", ("#2EE6A8", "#0B8F6C"), [(BEAR_EARS, W), (PLAIN, W)]),
    ("dog", ("#FF7EB6", "#8A3FFC"), [(DOG_EARS, "#FFD9EC"), (PLAIN, W)]),
    ("robot", ("#2B3558", "#0E1226"), [(ROBOT_BITS, "#7FB2FF"), (PLAIN, W)]),
    ("knight", ("#93A4C8", "#46527A"), [(PLUME, "#FF7D8D"), (KNIGHT, W)]),
    ("shield", ("#4C97FF", "#1D5CE0"), [(SHIELD, W)]),
]

def vector(layers, note, size=108, scale=0.5, colour=None):
    out = ['<?xml version="1.0" encoding="utf-8"?>', f'<!-- {note} (made by android/tools/make-icons.py) -->',
           '<vector xmlns:android="http://schemas.android.com/apk/res/android"',
           f'    android:width="{size}dp" android:height="{size}dp" android:viewportWidth="24" android:viewportHeight="24">']
    pad = "    "
    if scale != 1:
        out.append(f'    <group android:pivotX="12" android:pivotY="12" android:scaleX="{scale}" android:scaleY="{scale}">'); pad = "        "
    for d, fill in layers:
        out.append(f'{pad}<path android:fillColor="#FF{(colour or fill)[1:]}" android:fillType="evenOdd" android:pathData="{d}" />')
    if scale != 1: out.append('    </group>')
    return "\n".join(out + ['</vector>', ''])

def grad(bg): return (f'<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="{bg[0]}"/>'
                      f'<stop offset="1" stop-color="{bg[1]}"/></linearGradient></defs>')
def paths(layers): return "".join(f'<path fill="{fill}" fill-rule="evenodd" d="{d}"/>' for d, fill in layers)

for i, (name, bg, layers) in enumerate(ICONS):
    suffix = "" if i == 0 else "_" + name
    open(f"{RES}/drawable/ic_fg{suffix}.xml", "w").write(vector(layers, "Launcher icon, the picture: " + name))
    open(f"{RES}/drawable/ic_bg{suffix}.xml", "w").write(
        '<?xml version="1.0" encoding="utf-8"?>\n<shape xmlns:android="http://schemas.android.com/apk/res/android" android:shape="rectangle">\n'
        f'    <gradient android:angle="315" android:startColor="{bg[0]}" android:endColor="{bg[1]}" />\n</shape>\n')
    open(f"{RES}/mipmap-anydpi-v26/ic_launcher{suffix}.xml", "w").write(
        '<?xml version="1.0" encoding="utf-8"?>\n<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">\n'
        f'    <background android:drawable="@drawable/ic_bg{suffix}" />\n    <foreground android:drawable="@drawable/ic_fg{suffix}" />\n'
        f'    <monochrome android:drawable="@drawable/ic_fg{suffix}" />\n</adaptive-icon>\n')
    # The preview shows what a launcher shows: the middle two thirds.
    open(f"{WEB}/{name}.svg", "w").write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="18 18 72 72">{grad(bg)}'
        f'<rect x="18" y="18" width="72" height="72" fill="url(#g)"/><g transform="translate(27 27) scale(2.25)">{paths(layers)}</g></svg>\n')

# The app's own mark, everywhere else: the first icon.
name, bg, layers = ICONS[0]
one = [(d, W) for d, _ in layers]
open(f"{RES}/drawable/ic_logo.xml", "w").write(vector(one, "ONISM mark, one colour (the widget, autofill rows)", 24, 1))
open(f"{RES}/drawable/ic_stat.xml", "w").write(vector(one, "ONISM mark, one colour (notifications)", 24, 1))
if os.path.exists(f"{RES}/drawable/ic_mono.xml"): os.remove(f"{RES}/drawable/ic_mono.xml")
svg = lambda rx, tr: (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512">\n{grad(bg)}\n'
                      f'<rect width="512" height="512" rx="{rx}" fill="url(#g)"/>\n<g transform="{tr}">{paths(layers)}</g>\n</svg>\n')
open(f"{WEBI}/icon.svg", "w").write(svg(116, "translate(58 58) scale(16.5)"))
tmp = WEBI + "/.maskable.svg"
open(tmp, "w").write(svg(0, "translate(112 112) scale(12)"))
for src, size, out in [(WEBI + "/icon.svg", 192, "icon-192.png"), (WEBI + "/icon.svg", 512, "icon-512.png"), (tmp, 512, "icon-maskable-512.png")]:
    subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), src, "-o", f"{WEBI}/{out}"], check=True)
os.remove(tmp)
print(" ".join(n for n, *_ in ICONS))
