#!/usr/bin/env python3
"""Regenerates the binary OS package database fixtures (rpm SQLite, Berkeley DB
and NDB, Nix, winget). The text fixtures (dpkg, apk, pacman, ...) are plain
files. Run from this directory. Written from the format descriptions, not from
the reference tools' test data."""
import os, sqlite3, struct

HERE = os.path.dirname(os.path.abspath(__file__))


def w(path, data):
    path = os.path.join(HERE, path)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(data)


def cstr(s):
    return s.encode() + b"\0"


def rpm_header(name, version, release, arch, srpm, epoch=None, license=None,
               provides=(), requires=()):
    """One rpm header blob: il, dl, index entries, data."""
    entries = []  # (tag, type, count, bytes)
    entries.append((1000, 6, 1, cstr(name)))
    entries.append((1001, 6, 1, cstr(version)))
    entries.append((1002, 6, 1, cstr(release)))
    if epoch is not None:
        entries.append((1003, 4, 1, struct.pack(">I", epoch)))
    if license:
        entries.append((1014, 6, 1, cstr(license)))
    entries.append((1022, 6, 1, cstr(arch)))
    if srpm:
        entries.append((1044, 6, 1, cstr(srpm)))
    if provides:
        entries.append((1047, 8, len(provides), b"".join(cstr(p) for p in provides)))
    if requires:
        entries.append((1049, 8, len(requires), b"".join(cstr(p) for p in requires)))
    data = b""
    index = b""
    for tag, ty, count, b in entries:
        index += struct.pack(">IIII", tag, ty, len(data), count)
        data += b
    return struct.pack(">II", len(entries), len(data)) + index + data


def packages():
    big = [f"bigcap{i}-{'x' * 40}" for i in range(400)]
    return [
        rpm_header("gpg-pubkey", "5323552a", "6174f7a8", "(none)", None),
        rpm_header("openssl-libs", "3.0.7", "24.fc38", "x86_64", "openssl-3.0.7-24.fc38.src.rpm",
                   epoch=1, license="ASL 2.0",
                   provides=["openssl-libs", "libssl.so.3()(64bit)"], requires=["rpmlib(CompressedFileNames)", "/bin/sh"]),
        rpm_header("curl", "8.0.1", "1.fc38", "x86_64", "curl-8.0.1-1.fc38.src.rpm",
                   epoch=0, license="MIT", provides=["curl"],
                   requires=["libssl.so.3()(64bit)", "rpmlib(PayloadIsZstd)", "/usr/bin/sh"]),
        rpm_header("curl", "8.0.1", "1.fc38", "i686", "curl-8.0.1-1.fc38.src.rpm"),
        rpm_header("kernel-core", "6.2.9", "300.fc38", "x86_64", "(none)", provides=big),
    ]


def rpm_sqlite(path):
    full = os.path.join(HERE, path)
    os.makedirs(os.path.dirname(full), exist_ok=True)
    if os.path.exists(full):
        os.remove(full)
    db = sqlite3.connect(full)
    db.execute("PRAGMA journal_mode=DELETE")
    db.execute("CREATE TABLE Packages (hnum INTEGER PRIMARY KEY AUTOINCREMENT, blob BLOB NOT NULL)")
    for i, h in enumerate(packages(), 1):
        db.execute("INSERT INTO Packages (hnum, blob) VALUES (?, ?)", (i * 3, h))
    db.commit()
    db.execute("VACUUM")
    db.close()


def rpm_ndb(path):
    blobs = packages()
    out = bytearray(4096)
    out[0:4] = b"RpmP"
    struct.pack_into("<IIII", out, 4, 0, 1, 1, len(blobs) + 1)
    blocks = bytearray()
    base = 4096 // 16
    slots = []
    for i, b in enumerate(blobs, 1):
        off = base + len(blocks) // 16
        blk = b"BlbS" + struct.pack("<III", i, 1, len(b)) + b
        trailer = struct.pack("<II", 0, len(b)) + b"BlbE"
        blk += trailer
        blk += b"\0" * (-len(blk) % 16)
        blocks += blk
        slots.append((i, off, len(blk) // 16))
    pos = 32
    for idx, off, cnt in slots:
        out[pos:pos + 16] = b"Slot" + struct.pack("<III", idx, off, cnt)
        pos += 16
    w(path, bytes(out) + bytes(blocks))


def rpm_bdb(path, page=512):
    """A hash file: meta page, one hash page per record, overflow pages for the
    records that do not fit."""
    blobs = [b for b in packages()]
    pages = [bytearray(page)]
    meta = pages[0]
    struct.pack_into("<I", meta, 12, 0x00061561)
    struct.pack_into("<I", meta, 16, 9)
    struct.pack_into("<I", meta, 20, page)
    meta[25] = 8
    # The counter record rpm keeps under key 0.
    records = [struct.pack("<I", 0), struct.pack("<I", len(blobs) * 3)]
    items = [(struct.pack("<I", 0), struct.pack("<I", len(blobs) * 3))]
    for i, b in enumerate(blobs, 1):
        items.append((struct.pack("<I", i * 3), b))
    for key, data in items:
        pg = bytearray(page)
        n = len(pages)
        struct.pack_into("<I", pg, 8, n)
        pg[25] = 13
        key_item = b"\x01" + key
        if len(data) + 1 + len(key_item) + 4 + 26 <= page:
            data_item = b"\x01" + data
            overflow = []
        else:
            first = n + 1
            overflow = []
            chunk = page - 26
            for j in range(0, len(data), chunk):
                op = bytearray(page)
                struct.pack_into("<I", op, 8, first + len(overflow))
                op[25] = 7
                part = data[j:j + chunk]
                struct.pack_into("<H", op, 22, len(part))
                op[26:26 + len(part)] = part
                overflow.append(op)
            for k, op in enumerate(overflow):
                nxt = first + k + 1 if k + 1 < len(overflow) else 0
                struct.pack_into("<I", op, 16, nxt)
            data_item = b"\x03\0\0\0" + struct.pack("<II", first, len(data))
        end = page
        offs = []
        for it in (key_item, data_item):
            end -= len(it)
            pg[end:end + len(it)] = it
            offs.append(end)
        struct.pack_into("<H", pg, 20, 2)
        struct.pack_into("<H", pg, 22, end)
        for k, o in enumerate(offs):
            struct.pack_into("<H", pg, 26 + 2 * k, o)
        pages.append(pg)
        pages.extend(overflow)
    struct.pack_into("<I", meta, 32, len(pages) - 1)
    w(path, b"".join(bytes(p) for p in pages))


def nix_db(path):
    full = os.path.join(HERE, path)
    os.makedirs(os.path.dirname(full), exist_ok=True)
    if os.path.exists(full):
        os.remove(full)
    db = sqlite3.connect(full)
    db.execute("CREATE TABLE ValidPaths (id integer primary key autoincrement not null, "
               "path text unique not null, hash text not null, registrationTime integer not null, "
               "deriver text, narSize integer, ultimate integer, sigs text, ca text)")
    h = "0123456789abcdfghijklmnpqrsvwxyz"
    paths = [
        f"/nix/store/{h}-glibc-2.38-27",
        f"/nix/store/{h[1:] + h[0]}-openssl-3.0.12-dev",
        f"/nix/store/{h[::-1]}-openssl-3.0.12",
        f"/nix/store/{h}-hello-2.12.drv",
        f"/nix/store/{h}-source",
        f"/nix/store/{h}-bash-5.2-p15",
    ]
    for i, p in enumerate(paths, 1):
        db.execute("INSERT INTO ValidPaths (id, path, hash, registrationTime) VALUES (?,?,?,?)",
                   (i, p, "sha256:00", 0))
    db.commit()
    db.execute("VACUUM")
    db.close()


def winget_db(path):
    full = os.path.join(HERE, path)
    os.makedirs(os.path.dirname(full), exist_ok=True)
    if os.path.exists(full):
        os.remove(full)
    db = sqlite3.connect(full)
    for t, c in [("ids", "id"), ("names", "name"), ("monikers", "moniker"),
                 ("versions", "version"), ("channels", "channel")]:
        db.execute(f"CREATE TABLE {t} ({c} TEXT NOT NULL)")
    db.execute("CREATE TABLE manifest (id INT64 NOT NULL, name INT64 NOT NULL, moniker INT64 NOT NULL, "
               "version INT64 NOT NULL, channel INT64 NOT NULL, pathpart INT64, hash BLOB)")
    for t, c, v in [("ids", "id", "Microsoft.PowerToys"), ("ids", "id", "7zip.7zip"),
                    ("names", "name", "PowerToys"), ("names", "name", "7-Zip"),
                    ("monikers", "moniker", ""), ("versions", "version", "0.77.0"),
                    ("versions", "version", "23.01"), ("channels", "channel", "")]:
        db.execute(f"INSERT INTO {t} ({c}) VALUES (?)", (v,))
    db.execute("INSERT INTO manifest VALUES (1,1,1,1,1,NULL,NULL)")
    db.execute("INSERT INTO manifest VALUES (2,2,1,2,1,NULL,NULL)")
    db.commit()
    db.close()


if __name__ == "__main__":
    rpm_sqlite("os_rpm_sqlite/usr/lib/sysimage/rpm/rpmdb.sqlite")
    rpm_ndb("os_rpm_ndb/var/lib/rpm/Packages.db")
    rpm_bdb("os_rpm_bdb/var/lib/rpm/Packages")
    nix_db("os_nix/nix/var/nix/db/db.sqlite")
    winget_db("os_winget/Users/a/AppData/Local/Packages/Microsoft.DesktopAppInstaller_8wekyb3d8bbwe/LocalState/installed.db")
