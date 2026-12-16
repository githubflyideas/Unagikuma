// Run from repository root with node e2e/nagios-files.cjs.
// Render the actual import tab with Preact. No account or live server needed.
const { chromium } = require('playwright');
const fs = require('node:fs');
const assert = require('node:assert/strict');

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.UNAGIKUMA_E2E_CHROME || process.env.CHROMIUM || undefined });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(3500);
    page.on('pageerror', e => console.error(e));
    const requests = [];
    await page.route('http://test.local/**', async route => {
      const req = route.request(), url = new URL(req.url());
      if (url.pathname === '/') return route.fulfill({ contentType: 'text/html', body:
        '<script type="module">import {render,html} from "/js/lib.js";import {ImportTab} from "/js/views/config.js";render(html`<${ImportTab}/>`,document.body)</script><body></body>' });
      if (url.pathname === '/api/v1/import/nagios') {
        const data = await new Response(req.postDataBuffer(), {headers: { "content-type": req.headers()["content-type"] }}).formData();
        requests.push([url.searchParams.has('apply'), data.getAll('files').map(f => f.name)]);
        return route.fulfill({ json:{monitors:2,channels:0,items:[],text:'preview'} });
      }
      let body = fs.readFileSync('web/ui' + url.pathname,'utf8');
      if (url.pathname === '/js/views/config.js') {
        body = body.replace(/^import .* from '\.\.\/(i18n|api|ui)\.js';$/gm,'') +
          '\nexport { ImportTab }; const t=x=>x, tip=t, me={}, useFetch=()=>({}), authFetch=(url,opt)=>fetch(url,opt), get=async()=>({}), toast=()=>{}, toastError=console.error, PRODUCT="Test", Field=p=>p.children;';
      }
      await route.fulfill({contentType:'text/javascript',body});
    });
    await page.goto('http://test.local/');
    const input = page.locator('input[type=file]');
    const click = name => page.getByRole('button',{name,exact:true}).click();
    const add = (...names) => input.setInputFiles(names.map(name=>({name,mimeType:'text/plain',buffer:Buffer.from(name)})));
    await add('host.cfg');
    await add('service.cfg','cmd.cfg');
    await page.getByText('service.cfg', { exact: true }).waitFor();
    assert.match(await page.locator('body').innerText(),/host\.cfg/);
    await click('ui.import.preview');
    await page.getByText('preview',{exact:true}).waitFor();
    await page.getByRole('button',{name:/ui.remove.*cmd.cfg/}).click();
    assert.equal(await page.getByText('ui.import.apply').count(),0);
    await add('cmd.cfg');
    await click('ui.import.preview');
    await click('ui.import.apply');
    await page.getByText('ui.import.done').waitFor();
    const names=['host.cfg','service.cfg','cmd.cfg'];
    assert.deepEqual(requests,[[false,names],[false,names],[true,names]]);
    console.log('PASS: append, remove, invalidate, preview and apply');
  } finally { await browser.close(); }
})().catch(e=>{console.error(e); process.exitCode=1;});
