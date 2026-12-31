# Build the offline preview

[Open in a browser](https://anthony-pan.github.io/routeguard-macos/?lang=en) · [Mac setup](../README.en.md) · [自定义清单](../docs/自定义分流.md)

The browser runs [the shared routing code](../core/rules.go) with a small [WebAssembly bridge](../core/preview_js.go). The build includes only those two Go files from the application. It leaves out the relay, VPN configuration reader, process manager and installer. The HTML contains its own CSS, script, compressed WebAssembly, font and notices. It does not send the entered names to a server.

## Build

From the repository root, use Go 1.26 or newer, Python 3.9+ and an available Go module cache. The initial Mac build fetches the pinned modules. To build only the web page, run `go mod download golang.org/x/net` first. The public build used Go 1.27.5. Open `docs/index.html` in a current browser with WebAssembly and gzip stream support.

```sh
python3 web/build.py
```

[build.py](build.py) compiles for `GOOS=js GOARCH=wasm`, uses the matching Go runtime, removes local paths, embeds the assets and writes the script digest into the page’s Content Security Policy. Changes to the toolchain or compression library can change the bytes. Edit the files in `web/` or `core/`, then rebuild. Avoid hand-editing the generated HTML.

The default domain groups live in `core/rules.go`. If those change, keep `browser/domains.json` and the expected test counts in sync, regenerate the extension’s default PAC and rerun the suites.

```sh
./routeguard build
.build/RouteGuardRelay --pac > .build/default.pac && cp .build/default.pac browser/route.pac
./routeguard test
python3 web/build.py
```

## Optional browser tests

On macOS, build the native program first. Use Node.js 22+ and Playwright. Initial setup downloads packages and browser binaries. After that, the suite opens only the local HTML in fresh, offline profiles.

```sh
npm install --prefix .build/web-check --no-save --ignore-scripts playwright@1.66.1
.build/web-check/node_modules/.bin/playwright install chromium firefox webkit
export NODE_PATH="$PWD/.build/web-check/node_modules"
for engine in chromium firefox webkit; do
  BROWSER="$engine" node --test web/verify.cjs
done
```

[The browser tests](verify.cjs) cover switch behavior, blocked states, errors, clean export, localization and nine viewport widths. Per engine, 124 hostnames × 8 switch combinations × 2 tunnel states × 2 proxy modes produce 3,968 comparisons with the native command. Both paths share Go code. These comparisons check the browser integration. The independent expectations and connection tests live in [policy_test.go](../core/policy_test.go), [gate_test.go](../core/gate_test.go) and [Rules.swift](../tests/Rules.swift).

## Notices

App sources are MIT licensed. Each built page carries the Go and x/net license notices, the [Public Suffix List](https://publicsuffix.org/list/) source reference and the [SIL Open Font License](fonts/OFL.txt). The Latin Manrope variable font is from `@fontsource-variable/manrope` 6.0.0. The installed Mac app does not need Node.js, Python or a browser to run.
