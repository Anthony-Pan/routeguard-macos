
;(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const userLanguage = new URLSearchParams(location.search).get('lang');
  let zh = userLanguage === 'zh' || (userLanguage !== 'en' && navigator.language.startsWith('zh'));
  const t = (en, cn) => zh ? cn : en;
  const toggles = ['online', 'master', 'claude', 'other', 'custom'];
  const samples = JSON.parse($('samples').textContent);
  let list = [], engineError = false, active = '';
  const originals = [...document.querySelectorAll('[data-zh]')].map(i => [i, i.textContent]);
  const groupLabel = id => ({
    'claude': 'Claude',
    'google-openai': t('Google & OpenAI', 'Google 和 OpenAI'),
    'custom': t('Custom domains', '自定义域名')
  }[id] || '');
  const note = (id, message) => {
    $(id).hidden = !message;
    $(id).textContent = message;
  };
  function localized(error) {
    if (!error) return '';
    const idx = error.indexOf('。');
    if (idx < 0) return error;
    return zh ? error.slice(0, idx + 1) : error.slice(idx + 1).trim();
  }
  function route(to) {
    $('map').dataset.state = to || 'invalid';
    for (const stop of document.querySelectorAll('[data-stop]')) {
      stop.classList.toggle('chosen', stop.dataset.stop === to);
    }
    if (to === active) return;
    active = to;
    const el = $('active');
    el.classList.remove('draw');
    el.setAttribute('d', to ? document.querySelector('.rail.' + to).getAttribute('d') : '');
    if (to) {
      el.getBoundingClientRect();
      el.classList.add('draw');
    }
  }
  function render() {
    const explicit = $('mode').value === 'explicit';
    const master = $('master').checked;
    const mask = master ? Number($('claude').checked) + 2 * $('other').checked + 4 * $('custom').checked : 0;
    const host = $('host').value.trim();
    $('client').textContent = explicit ? t('Proxy', '显式') : 'PAC';
    for (const node of document.querySelectorAll('[data-host]')) {
      node.setAttribute('aria-pressed', String(node.dataset.host === host.toLowerCase()));
    }
    for (const name of toggles.slice(2)) $(name).disabled = !master;
    if (engineError) {
      route('');
      $('save').disabled = true;
      $('result').textContent = t('Preview unavailable', '预演无法加载');
      $('match').textContent = '';
      $('reason').textContent = t('Use a current browser with WebAssembly and gzip streams, or run ./routeguard plan on your Mac.', '请用支持 WebAssembly 和 gzip 流的新版浏览器，或在 Mac 上运行 ./routeguard plan。');
      return;
    }
    const raw = $('domains').value;
    const down = !$('online').checked;
    const loading = !globalThis.routeGuardPlan;
    if (loading) {
      // Sample results come from the build, and are valid only for the
      // original list. Never guess what a typed or edited rule would do.
      $('save').disabled = true;
      $('count').textContent = t('Loading the rule engine…', '正在加载完整规则…');
      if (raw !== samples.list || !Object.hasOwn(samples.cases, host)) {
        route('');
        $('result').textContent = t('Loading local rules…', '正在加载本地规则…');
        $('match').textContent = '';
        $('reason').textContent = t('Your edits will run on this device when the page finishes loading.', '下载完成后会在本机预演你输入的规则。');
        return;
      }
    }
    const choice = loading
      ? samples.cases[host][mask | (down ? 8 : 0) | (explicit ? 16 : 0)]
      : globalThis.routeGuardPlan(host, raw.trim() ? raw : '', mask, down, explicit);
    list = choice.domains || [];
    $('custom').disabled = !master || (!loading && !list.length);
    if (!loading) $('count').textContent = list.length + t(' of 64 rules', ' / 64 条规则');
    $('save').disabled = !list.length;
    note('listError', localized(choice.error));
    note('hostError', localized(choice.hostError));
    $('domains').setAttribute('aria-invalid', Boolean(choice.error));
    $('host').setAttribute('aria-invalid', Boolean(choice.hostError));
    if (!choice.route) {
      route('');
      $('result').textContent = choice.error ? t('Check your rules', '请检查自定义规则') : t('Enter a domain', '请输入域名');
      $('match').textContent = localized(choice.error || choice.hostError);
      $('reason').textContent = t('Use plain domain names like docs.example.org. Leave out paths, ports and wildcards.', '只填 docs.example.org 这样的域名。请移除路径、端口和通配符。');
      return;
    }
    route(choice.route);
    $('result').textContent = {
      tunnel: t('Use the WireGuard tunnel', '走 WireGuard 专线'),
      blocked: t('Block this request', '拒绝这次连接'),
      system: t('Use the system route', '走系统默认线路')
    }[choice.route];
    $('match').textContent = loading
      ? t('Example · Loading custom rules…', '示例预演 · 正在加载自定义规则…')
      : choice.matched
      ? groupLabel(choice.group) + '  ·  ' + t('Matched ', '命中 ') + choice.matched
      : t('No matching rule', '没有匹配的域名规则');
    $('reason').textContent = {
      'allowed': t('The group is on. The local proxy would try the shared tunnel and refuse the connection if it failed.', '分组已开启。本机代理会尝试通过共用隧道转发，失败就拒绝连接。'),
      'not-listed': t('The automatic proxy leaves this site to macOS. Its default network may already use another VPN.', '自动代理把未列出的域名交给 macOS。系统默认线路可能已经经过另一条 VPN。'),
      'unlisted-proxy': t('The explicit proxy accepts listed domains only. Switch to PAC to see how an unlisted site is treated.', '显式代理只接受列出的域名。换成自动代理，可以看到清单外的站点如何分流。'),
      'switch-off': master
        ? t('This group is off. The proxy closes existing connections in this group and rejects new ones.', '这组开关已关闭。代理会断开该组已有连接，并拒绝新连接。')
        : t('The master switch is off. All listed groups are blocked. Turn it on to restore your choices.', '总开关已关闭。所有已列分组都被阻断，重新打开即可恢复各组的选择。'),
      'tunnel-down': t('The tunnel is unavailable. A matching request stays with the proxy and fails without a direct retry.', '专线不可用。命中的请求仍交给本机代理，连接失败后不会尝试直连。')
    }[choice.reason];
  }
  function catalog() {
    $('catalog').replaceChildren();
    if (!globalThis.routeGuardRules) return;
    for (const name of ['claude','google-openai']) {
      const section = document.createElement('div');
      const label = document.createElement('strong');
      label.textContent = groupLabel(name);
      section.append(label);
      for (const domain of Object.keys(routeGuardRules).sort()) {
        if (routeGuardRules[domain] !== name) continue;
        const button = document.createElement('button');
        button.textContent = domain;
        button.onclick = () => select(domain);
        section.append(button);
      }
      $('catalog').append(section);
    }
  }
  function translate() {
    document.documentElement.lang = zh ? 'zh-CN' : 'en';
    document.title = t('RouteGuard · Preview domain split tunneling on macOS', 'RouteGuard · macOS 域名分流预演');
    $('language').textContent = t('中文', 'English');
    $('language').lang = t('zh-CN','en');
    document.querySelector('.examples').setAttribute('aria-label', t('Sample domains', '示例域名'));
    for (const id of ['guide','install']) $(id).href = 'https://github.com/Anthony-Pan/routeguard-macos/blob/main/' + t('README.en.md', 'docs/安装指南.md');
    for (const [element, english] of originals) element.textContent = t(english,element.dataset.zh);
    catalog();
    render();
  }
  function select(host) {
    $('host').value = host;
    $('host').focus();
    $('host').select();
    render();
  }
  for (const button of document.querySelectorAll('[data-host]')) button.onclick = () => select(button.dataset.host);
  $('language').onclick = () => { zh = !zh; translate(); };
  for (const name of [...toggles,'host','domains','mode']) $(name).addEventListener('input',render);
  $('reset').onclick = () => {
    for (const name of toggles) $(name).checked = true;
    $('mode').value = 'pac';
    render();
  };
  $('save').onclick = () => {
    render();
    if (!list.length || engineError) return;
    const data = new Blob([list.join('\n')], {type:'text/plain;charset=UTF-8'});
    const link = document.createElement('a');
    link.download = 'domains.routeguard.txt';
    link.href = URL.createObjectURL(data);
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(link.href), 30000);
  };
  translate();
  async function boot() {
    const data = Uint8Array.from(atob($('engine').textContent.trim()), c => c.charCodeAt(0));
    const stream = new Blob([data]).stream().pipeThrough(new DecompressionStream('gzip'));
    const bytes = await new Response(stream).arrayBuffer();
    const go = new Go();
    const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
    const running = go.run(instance);
    if (!globalThis.routeGuardPlan) throw new Error('Could not start the rule engine');
    catalog();
    render();
    await running;
    fail();
  }
  function fail() {
    engineError = true;
    $('count').textContent = '';
    render();
  }
  document.addEventListener('DOMContentLoaded', () => boot().catch(fail), { once:true });
})();
