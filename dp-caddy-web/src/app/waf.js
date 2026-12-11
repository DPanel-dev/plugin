export function setupWAF({
  api,
  esc,
  table,
  timeText,
  getState,
  filter,
  refresh,
  render,
  confirmOperation,
}) {
  const bar = document.querySelector("#waf-bar"),
    dialog = document.querySelector("#waf-dialog"),
    body = dialog.querySelector(".waf-body"),
    error = dialog.querySelector("[role=alert]");
  const resultLabel = { block: "拦截", detect: "提示", pass: "提示" },
    targetLabel = {
      path: "请求路径",
      method: "请求方法",
      argument: "请求参数",
    },
    operatorLabel = { equals: "等于", prefix: "开头是", contains: "包含" },
    tabLabel = { log: "命中日志", rules: "规则管理" };
  const symbol = {
    log: "M4 4h16v16H4z M8 9h8 M8 14h6",
    rules: "M3 7h9m4 0h5M3 17h3m4 0h11M12 4h4v6h-4zM6 14h4v6H6z",
    block: "M12 2l8 3v6c0 5-4 9-8 11-4-2-8-6-8-11V5z M9 8l6 6m0-6l-6 6",
    alert: "M12 3L2 20h20z M12 9v4m0 3v1",
    unknown:
      "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0z M9 9a3 3 0 0 1 6 0c0 2-3 2-3 5m0 2v1",
  };
  const svg = (k) =>
    `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${symbol[k]}"></path></svg>`;
  let tab = "log",
    domain = "",
    type = "all",
    query = "",
    page = 1,
    catalog,
    event,
    policy,
    revision,
    editing,
    busy = false;
  const opt = (k, v, selected) =>
    `<md-select-option value="${esc(k)}" ${String(k) === String(selected) ? "selected" : ""}><span slot="headline">${esc(v)}</span></md-select-option>`;
  const select = (name, label, entries, value, attrs = "") =>
    `<md-outlined-select menu-positioning="fixed" name="${name}" label="${label}" ${attrs}>${entries.map(([k, v]) => opt(k, v, value)).join("")}</md-outlined-select>`;
  const button = (op, text, value = "", cls = "") => {
    const tag = cls === "primary" ? "md-filled-button" : "md-text-button";
    return `<${tag} type="button" class="w-button ${cls}" data-w-op="${op}" value="${esc(value)}">${esc(text)}</${tag}>`;
  };
  const scopeText = (r) =>
    r.scope === "sites" ? r.siteList?.join("、") || "无生效站点" : "全部站点";
  const applies = (r, host) => r.scope === "all" || r.siteList?.includes(host);
  const siteWAF = (host) =>
    getState().list.some(
      ({ site }) => site.domain === host && site.waf !== "off",
    );
  function header() {
    const state = getState();
    const sites = state.list.map((x) => x.site.domain);
    if (domain && !sites.includes(domain)) sites.push(domain);
    const siteSelect = select("domain", "站点", [["", "全部站点"], ...sites.map(x => [x, x])], domain);
    bar.innerHTML =
      `<nav class="w-tabs" aria-label="WAF 功能">${Object.entries(tabLabel).map(([k, v]) =>
        `<md-text-button type="button" data-w-tab="${k}" aria-current="${tab === k ? "page" : "false"}"><span slot="icon">${svg(k)}</span>${v}</md-text-button>`).join("")}</nav>` +
      (tab === "log"
        ? `<form class="w-filters">${siteSelect}<md-outlined-text-field class="w-ip-input" name="sourceIP" label="来源 IP" autocomplete="off" spellcheck="false" placeholder="输入 IPv4 / IPv6，回车筛选" value="${esc(filter.sourceIP)}"><md-icon-button slot="trailing-icon" type="button" data-clear-ip aria-label="清空来源 IP">×</md-icon-button></md-outlined-text-field>${select("hours", "时间范围", [[1, "近 1 小时"], [24, "近 24 小时"], [168, "近 7 天"]], filter.hours)}</form>`
        : `<div class="w-filters">${siteSelect}<md-outlined-text-field name="query" label="搜索规则" placeholder="规则 ID 或名称" value="${esc(query)}"></md-outlined-text-field>${select("type", "类型", Object.entries({ all: "全部规则", builtin: "内置规则", custom: "自定义规则", exception: "规则排除" }), type)}<div class="w-actions">${domain && !siteWAF(domain) ? "本站未开启 WAF，无法新增规则或排除" : `${button("add-exception", "添加排除")}${button("add-rule", "＋ 新建规则", "", "primary")}`}</div></div>`);

    const site = state.list.find(row => row.site.domain === domain)?.site;
    if (!site) return;
    bar.insertAdjacentHTML("beforeend", `<section class="site-waf" aria-label="本站 WAF"><div>
      <strong>本站防护 · ${esc(site.domain)}</strong>
      ${select("waf", "防护模式", [["off", "关闭"], ["detect", "仅检测"], ["block", "拦截"]], site.waf)}
      <md-filled-button type="button" id="apply-site-waf" disabled>应用模式</md-filled-button>
      </div><small>关闭防护不会删除规则、排除或历史日志。</small><p role="alert" hidden></p></section>`);
    const mode = bar.querySelector("[name=waf]"), apply = bar.querySelector("#apply-site-waf"),
      modeError = bar.querySelector(".site-waf [role=alert]");
    mode.onchange = () => { apply.disabled = mode.value === site.waf; };
    apply.onclick = async () => {
      apply.disabled = true;
      mode.disabled = true;
      modeError.hidden = true;
      try {
        await api("site", { action: "waf", original: site.domain, revision: state.revision, record: { waf: mode.value } });
        await refresh();
      } catch (e) {
        modeError.textContent = e.message;
        modeError.hidden = false;
        mode.disabled = false;
        apply.disabled = mode.value === site.waf;
      }
    };
  }
  function applyIP(value) {
    const input = bar.querySelector("[name=sourceIP]");
    const ip = value.trim();
    let valid =
      !ip ||
      (/^(?:0|[1-9]\d{0,2})(?:\.(?:0|[1-9]\d{0,2})){3}$/.test(ip) &&
        ip.split(".").every((s) => Number(s) <= 255));
    if (ip.includes(":") && /^[0-9a-f:.]+$/i.test(ip)) {
      try {
        valid = !!new URL(`http://[${ip}]/`).hostname;
      } catch {
        valid = false;
      }
    }
    if (!valid) {
      input.setCustomValidity("请输入完整的 IPv4 或 IPv6 地址");
      input.reportValidity();
      return false;
    }
    input.setCustomValidity("");
    filter.sourceIP = ip;
    return true;
  }
  bar.onkeydown = (e) => {
    if (e.target.name === "sourceIP" && e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      e.target.closest("form").requestSubmit();
    }
  };
  bar.onsubmit = (e) => {
    e.preventDefault();
    if (applyIP(e.target.elements.sourceIP.value)) refresh();
  };
  bar.oninput = (e) => {
    if (e.target.name === "sourceIP") e.target.setCustomValidity("");
    if (e.target.name === "query") {
      query = e.target.value;
      page = 1;
      if (catalog) render(ruleTable());
    }
  };
  bar.onchange = (e) => {
    if (e.target.name === "type") {
      type = e.target.value;
      page = 1;
      if (catalog) render(ruleTable());
    }
    if (["hours", "domain"].includes(e.target.name)) {
      if (tab === "log" && !applyIP(bar.querySelector("[name=sourceIP]").value)) {
        e.target.value = e.target.name === "domain" ? domain : filter.hours;
        return;
      }
      if (e.target.name === "domain") {
        bar.querySelector(".site-waf")?.remove();
        domain = e.target.value;
        page = 1;
      } else filter.hours = e.target.value;
      refresh();
    }
  };
  bar.onclick = (e) => {
    const b = e.target.closest("[data-w-tab], [data-clear-ip], [data-w-op]");
    if (!b) return;
    if (b.dataset.wTab) {
      tab = b.dataset.wTab;
      refresh();
    } else if (b.hasAttribute("data-clear-ip")) {
      applyIP("");
      refresh();
    } else if (b.dataset.wOp) open(b);
  };
  function heading(title, note) {
    return `<div class="w-heading"><div><h2>${esc(title)}</h2><p>${esc(note)}</p></div></div>`;
  }
  function resultIcon(value) {
    const key =
        value === "block" ? "block" : resultLabel[value] ? "alert" : "unknown",
      text = resultLabel[value] || "未确认";
    return `<span class="w-result ${key}" role="img" tabindex="0" aria-label="${text}" data-tip="${text}">${svg(key)}</span>`;
  }
  function hitButton(e) {
    return `<button type="button" class="w-link" data-waf-event="${esc(JSON.stringify(e))}">${esc(e.matchList?.map((r) => r.name || `规则 ${r.id}`).join("；") || e.detail)}</button>`;
  }
  function hitTable(list) {
    const rowList = list.map(
      (e) =>
        `<tr data-event="${esc(e.cursor)}" data-waf-event="${esc(JSON.stringify(e))}"><td class="w-mono">${esc(timeText(e.time * 1000))}</td><td>${e.sourceIP ? `<md-text-button type="button" class="w-link w-mono" title="按 ${esc(e.sourceIP)} 筛选" data-w-ip="${esc(e.sourceIP)}"><span class="w-clip">${esc(e.sourceIP)}</span></md-text-button>` : "未记录"}</td><td><span class="w-clip" title="${esc(e.domain)}">${esc(e.domain || "未记录")}</span></td><td><md-text-button type="button" class="w-link w-mono" data-waf-request title="${esc(e.path || "查看请求详情")}"><span class="w-clip">${esc(e.path || "路径未记录")}</span></md-text-button></td><td>${[...new Set((e.matchList || []).map((m) => m.id))].map((id) => `<md-text-button type="button" class="w-id" data-waf-rule="${id}">${id}</md-text-button>`).join(" ") || "未记录"}</td><td>${resultIcon(e.result)}</td></tr>`,
    );
    return (
      heading(
        "命中日志",
        "按请求汇总，点击路径查看请求，点击编号查看命中规则。",
      ) +
      `<div class="w-log">${table(["时间", "来源 IP", "站点", "请求路径", "规则 ID", "处理结果"], rowList, "当前筛选范围内没有命中记录")}</div><small class="w-scroll-note">左右滑动可查看全部列</small>`
    );
  }
  const globalPolicy = () => getState().wafPolicy || {};
  function builtin(id, p) {
    return (
      p.builtinList?.find((x) => x.id === id) || {
        id,
        scope: "all",
        enable: true,
      }
    );
  }
  function ruleTable() {
    const p = globalPolicy(),
      rowList = [];
    if (type === "exception") {
      (p.exceptionList || []).forEach((x, i) => {
        const name =
          catalog[x.id]?.name ||
          p.ruleList?.find((r) => r.id === x.id)?.name ||
          "";
        rowList.push({
          id: x.id,
          name,
          from: "排除",
          r: x,
          op: "edit-exception",
          key: i,
          note: `${x.path || "所有路径"} · ${x.field || "整个规则"}`,
        });
      });
    } else {
      if (type !== "builtin")
        for (const r of p.ruleList || [])
          rowList.push({
            id: r.id,
            name: r.name,
            from: "自定义",
            r,
            op: "edit-rule",
            key: r.id,
          });
      if (type !== "custom")
        for (const r of Object.values(catalog).sort(
          (a, b) => Number(b.exclude) - Number(a.exclude),
        ))
          rowList.push({
            id: r.id,
            name: r.name,
            from: "内置",
            r: builtin(r.id, p),
            op: r.exclude ? "edit-builtin" : "definition",
            key: r.id,
          });
    }
    const list = rowList.filter(
      (x) =>
        (!domain || applies(x.r, domain)) &&
        `${x.id} ${x.name}`.toLowerCase().includes(query.trim().toLowerCase()),
    );
    const max = Math.max(1, Math.ceil(list.length / 15));
    page = Math.min(page, max);
    return (
      heading(
        (domain ? domain + " · " : "全局") +
          (type === "exception" ? "规则排除" : "规则"),
        domain
          ? siteWAF(domain)
            ? "显示全局和适用于本站的配置；在这里新增仅影响本站。"
            : "本站 WAF 未开启，以下配置不会执行。"
          : "全局管理规则与排除。选择站点可查看或配置本站规则。",
      ) +
      `<div class="w-rules">${table(
        ["规则 / 编号", "类型", "状态", "启用时范围", "操作"],
        list.slice((page - 1) * 15, page * 15).map((x) => {
          let action = button(
            x.op,
            x.op === "definition" ? "查看" : "编辑",
            x.key,
          );
          if (
            domain &&
            (!siteWAF(domain) ||
              x.from === "内置" ||
              x.r.scope === "all" ||
              x.r.siteList?.length !== 1)
          ) {
            action =
              siteWAF(domain) &&
              x.from !== "排除" &&
              (x.from === "自定义" || catalog[x.id]?.exclude)
                ? button("site-exception", "本站排除", x.id)
                : button("definition", "查看", x.id);
          }
          return `<tr><td><md-text-button type="button" class="w-link" data-w-op="definition" value="${x.id}">${esc(x.name)}</md-text-button><small>#${x.id}${x.note ? " · " + esc(x.note) : ""}</small></td><td>${x.from}</td><td><span class="w-state ${x.r.enable ? "on" : ""}">${x.r.enable ? "启用" : "停用"}</span></td><td>${domain && x.r.scope === "sites" && x.r.siteList?.length === 1 ? "仅本站" : esc(scopeText(x.r))}</td><td>${action}</td></tr>`;
        }),
        "没有匹配的配置",
      )}</div><div class="w-pages"><span>共 ${list.length} 条 · ${page} / ${max}</span>${page > 1 ? button("prev", "上一页") : ""}${page < max ? button("next", "下一页") : ""}</div>`
    );
  }
  async function loadCatalog() {
    catalog ??= await api("waf-catalog");
  }
  function pageDialog(name, html, kicker = "WAF 防护") {
    dialog.querySelector(".w-kicker").textContent = kicker;
    dialog.querySelector("h2").textContent = name;
    body.innerHTML = html;
    error.textContent = "";
  }
  function fact(label, value) {
    return `<div><dt>${esc(label)}</dt><dd>${esc(value || "未记录")}</dd></div>`;
  }
  function requestDetail() {
    pageDialog(
      "请求详情",
      `<dl class="w-facts">${fact("来源 IP", event.sourceIP)}${fact("站点", event.domain)}${fact("请求时间", timeText(event.time * 1000))}${fact("处理结果", resultLabel[event.result] || "未确认")}</dl><div class="w-request-line"><b>${esc(event.method || "方法未记录")}</b> <code>${esc(event.path || "路径未记录")}</code></div><h3>命中明细</h3>` +
        (event.matchList || [])
          .map(
            (m) =>
              `<article>${button("definition", `#${m.id} · ${m.name || "查看规则"}`, m.id)}${m.field || m.evidence ? `<dl class="w-facts">${fact("命中位置", m.field)}${fact("脱敏片段", m.evidence)}</dl>` : ""}</article>`,
          )
          .join(""),
      "命中日志 / 请求",
    );
  }
  function definition(id) {
    const d = catalog[id],
      r = d
        ? builtin(id, policy)
        : policy.ruleList.find(
            (x) =>
              x.id === id &&
              (!event ||
                (event.matchList?.some(
                  (m) => m.id === id && m.name === x.name,
                ) &&
                  (x.scope === "all" || x.siteList?.includes(event.rule)))),
          ),
      m = event?.matchList?.find((x) => x.id === id);
    const score = id === 949110 || id === 959100;
    pageDialog(
      m?.name || d?.name || r?.name || "规则定义不可用",
      `<div class="w-tags"><span>${d ? "内置规则" : "自定义规则"}</span><code>#${id}</code></div><dl class="w-facts">${fact("当前状态", r ? (r.enable ? "启用" : "停用") : "当前定义不可用")}${fact("生效范围", r ? scopeText(r) : "未知")}</dl>` +
        (score
          ? `<p class="w-callout">此规则检查累计风险评分，不直接匹配某个字段。达到门槛不等于请求已被拦截。</p>`
          : "") +
        (event
          ? `<h3>本次命中</h3><p>${esc(m?.name || "未保留原因")} · ${resultLabel[event.result] || "结果未确认"}</p>` +
            (score
              ? (event.matchList || [])
                  .filter((x) => x.id !== id)
                  .map((x) =>
                    button(
                      "definition",
                      `${x.id} · ${x.name || "关联规则"}`,
                      x.id,
                    ),
                  )
                  .join("")
              : `<dl class="w-facts">${fact("命中位置", m?.field)}${fact("脱敏片段", m?.evidence)}</dl>`)
          : "") +
        (d
          ? `<details class="w-source"><summary>查看规则原文</summary><pre>${esc(d.condition)}</pre></details>`
          : r
            ? `<p class="w-callout">${targetLabel[r.target]} ${esc(r.key || "")} ${operatorLabel[r.operator]} <strong>${esc(r.value)}</strong> → ${r.action === "block" ? "拦截" : "记录"}</p>`
            : "") +
        (event?.rule && r
          ? `<h3>本站适用例外</h3><p>${esc(
              policy.exceptionList
                .filter(
                  (x) =>
                    x.id === id &&
                    x.enable &&
                    (x.scope === "all" || x.siteList?.includes(event.rule)),
                )
                .map(
                  (x) => `${x.path || "所有路径"} / ${x.field || "整个规则"}`,
                )
                .join("；") || "没有启用的例外",
            )}</p>`
          : "") +
        `<footer>${event ? button("request", "查看请求详情") : ""}${event?.rule && siteWAF(event.rule) && r && applies(r, event.rule) && (d?.exclude || (!d && r && m?.name === r.name)) ? button("from-hit", "为本站添加例外", id, "primary") : ""}</footer>`,
      "规则管理 / 规则详情",
    );
  }
  function editor(kind, id, seed, host = domain) {
    const list = policy[kind];
    const index =
      kind === "exceptionList" ? id : list.findIndex((r) => r.id === id);
    const r =
      seed ||
      list[index] ||
      (kind === "builtinList"
        ? builtin(id, policy)
        : host
          ? { scope: "sites", siteList: [host] }
          : {});
    editing = { kind, index, id };
    const custom = kind === "ruleList",
      exception = kind === "exceptionList";
    const input = (name, label, val, attrs = "") =>
      `<md-outlined-text-field name="${name}" label="${label}" value="${esc(val)}" ${attrs}></md-outlined-text-field>`;
    const siteList = getState()
      .list.filter(({ site }) =>
        host
          ? site.domain === host
          : site.waf !== "off" || r.siteList?.includes(site.domain),
      )
      .map(({ site }) => site.domain);
    const ids = Object.fromEntries(
      [
        ...Object.values(catalog).filter(
          (d) => d.exclude && (!host || applies(builtin(d.id, policy), host)),
        ),
        ...policy.ruleList.filter((r) => !host || applies(r, host)),
      ].map((r) => [r.id, `${r.id} · ${r.name}`]),
    );
    pageDialog(
      custom
        ? index < 0
          ? "新建自定义规则"
          : "编辑自定义规则"
        : exception
          ? index < 0
            ? "添加规则排除"
            : "编辑规则排除"
          : "编辑内置规则",
      `<form class="w-editor">${custom ? `
        ${input("name", "规则名称", r.name, 'required maxlength="64"')}
        <div class="w-grid">${select("target", "匹配对象", Object.entries(targetLabel), r.target || "path")}${select("operator", "匹配方式", Object.entries(operatorLabel), r.operator || "equals")}</div>
        ${input("key", "参数名", r.key, `data-key-field maxlength="64" ${r.target === "argument" ? "required" : "hidden"}`)}
        ${input("value", "匹配字面值", r.value, 'required maxlength="128"')}
        ${select("action", "处理动作", [["log", "仅记录"], ["block", "拦截"]], r.action || "log")}` : exception ? `
        ${select("id", "排除规则", [["", "请选择"], ...Object.entries(ids)], r.id || "", "required")}
        <div class="w-grid">${input("path", "确切路径（可选）", r.path, 'placeholder="/contact"')}${input("field", "请求参数（可选）", r.field, 'placeholder="message"')}</div>` : `<p class="w-callout">#${id} · ${esc(catalog[id].name)}</p>`}
        <div class="w-grid">${select("scope", "启用时的范围", [["all", "全部已开启 WAF 的站点"], ["sites", "指定站点"]], r.scope || "sites", host ? "disabled" : "")}${select("enable", "状态", [["on", "启用"], ["off", "停用"]], r.enable === false ? "off" : "on")}</div>
        <fieldset data-site-choice ${r.scope === "all" ? "hidden" : ""} ${host ? "disabled" : ""}><legend>选择站点</legend>${siteList.map((name) => `<label><md-checkbox name="host" value="${esc(name)}" ${r.siteList?.includes(name) ? "checked" : ""}></md-checkbox>${esc(name)}${siteWAF(name) ? "" : "（WAF 已关闭）"}</label>`).join("") || "没有已开启 WAF 的站点"}</fieldset>
        <footer>${index >= 0 && kind !== "builtinList" ? button("delete", "删除", "", "danger") : ""}${button("close", "取消")}<md-filled-button type="submit">保存并应用</md-filled-button></footer></form>`,
      "规则管理 / 配置",
    );
  }
  function syncEditor() {
    const f = body.querySelector("form");
    if (!f) return;
    f.querySelector("[data-site-choice]").hidden =
      f.elements.scope.value !== "sites";
    if (f.elements.target) {
      f.querySelector("[data-key-field]").hidden =
        f.elements.target.value !== "argument";
      f.elements.key.required = f.elements.target.value === "argument";
    }
  }
  async function persist(next) {
    busy = true;
    body.inert = true;
    try {
      await api("site", { action: "waf-global", revision, wafPolicy: next });
      await dialog.close();
      await refresh();
    } catch (e) {
      error.textContent = e.message;
    } finally {
      busy = false;
      body.inert = false;
    }
  }
  body.onchange = syncEditor;
  body.onsubmit = async (e) => {
    e.preventDefault();
    if (busy) return;
    const f = e.target.elements,
      { kind, index, id } = editing,
      next = structuredClone(policy);
    const siteList =
      f.scope.value === "sites"
        ? [...body.querySelectorAll("[name=host]")].filter((x) => x.checked).map((x) => x.value)
        : [];
    if (
      f.enable.value === "on" &&
      f.scope.value === "sites" &&
      !siteList.length
    ) {
      error.textContent = "请至少选择一个站点";
      return;
    }
    let r = { scope: f.scope.value, siteList, enable: f.enable.value === "on" };
    if (kind === "ruleList") {
      let n = id;
      if (index < 0) {
        n = 10000;
        while (policy.ruleList.some((x) => x.id === n)) n++;
      }
      Object.assign(r, {
        id: n,
        name: f.name.value.trim(),
        target: f.target.value,
        key: f.target.value === "argument" ? f.key.value.trim() : "",
        operator: f.operator.value,
        value: f.value.value.trim(),
        action: f.action.value,
      });
    } else if (kind === "builtinList") {
      r.id = id;
    } else
      Object.assign(r, {
        id: Number(f.id.value),
        path: f.path.value.trim(),
        field: f.field.value.trim(),
      });
    if (
      ((!r.enable && kind !== "exceptionList") ||
        (r.enable && kind === "exceptionList" && r.scope === "all")) &&
      !(await confirmOperation(
        "确认全局规则变更？",
        r.enable
          ? `将规则 ${r.id} 的排除应用至全部站点，包括以后新增的站点。`
          : `将停用规则 ${r.id}。即使已选择站点，这条规则也不会在任何站点执行。`,
      ))
    )
      return;
    if (index < 0) next[kind].push(r);
    else next[kind][index] = r;
    await persist(next);
  };
  async function operate(op, value) {
    const id = Number(value);
    if (op === "request") return requestDetail();
    if (op === "definition") {
      await loadCatalog();
      return definition(id);
    }
    if (op === "site-exception")
      return editor("exceptionList", -1, {
        id,
        scope: "sites",
        siteList: [domain],
      });
    if (op === "from-hit") {
      const m = event.matchList.find((x) => x.id === id);
      return editor(
        "exceptionList",
        -1,
        {
          id,
          scope: "sites",
          siteList: [event.rule],
          path: event.path && !event.path.includes("…") ? event.path : "",
          field: /^ARGS(?:_POST|_GET)?:/.test(m.field || "")
            ? m.field.split(":")[1]
            : "",
        },
        event.rule,
      );
    }
    if (op === "delete") {
      const { kind, index } = editing,
        r = policy[kind][index];
      if (
        kind === "ruleList" &&
        policy.exceptionList.some((x) => x.id === r.id)
      ) {
        error.textContent = "请先删除引用此规则的例外";
        return;
      }
      if (
        await confirmOperation(
          "删除这条配置？",
          `规则 ${r.id} · ${scopeText(r)}`,
        )
      ) {
        const next = structuredClone(policy);
        next[kind].splice(index, 1);
        await persist(next);
      }
      return;
    }
    if (op === "add-rule" || op === "edit-rule")
      editor("ruleList", op === "add-rule" ? -1 : id);
    if (op === "edit-builtin") editor("builtinList", id);
    if (op === "add-exception" || op === "edit-exception")
      editor("exceptionList", op === "add-exception" ? -1 : id);
  }
  dialog.onclick = async (e) => {
    const b = e.target.closest("[data-w-op]");
    if (!b || busy) return;
    if (b.dataset.wOp === "close") return dialog.close();
    try {
      await operate(b.dataset.wOp, b.value);
    } catch (e) {
      error.textContent = e.message;
    }
  };
  // Material reports both Escape and backdrop clicks as cancel. Intercept only
  // clicks on the native dialog's backdrop, before Material handles them.
  for (const modal of [dialog, document.querySelector("#waf-confirm")]) {
    modal.addEventListener("click", (e) => {
      if (e.composedPath()[0] instanceof HTMLDialogElement && modal.querySelector("form")) {
        e.stopPropagation();
      }
    }, { capture: true });
  }
  dialog.oncancel = (e) => {
    if (busy) e.preventDefault();
  };
  async function open(el) {
    if (el.dataset.wIp) {
      filter.sourceIP = el.dataset.wIp;
      refresh();
      return;
    }
    if (["next", "prev"].includes(el.dataset.wOp)) {
      page += el.dataset.wOp === "next" ? 1 : -1;
      render(ruleTable());
      return;
    }
    const data = el.closest("[data-waf-event]")?.dataset.wafEvent;
    event = data ? JSON.parse(data) : null;
    const p = globalPolicy();
    policy = structuredClone({
      ruleList: p.ruleList || [],
      exceptionList: p.exceptionList || [],
      builtinList: p.builtinList || [],
    });
    revision = getState().revision;
    pageDialog("规则详情", "正在读取…");
    await dialog.show();
    if (!dialog.open) return;
    try {
      if (event && !el.dataset.wafRule) return requestDetail();
      await loadCatalog();
      if (!dialog.open) return;
      await operate(
        el.dataset.wafRule ? "definition" : el.dataset.wOp,
        el.dataset.wafRule || el.value,
      );
    } catch (e) {
      error.textContent = e.message;
    }
  }
  return {
    get tab() {
      return tab;
    },
    get domain() {
      return domain;
    },
    select(host = "") {
      bar.replaceChildren();
      domain = host;
      tab = "log";
      type = "all";
      query = "";
      page = 1;
      filter.sourceIP = "";
    },
    header,
    loadCatalog,
    ruleTable,
    hitButton,
    hitTable,
    open,
    heading,
  };
}
