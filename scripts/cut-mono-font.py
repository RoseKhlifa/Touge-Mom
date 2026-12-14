# Cuts LXGW WenKai Mono (regular) down to the characters numbers, versions,
# amounts and paths use, for the client UI (ui/src/fonts/wenkai-mono).
# Needs fontTools and brotli; <package dir> is an unpacked lxgw-wenkai-webfont
# npm package (1.7.0 ships the font v1.250):
#   python scripts/cut-mono-font.py <package dir> ui/src/fonts/wenkai-mono
import re
import shutil
import sys
from pathlib import Path

from fontTools import subset
from fontTools.ttLib import TTFont

pkg, out = Path(sys.argv[1]), Path(sys.argv[2])
want = set(range(0x20, 0x7F)) | {ord(c) for c in "·…—×"}


def faces(css_path):
    text = css_path.read_text(encoding="utf-8")
    for block in re.findall(r"@font-face\s*{(.*?)}", text, re.S):
        file = re.search(r"url\('\./files/([^']+)'\)", block).group(1)
        ranges = re.search(r"unicode-range:\s*([^;]+)", block).group(1)
        cps = set()
        for part in ranges.split(","):
            part = part.strip().upper().replace("U+", "")
            if "-" in part:
                a, b = part.split("-")
                cps.update(range(int(a, 16), int(b, 16) + 1))
            else:
                cps.add(int(part, 16))
        yield file, cps


def ranges_of(cps):
    runs = []
    for cp in sorted(cps):
        if runs and cp == runs[-1][-1] + 1:
            runs[-1].append(cp)
        else:
            runs.append([cp])
    return ", ".join(f"U+{r[0]:x}" if len(r) == 1 else f"U+{r[0]:x}-{r[-1]:x}" for r in runs)


rules, total, n = [], 0, 0
for file, cps in faces(pkg / "lxgwwenkaimono-regular.css"):
    need = want & cps
    if not need:
        continue
    n += 1
    font = TTFont(pkg / "files" / file)
    options = subset.Options()
    options.flavor = "woff2"
    options.layout_features = ["*"]
    options.name_IDs = ["*"]
    sub = subset.Subsetter(options)
    sub.populate(unicodes=need)
    sub.subset(font)
    name = f"lxgwwenkaimono-regular-{n}.woff2"
    font.flavor = "woff2"
    font.save(out / name)
    total += (out / name).stat().st_size
    rules.append(
        "@font-face {\n  font-family: 'LXGW WenKai Mono';\n  font-style: normal;\n  font-weight: 400;\n"
        f"  font-display: swap;\n  src: url('./{name}') format('woff2');\n  unicode-range: {ranges_of(need)};\n}}\n"
    )
    want -= need
header = ("/* LXGW WenKai Mono v" + (pkg / "VERSION").read_text().strip().lstrip("v") +
          " (SIL OFL 1.1, see OFL.txt), cut to the characters numbers, versions,\n"
          "   amounts and paths use, by scripts/cut-mono-font.py from the\n"
          "   lxgw-wenkai-webfont package. */\n")
with open(out / "lxgwwenkaimono-regular.css", "w", encoding="utf-8", newline="\n") as f:
    f.write(header + "\n".join(rules))
shutil.copyfile(pkg / "OFL.txt", out / "OFL.txt")
print(f"{n} faces, {total / 1024:.1f} KB; missing: {''.join(chr(c) for c in sorted(want))!r}")
