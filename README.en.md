# RouteGuard for macOS

**Give selected HTTPS destinations their own WireGuard route.** Use the Mac menu bar to cut off one group of proxied connections while the other groups keep working. The browser and CLI let you test the rules without connecting to a VPN.

[Try the offline-capable preview](https://anthony-pan.github.io/routeguard-macos/?lang=en) · [Get the source](https://github.com/Anthony-Pan/routeguard-macos/releases) · [中文说明](README.md)

[![RouteGuard models a custom domain using the shared WireGuard tunnel, with separate switches for two built-in groups and one custom list.](docs/preview.png)](https://anthony-pan.github.io/routeguard-macos/?lang=en)

## Try it in a minute

Open the [preview](https://anthony-pan.github.io/routeguard-macos/?lang=en). Turn off **Custom domains**. The simulated request to `api.docs.example.org` is blocked. Choose **Claude** and it still uses the tunnel. Toggle **Tunnel available** off and that request is blocked too. Choose **Unlisted** and switch between automatic and explicit proxy modes.

| HTTPS on port 443 | Automatic proxy (PAC) | Explicit proxy |
| --- | --- | --- |
| Matched and enabled | Attempt the shared tunnel | Attempt the shared tunnel |
| Matched but group off or tunnel unavailable | Refuse the request | Refuse the request |
| Outside the list | Use the system route | Refuse the request |

The system route may include an existing VPN. The [local relay](core/main.go) does not retry failed tunnel requests on an ordinary connection. This holds only for traffic that reaches that relay. Apps can ignore proxy settings. Independent DNS, UDP, WebRTC, virtual machines and other profiles are outside this guarantee. **No device-wide kill switch or per-process routing is implied.** The preview cannot inspect your Mac, verify an exit IP or tell whether an application honors a proxy.

## The menu bar

<img src="docs/menu-en.png" width="340" alt="The native menu with Claude off and both other groups enabled, rendered with sample data.">

The panel above uses sample data. The native menu follows your Mac’s preferred language, with English for non-Chinese locales. The Chrome popup follows its own browser language and includes a language switch. The command-line installer prints messages in Chinese. English commands are shown below.

## Build and check offline

Use macOS, Xcode Command Line Tools and Go 1.26 or later. Build on your own Mac as a regular user. The first build downloads Go dependencies. The programs are ad hoc signed for local use. This repository includes no provider access, keys or signed installer.

```sh
git clone https://github.com/Anthony-Pan/routeguard-macos.git
cd routeguard-macos
./routeguard build
./routeguard test
./routeguard plan --offline chatgpt.com news.example.net
```

The test uses temporary directories, synthetic tunnel peers and loopback traffic. It does not register a login agent. With the simulated outage, the command reports `blocked` for ChatGPT and `system` for the unlisted host.

### Your own domains

Edit the list in the preview and choose **Export .txt**. Plain ASCII domains only, one per line, with subdomains included. A full-line `#` comment is allowed. The limit is 64 domains and 8 KiB. The parser rejects invalid names, addresses, wildcards, public suffixes from its bundled snapshot, and overlaps with other rules. The two built-in groups contain [39 domains](browser/domains.json). Only an explicit list adds a third group.

```sh
LIST="$HOME/Downloads/domains.routeguard.txt"
./routeguard plan --domains "$LIST" api.docs.example.org
./routeguard plan --domains "$LIST" --off custom --json docs.example.org chatgpt.com
./routeguard plan --explicit news.example.net
```

The examples assume the exported sample list. Replace the test hostnames to match your file. Put flags before up to 128 domains. `--off` takes `claude`, `google-openai`, `custom`, `all` or comma-separated groups. All simulations start with switches enabled unless told otherwise. They ignore installed settings. The [web preview](web/README.md) compiles the same [Go rules](core/rules.go) to WebAssembly. The exported list contains only normalized names.

**Keep lists outside the checkout.** The installed PAC script is readable by other processes on the same Mac through the loopback listener. Avoid sensitive hostnames. Shell history can also retain arguments. Never paste a private profile into a web page.

## Optional installation

Read through [recovery](#recovery) before changing anything. If a company policy, existing proxy or another extension controls your network, check with its administrator first. Use a WireGuard profile you are authorized to use. It must support a single peer, IPv4 tunnel addressing, an IPv4 resolver inside the tunnel and `AllowedIPs = 0.0.0.0/0`. The relay uses a userspace tunnel for permitted requests. It does not replace macOS’s default route. See the [profile guide in Chinese](docs/获取配置.md).

1. Keep the profile outside this repository. Import creates `~/.config/routeguard/wg.conf` and refuses to overwrite an existing file. Replace the example path with your own.

   ```sh
   ./routeguard import "$HOME/Downloads/your-profile.conf"
   ```

2. For a **new installation**, the following command starts a per-user login agent with your list. Omit `--domains` and its path to use the built-in groups alone.

   ```sh
   ./routeguard install --domains "$HOME/Downloads/domains.routeguard.txt"
   ./routeguard status
   ```

3. Connect one test client. For Chrome, open `chrome://extensions/` in a separate profile, enable developer mode and load `~/Library/Application Support/RouteGuard/browser` as an unpacked extension. Check its popup. Alternatively, for an application that supports system PAC, record the previous proxy settings and set automatic proxy configuration to `http://127.0.0.1:47870/route.pac`. Do not overwrite an existing policy. The local HTTP CONNECT relay listens on `127.0.0.1:47871`.
4. Click **Routes** (分流) in the menu bar. **All groups** is the master switch. **Custom domains** controls the optional group. Switching off a group cancels pending dials and closes its open proxy connections. Use **Test route** or **Test built-ins** to probe enabled built-in sites. `./routeguard check` also makes real HTTPS requests to built-in sites only. These checks never automatically visit your custom domains.
5. Test a non-sensitive service you control. Check the intended path while enabled and verify failure on a new request with the group off. Do this without an active login or unsaved work. A successful probe does not verify all application traffic.

Optional native process suspension is disabled by default. Read the [scope](docs/工作原理.md), [firewall notes](docs/防火墙.md) and [installation guide](docs/安装指南.md) before considering it. Use the software within your network authorization and applicable service terms.

## Recovery

Close affected clients, disable the extension and restore any previous system proxy settings. Restore any shell or firewall changes you made. From the checkout, `./routeguard uninstall` asks you to type `卸载` in an interactive terminal. It removes the installed programs, local rules and login item, keeping the private WireGuard configuration. To replace the list, save your original file and switch preferences, uninstall, rebuild and test, then install with the new list. Reconnect the intended clients and verify the new rules. Fresh installs begin with configured groups enabled. A running installation never reads edits to the Downloads copy.

## Contribute

Small reports with synthetic domains and exact switch states are welcome. Never include profiles, endpoint addresses, addresses from your network, screenshots with personal data or raw logs. See [privacy and reporting](SECURITY.md) and [the test guide](web/README.md).

[MIT](LICENSE). Third-party notices are embedded in the preview. This independent project is unaffiliated with the named vendors. Codex contributed to the implementation and testing.
