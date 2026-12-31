"""Build an offline preview using the Mac relay's rule evaluator. Python 3.9+."""
from pathlib import Path
import base64
import gzip
import hashlib
import html
import os
import re
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "web"
env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local")


def go(*args):
    return subprocess.check_output(["go", *args], cwd=ROOT, env=env).decode().strip()


def encoded(raw):
    return base64.b64encode(raw).decode("ascii")


goroot = Path(go("env", "GOROOT"))
net = Path(go("list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "golang.org/x/net"))
page = (WEB / "preview.html").read_text()


def browser_module(work):
    """Compile only the suffix matcher, omitting its unrelated HTTP adapter.

    x/net/publicsuffix declares List as a cookiejar.PublicSuffixList. The
    explicit type pulls net/http into Wasm even though we call PublicSuffix
    directly. Use a temporary copy, leaving the module cache and Mac build
    untouched. If upstream changes, fall back to the unmodified package.
    """
    source = net / "publicsuffix"
    code = (source / "list.go").read_text()
    lines = ('\t"net/http/cookiejar"\n', 'var List cookiejar.PublicSuffixList = list{}')
    if not all(code.count(line) == 1 for line in lines):
        return ROOT
    package = work / "net/publicsuffix"
    package.mkdir(parents=True)
    shutil.copyfile(net / "go.mod", work / "net/go.mod")
    shutil.copyfile(source / "table.go", package / "table.go")
    shutil.copytree(source / "data", package / "data", copy_function=shutil.copyfile)
    (package / "list.go").write_text(
        code.replace(lines[0], "").replace(lines[1], "var List = list{}"))
    (work / "go.mod").write_text((ROOT / "go.mod").read_text()
                                + "\nreplace golang.org/x/net => ./net\n")
    shutil.copyfile(ROOT / "go.sum", work / "go.sum")
    (work / "core").mkdir()
    for f in ("rules.go", "preview_js.go"):
        shutil.copyfile(ROOT / "core" / f, work / "core" / f)
    return work


with tempfile.TemporaryDirectory() as tmp:
    work = Path(tmp)
    wasm = work / "rules.wasm"
    # Use the original, pinned module for the precomputed sample cases.
    shutil.copyfile(ROOT / "core/rules.go", work / "rules.go")
    shutil.copyfile(WEB / "samples.go", work / "samples.go")
    hosts = re.findall(r'data-host="([^"]+)"', page)
    default = re.search(r'<textarea id="domains"[^>]*>([^<]+)</textarea>', page)[1]
    assert len(hosts) == len(set(hosts)) == 4
    samples = go("run", "-mod=readonly", str(work / "rules.go"),
                 str(work / "samples.go"), default, *hosts)
    subprocess.run(
        ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
         "-ldflags=-s -w -buildid=", "-o", str(wasm), "core/rules.go", "core/preview_js.go"],
        check=True, cwd=browser_module(work),
        env=dict(env, GOOS="js", GOARCH="wasm", CGO_ENABLED="0"))
    binary = wasm.read_bytes()
    assert b"/Users/" not in binary and b"/home/" not in binary
    # mtime and OS code are fixed to avoid host-specific gzip header differences.
    packed = bytearray(gzip.compress(binary, compresslevel=9, mtime=0))
    packed[9] = 255
    payload = encoded(packed)

style = (WEB / "preview.css").read_text().replace(
    "@@FONT@@", encoded((WEB / "fonts/manrope.woff2").read_bytes()))
runtime = (goroot / "lib/wasm/wasm_exec.js").read_text()
script = runtime + "\n" + (WEB / "preview.js").read_text()
assert "</script" not in script.lower()
notices = "\n\n".join([
    (ROOT / "LICENSE").read_text(),
    "Go runtime and wasm_exec.js\n" + (goroot / "LICENSE").read_text(),
    "golang.org/x/net/publicsuffix (HTTP cookie jar type omitted in the web build)\n"
    + (net / "LICENSE").read_text(),
    "Public Suffix List, publicsuffix.org, provided under MPL 2.0.\n"
    "https://www.mozilla.org/MPL/2.0/\n"
    "https://github.com/golang/net/tree/v0.39.0/publicsuffix",
    "Manrope (Fontsource 6.0.0)\n" + (WEB / "fonts/OFL.txt").read_text(),
])
for k, v in (
    ("STYLE", style),
    ("NOTICES", html.escape(notices)),
    ("DIGEST", encoded(hashlib.sha256(script.encode()).digest())),
    ("WASM", payload),
    ("SAMPLES", samples),
    ("SCRIPT", script),
):
    assert page.count("@@" + k + "@@") == 1
    page = page.replace("@@" + k + "@@", v)
assert "@@" not in page
(ROOT / "docs/index.html").write_bytes(page.encode())
print("Built docs/index.html", len(page.encode()), "bytes")
