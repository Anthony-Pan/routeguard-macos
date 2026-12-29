const button = document.getElementById('apply');
async function verify(message) {
  button.disabled = true;
  const ok = await chrome.runtime.sendMessage(message).catch(() => false);
  document.getElementById('state').textContent = ok ? '39 组域名规则已生效' : '规则未生效';
  document.getElementById('detail').textContent = ok
    ? '目标请求会交给本机代理。其他网站使用系统默认线路。'
    : '请先别访问目标网站。请检查其他代理扩展或浏览器管理策略。';
  button.disabled = false;
}
button.addEventListener('click', () => verify('应用'));
void verify('检查');
