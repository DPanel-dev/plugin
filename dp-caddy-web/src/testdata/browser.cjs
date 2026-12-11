// Run against the disposable fixtures created by TestGatewayIntegration only.
const assert = require('node:assert/strict');
const {spawn} = require('node:child_process');
const {once} = require('node:events');
const fs=require('node:fs'),path=require('node:path');
const http = require('node:http');
const {setTimeout: sleep} = require('node:timers/promises');
const [chrome, profile, ui, upstream, proxy, panel] = process.argv.slice(2);
const domain = 'nas.example.test';
const marker = 'isolated upstream';

async function test() {
  for (const url of [ui, proxy, panel]) assert.equal(new URL(url).hostname, '127.0.0.1');
  const agent = spawn(chrome, ['--headless', '--no-proxy-server', '--no-first-run', '--no-default-browser-check', '--use-mock-keychain', '--password-store=basic', '--disable-extensions', '--disable-background-networking', `--user-data-dir=${profile}`, '--remote-debugging-pipe', 'about:blank'], {stdio:['ignore','ignore','ignore','pipe','pipe']});
  const exit = once(agent, 'exit');
  let id = 0, session, context, buffer = '';
  const pending = new Map(), contexts = new Map();
  agent.stdio[4].setEncoding('utf8');
  agent.stdio[4].on('data', chunk => {
    buffer += chunk;
    let i;
    while ((i = buffer.indexOf('\0')) !== -1) {
      const msg = JSON.parse(buffer.slice(0,i)); buffer = buffer.slice(i+1);
      if (msg.id) pending.get(msg.id)?.(msg);
      if (msg.method === 'Runtime.executionContextCreated') {
        const c = msg.params.context;
        if (c.auxData?.isDefault) contexts.set(c.id,c.origin);
      }
      if (msg.method === 'Runtime.executionContextsCleared') contexts.clear();
      if (msg.method === 'Runtime.executionContextDestroyed') contexts.delete(msg.params.executionContextId);
    }
  });
  function call(method, params={}) {
    return new Promise((resolve,reject) => {
      const n=++id, timer=setTimeout(()=>reject(Error(method+' timed out')),20000);
      pending.set(n, msg => {clearTimeout(timer);pending.delete(n);msg.error ? reject(Error(msg.error.message)) : resolve(msg.result)});
      agent.stdio[3].write(JSON.stringify({id:n,method,params,sessionId:session})+'\0');
    });
  }
  async function run(expression) {
    const r=await call('Runtime.evaluate',{expression,contextId:context,returnByValue:true});
    if (r.exceptionDetails) throw Error(r.exceptionDetails.exception?.description || expression);
    return r.result.value;
  }
  async function until(expression) {
    for(let i=0;i<160;i++){if(await run(expression))return;await sleep(40)}
    throw Error('UI did not reach: '+expression+'; '+await run(`JSON.stringify([document.querySelector('#form-error')?.textContent,document.querySelector('#message')?.textContent,document.querySelector('[data-health]')?.textContent,document.querySelector('#operation-confirm')?.returnValue,document.querySelector('#operation-confirm')?.open])`));
  }
  const click = async selector=>{
    await until(`!!document.querySelector(${JSON.stringify(selector)})`);
    await run(`{const el=document.querySelector(${JSON.stringify(selector)});(el.shadowRoot?.querySelector('button,input')||el).click()}`);
  };
  const listReady = ()=>until(`!document.querySelector('#path-overview').hidden && document.querySelector('#path-editor').hidden && !document.querySelector('#rule').inert && !!document.querySelector('[data-root-edit]')`);
  const ready = ()=>until(`!!document.querySelector('#action:not(:disabled)') && !!document.querySelector('#tools md-outlined-select:defined')`);
  async function capture(name){if(!process.env.DP_UI_CAPTURE)return;const {data}=await call('Page.captureScreenshot',{format:'png'});fs.writeFileSync(path.join(process.env.DP_UI_CAPTURE,name+'.png'),Buffer.from(data,'base64'));}
  async function visit(host,status) {
    const [code,body]=await new Promise((resolve,reject)=>{
      http.get(proxy,{headers:{Host:host}},r=>{let body='';r.on('data',d=>body+=d);r.on('end',()=>resolve([r.statusCode,body]))}).on('error',reject);
    });
    assert.equal(code,status);if(status===200)assert.equal(body,marker);
  }
  try {
    const {targetInfos}=await call('Target.getTargets');
    ({sessionId:session}=await call('Target.attachToTarget',{targetId:targetInfos.find(t=>t.type==='page').targetId,flatten:true}));
    await call('Runtime.enable');
    await call('Page.enable');
    for(const [address,width,height] of [[ui,1100,620],[panel,390,650]]) {
      context=undefined;contexts.clear();
      await call('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:false});
      console.log('Opening '+(address===ui?'standalone page':'panel'));
      await call('Page.navigate',{url:address});
      for(let i=0;i<160;i++){context=[...contexts].find(([,origin])=>origin===ui)?.[0];if(context)break;await sleep(40)}
      assert.ok(context, 'plugin document not loaded');await until(`document.querySelector('[data-view=overview][aria-current=page]') && document.querySelector('#content').textContent.includes('证书待关注')`);
      if(process.env.DP_TEST_WAF_ONLY==='1'){
        const headers={'X-DP-Proxy':'1','Content-Type':'application/json'}, host='review.example.test';
        const {revision}=await (await fetch(ui+'/api/state',{headers})).json();
        const result=await fetch(ui+'/api/site',{method:'POST',headers,body:JSON.stringify({action:'save',revision,record:{name:'测试范围',domain:host,tls:'http',waf:'off',enable:true,upstream}})});assert.equal(result.status,200);
        await require('./waf-browser.cjs')({run,until,click,call,capture,host,proxy,ui,upstream});console.log('WAF browser acceptance passed');return;
      }
      if(await run(`!document.querySelector('#navigation').offsetWidth`)){await click('#menu');await until(`document.querySelector('#navigation').matches(':popover-open')`)}
      await click('[data-view=route]');await ready();
      assert.equal(await run('window!==window.top'),address===panel);
      assert.equal(await run(`document.querySelector('#count').textContent`),'0');
      if(address===ui){
        await run(`{const field=document.querySelector('#search');field.value='qa-filter';field.dispatchEvent(new Event('input',{bubbles:true}))}`);
        for(const w of [740,390,1100]){
          await call('Emulation.setDeviceMetricsOverride',{width:w,height:480,deviceScaleFactor:1,mobile:false});
          await until(`document.documentElement.clientWidth===${w}`);
          assert.equal(await run(`document.querySelector('#search').value`),'qa-filter');
          if(w===740)assert.ok(await run(`document.querySelector('.nav').offsetWidth>0 && !document.querySelector('.nav-title').offsetWidth`));
          if(w===390){await click('#menu');await until(`document.querySelector('#navigation').matches(':popover-open')`);await click('#menu');await until(`!document.querySelector('#navigation').matches(':popover-open')`)}
        }
        await run(`{const field=document.querySelector('#search');field.value='';field.dispatchEvent(new Event('input',{bubbles:true}))}`);
      }
      await click('#action');
      assert.equal(await run(`document.querySelector('#rule').elements.siteName.checkValidity()`),false);
      assert.ok(await run(`!document.querySelector('#editor-tabs,#enable-tls,#enable-waf') && !document.querySelector('#panel-basic').hidden && !document.querySelector('#panel-root').hidden && document.querySelector('#panel-paths').hidden`));
      if(address===ui){
        await run(`document.querySelector('#rule').elements.domain.value='draft.example.test'`);
        for(const w of [390,1100]){
          await call('Emulation.setDeviceMetricsOverride',{width:w,height:height,deviceScaleFactor:1,mobile:false});
          await until(`document.querySelector('#editor').open && document.querySelector('#rule').elements.domain.value==='draft.example.test'`);
        }
      }
      await run(`{const f=document.querySelector('#rule');f.elements.siteName.value='测试站点';f.elements.bodyMiB.value='2';f.elements.domain.value='${domain}';f.elements.upstream.value=${JSON.stringify(upstream)};document.querySelector("#save").shadowRoot.querySelector("button").click()}`);
      await until(`!!document.querySelector('[data-edit="${domain}"]')`);await visit(domain,200);assert.equal(await run(`document.querySelector('[data-copy]').dataset.copy`),`http://${domain}:${new URL(proxy).port}`);await capture(address===ui?'desktop-rules':'mobile-rules');
      assert.equal(await run(`document.querySelector('a[data-open][target="_blank"]').getAttribute('href')`), `http://${domain}:${new URL(proxy).port}`);
      if (address===panel) {await click('[data-copy]');await until(`document.querySelector('#notice').textContent.includes('复制失败')`);await click('[data-open]');assert.equal(await run(`document.querySelector('#address-dialog').open`),false);}

      const tlsButton='[data-settings][data-tab-target=tls]', wafButton='[data-settings][data-tab-target=waf]';
      assert.ok(await run(`Array.from(document.querySelectorAll('[data-settings]')).every(b=>b.textContent.trim()==='未启用' && b.classList.contains('risk') && b.title)`));
      if(address===ui)assert.ok(await run(`Array.from(document.querySelectorAll('[data-settings]')).every(b=>{const th=document.querySelectorAll('.rule-table th')[b.closest('td').cellIndex],r=th.getBoundingClientRect(),i=b.getBoundingClientRect();return Math.abs((r.left+r.width/2)-(i.left+i.width/2))<1})`));
      await click(wafButton);
      const modeField="document.querySelector('#waf-bar [name=waf]')";
      await until(`${modeField}?.value==='off' && document.querySelector('#waf-bar [name=domain]').value==='${domain}'`);
      assert.equal(await run(`document.querySelector('#editor').open`),false);
      for(const mode of ['detect','off']) {
        await run(`{const f=${modeField};f.value='${mode}';f.dispatchEvent(new Event('change',{bubbles:true}))}`);
        await click('#apply-site-waf');
        await until(`${modeField}.value==='${mode}' && !${modeField}.disabled && document.querySelector('#apply-site-waf').disabled`);
      }
      await click('[data-view=route]');await until(`document.querySelector('${wafButton}')?.classList.contains('risk')`);
      // A stopped site exercises automatic TLS without starting ACME or enabling the site.
      await click('[data-toggle]');await until(`!document.querySelector('[data-toggle]').selected`);await visit(domain,404);
      await click(tlsButton);await until(`document.querySelector('${tlsButton}').classList.contains('pending') && !document.querySelector('#editor').open`);
      await click(tlsButton);await until(`document.querySelector('#editor').open && !document.querySelector('#panel-tls').hidden`);
      await run(`document.querySelector('#rule').elements.tls.value='http'`);await click('#save');await until(`document.querySelector('${tlsButton}').classList.contains('risk') && !document.querySelector('#editor').open`);
      await click('[data-toggle]');await until(`document.querySelector('[data-toggle]').selected`);await visit(domain,200);
      await click('[data-edit]');await until(`document.querySelector('#editor').open`);await sleep(650);await capture(address===ui?'desktop-editor':'mobile-editor');await click('#cancel');await until(`!document.querySelector('#editor').open`);await click('[data-rules]');assert.equal(await run(`document.querySelector('#path-list tbody tr').cells[0].textContent`),'/');await click('#add-path');
      await run(`{const row=document.querySelector('#path-editor');if(row.querySelector('[data-key=target]').matches(':disabled') || row.querySelector('[data-key=target]').value!==${JSON.stringify(upstream)})throw Error('inherited upstream missing');row.querySelector('[data-key=prefix]').value='/api';row.querySelector('[data-key=target]').value=${JSON.stringify(upstream)};row.querySelector('[data-key=mode]').value='strip';row.querySelector('[data-key=mode]').dispatchEvent(new Event('change',{bubbles:true}))}`);
      assert.ok(await run(`document.querySelector('#path-editor output').textContent.includes('/api/users')`));
      assert.ok(await run(`Array.from(document.querySelectorAll('#path-editor [data-list]')).every(s=>{const h=s.querySelector('h3').getBoundingClientRect(),a=s.querySelector('[data-add]').getBoundingClientRect();return a.left>=h.right && a.top<h.bottom && h.top<a.bottom && s.querySelector('.header-note').offsetHeight===0})`));
      await click('#path-editor [data-add=response]');await run(`{const header=document.querySelector('#path-editor [data-direction=response]');header.querySelector('[data-key=name]').value='X-UI-Response';header.querySelector('[data-key=value]').value='child-only'}`);
      await click('#save');await listReady();assert.ok(await run(`document.querySelector('#path-list').textContent.includes('/api')`));await click('#add-path');await run(`document.querySelector('#path-editor [data-key=prefix]').value='/api'`);await click('#save');await until(`document.querySelector('#form-error').textContent.includes('已存在') && document.querySelector('#path-editor [data-key=prefix]').value==='/api'`);await click('#cancel');await listReady();assert.equal(await run(`document.querySelectorAll('#path-list tbody tr').length`),2);
      await click('[data-root-edit]');assert.ok(await run(`!document.querySelector('#path-editor [data-key=bodyMiB]')`));await click('#save');await listReady();await click('#cancel');await until(`!document.querySelector('#editor').open`);await click('[data-edit]');assert.equal(await run(`document.querySelector('#panel-basic [name=bodyMiB]').value`),'2');await click('#connection summary');await run(`document.querySelector('#rule').elements.dialSecond.value='3'`);
      await click('#add-header');await run(`{const row=document.querySelector('#header-list .header-row');row.querySelector('[data-key=name]').value='X-UI';row.querySelector('[data-key=value]').value='demo'}`);
      await click('#add-response-header');await run(`{const row=document.querySelector('#response-header-list .header-row');row.querySelector('[data-key=name]').value='X-UI-Response';row.querySelector('[data-key=value]').value='test'}`);
      await run(`{const f=document.querySelector('#rule');f.elements.domain.value='edit.${domain}, alias.${domain}';document.querySelector("#save").shadowRoot.querySelector("button").click()}`);
      await until(`!!document.querySelector('[data-edit="edit.${domain}"]')`);await visit(domain,404);await visit('edit.'+domain,200);
      await visit('alias.'+domain,200);await click('[data-rules]');await click('[data-path-edit]');assert.equal(await run(`document.querySelector('#path-editor [data-key=prefix]').value`),'/api');
      assert.equal(await run(`document.querySelector('#path-editor [data-local-headers] [data-direction=response]').dataset.keep`),'true');
      assert.ok(await run(`(()=>{const row=document.querySelector('#path-editor [data-list=request] [data-source=root]');return row.querySelector('[data-key=name]').value==='X-UI' && row.querySelector('[data-key=value]').disabled && row.querySelector('[type=checkbox]').checked})()`));
      await click('#path-editor [data-list=request] [data-source=root] [type=checkbox]');await click('#path-editor [data-add=request]');
      await run(`{const row=document.querySelector('#path-editor [data-local-headers] [data-direction=request]'),name=row.querySelector('[data-key=name]');name.value='x-ui';name.dispatchEvent(new Event('input',{bubbles:true}));row.querySelector('[data-key=value]').value='local'}`);
      assert.ok(await run(`document.querySelector('#path-editor [data-source=root] input[type=checkbox]').disabled`));await click('#path-editor [data-direction=request]:not([data-source=root]) button');
      assert.equal(await run(`document.querySelector('#path-editor [data-source=root] input[type=checkbox]').checked`),false);
      assert.ok(await run(`!document.querySelector('#path-editor .path-limit').open && document.querySelector('#path-editor [data-key=bodyMiB]').placeholder.includes('2 MiB')`));await click('#path-editor .path-limit summary');await run(`document.querySelector('#path-editor [data-key=bodyMiB]').value='4'`);await click('#save');await listReady();await click('[data-path-edit]');
      assert.equal(await run(`document.querySelector('#path-editor [data-key=bodyMiB]').value`),'4');assert.ok(await run(`!document.querySelector('#path-editor [data-list=request] [data-source=root] [type=checkbox]').checked`));
      assert.ok(await run(`document.querySelector('#path-editor .path-limit').open`));
      for (const value of ['0','']) {
        await run(`document.querySelector('#path-editor [data-key=bodyMiB]').value=${JSON.stringify(value)}`);await click('#save');await listReady();await click('[data-path-edit]');
        assert.equal(await run(`document.querySelector('#path-editor [data-key=bodyMiB]').value`),value);
        assert.equal(await run(`document.querySelector('#path-editor .path-limit').open`),value!=='');
      }
      const pathResponse=await new Promise((resolve,reject)=>http.get(proxy+'/api/probe',{headers:{Host:'alias.'+domain}},r=>{r.resume();resolve(r.headers['x-ui-response'])}).on('error',reject)); assert.equal(pathResponse,'child-only');
      await click('#cancel');await listReady();await click('#cancel');await until(`!document.querySelector('#editor').open`);await click('[data-edit]');assert.equal(await run(`document.querySelector('#response-header-list [data-key=name]').value`),'X-UI-Response');assert.ok(await run(`document.querySelector('#header-list [data-key=value]').value==='' && document.querySelector('#header-list .header-row').dataset.keep==='true'`));
      await click('#connection summary');assert.equal(await run(`document.querySelector('#rule').elements.dialSecond.value`),'3');await click('#cancel');await until(`!document.querySelector('#editor').open`);
      await click('[data-toggle]');await until(`document.querySelector('[data-toggle]')?.selected===false`);await visit('edit.'+domain,404);
      await click('[data-toggle]');await until(`document.querySelector('[data-toggle]')?.selected===true`);await visit('edit.'+domain,200);
      for(let i=0;i<30;i++)await visit('edit.'+domain,200);
      for(const name of ['cert','chart','shield','log','route']){
        if(await run(`!document.querySelector('#navigation').offsetWidth`)){await click('#menu');await until(`document.querySelector('#navigation').matches(':popover-open')`)}
        await click(`[data-view="${name}"]`);if(name==='shield')await until(`!!document.querySelector(".w-log")`);else await ready();
        assert.ok(await run(`document.querySelector('[aria-current=page]').dataset.view==='${name}' && !document.querySelector('#navigation').matches(':popover-open')`));
        assert.equal(await run(`document.querySelector('#message').textContent`),'');
        assert.ok(await run(`document.querySelector('.shell').offsetHeight===innerHeight && document.documentElement.scrollWidth<=innerWidth && document.documentElement.scrollHeight<=innerHeight`),name+' overflow');
        if(name==='chart'){await until(`!!document.querySelector('.trend polyline')`);await capture(address===ui?'desktop-chart':'mobile-chart')}
        if(name==='log')assert.ok(await run(`(()=>{const main=document.querySelector('main'), panel=document.querySelector('#content .panel'), head=panel.querySelector('th'), y=head.getBoundingClientRect().top, first=panel.querySelector('td'), f=first.getBoundingClientRect().top;panel.scrollTop=100;return panel.querySelectorAll('tbody tr').length>=30 && main.scrollHeight===main.clientHeight && panel.scrollTop>0 && Math.abs(head.getBoundingClientRect().top-y)<2 && first.getBoundingClientRect().top<f})()`),'log table must scroll independently with sticky headers');
        if (name==='log') {
          assert.deepEqual(await run(`Array.from(document.querySelectorAll('#content th'), e=>e.textContent)`),['时间','类型','级别','站点','事件']);
          await click('#clear-log'); await until(`!document.querySelector('#content [data-event]')`); await sleep(1150); assert.equal(await run(`!!document.querySelector('#content [data-event]')`),false);
          await visit('edit.'+domain,200); await until(`!!document.querySelector('#content [data-event]')`);
        }
      }
        if(address===ui){
          await require('./waf-browser.cjs')({run,until,click,call,capture,host:'edit.'+domain,proxy,ui,upstream});
          await click('[data-view=route]');await ready();
        }
      await click('[data-edit]');await click('#remove');await click('#delete-rule [value=cancel]');await until(`!document.querySelector('#delete-rule').open`);await visit('edit.'+domain,200);
      await click('#remove');await click('#delete-rule [value=delete]');await until(`document.querySelector('#count').textContent==='0'`);await visit('edit.'+domain,404);
      // A static list keeps its draft and re-reads the revision on re-entry.
      if(address===ui){await click('#action');await run(`document.querySelector('#rule').elements.domain.value='local-draft.test'`);
        async function external(action){const headers={'X-DP-Proxy':'1','Content-Type':'application/json'};const state=await (await fetch(ui+'/api/state',{headers})).json();const result=await fetch(ui+'/api/site',{method:'POST',headers,body:JSON.stringify({revision:state.revision,action,original:action==='delete'?'sync.test':'',record:{name:'外部同步',domain:'sync.test',upstream,tls:'http',waf:'off',enable:true,forward:{headerList:[{direction:'response',name:'X-Legacy',action:'add',value:'existing'},{direction:'request',name:'X-Remove',action:'delete'}]}}})});assert.equal(result.status,200);assert.deepEqual(await result.json(),{success:true})}
        await external('save'); await sleep(1350); assert.equal(await run(`!!document.querySelector('[data-site="sync.test"]')`),false); assert.equal(await run(`document.querySelector('#rule').elements.domain.value`),'local-draft.test'); await click('#cancel'); await click('[data-view=route]'); await until(`!!document.querySelector('[data-site="sync.test"]')`); await click('[data-rules]');await click('[data-root-edit]');await click('#save');await listReady();await click('[data-root-edit]');assert.deepEqual(await run(`Array.from(document.querySelectorAll('#path-editor .header-row'),row=>[row.dataset.action,row.dataset.keep])`),[['delete','false'],['add','true']]);await click('#cancel');await click('#cancel');await until(`!document.querySelector('#editor').open`); await external('delete'); await click('[data-view=route]'); await until(`!document.querySelector('[data-site="sync.test"]')`);
      }
      // Create a non-proxy site without an upstream and edit a path independently.
      await click('#action');await run(`{const f=document.querySelector('#rule');f.elements.siteName.value='静态站点';f.elements.domain.value='*.ui.test';f.querySelector('#site-action [data-kind][value=static]').click();f.querySelector('[data-field=directory]').value='front'}`);
      await click('#save');await until(`!!document.querySelector('[data-edit="*.ui.test"]')`);await click(tlsButton);await until(`document.querySelector('#editor').open && document.querySelector('#rule').elements.tls.value==='manual'`);await click('#save');await until(`!!document.querySelector('#form-error').textContent`);await click('#cancel');await until(`!document.querySelector('#editor').open`);await click('[data-open]');await until(`document.querySelector('#address-dialog').open`);await run(`document.querySelector('#address-value').value='outside.test'`);await click('#address-open');assert.ok(await run(`document.querySelector('#address-note').textContent.includes('匹配')`));await click('#address-cancel');await click('[data-rules]');await click('#add-path');
      await run(`{const row=document.querySelector('#path-editor');row.querySelector('[data-key=prefix]').value='/status';row.querySelector('[data-kind][value=respond]').click();const preset=row.querySelector('[data-field=preset]');preset.value='204';preset.dispatchEvent(new Event('change',{bubbles:true}));if(!row.querySelector('[data-field=body]').closest('label').hidden)throw Error('204 must hide body');preset.value='custom';preset.dispatchEvent(new Event('change',{bubbles:true}));row.querySelector('[data-field=status]').value='201';row.querySelector('[data-field=status]').dispatchEvent(new Event('input',{bubbles:true}));row.querySelector('[data-field=body]').value='ui ready'}`);
      await until(`(()=>{const box=document.querySelector('#editor').shadowRoot.querySelector('dialog').getBoundingClientRect(), path=document.querySelector('#path-editor'), rect=k=>path.querySelector('[data-field='+k+']').closest('label').getBoundingClientRect(), preset=rect('preset'), status=rect('status'), body=rect('body'), wide=innerWidth>850;return Math.abs(box.width-innerWidth*(wide ? 0.8 : 0.96))<2 && (wide?Math.abs(status.top-preset.top)<2 && body.width>status.width*1.8:status.top>=preset.bottom)})()`);
      await click('#save');await listReady();await click('[data-path-toggle]');await until(`!document.querySelector('#rule').inert && !document.querySelector('[data-path-toggle]').checked`);await click('[data-path-toggle]');await until(`!document.querySelector('#rule').inert && document.querySelector('[data-path-toggle]').checked`);
      const check=await new Promise((resolve,reject)=>http.get(proxy+'/status',{headers:{Host:'demo.ui.test'}},r=>{let b='';r.on('data',d=>b+=d);r.on('end',()=>resolve([r.statusCode,b]))}).on('error',reject));assert.deepEqual(check,[201,'ui ready']);
      await click('[data-path-remove]');await click('#operation-confirm [value=apply]');await until(`!document.querySelector('[data-path-edit]') && !!document.querySelector('[data-root-edit]') && !document.querySelector('#rule').inert`);await click('#cancel');await until(`!document.querySelector('#editor').open`);
      if(await run(`!document.querySelector('#navigation').offsetWidth`)){await click('#menu');await until(`document.querySelector('#navigation').matches(':popover-open')`)}
      await click('[data-view=overview]');await until(`!!document.querySelector('[data-logs="*.ui.test"]')`);
      await capture(address===ui?'desktop-overview':'mobile-overview');
      await click('[data-service=stop]');await run(`window.confirmationClosed=false;document.querySelector('#operation-confirm').addEventListener('close',()=>window.confirmationClosed=true,{once:true})`);await click('#operation-confirm [value=cancel]');await until(`window.confirmationClosed`);assert.equal(await run(`document.querySelector('[data-health]').textContent`),'运行中');
      await run(`window.baseFetch=window.fetch;window.calls=[];window.fetch=async (url,opt)=>{const path=new URL(url).pathname.split('/').pop();calls.push([path,performance.now()]);if(path==='service')await new Promise(r=>setTimeout(r,350));const res=await baseFetch(url,opt);if(path==='journal'){await new Promise(r=>setTimeout(r,350));calls.push(['journalEnd',performance.now()])}return res}`);
      await click('[data-service=stop]');assert.equal(await run(`document.querySelector('#operation-confirm [value=apply]').textContent`),'停止 Caddy');await click('#operation-confirm [value=apply]');
      await until(`document.querySelector('[data-service=stop]').textContent==='正在停止…' && !document.querySelector('[data-service]:not(:disabled)')`);
      await until(`!!document.querySelector('[data-service=start]:not(:disabled)')`);
      const afterStop=await run(`calls.slice(calls.findIndex(c=>c[0]==='service')).map(c=>c[0]).filter(p=>p!=='journalEnd')`);assert.deepEqual(afterStop,['service','state']);
      const callCount=await run('calls.length');await sleep(2200);assert.equal(await run('calls.length'),callCount,'stopped service must not poll');
      await run('calls.length=0');await click('[data-service=start]');await until(`document.querySelector('[data-service=start]').textContent==='正在启动…'`);await until(`document.querySelector('[data-health]').textContent==='运行中'`);
      await until(`calls.findIndex((c,i)=>c[0]==='state' && calls[i-1]?.[0]==='journalEnd')>=0`);
      assert.ok(await run(`calls.some((c,i)=>c[0]==='state' && calls[i-1]?.[0]==='journalEnd' && c[1]-calls[i-1][1]>=999)`),'poll must wait a full second after the last response');
      if(address===ui){
        await click('[data-service=restart]');await click('#operation-confirm [value=apply]');await until(`document.querySelector('[data-service=restart]')?.textContent==='正在重启…'`);await until(`document.querySelector('#notice').textContent==='Caddy 已重启'`);
        await run(`const traceFetch=window.fetch;window.failNextState=false;window.fetch=(url,o)=>{if(url.endsWith('/api/service'))failNextState=true;else if(url.endsWith('/api/state') && failNextState){failNextState=false;throw Error('offline')}return traceFetch(url,o)}`);
        await click('[data-service=reload]');await until(`document.querySelector('[data-service=reload]')?.getAttribute('aria-busy')==='true'`);await until(`document.querySelector('#notice').textContent.includes('状态待确认') && document.querySelector('[data-health]').textContent==='状态待确认'`);
      }
      await run('window.fetch=window.baseFetch');await until(`document.querySelector('[data-health]').textContent==='运行中'`);

      if(address===ui){
        assert.equal(await run(`document.querySelector('[data-health]').textContent`),'运行中');
        assert.equal(await run(`document.querySelector('[data-window][aria-pressed=true]').dataset.window`),'15');
        for (const [minutes,step] of [[60,'2 分钟'],[43200,'1 天'],[15,'30 秒']]) {
          await click(`[data-window="${minutes}"]`);
          await until(`document.querySelector('[data-window][aria-pressed=true]').dataset.window==='${minutes}' && document.querySelector('.chart-note').textContent.includes('${step}')`);
        }
        await call('Emulation.setDeviceMetricsOverride',{width:853,height:643,deviceScaleFactor:1,mobile:false});
        await until(`document.querySelector('.traffic .ticks').getBoundingClientRect().bottom<=innerHeight && document.querySelector('#content').scrollTop===0`);
        await capture('reference-overview');
        await call('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:false});
        await run(`window.originalFetch=window.fetch;window.fetch=(p,...args)=>String(p).includes('/api/journal?')?Promise.reject(Error('offline')):originalFetch(p,...args)`);const previous=await run(`document.querySelectorAll('.traffic-data dd b')[1].textContent`);await until(`!document.querySelector('#sync').hidden && !!document.querySelector('[data-logs="*.ui.test"]')`);assert.equal(await run(`document.querySelectorAll('.traffic-data dd b')[1].textContent`),previous);await run(`window.fetch=window.originalFetch`);await until(`document.querySelector('#sync').hidden`);
      }
      await click('[data-logs]');await ready();await until(`document.querySelector('#content').textContent.includes('demo.ui.test')`);assert.equal(await run(`document.querySelector('[data-filter=domain]').value`),'*.ui.test');
      if(await run(`!document.querySelector('#navigation').offsetWidth`)){await click('#menu');await until(`document.querySelector('#navigation').matches(':popover-open')`)}
      await click('[data-view=route]');await ready();await click('[data-edit]');await click('#remove');await click('#delete-rule [value=delete]');await until(`document.querySelector('#count').textContent==='0'`);
      console.log(address===ui?'Independent page passed':'Cross-origin sandboxed panel frame passed');
    }
  } finally {agent.kill('SIGTERM');await exit}
}
test().catch(e=>{console.error(e);process.exitCode=1});
