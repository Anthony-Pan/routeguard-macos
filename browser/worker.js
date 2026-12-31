// 只在系统代理或浏览器默认状态下接管，保留用户或管理员配置的其他代理。
async function applyRules(install) {
  const res = await fetch(chrome.runtime.getURL('route.pac'));
  if (!res.ok) throw new Error('无法读取本地规则');
  // Chrome 只接受 ASCII 格式的内嵌 PAC。中文注释放在此处，勿写入规则文件。
  const data = await res.text();
  if (/[^\x00-\x7f]/.test(data)) throw new Error('代理脚本包含不兼容字符');
  const config = chrome.proxy.settings;
  let active = await config.get({incognito: false});
  const canSet = active.levelOfControl === 'controllable_by_this_extension'
    && ['system', 'direct'].includes(active.value.mode);
  const owns = active.levelOfControl === 'controlled_by_this_extension';
  if (install && (owns || canSet)) {
    await config.set({
      scope: 'regular',
      value: {mode: 'pac_script', pacScript: {mandatory: true, data}}
    });
    active = await config.get({incognito: false});
  }
  const ok = active.levelOfControl === 'controlled_by_this_extension'
    && active.value.mode === 'pac_script'
    && active.value.pacScript?.mandatory === true
    && active.value.pacScript.data === data;
  return ok;
}

async function refresh(install) {
  let ok = false;
  try { ok = await applyRules(install); } catch { /* 无法确认时显示警告 */ }
  await chrome.action.setBadgeBackgroundColor({color: ok ? '#0b7367' : '#ad432c'});
  const caption = /^zh(?:[-_]|$)/i.test(chrome.i18n.getUILanguage()) ? '规则' : 'PAC';
  await chrome.action.setBadgeText({text: ok ? caption : '!'});
  return ok;
}

chrome.runtime.onInstalled.addListener(() => { void refresh(true); });
chrome.runtime.onStartup.addListener(() => { void refresh(true); });
chrome.proxy.settings.onChange.addListener(() => { void refresh(false); });
chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id || !['检查', '应用'].includes(message)) return;
  refresh(message === '应用').then(respond, () => respond(false));
  return true;
});
