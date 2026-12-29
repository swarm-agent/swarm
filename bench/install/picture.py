"""Makes a PNG of what xwd wrote: python3 picture.py FROM TO. It fails if the screen is empty."""
import struct
import sys
import zlib

data = open(sys.argv[1], "rb").read()
head = struct.unpack(">25I", data[:100])
wide, high, line = head[4], head[5], head[12]
at = head[0] + head[19] * 12  # after the head and the colors
rows = bytearray()
for y in range(high):
    row = data[at + y * line : at + y * line + wide * 4]
    colors = bytearray(wide * 3)
    colors[0::3], colors[1::3], colors[2::3] = row[2::4], row[1::4], row[0::4]
    rows += b"\0" + colors
if len({bytes(rows[i : i + 3]) for y in range(high) for i in range(y * (wide * 3 + 1) + 1, (y + 1) * (wide * 3 + 1), 3)}) < 50:
    sys.exit("the screen is empty: it has fewer than 50 colors")


def part(name, what):
    return struct.pack(">I", len(what)) + name + what + struct.pack(">I", zlib.crc32(name + what))


with open(sys.argv[2], "wb") as f:
    f.write(b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", wide, high, 8, 2, 0, 0, 0)))
    f.write(part(b"IDAT", zlib.compress(bytes(rows))) + part(b"IEND", b""))
