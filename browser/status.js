const button = document.getElementById('apply');
const language = document.getElementById('language');
let zh = /^zh(?:[-_]|$)/i.test(chrome.i18n.getUILanguage());
let ok = null;

function display() {
  const t = (cn, en) => zh ? cn : en;
  document.documentElement.lang = t('zh-CN', 'en');
  document.title = t('专线分流', 'RouteGuard');
  language.textContent = t('English', '中文');
  language.lang = t('en', 'zh-CN');
  button.textContent = t('重新应用规则', 'Reapply rules');
  button.disabled = ok === null;
  document.querySelector('footer').textContent = t(
    '这里检查当前浏览器配置。请在 Mac 菜单栏的「分流」中测试内置组。自定义域名需单独核实。',
    'To test built-in groups, open Routes in the Mac menu bar. Check your custom domains separately.'
  );
  document.getElementById('state').textContent = ok === null
    ? t('正在检查浏览器规则…', 'Checking browser rules…')
    : ok ? t('已载入本机分流规则', 'Browser rules loaded') : t('规则未生效', 'Rules are inactive');
  document.getElementById('detail').textContent = ok === null ? '' : ok
    ? t('匹配的域名交给本机代理。其余网站使用系统默认线路。这里不检查专线连通性。',
        'Listed domains use the local proxy. Other sites use the system route. This check does not test the tunnel.')
    : t('请先别访问目标网站。请检查其他代理扩展或浏览器管理策略。',
        'Avoid visiting listed sites until you have checked for other proxy extensions or managed browser policies.');
}

async function verify(message) {
  ok = null;
  display();
  try {
    ok = (await chrome.runtime.sendMessage(message)) === true;
  } catch {
    ok = false;
  }
  display();
}
language.addEventListener('click', () => { zh = !zh; display(); });
button.addEventListener('click', () => verify('应用'));
void verify('检查');
