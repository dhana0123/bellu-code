#!/usr/bin/env python3
"""Regenerates the binary fixtures (ELF, JAR, AI model headers). Run from this directory."""
import io, json, os, struct, zipfile, zlib

def w(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(data)

def varint(n):
    out = bytearray()
    while True:
        b = n & 0x7F
        n >>= 7
        out.append(b | (0x80 if n else 0))
        if not n:
            return bytes(out)

def go_record():
    info = (b"path\texample.com/app\nmod\texample.com/app\t(devel)\t\n"
            b"dep\tgithub.com/pkg/errors\tv0.9.1\th1:aa\n"
            b"dep\tgolang.org/x/text\tv0.3.0\th1:bb\n"
            b"=>\tgolang.org/x/text\tv0.3.7\th1:cc\n")
    framed = b"\x00" * 16 + info + b"\x00" * 16
    ver = b"go1.21.0"
    head = b"\xff Go buildinf:" + bytes([8, 2]) + b"\x00" * 16
    return head + varint(len(ver)) + ver + varint(len(framed)) + framed

def elf64(sections):
    """sections: list of (name, type, flags, data). Index 0 is the null section;
    the last is .shstrtab added here."""
    names = [b""] + [n.encode() for n, *_ in sections] + [b".shstrtab"]
    strtab = b""
    offs = []
    for n in names:
        offs.append(len(strtab))
        strtab += n + b"\x00"
    return strtab, offs

def build_elf(secs, shstr_flags=0, shstr_override=None):
    strtab, offs = elf64(secs)
    if shstr_override is not None:
        strtab_data = shstr_override
    else:
        strtab_data = strtab
    body = b""
    base = 64
    layout = []  # (name_off, type, flags, offset, size)
    layout.append((0, 0, 0, 0, 0))
    cur = base
    datas = []
    for i, (n, t, fl, data) in enumerate(secs):
        layout.append((offs[i + 1], t, fl, cur, len(data)))
        datas.append(data)
        cur += len(data)
    layout.append((offs[-1], 3, shstr_flags, cur, len(strtab_data)))
    datas.append(strtab_data)
    cur += len(strtab_data)
    cur = (cur + 7) & ~7
    shoff = cur
    out = bytearray(b"\x7fELF" + bytes([2, 1, 1, 0]) + b"\x00" * 8)
    out += struct.pack("<HHIQQQIHHHHHH", 2, 62, 1, 0, 0, shoff, 0, 64, 0, 0, 64, len(layout), len(layout) - 1)
    for d in datas:
        out += d
    out += b"\x00" * (shoff - len(out))
    for (no, t, fl, off, size) in layout:
        out += struct.pack("<IIQQQQIIQQ", no, t, fl, 0, off, size, 0, 0, 1, 0)
    return bytes(out)

# Go build info inside an ELF-looking file, twice (multi-arch style).
rec = go_record()
pad = lambda b: b + b"\x00" * (-len(b) % 16)
go = pad(b"\x7fELF" + b"\x00" * 60) + rec
go = pad(go) + pad(b"\x00" * 16) + rec
w("go_buildinfo/app.bin", go)

audit = {"packages": [
    {"name": "app", "version": "0.1.0", "source": "local", "kind": "runtime", "dependencies": [1], "root": True},
    {"name": "serde", "version": "1.0.1", "source": "crates.io", "kind": "runtime", "dependencies": [2]},
    {"name": "itoa", "version": "1.0.0", "source": "crates.io", "kind": "runtime", "dependencies": []},
]}
w("rust_audit/app.bin", build_elf([(".dep-v0", 1, 0, zlib.compress(json.dumps(audit).encode()))]))

# Section-name table flagged compressed, declaring 256 MiB inflated.
chdr = struct.pack("<IIQQ", 1, 0, 256 * 1024 * 1024, 1) + zlib.compress(b"\x00.shstrtab\x00")
w("elf_bomb/app.bin", build_elf([(".text", 1, 6, b"\x90" * 16)], shstr_flags=0x800, shstr_override=chdr))

def jar(entries):
    bio = io.BytesIO()
    with zipfile.ZipFile(bio, "w", zipfile.ZIP_DEFLATED) as z:
        for name, data in entries:
            z.writestr(zipfile.ZipInfo(name), data)
    return bio.getvalue()

def pp(g, a, v):
    return f"#Generated\ngroupId={g}\nartifactId={a}\nversion={v}\n".encode()

third = jar([("META-INF/maven/org.third/third/pom.properties", pp("org.third", "third", "9.9.9"))])
inner = jar([("META-INF/maven/org.inner/inner/pom.properties", pp("org.inner", "inner", "2.0.0")),
             ("lib/third.jar", third)])
outer = jar([("META-INF/maven/org.example/outer/pom.properties", pp("org.example", "outer", "1.0.0")),
             ("BOOT-INF/lib/inner.jar", inner)])
w("jar_nested/app.jar", outer)

slip = jar([("META-INF/maven/org.ok/ok/pom.properties", pp("org.ok", "ok", "1.0.0")),
            ("META-INF/maven/../../evil/pom.properties", pp("org.evil", "evil", "6.6.6")),
            ("../evil.jar", third)])
w("jar_zipslip/app.jar", slip)


# --- AI model fixtures (task 21.11): GGUF, safetensors, ONNX headers ---------
def _s(x):
    b = x.encode()
    return struct.pack("<Q", len(b)) + b


def _kv(k, v):
    return _s(k) + struct.pack("<I", 8) + _s(v)


def _ld(field, data):
    return varint(field << 3 | 2) + varint(len(data)) + data


def gen_models():
    kvs = (_kv("general.architecture", "llama") + _kv("general.name", "tinyllama")
           + _kv("general.version", "v1.1") + _kv("general.license", "apache-2.0")
           + _s("general.file_type") + struct.pack("<II", 4, 2)
           + _s("llama.context_length") + struct.pack("<IQ", 10, 2048))
    w("model_gguf/tinyllama.gguf",
      b"GGUF" + struct.pack("<IQQ", 3, 0, 6) + kvs + b"\0" * 64)
    # A header that declares 2**62 entries and a 2**40 byte string.
    w("model_gguf_bomb/bomb.gguf",
      b"GGUF" + struct.pack("<IQQ", 3, 0, 2 ** 62) + _s("general.name")
      + struct.pack("<I", 8) + struct.pack("<Q", 2 ** 40))
    h = json.dumps({"__metadata__": {"format": "pt", "name": "mini-bert", "version": "2",
                                      "license": "mit"},
                    "w": {"dtype": "F32", "shape": [1], "data_offsets": [0, 4]}}).encode()
    w("model_safetensors/mini-bert.safetensors", struct.pack("<Q", len(h)) + h + b"\0" * 4)
    w("model_safetensors_bad/broken.safetensors", struct.pack("<Q", 2 ** 40) + b"{}")
    w("model_onnx/resnet.onnx",
      varint(1 << 3) + varint(8) + _ld(2, b"pytorch") + _ld(3, b"2.1")
      + varint(5 << 3) + varint(3) + _ld(7, b"\x0a\x01x" * 10))
    w("model_onnx_bad/junk.onnx", b"\xff" * 11)


gen_models()
