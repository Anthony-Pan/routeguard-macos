const button = document.getElementById('apply');
async function verify(message) {
  button.disabled = true;
  const ok = await chrome.runtime.sendMessage(message).catch(() => false);
  document.getElementById('state').textContent = ok ? '已载入本机分流规则' : '规则未生效';
  document.getElementById('detail').textContent = ok
    ? '匹配的域名交给本机代理。其余网站使用系统默认线路。这里不检查专线连通性。'
    : '请先别访问目标网站。请检查其他代理扩展或浏览器管理策略。';
  button.disabled = false;
}
button.addEventListener('click', () => verify('应用'));
void verify('检查');
