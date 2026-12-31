"""Build an offline preview using the Mac relay's rule evaluator. Python 3.9+."""
from pathlib import Path
import base64
import gzip
import hashlib
import html
import os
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
with tempfile.TemporaryDirectory() as tmp:
    wasm = Path(tmp) / "rules.wasm"
    subprocess.run(
        ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
         "-ldflags=-s -w -buildid=", "-o", str(wasm), "core/rules.go", "core/preview_js.go"],
        check=True, cwd=ROOT, env=dict(env, GOOS="js", GOARCH="wasm", CGO_ENABLED="0"))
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
    "golang.org/x/net/publicsuffix\n" + (net / "LICENSE").read_text(),
    "Public Suffix List, publicsuffix.org, provided under MPL 2.0.\n"
    "https://www.mozilla.org/MPL/2.0/\n"
    "https://github.com/golang/net/tree/v0.39.0/publicsuffix",
    "Manrope (Fontsource 6.0.0)\n" + (WEB / "fonts/OFL.txt").read_text(),
])
page = (WEB / "preview.html").read_text()
for k, v in (
    ("STYLE", style),
    ("NOTICES", html.escape(notices)),
    ("DIGEST", encoded(hashlib.sha256(script.encode()).digest())),
    ("WASM", payload),
    ("SCRIPT", script),
):
    assert page.count("@@" + k + "@@") == 1
    page = page.replace("@@" + k + "@@", v)
assert "@@" not in page
(ROOT / "docs/index.html").write_bytes(page.encode())
print("Built docs/index.html", len(page.encode()), "bytes")
