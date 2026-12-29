#!/bin/zsh -f
# 只使用随机测试数据和临时主目录。绝不启动登录项或连接服务器。
emulate -LR zsh
setopt ERR_EXIT NO_UNSET PIPE_FAIL
umask 077
root="$1"
sandbox=$(/usr/bin/mktemp -d /private/tmp/routeguard-test.XXXXXXXX)
{
  export HOME="$sandbox"
  cd "$sandbox"
  cli="$root/routeguard"
  installed="$HOME/.config/routeguard/wg.conf"
  example="示例 配置 (1).conf"
  expect_failure() {
    if "$@" >/dev/null 2>&1; then
      print -ru2 -- '测试失败，错误的配置未被拒绝。'
      return 1
    fi
  }
  # 文档专用的测试网段。下面的密钥彼此独立，无法建立隧道。
  cat > "$example" <<EOF
[Interface]
PrivateKey = $(/usr/bin/openssl rand -base64 32)
Address = 192.0.2.2/32
DNS = 192.0.2.1
[Peer]
PublicKey = $(/usr/bin/openssl rand -base64 32)
AllowedIPs = 0.0.0.0/0
Endpoint = 198.51.100.8:51820
EOF
  /usr/bin/grep -v '^DNS' "$example" > "无解析器.conf"
  /bin/ln -s "$example" "链接.conf"
  expect_failure "$cli" 导入 "无解析器.conf"
  expect_failure "$cli" 导入 "链接.conf"
  [[ ! -e "$installed" ]]
  /bin/ln "$example" "硬链接.conf"
  expect_failure "$cli" 导入 "硬链接.conf"
  /bin/rm "硬链接.conf"
  "$cli" 导入 "$example" >/dev/null
  [[ "$(/usr/bin/stat -f %Lp "$installed")" == 600 ]]
  [[ "$(/usr/bin/stat -f %Lp "${installed:h}")" == 700 ]]
  /usr/bin/cmp "$example" "$installed"
  /usr/bin/sed 's/51820/51821/' "$example" > "另一份.conf"
  expect_failure "$cli" 导入 "另一份.conf"
  /usr/bin/cmp "$example" "$installed"
  /bin/chmod 644 "$installed"
  expect_failure "$root/.build/RouteGuardRelay" --validate "$installed"
  print -r -- '通过：相对路径、中文与空格、缺少解析器、文件链接、权限校验和防覆盖。'
} always {
  cd "$root"
  if [[ "$sandbox" == /private/tmp/routeguard-test.???????? && -d "$sandbox" && ! -L "$sandbox" ]]; then
    /bin/rm -r -- "$sandbox"
  fi
}
