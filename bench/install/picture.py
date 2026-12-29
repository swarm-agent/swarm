"""Makes a PNG of what xwd wrote: python3 picture.py FROM TO [START]. It fails if the screen is empty, and with START,
what xwd wrote while the app started, also if it still shows about the same: a sign that moves or another line of
text there is far less than a hundredth of the screen, and a page is far more."""
import struct
import sys
import zlib


def read(name):
    data = open(name, "rb").read()
    head = struct.unpack(">25I", data[:100])
    wide, high, line = head[4], head[5], head[12]
    at = head[0] + head[19] * 12  # after the head and the colors
    rows = bytearray()
    for y in range(high):
        row = data[at + y * line : at + y * line + wide * 4]
        colors = bytearray(wide * 3)
        colors[0::3], colors[1::3], colors[2::3] = row[2::4], row[1::4], row[0::4]
        rows += b"\0" + colors
    return wide, high, rows


wide, high, rows = read(sys.argv[1])
if len({bytes(rows[i : i + 3]) for y in range(high) for i in range(y * (wide * 3 + 1) + 1, (y + 1) * (wide * 3 + 1), 3)}) < 50:
    sys.exit("the screen is empty: it has fewer than 50 colors")


def part(name, what):
    return struct.pack(">I", len(what)) + name + what + struct.pack(">I", zlib.crc32(name + what))


with open(sys.argv[2], "wb") as f:
    f.write(b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", wide, high, 8, 2, 0, 0, 0)))
    f.write(part(b"IDAT", zlib.compress(bytes(rows))) + part(b"IEND", b""))

if len(sys.argv) > 3:
    start = read(sys.argv[3])[2]
    # Without the byte in front of each row.
    other = sum(rows[i : i + 3] != start[i : i + 3] for y in range(high) for i in range(y * (wide * 3 + 1) + 1, (y + 1) * (wide * 3 + 1), 3))
    print(f"{other} of {wide * high} pixels are others than while it started")
    if other < wide * high / 100:
        sys.exit("it still shows the start")
