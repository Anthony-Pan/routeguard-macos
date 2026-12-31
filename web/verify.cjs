// Optional offline cross-check. See web/README.md. No live VPN or Chrome profile.
const { chromium, firefox, webkit } = require('playwright');
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const { pathToFileURL } = require('node:url');
const { tmpdir } = require('node:os');
const { execFileSync } = require('node:child_process');
const { test } = require('node:test');

const root = path.join(__dirname,'..');
const url = pathToFileURL(path.join(root,'docs/index.html')).href;
const engine = process.env.BROWSER || 'chromium';
const chosen = { chromium, firefox, webkit }[engine];
const zones = JSON.parse(fs.readFileSync(path.join(root,'browser/domains.json'),'utf8'));
const read = (p,id) => p.locator(id).textContent();
const state = p => p.locator('#map').getAttribute('data-state');

async function browser(t) {
  const b = await chosen.launch();
  const p = await b.newPage({ viewport: {width:1280,height:900} });
  const errors = [];
  p.on('request', r=>{ if (/^https?:/.test(r.url())) errors.push('Unexpected request'); });
  p.on('pageerror', err => errors.push(err.message));
  t.after(async () => { await b.close(); assert.deepEqual(errors,[]); });
  await p.context().setOffline(true);
  p.setDefaultTimeout(6000);
  await p.goto(url+'?lang=en');
  await p.waitForFunction(()=>document.getElementById('map').dataset.state);
  assert.equal(await state(p),'tunnel');
  assert.equal(await p.evaluate(()=>{const ids=[...document.querySelectorAll('[id]')].map(x=>x.id);return ids.length===new Set(ids).size;}),true);
  return p;
}

test(engine+' · controls, matching, no network and export', async t => {
  const p = await browser(t);
  await p.focus('#custom');
  await p.keyboard.press('Space');
  assert.equal(await state(p),'blocked');
  await p.click('[data-host="api.anthropic.com"]');
  assert.equal(await state(p),'tunnel');
  await p.click('#online');
  assert.equal(await state(p),'blocked');
  await p.click('[data-host="news.example.net"]');
  assert.equal(await state(p),'system');
  await p.selectOption('#mode','explicit');
  assert.equal(await state(p),'blocked');
  await p.click('#reset');
  assert.equal(await state(p),'system');
  await p.fill('#host','chatgpt.com');
  assert.equal(await state(p),'tunnel');
  await p.uncheck('#other');
  assert.equal(await state(p),'blocked');
  await p.uncheck('#master');
  assert.equal(await p.isDisabled('#claude'),true);
  await p.check('#master');
  assert.equal(await p.isChecked('#other'),false);
  await p.click('#language');
  assert.match(await read(p,'#result'), /拒绝/);
  await p.fill('#domains','docs.example.org\nexample.org');
  assert.equal(await state(p),'invalid');
  assert.equal(await p.isDisabled('#save'),true);
  assert.match(await read(p,'#listError'), /重叠/);
  await p.fill('#domains','  TEAM.EXAMPLE.ORG. \r\n# demo\r\nservice.example.com');
  await p.fill('#host','https://example.org');
  assert.equal(await state(p),'invalid');
  await p.fill('#host','api.team.example.org');
  assert.equal(await state(p),'tunnel');
  const [download]=await Promise.all([p.waitForEvent('download'),p.click('#save')]);
  assert.equal(download.suggestedFilename(),'domains.routeguard.txt');
  assert.equal(fs.readFileSync(await download.path(),'utf8'),'service.example.com\nteam.example.org');
  await p.click('#defaults');
  assert.equal(await p.locator('#catalog button').count(),zones.length);
  await p.locator('#catalog button').first().click();
  assert.ok(zones.includes(await p.inputValue('#host')));
  await p.fill('#domains','');
  assert.equal(await p.isDisabled('#save'),true);
  assert.equal(await p.isDisabled('#custom'),true);
});

test(engine+' · narrow and wide layouts, both languages',async t=>{
  const p=await browser(t);
  await p.evaluate(async()=>{await document.fonts.ready;document.querySelectorAll('details').forEach(el=>el.open=true);});
  for (const lang of ['en','zh']){
    if(lang==='zh')await p.click('#language');
    for (const width of [320,375,430,730,731,830,881,1100,1450]){
      await p.setViewportSize({width,height:900});
      for (const host of ['api.docs.example.org','news.example.net','api.openai.com','a'.repeat(62)+'.example.org']){
        await p.fill('#host',host);
        const ok=await p.evaluate(()=>{
          const box=s=>document.querySelector(s).getBoundingClientRect();
          return document.documentElement.scrollWidth<=innerWidth+1 &&
            box('.rails').bottom<=box('#reason').top+1 &&
            box('.stops').bottom<=box('#reason').top+1 &&
            box('.diagram').top>=box('.result').bottom-1;
        });
        assert.ok(ok,lang+' '+width+' '+host);
      }
    }
  }
});

test(engine+' · browser and native Go decisions match',async t=>{
  const p=await browser(t);
  const dir=fs.mkdtempSync(path.join(tmpdir(),'routeguard-'));
  const file=path.join(dir,'test.txt');
  const input='docs.example.org\nfiles.example.com';
  fs.writeFileSync(file,input,{mode:0o600});
  t.after(()=>{fs.unlinkSync(file);fs.rmdirSync(dir);});
  const hosts=[...zones,...input.split('\n')].flatMap(z=>[z,'a.'+z,'not'+z]).concat('news.example.net');
  const relay=path.join(root,'.build/RouteGuardRelay');
  let count=0;
  for (let mask=0;mask<=7;mask++) for(const down of [false,true]) for(const explicit of [false,true]){
    const off=['claude','google-openai','custom'].filter((g,i)=>!(mask & (1<<i)));
    const args=['--plan','--json','--domains',file];
    if(off.length)args.push('--off',off.join(','));
    if(down)args.push('--offline');
    if(explicit)args.push('--explicit');
    const native=JSON.parse(execFileSync(relay,[...args,...hosts],{encoding:'utf8'}));
    const wasm=await p.evaluate(({hosts,input,mask,down,explicit})=>hosts.map(host=>{
      const {domains,...row}=routeGuardPlan(host,input,mask,down,explicit);
      return row;
    }),{hosts,input,mask,down,explicit});
    assert.deepEqual(wasm,native);
    for (const row of native){
      if(!row.matched)assert.equal(row.route,explicit?'blocked':'system');
      else if(down || mask===0)assert.equal(row.route,'blocked');
    }
    count+=native.length;
  }
  assert.equal(count,3968);
  t.diagnostic(count+' offline decisions matched');
});
