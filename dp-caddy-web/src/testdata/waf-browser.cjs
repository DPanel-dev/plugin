// Driven by the disposable management page in browser.cjs; never target a live gateway.
const assert = require("node:assert/strict");
const http = require("node:http");
module.exports = async function wafBrowser({
  run,
  click,
  until,
  call,
  capture,
  host,
  ui,
  upstream,
  proxy,
}) {
  const $ = (selector) => `document.querySelector(${JSON.stringify(selector)})`;
  const checkedSiteList = `Array.from(document.querySelectorAll('.w-editor [name=host]')).filter(el => el.checked).map(el => el.value)`;
  const tab = (name) => click(`[data-w-tab=${name}]`);
  const close = () => click("#waf-dialog header [data-w-op=close]");
  const clickBackdrop = async () => {
    for (const type of ["mousePressed", "mouseReleased"]) {
      await call("Input.dispatchMouseEvent", { type, x: 2, y: 2, button: "left", clickCount: 1 });
    }
  };
  const save = async () => {
    await click(".w-editor [type=submit]");
    await until(`!${$("#waf-dialog")}.open`);
  };
  const query = async (selector, value, event = "input") => {
    await until(`!!${$(selector)}`);
    return run(
      `{const el=${$(selector)};el.value=${JSON.stringify(value)};el.dispatchEvent(new Event('${event}',{bubbles:true}))}`,
    );
  };
  const ip = "2001:db8:1234:5678::25",
    input = ".w-ip-input";
  const peer = "peer.waf.test";
  const headers = { "X-DP-Proxy": "1", "Content-Type": "application/json" };
  async function peerSite(action) {
    const { revision } = await (
      await fetch(ui + "/api/state", { headers })
    ).json();
    const res = await fetch(ui + "/api/site", {
      method: "POST",
      headers,
      body: JSON.stringify({
        action,
        revision,
        original: action === "delete" ? peer : "",
        record: {
          name: "范围对照",
          domain: peer,
          waf: "detect",
          tls: "http",
          enable: true,
          upstream,
        },
      }),
    });
    assert.equal(res.status, 200, await res.text());
  }
  await peerSite("save");
  const domainSelect = "#waf-bar [name=domain]";
  await click("[data-view=route]");
  await until(`!!${$(`[data-rules="${peer}"]`)}`);
  await click(`[data-rules="${host}"]`);
  await until(`${$("#editor")}.open && !${$("#panel-paths")}.hidden`);
  assert.equal(await run(`!!${$("#rule [name=waf]")}`), false);
  await click("#cancel");
  await until(`!${$("#editor")}.open`);
  await click(`[data-settings="${host}"][data-tab-target=waf]`);
  const mode = "#waf-bar [name=waf]";
  await until(`${$(domainSelect)}?.value==='${host}' && !!${$(".w-log")}`);
  await query(mode, "detect", "change");
  await click("#apply-site-waf");
  await until(`${$(mode)}.value==='detect' && !${$(mode)}.disabled && ${$("#apply-site-waf")}.disabled`);
  await capture("waf-site-settings");
  await tab("rules");
  await until(`!!${$(".w-rules")} && ${$(domainSelect)}.value==='${host}'`);
  for (const [name, scope] of [
    ["浏览器验收", "sites"],
    ["第二条规则", "all"],
  ]) {
    if (scope === "all") {
      await query(domainSelect, "", "change");
      await until(`${$(".w-heading h2")}?.textContent==='全局规则'`);
      assert.equal(await run(`!!${$(mode)}`), false);
    }
    await click("[data-w-op=add-rule]");
    await until(`!!${$(".w-editor")}`);
    if (scope === "sites")
      assert.ok(
        await run(
          `${$(".w-editor [name=scope]")}.disabled && ${checkedSiteList}.includes('${host}')`,
        ),
      );
    await run(
      `{const f=${$(".w-editor")}.elements;f.name.value='${name}';f.value.value='/waf-ui-check';f.action.value='block';f.scope.value='${scope}';${$(`[name=host][value="${host}"]`)}.checked=true}`,
    );
    await clickBackdrop();
    await until(`!${$("#waf-dialog")}.getAnimations({subtree:true}).some(a => a.playState === 'running')`);
    assert.ok(await run(`${$("#waf-dialog")}.open`));
    assert.equal(await run(`${$(".w-editor [name=name]")}.value`), name);
    await save();
    await until(`${$(".w-rules")}?.textContent.includes('${name}')`);
  }
  await query(domainSelect, peer, "change");
  await until(`${$(".w-heading h2")}?.textContent.includes('${peer}')`);
  assert.ok(
    await run(
      `!${$(".w-rules")}.textContent.includes('浏览器验收') && ${$(".w-rules")}.textContent.includes('第二条规则')`,
    ),
  );
  await query(domainSelect, host, "change");
  await until(`${$(".w-heading h2")}?.textContent.includes('${host}')`);
  assert.ok(
    await run(
      `${$(".w-rules")}.textContent.includes('浏览器验收') && ${$(".w-rules")}.textContent.includes('第二条规则') && !${$('[data-w-op=edit-rule][value="10001"]')}`,
    ),
  );
  await click('[data-w-op=site-exception][value="10001"]');
  await until(`!!${$(".w-editor")}`);
  assert.deepEqual(await run(checkedSiteList), [host]);
  await close();
  await capture("waf-rules");
  const status = await new Promise((resolve, reject) =>
    http
      .get(proxy + "/waf-ui-check", { headers: { Host: host } }, (r) => {
        r.resume();
        resolve(r.statusCode);
      })
      .on("error", reject),
  );
  assert.equal(status, 200);
  await tab("log");
  const row = `Array.from(document.querySelectorAll('tr[data-waf-event]')).find(r=>r.querySelector('[data-waf-request]').textContent==='/waf-ui-check')`;
  await until(
    `(${row})?.querySelectorAll('[data-waf-rule]').length===2 && (${row}).querySelector('.w-result').ariaLabel==='提示'`,
  );
  await run(`(${row}).querySelector('[data-waf-rule="10000"]').click()`);
  await until(`${$("#waf-title")}.textContent==='浏览器验收'`);
  await click("[data-w-op=from-hit]");
  assert.equal(
    await run(`${$(".w-editor [name=path]")}.value`),
    "/waf-ui-check",
  );
  assert.deepEqual(await run(checkedSiteList), [host]);
  await save();
  await tab("rules");
  await query("[name=type]", "exception", "change");
  await until(`${$(".w-rules")}?.textContent.includes('/waf-ui-check')`);
  await click("[data-w-op=edit-exception]");
  await query(".w-editor [name=enable]", "off", "change");
  await save();
  await until(`${$(".w-rules")}?.textContent.includes('停用')`);
  await tab("log");
  await query(domainSelect, "", "change");
  await until(`!!${$(`[data-w-ip="${ip}"]`)}`);
  await click(`[data-w-ip="${ip}"]`);
  await until(
    `${$(input)}?.value==='${ip}' && document.querySelectorAll('tr[data-waf-event]').length===2`,
  );
  await click("[data-clear-ip]");
  await until(`${$(input)}?.value==='' && !!(${row})`);
  await query(input, ip);
  await run(`${$(input)}.focus()`);
  for (const type of ["keyDown", "keyUp"])
    await call("Input.dispatchKeyEvent", {
      type,
      key: "Enter",
      code: "Enter",
      windowsVirtualKeyCode: 13,
    });
  await until(`document.querySelectorAll('tr[data-waf-event]').length===2`);
  assert.deepEqual(
    await run(
      `Array.from(document.querySelectorAll('.w-log th'),e=>e.textContent)`,
    ),
    ["时间", "来源 IP", "站点", "请求路径", "规则 ID", "处理结果"],
  );
  const path = ".w-log [data-waf-request]";
  assert.ok(await run(`${$(path + " .w-clip")}.scrollWidth>${$(path + " .w-clip")}.clientWidth`));
  await run("document.activeElement.blur()");
  await capture("waf-desktop");
  await click('[data-waf-rule="930130"]');
  await until(`!!${$(".w-source")}`);
  assert.equal(await run(`${$(".w-source")}.open`), false);
  await capture("waf-rule-detail");
  await click(".w-source summary");
  assert.ok(
    await run(
      `${$(".w-source pre")}.textContent.includes('restricted-files.data')`,
    ),
  );
  await clickBackdrop();
  await until(`!${$("#waf-dialog")}.open`);
  await click('[data-waf-rule="949110"]');
  await until(`${$(".waf-body")}.textContent.includes('累计风险评分')`);
  await close();
  await call("Emulation.setDeviceMetricsOverride", {
    width: 390,
    height: 700,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await until(
    `document.documentElement.scrollWidth<=innerWidth && ${$(".w-log .panel")}.scrollWidth>${$(".w-log .panel")}.clientWidth`,
  );
  await capture("waf-mobile");
  await run(`${$(".w-log .panel")}.scrollLeft=10000`);
  await capture("waf-mobile-result");
  await click(path);
  await until(
    `${$(".w-request-line")}?.textContent.includes('restricted/report.txt')`,
  );
  await capture("waf-mobile-request");
  await close();
  await call("Emulation.setDeviceMetricsOverride", {
    width: 1100,
    height: 620,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await peerSite("delete");
};
