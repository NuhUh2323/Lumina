#!/usr/bin/env python3
"""Build a Lumina font subset from the Terminus 8x16 bitmap font."""
from pathlib import Path
import re
import struct
import sys


def main():
    source, psf_file, c_file = map(Path, sys.argv[1:])
    bdf = source.read_text(encoding="ascii")
    bitmaps = {
        int(codepoint): bytes.fromhex(bitmap)
        for codepoint, bitmap in re.findall(
            r"ENCODING (\d+)\n[^\n]*\n[^\n]*\nBBX 8 16 0 -4\nBITMAP\n"
            r"((?:[0-9A-Fa-f]{2}\n){16})ENDCHAR",
            bdf,
        )
    }
    bitmaps[0x263e] = bytes([
        0, 0x18, 0x30, 0x60, 0x60, 0x40, 0x40, 0x40,
        0x40, 0x60, 0x60, 0x38, 0x1e, 0x0c, 0, 0,
    ])
    boxes = list(map(ord, "─│┌┐└┘├┤┬┴┼═║╔╗╚╝╠╣╦╩╬░▒▓█"))
    mapping = boxes + [0] * (32 - len(boxes))
    mapping += [*range(32, 127), 0x263e, *range(0x410, 0x450), 0x401, 0x451]
    mapping += list(map(ord, "–—‘’“”…«»€№°±©®£×·•"))
    mapping += [code for code in range(0xc0, 0x100) if code not in mapping]
    mapping = mapping[:255] + [0xfffd]
    glyphs = b"".join(bitmaps[point] if point else bytes(16) for point in mapping)
    table = []
    for point in mapping:
        if point:
            table.append(point)
        table.append(0xffff)
    psf_file.write_bytes(b"\x36\x04\x02\x10" + glyphs + struct.pack(f"<{len(table)}H", *table))
    with c_file.open("w") as out:
        out.write("#include <stdint.h>\nconst unsigned char lumina_font[4096] = {\n")
        for i in range(0, len(glyphs), 16):
            out.write("    " + ", ".join(f"0x{v:02x}" for v in glyphs[i:i+16]) + ",\n")
        out.write("};\nconst uint16_t lumina_codepoints[256] = {\n")
        for i in range(0, len(mapping), 8):
            out.write("    " + ", ".join(f"0x{v:04x}" for v in mapping[i:i+8]) + ",\n")
        out.write("};\n")


if __name__ == "__main__":
    main()
