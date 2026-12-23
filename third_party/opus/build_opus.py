import os, subprocess, sys, concurrent.futures as cf

S = os.environ["LOCALAPPDATA"] + r"\AI-DEVELOPMENT\direct-stand"
SRC = S + r"\dl\opus-1.5.2"
OUT = S + r"\dl\opus-build"
CC = S + r"\llvm-mingw-20260922-ucrt-x86_64\bin\x86_64-w64-mingw32-clang.exe"
AR = S + r"\llvm-mingw-20260922-ucrt-x86_64\bin\llvm-ar.exe"
BS = chr(92)


def mk(name, var):
    lines = open(os.path.join(SRC, name), encoding="utf-8").read().replace(chr(13), "").split(chr(10))
    out, on = [], False
    for l in lines:
        if l.startswith(var + " ="):
            on = True
            l = l.split("=", 1)[1]
        if on:
            x = l.strip().rstrip(BS).strip()
            if x:
                out.append(x)
            if not l.rstrip().endswith(BS):
                break
    return out


files = (mk("celt_sources.mk", "CELT_SOURCES") + mk("silk_sources.mk", "SILK_SOURCES")
         + mk("silk_sources.mk", "SILK_SOURCES_FLOAT") + mk("opus_sources.mk", "OPUS_SOURCES")
         + mk("opus_sources.mk", "OPUS_SOURCES_FLOAT") + mk("lpcnet_sources.mk", "DEEP_PLC_SOURCES")
         + mk("lpcnet_sources.mk", "DRED_SOURCES"))
flags = ["-O2", "-DOPUS_BUILD", "-DUSE_ALLOCA", "-DHAVE_LRINTF", "-DHAVE_LRINT", "-DENABLE_DEEP_PLC", "-DENABLE_DRED",
         '-DPACKAGE_VERSION="1.5.2"', "-I" + SRC + r"\include", "-I" + SRC + r"\celt", "-I" + SRC + r"\silk",
         "-I" + SRC + r"\silk\float", "-I" + SRC + r"\dnn", "-I" + SRC, "-w"]
os.makedirs(OUT, exist_ok=True)


def comp(f):
    o = os.path.join(OUT, f.replace("/", "_").replace(".c", ".o"))
    r = subprocess.run([CC, "-c", os.path.join(SRC, f), "-o", o] + flags, capture_output=True, text=True)
    return f, o, r.returncode, r.stderr[-600:]


objs = []
with cf.ThreadPoolExecutor(8) as ex:
    for f, o, rc, err in ex.map(comp, files):
        if rc:
            print("FAIL", f, err)
            sys.exit(1)
        objs.append(o)
lib = os.path.join(OUT, "libopus.a")
if os.path.exists(lib):
    os.remove(lib)
subprocess.run([AR, "rcs", lib] + objs, check=True)
print(len(objs), "objects", os.path.getsize(lib), "bytes", lib)
