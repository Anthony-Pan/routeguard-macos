// Only the unpacked extension inside a disposable Chrome for Testing profile.
// No running relay, installed Chrome profile, account or VPN is required.
const {chromium} = require('playwright');
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {tmpdir} = require('node:os');
const {execFileSync} = require('node:child_process');

const root = path.join(__dirname,'..');
const relay = path.join(root,'.build','RouteGuardRelay');
for (const custom of [false,true]) {
  test('extension · ' + (custom ? 'custom rules' : 'built-in rules'), async t => {
    const tmp = fs.mkdtempSync(path.join(tmpdir(),'routeguard-browser-'));
    const stage = path.join(tmp,'stage');
    const extension = path.join(stage,'browser');
    const list = path.join(tmp,'rules.txt');
    const traffic = [];
    let context;
    t.after(async () => {
      await context?.close();
      fs.rmSync(tmp,{recursive:true,force:true});
      assert.deepEqual(traffic,[]);
    });
    fs.mkdirSync(extension,{recursive:true,mode:0o700});
    fs.writeFileSync(list,'docs.example.org\n',{mode:0o600});
    for (const f of ['manifest.json','worker.js','status.html','status.js']) {
      fs.copyFileSync(path.join(root,'browser',f),path.join(extension,f));
    }
    execFileSync(relay,['--write-policy',stage,...(custom ? [list] : [])]);
    execFileSync(relay,['--verify-policy',stage]);
    context = await chromium.launchPersistentContext(path.join(tmp,'profile'),{
      executablePath:chromium.executablePath(),headless:true,offline:true,
      args:['--disable-background-networking','--disable-sync',
        '--disable-extensions-except='+extension,'--load-extension='+extension]
    });
    context.on('request',r=>{if (/^https?:/.test(r.url())) traffic.push('unexpected web request');});
    const worker = context.serviceWorkers()[0] || await context.waitForEvent('serviceworker',{timeout:8000});
    const popup = await context.newPage();
    popup.setDefaultTimeout(6000);
    await popup.goto('chrome-extension://'+new URL(worker.url()).host+'/status.html');
    const ready = () => popup.waitForFunction(()=>!document.getElementById('apply').disabled);
    await ready();
    await popup.click('#apply');
    await ready();
    const zh = await popup.evaluate(()=>document.documentElement.lang==='zh-CN');
    const success = zh ? '已载入本机分流规则' : 'Browser rules loaded';
    assert.equal(await popup.textContent('#state'),success);
    await popup.click('#language');
    assert.equal(await popup.textContent('#state'),zh ? 'Browser rules loaded' : '已载入本机分流规则');
    await popup.click('#language');
    const settings = () => worker.evaluate(async()=>{
      const s=await chrome.proxy.settings.get({incognito:false});
      return {control:s.levelOfControl,mode:s.value.mode,mandatory:s.value.pacScript?.mandatory,
        data:s.value.pacScript?.data};
    });
    const desired = await settings();
    assert.equal(desired.control,'controlled_by_this_extension');
    assert.equal(desired.mode,'pac_script');
    assert.equal(desired.mandatory,true);
    assert.equal(desired.data,fs.readFileSync(path.join(extension,'route.pac'),'utf8'));
    assert.equal(desired.data.includes('docs.example.org'),custom);

    // Clear only this test extension's setting in the temporary profile.
    await worker.evaluate(()=>chrome.proxy.settings.clear({scope:'regular'}));
    await popup.reload();
    await ready();
    assert.equal(await popup.textContent('#state'),zh ? '规则未生效' : 'Rules are inactive');
    await popup.click('#apply');
    await ready();
    assert.equal(await popup.textContent('#state'),success);
    assert.deepEqual(await settings(),desired);
  });
}
