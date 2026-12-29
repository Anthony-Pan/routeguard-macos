# RouteGuard macOS · 让 Claude 直连指定的 VPN

**打开 Claude，不用先开全局 VPN。** 配好 RouteGuard 后，已接入且匹配规则的 Claude 请求只走指定的 WireGuard 专线。**专线不通，本机代理就拒绝转发，不会改走普通网络。**

## 为什么要给 Claude 单独配一条线路？

你可能每次打开 Claude 前都会检查 VPN，但后台重连不会等你。比如 Mac 刚唤醒，Wi-Fi 已经恢复，全局 VPN 还在重连，Claude 桌面端就可能先用本地网络发出请求。即使浏览器走了 VPN，终端里的 Claude Code 也可能走另一条路。

RouteGuard 用你提供的 [WireGuard 配置](docs/获取配置.md)，通过 Wi-Fi 或有线网卡直连指定的 VPN 节点。[分别接入网页版、桌面端和 Claude Code](docs/安装指南.md#选择接入方式) 后，三个入口可以共用这条专线。你可以照常切换全局 VPN，无需跟着给 Claude 换线路。

## 能降低 Claude 的封号风险吗？

担心网络出口反复变化会影响账号，是做这个工具的初衷。RouteGuard 能帮你尽量减少忘开 VPN、掉线或换网时意外走错线路的情况。

**个人实测期间，Claude 账号没有被封。** 这段经历无法证明封号概率降低，也不能保证今后不会封号。使用 VPN 不会改变 Anthropic 对实际所在地的要求。请先查看[支持地区政策](https://www.anthropic.com/legal/supported-regions)和[账号停用说明](https://support.claude.com/en/articles/8241253-safeguards-warnings-and-appeals)。

你可以自己[验证断流保护](docs/验证与排错.md#验证关断)。保存工作后，保持全局 VPN 开启，只关掉菜单栏里的「Claude」。走代理的 Claude 连接应立即断开，新请求也应失败，Google 和 OpenAI 组仍可继续使用。若桌面端还能加载新内容，请检查[防火墙设置](docs/防火墙.md)。

## 从哪里开始？

**先做离线测试，再导入配置。** 如果只在 Chrome 里使用 Claude，先完成浏览器部分即可。

| 想做什么 | 从这里开始 |
| --- | --- |
| 我还没有 `.conf` 文件 | [找到服务商的 WireGuard 下载入口，核对格式并保管密钥](docs/获取配置.md) |
| 我第一次用终端 | [安装工具、构建、导入和启用菜单栏](docs/安装指南.md) |
| 我平时用 Chrome、原有图标、Claude Code 或 Codex | [选择接入方式](docs/安装指南.md#选择接入方式) |
| 我想确认关闭时真的不能连接 | [不用关闭主 VPN 的断流测试](docs/验证与排错.md#验证关断) |
| 提示连接重置，或者菜单图标消失了 | [按现象排查](docs/验证与排错.md#常见问题) |
| 我想恢复原状 | [恢复代理和卸载](docs/验证与排错.md#恢复原状) |

## 菜单怎么用

| 开关 | 开启时 | 关闭时 |
| --- | --- | --- |
| 全部线路 | 按两个分组各自的选择转发 | 拒绝两组的新请求，断开两组已有的代理连接，记住原分组选择 |
| Claude | 包括 Claude、Anthropic 网页及客户端使用的已列域名 | 仅阻断这一组的代理连接 |
| Google 和 OpenAI | 包括搜索、登录、Gmail、Drive、Gemini、YouTube、ChatGPT、Codex 和相关接口 | 仅阻断这一组的代理连接，正在工作的 Codex 也可能掉线 |

两组共用同一份配置。只有来自已接入程序、匹配[域名清单](browser/domains.json)的 HTTPS 请求才能通过本机代理。其他域名在自动代理规则里使用系统默认网络，可能经过现有 VPN。域名按完整名称和子域名匹配，`example-claude.ai` 不会被当成 `claude.ai`。

**关掉开关不会把已接入的目标请求改为直连。** 线路不通时，本机代理拒绝请求。没有接入的应用、忽略代理的进程、其他浏览器资料、系统解析、虚拟机和独立的 UDP 连接仍有自己的网络路径。读完[保护范围](docs/工作原理.md)再决定是否使用。

## 已有开发工具的快速检查

在终端逐行执行。需要 macOS、Xcode 命令行工具和 Go 1.26 或更新版本。初次构建会下载依赖，离线测试只用本机资源。

```sh
mkdir -p "$HOME/Developer"
cd "$HOME/Developer"
git clone https://github.com/Anthony-Pan/routeguard-macos.git
cd routeguard-macos
./routeguard 构建
./routeguard 离线测试
```

看到「离线测试与临时目录安装预演完成」后，按[安装指南](docs/安装指南.md)继续。此时还没有载入登录项，也没有更改网络。不要把个人配置放进仓库。

## 使用前须知

- 本仓库提供源代码和测试。没有节点、账号、订阅、密钥或可直接安装的签名应用。
- VPN 服务商仍可能更换出口 IP。程序不能改变账户资格、隐藏设备信息或关闭客户端内的设备检查。请遵守适用规则及服务条款，并确认 [Anthropic](https://www.anthropic.com/legal/supported-regions) 和 [OpenAI](https://help.openai.com/en/articles/7947663-chatgpt-supported-countries) 的服务范围。
- 本项目与文中提及的厂商没有隶属关系。提交反馈前请读[安全与隐私](SECURITY.md)。
- 项目使用 [MIT 许可证](LICENSE)，附[中文译文](docs/许可证中文译文.md)。
