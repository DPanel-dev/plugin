import { translate } from "./lang.js";
import "./material.js";
import { setupWAF } from "./waf.js";
const paths = {
  copy: "M8 8h12v13H8z M16 8V3H3v13h5",
  open: "M14 3h7v7 M21 3l-11 11 M10 5H4v15h15v-6",
  menu: "M3 6h18 M3 12h18 M3 18h18",
  route:
    "M4 5h6a3 3 0 013 3v8a3 3 0 003 3h4 M16 15l4 4-4 4 M8 2L5 5l3 3 M13 12l7-7 M15 5h5v5",
  cert: "M6 3h12v12H6z M9 15v6l3-2 3 2v-6 M9 7h6 M9 10h4",
  unlock: "M5 10h14v11H5z M8 10V7a4 4 0 018-1 M12 14v3",
  shieldOff: "M12 2l8 3v6c0 5-4 8-8 11-4-3-8-6-8-11V5z M9 9l6 6 M15 9l-6 6",
  clock: "M22 12a10 10 0 11-20 0 10 10 0 0120 0 M12 6v6l4 2",
  shield: "M12 2l8 3v6c0 5-4 8-8 11-4-3-8-6-8-11V5z M8.5 12l2.4 2.4 4.8-5",
  chart: "M3 20h18 M5 16l5-6 4 3 6-8",
  log: "M4 4h16v16H4z M7 8h10 M7 12h7 M7 16h9",
  server: "M3 4h18v6H3z M3 14h18v6H3z M6 7h1 M6 17h1",
  plus: "M12 5v14 M5 12h14",
  search: "M15.5 15.5l5 5 M17 10a7 7 0 11-14 0 7 7 0 0114 0",
  filter: "M3 6h18 M6 12h12 M9 18h6",
  down: "M6 9l6 6 6-6",
  left: "M15 6l-6 6 6 6",
  right: "M9 6l6 6-6 6",
  globe:
    "M22 12a10 10 0 11-20 0 10 10 0 0120 0 M2 12h20 M12 2c-6 6-6 14 0 20 6-6 6-14 0-20",
  lock: "M5 10h14v11H5z M8 10V7a4 4 0 018 0v3",
  eye: "M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z M15 12a3 3 0 11-6 0 3 3 0 016 0",
  edit: "M4 16l-1 5 5-1L20 8l-4-4z M13 7l4 4",
  info: "M22 12a10 10 0 11-20 0 10 10 0 0120 0 M12 11v6 M12 7v1",
  minus: "M5 12h14",
  trash: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
};
function icon(n, slot = "") {
  return `<svg ${slot ? 'slot="icon"' : ""} aria-hidden="true" class="ico" viewBox="0 0 24 24"><path d="${paths[n]}"/></svg>`;
}
const $ = (selector) => document.querySelector(selector);
const tlsLabel = { http: "仅 HTTP", auto: "自动签发", manual: "手动导入" };
const kindLabel = {
  access: "站点访问",
  caddy: "Caddy 运行",
  manager: "管理服务",
  waf: "WAF 命中",
};
const esc = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const timeText = (t) => new Date(t).toLocaleString("zh-CN", { hour12: false });
const table = (columns, rows, empty) =>
  `<div class="panel"><table><thead><tr>${columns.map((x) => `<th>${x}</th>`).join("")}</tr></thead><tbody>${rows.join("")}</tbody></table>${rows.length ? "" : `<div class="empty">${empty}</div>`}</div>`;
const hostList = (site) => [site.domain, ...(site.aliasList || [])];
const inputHostList = () =>
  form.elements.domain.value
    .trim()
    .toLowerCase()
    .split(/[\s,，]+/)
    .filter(Boolean);
const editButton = (domain, tab = "basic") =>
  `<button type="button" class="edit" data-edit="${esc(domain)}" data-tab-target="${tab}" aria-label="编辑 ${esc(domain)}">编辑</button>`;
let view = "overview",
  state = null,
  page = 1,
  request = 0,
  editing = "",
  editorScope = "",
  pathSite,
  serviceAction = "",
  editRevision,
  saving = false;
let filter = {
  search: "",
  status: "",
  sourceIP: "",
  hours: "24",
  domain: "",
  level: "",
  kind: "",
};
const form = $("#rule"),
  dialog = $("#editor");
const wafUI = setupWAF({
  filter, render,
  api,
  esc,
  table,
  timeText,
  getState: () => state,
  refresh,
  confirmOperation: (title, impact) => confirmOperation(title, impact, "确定", $("#waf-confirm")),
});
let pageRead;
async function api(path, body) {
  const init = {
    headers: { "X-DP-Proxy": "1" },
    credentials: "omit",
    cache: "no-store",
    ...(body
      ? {}
      : {
          signal: AbortSignal.any([
            AbortSignal.timeout(12000),
            ...(pageRead && path !== "waf-catalog" ? [pageRead.signal] : []),
          ]),
        }),
  };
  if (body) {
    init.method = "POST";
    init.headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  let response;
  try {
    response = await fetch(
      new URL("/api/" + path, window.location.href).href,
      init,
    );
  } catch {
    throw Error(translate(".langNetwork"));
  }
  if (!response.ok)
    throw Error(
      translate((await response.text()).trim()) ||
        `${translate(".langRequestFailed")}（HTTP ${response.status}）`,
    );
  return response.json();
}
function message(text = "") {
  $("#message").hidden = !text;
  $("#message").textContent = text;
}
function select(name, label, options) {
  return `<md-outlined-select menu-positioning="fixed" data-filter="${name}" label="${label}">${options.map(([k, v]) => `<md-select-option value="${esc(k)}" ${filter[name] === k ? "selected" : ""}><span slot="headline">${esc(v)}</span></md-select-option>`).join("")}</md-outlined-select>`;
}
function tools() {
 if(view==="shield"){ $("#tools").replaceChildren();wafUI.header();return}
  if (view === "overview") return;
  if (view === "route" || view === "cert") {
    $("#tools").innerHTML =
      `<md-outlined-text-field class="search" id="search" label="搜索名称、入口或处理目标" value="${esc(filter.search)}"></md-outlined-text-field>` +
      select("status", "状态", [
        ["", "全部状态"],
        ["on", "启用"],
        ["off", "停用"],
      ]) +
      '<span class="total"></span>';
    return;
  }
  const domains = state.list.map((x) => x.site.domain);
  if (view === "log") domains.push("[caddy]");
  if (
    filter.domain &&
    !domains.includes(filter.domain) &&
    filter.domain !== "[caddy]"
  )
    domains.push(filter.domain);
  $("#tools").innerHTML =
    select("domain", "站点", [
      ["", "全部站点"],
      ...domains.map((d) => [d, d === "[caddy]" ? "Caddy（服务）" : d]),
    ]) +
    select("hours", "时间", [
      ["1", "近 1 小时"],
      ["24", "近 24 小时"],
      ["168", "近 7 天"],
    ]) +
    (view === "log"
      ? select("kind", "类型", [
          ["", "全部类型"],
          ...Object.entries(kindLabel),
        ]) +
        select("level", "级别", [
          ["", "全部级别"],
          ["info", "信息"],
          ["warn", "警告"],
          ["error", "错误"],
          ["debug", "调试"],
        ]) +
        '<button type="button" id="clear-log">清屏</button>'
      : "");
}
const actionLabel = {
  proxy: "反向代理",
  static: "静态目录",
  redirect: "跳转",
  respond: "直接返回",
};
function actionText(site) {
  const a = site.action || {};
  switch (a.kind) {
    case "static":
      return `静态目录 · ${a.directory}`;
    case "redirect":
      return `${a.status} 跳转 · ${a.url}`;
    case "respond":
      return `直接返回 · HTTP ${a.status}`;
    default:
      return `反向代理 · ${site.upstream}`;
  }
}
// Preserve the reading position when newer events arrive above the visible rows.
let displayedHTML = "";
function render(html) {
  if (displayedHTML === html) return;
  const content = $("#content"),
    panels = [...content.querySelectorAll(".panel")].map((p) => {
      const top = p.scrollTop,
        anchor =
          top &&
          [...p.querySelectorAll("tr[data-event]")].find(
            (r) => r.offsetTop >= top,
          );
      return {
        top,
        left: p.scrollLeft,
        key: anchor ? anchor.dataset.event : "",
        offset: anchor ? anchor.offsetTop - top : 0,
      };
    });
  const scroll = $("main").scrollTop,
    inside = content.scrollTop;
  const overviewFocus =
    view === "overview" && content.contains(document.activeElement)
      ? [
          ...content.querySelectorAll(".runtime button, .traffic button"),
        ].indexOf(document.activeElement)
      : -1;
  displayedHTML = html;
  content.innerHTML = html;
  content.querySelectorAll(".panel").forEach((p, i) => {
    const old = panels[i];
    if (!old) return;
    const anchor =
      old.key &&
      [...p.querySelectorAll("tr[data-event]")].find(
        (r) => r.dataset.event === old.key,
      );
    p.scrollTop = anchor ? anchor.offsetTop - old.offset : old.top;
    p.scrollLeft = old.left;
  });
  if (overviewFocus >= 0)
    content
      .querySelectorAll(".runtime button, .traffic button")
      [overviewFocus]?.focus({ preventScroll: true });
  content.scrollTop = inside;
  $("main").scrollTop = scroll;
}
const series = [
  ["total", "请求量", "#386fc7"],
  ["client", "4xx", "#a46512"],
  ["server", "5xx", "#b2465b"],
];
const windows = [
  [15, "15 分钟"],
  [60, "1 小时"],
  [300, "5 小时"],
  [1440, "1 天"],
  [10080, "7 天"],
  [43200, "30 天"],
];
let windowMinutes = 15,
  overviewJournal = null;
const rateText = (n) =>
  n === 0 ? "0" : n < 0.01 ? n.toPrecision(2) : Number(n.toFixed(2)).toString();
function trendChart(bins, traffic) {
  if (!bins.length) return '<p class="empty">暂无统计时段</p>';
  const lines = traffic
    ? [
        ["total", "完成速率", "#3677bf"],
        ["error", "错误速率", "#b36223"],
      ]
    : series;
  const val = (b, key) =>
      (key === "error" ? b.client + b.server : b[key]) /
      (traffic?.stepSeconds || 1),
    peak = Math.max(...bins.map((b) => val(b, "total")));
  const ceiling = traffic
    ? peak > 0
      ? Math.ceil(peak / 10 ** Math.floor(Math.log10(peak))) *
        10 ** Math.floor(Math.log10(peak))
      : 1
    : 4 * Math.max(1, Math.ceil(peak / 4));
  const x = (i) => (100 * (i + 0.5)) / bins.length,
    y = (v) => 98 - (94 * v) / ceiling,
    known = (b) =>
      !traffic ||
      (traffic.firstEvent > 0 &&
        b.time + traffic.stepSeconds > traffic.firstEvent);
  const tick = (t) =>
    new Date(t * 1000).toLocaleString(
      "zh-CN",
      (traffic ? windowMinutes > 1440 : Number(filter.hours) > 24)
        ? { month: "numeric", day: "numeric" }
        : { hour: "2-digit", minute: "2-digit", hour12: false },
    );
  const last = bins.at(-1);
  const ticks = [0, 1, 2, 3, 4].map((i) =>
    Math.round((i * (bins.length - 1)) / 4),
  );
  return `<figure class="trend"><figcaption>${traffic ? "" : "<b>请求趋势</b>"}<span class="legend">${lines.map(([, l, c]) => `<span style="--ink:${c}">${l}${traffic ? " <small>req/s</small>" : ""}</span>`).join("")}</span></figcaption><div class="plot"><div class="axis">${[4, 3, 2, 1, 0].map((n) => `<span>${rateText((ceiling * n) / 4)}</span>`).join("")}</div><div class="graph"><svg aria-hidden="true" viewBox="0 0 100 100" preserveAspectRatio="none">${[0, 1, 2, 3, 4].map((n) => `<path d="M0 ${y((ceiling * n) / 4)}H100" stroke="#e1e7ed" stroke-dasharray="3 4" vector-effect="non-scaling-stroke"/>`).join("")}${lines.map(([k, , c]) => `<polyline points="${bins.flatMap((b, i) => (known(b) ? [`${x(i)},${y(val(b, k))}`] : [])).join(" ")}" stroke="${c}" fill="none" stroke-width="2" vector-effect="non-scaling-stroke"/>${traffic && known(last) ? `<path d="M${x(bins.length - 1)} ${y(val(last, k))}h0.001" stroke="${c}" stroke-width="4" stroke-linecap="round" vector-effect="non-scaling-stroke"/>` : ""}`).join("")}</svg><div class="points">${bins
    .map((b, i) => {
      const text = `${timeText(b.time * 1000)} 起 · ${known(b) ? `${b.total} 请求 · 4xx ${b.client} · 5xx ${b.server}` : "无保留记录"}`;
      return `<button type="button" aria-label="${esc(text)}"><span style="${i < bins.length / 3 ? "left:0" : i > (bins.length * 2) / 3 ? "right:0" : "left:50%;transform:translateX(-50%)"}">${esc(text)}</span></button>`;
    })
    .join(
      "",
    )}</div></div></div><div class="ticks" style="grid-template-columns:repeat(${bins.length},minmax(0,1fr))">${ticks.map((i) => `<span style="grid-column:${i + 1}">${tick(bins[i].time)}</span>`).join("")}</div></figure>`;
}
function listenPortText() {
  return state.list.some(({ site }) => site.enable && site.tls !== "http")
    ? `HTTP :${state.http} · HTTPS :${state.https}`
    : `HTTP :${state.http}`;
}
const serviceTitle = {
  start: "启动",
  stop: "停止",
  restart: "重启",
  reload: "重载配置",
};
function updateServiceButtons() {
  for (const button of document.querySelectorAll("[data-service]")) {
    const action = button.dataset.service;
    button.disabled = !!serviceAction;
    button.setAttribute("aria-busy", String(action === serviceAction));
    button.textContent =
      action === serviceAction
        ? `正在${serviceTitle[action]}…`
        : serviceTitle[action];
  }
}
function runtimeCard(active) {
  const p = state.process,
    running = p?.status === "running",
    n = p?.uptimeSeconds || 0,
    uptime =
      n < 60
        ? `${n} 秒`
        : n < 3600
          ? `${Math.floor(n / 60)} 分钟`
          : `${Math.floor(n / 3600)} 小时 ${Math.floor((n % 3600) / 60)} 分`;
  return `<section class="dash-card runtime"><div class="runtime-head"><span class="health-badge ${running ? "up" : ""}" aria-hidden="true">${running ? "✓" : "—"}</span><div><h2>Caddy <span data-health>${running ? "运行中" : p?.status === "stopped" ? "已停止" : p ? "已退出" : "状态未知"}</span></h2><div class="runtime-actions">${(running
    ? ["stop", "restart", "reload"]
    : p
      ? ["start"]
      : []
  )
    .map(
      (key) =>
        `<button type="button" data-service="${key}">${serviceTitle[key]}</button>`,
    )
    .join("")}</div></div></div><dl class="runtime-data">${[
    ["运行时长", running ? uptime : "—"],
    ["进程 ID", p?.pid ?? "—"],
    ["启用站点", `${active.length} / ${state.list.length}`],
    ["监听端口", listenPortText()],
  ]
    .map(([k, v]) => `<div><dt>${k}</dt><dd>${v}</dd></div>`)
    .join("")}</dl></section>`;
}
async function overview(id, readJournal) {
  const rows = state.list,
    active = rows.filter(({ site }) => site.enable),
    certs = active.filter(
      ({ site, expiry }) =>
        site.tls !== "http" &&
        (!expiry || Date.parse(expiry) < Date.now() + 30 * 864e5),
    );
  const sites = table(
    ["访问入口", "默认处理", "路径例外", "状态", "日志"],
    rows.map(
      ({ site: s }) =>
        `<tr><td>${esc(hostList(s).join("、"))}</td><td>${esc(actionText(s))}</td><td>${s.forward?.pathList?.length || 0}</td><td>${s.enable ? "启用" : "停用"}</td><td><button class="edit" data-logs="${esc(s.domain)}">访问日志</button></td></tr>`,
    ),
    '还没有站点。<button class="edit" data-create>添加第一条规则</button>',
  );
  let waf, problem;
  const minutes = windowMinutes;
  if (readJournal) {
    try {
      const data = await api(`journal?minutes=${minutes}&kind=waf`);
      if (id !== request) return;
      state.process = data.process;
      overviewJournal = { minutes, data };
    } catch (e) {
      if (id !== request) return;
      problem = e;
    }
  }
  const data =
    overviewJournal?.minutes === minutes ? overviewJournal.data : null;
  if (data) {
    waf = table(
      ["时间", "请求主机", "命中记录"],
      data.list
        .slice(0, 5)
        .map(
          (e) =>
            `<tr><td>${timeText(e.time * 1000)}</td><td>${esc(e.domain || "—")}</td><td>${wafUI.hitButton(e)}</td></tr>`,
        ),
      "所选时段保留日志中没有 WAF 命中",
    );
  } else waf = "此时段的日志暂不可用。";
  const total = data?.trend.reduce((n, b) => n + b.total, 0),
    errors = data?.trend.reduce((n, b) => n + b.client + b.server, 0),
    covered = data?.trend.filter(
      (b) => data.firstEvent > 0 && b.time + data.stepSeconds > data.firstEvent,
    ),
    latest = data?.trend.at(-1);
  const stepLabel = !data
    ? ""
    : data.stepSeconds < 60
      ? `${data.stepSeconds} 秒`
      : data.stepSeconds === 86400
        ? "1 天"
        : `${data.stepSeconds / 60} 分钟`;
  const items = [
    [
      data ? `近 ${stepLabel} 完成速率` : "完成速率",
      covered?.length ? rateText(latest.total / data.stepSeconds) : "—",
      "req/s",
    ],
    ["完成请求", total ?? "—", "次"],
    ["错误请求", errors ?? "—", "次"],
    ["错误率", total ? rateText((100 * errors) / total) : "—", "%"],
  ];
  render(
    `${runtimeCard(active)}<section class="dash-card traffic"><header><h2>${state.process?.status === "running" ? "实时流量" : "历史流量"}</h2><div class="ranges" role="group" aria-label="流量时间范围">${windows.map(([v, l]) => `<button data-window="${v}" aria-pressed="${v === minutes}">${l}</button>`).join("")}</div></header><dl class="traffic-data">${items.map(([k, v, u]) => `<div><dt>${k}</dt><dd><b>${v}</b> <small>${u}</small></dd></div>`).join("")}</dl>${data ? trendChart(data.trend, data) : '<div class="traffic-empty">此时段的数据暂不可用。</div>'}<p class="chart-note">${data ? `每格 ${stepLabel} · 错误为 4xx / 5xx。日志保留起点前的时段留白。` : "仅统计保留的访问日志。"}</p></section><h3>代理规则</h3>${sites}<h3>证书待关注</h3>${table(
      ["启用站点", "状态"],
      certs.map(
        ({ site, expiry, note }) =>
          `<tr><td>${esc(hostList(site).join("、"))}</td><td>${expiry ? (Date.parse(expiry) <= Date.now() ? "已过期 · " : "即将到期 · ") + timeText(expiry) : esc(translate(note))}</td></tr>`,
      ),
      "没有证书缺失、异常或 30 天内到期的启用站点",
    )}<h3>最近 WAF 命中</h3>${waf}`,
  );
  updateServiceButtons();
  if (problem) throw problem;
}
function securityButton({ site, expiry, note }, feature) {
  let status, tone, detail;
  const unsupported = feature === "tls" && hostList(site).includes("*");
  if (feature === "waf") {
    [status, tone, detail] = {
      off: ["未启用", "risk", "点击打开本站 WAF 设置"],
      detect: ["仅检测", "detect", "点击设置"],
      block: [
        site.enable && state.process?.status === "running"
          ? "拦截中"
          : "拦截模式",
        "valid",
        "点击设置",
      ],
    }[site.waf];
  } else if (site.tls === "http") {
    status = unsupported ? "不支持" : "未启用";
    tone = "risk";
    detail = unsupported
      ? "默认站点仅支持 HTTP"
      : hostList(site).every(canAutoTLS)
        ? "点击开启自动签发"
        : "点击导入证书";
  } else if (!expiry) {
    status =
      note === ".langCertPending"
        ? "待签发"
        : note === ".langSiteStopped"
          ? "站点停用"
          : "待确认";
    tone = "pending";
    detail = `${translate(note)}；点击设置`;
  } else if (Date.parse(expiry) <= Date.now()) {
    [status, tone, detail] = ["已过期", "risk", "点击设置"];
  } else {
    [status, tone, detail] = [
      "有效",
      "valid",
      `证书有效至 ${timeText(expiry)}；点击设置`,
    ];
  }
  const label = `${site.domain} · ${feature.toUpperCase()} ${status}；${detail}`;
  return `<button type="button" class="security-icon ${tone}" data-settings="${esc(site.domain)}" data-tab-target="${feature}" aria-label="${esc(label)}" title="${esc(label)}" ${unsupported ? 'aria-disabled="true"' : ""}>${icon(feature === "tls" ? "cert" : "shield")}<span>${status}</span></button>`;
}
function siteList() {
  const list = state.list.filter(
    ({ site: s }) =>
      (!filter.status || s.enable === (filter.status === "on")) &&
      ([s.name, ...hostList(s), actionText(s)].join(" "))
        .toLowerCase()
        .includes(filter.search.toLowerCase()),
  );
  $(".total").textContent =
    `${state.list.length} 条规则 · ${state.list.filter((r) => r.site.enable).length} 条已启用`;
  if (view === "cert") {
    render(
      table(
        ["域名", "证书模式", "有效期 / 状态", "站点状态", "操作"],
        list.map(
          ({ site: s, expiry, note }) =>
            `<tr><td>${esc(hostList(s).join("、"))}</td><td>${tlsLabel[s.tls]}</td><td>${expiry ? (Date.parse(expiry) <= Date.now() ? "已过期 · " : "到期 · ") + esc(timeText(expiry)) : esc(translate(note))}</td><td>${s.enable ? "启用" : "停用"}</td><td>${editButton(s.domain, "tls")}</td></tr>`,
        ),
        "没有匹配的站点",
      ),
    );
    return;
  }
  page = Math.min(page, Math.max(1, Math.ceil(list.length / 10)));
  const start = (page - 1) * 10;
  const rowList = list.slice(start, start + 10).map((row) => {
    const s = row.site;
    const a = s.action,
      source =
        a?.kind === "redirect"
          ? a.url
          : a?.kind === "static"
            ? a.directory
            : a?.kind === "respond"
              ? `HTTP ${a.status}`
              : s.upstream;
    const tool = (key, value, name, label, disabled = false) =>
      `<button class="mini" type="button" data-${key}="${esc(value)}" title="${label}" aria-label="${label}" ${disabled ? "disabled" : ""}>${icon(name)}</button>`;
    const addressList = hostList(s)
      .map((host) => {
        const addr = entryAddress(s, host);
        return `<div class="address"><strong>${esc(addr)}</strong>${tool("copy", addr, "copy", "复制入口地址")}${s.enable && !host.startsWith("*") ? `<a class="mini" data-open="${esc(host)}" href="${esc(addr)}" target="_blank" rel="noopener noreferrer" title="打开站点" aria-label="打开站点">${icon("open")}</a>` : tool("open", host, "open", "打开站点", !s.enable)}</div>`;
      })
      .join("");
    return `<tr data-site="${esc(s.domain)}"><td><md-switch data-toggle="${esc(s.domain)}" ${s.enable ? "selected" : ""} aria-label="${s.enable ? "停用" : "启用"} ${esc(s.domain)}"></md-switch></td><td>${s.name ? `<strong>${esc(s.name)}</strong>` : ""}${addressList}</td><td><small>${actionLabel[a?.kind || "proxy"]}</small><div class="address">${esc(source)}${!a?.kind || a.kind === "proxy" || a.kind === "redirect" ? tool("copy", source, "copy", "复制目标地址") : ""}</div></td><td>${securityButton(row, "tls")}</td><td>${securityButton(row, "waf")}</td><td>${editButton(s.domain)} <button type="button" class="edit" data-rules="${esc(s.domain)}">规则</button></td></tr>`;
  });
  render(
    `<div class="rule-table">${table(["启停", "访问入口", "默认处理 / 目标", "TLS", "WAF", "操作"], rowList, state.list.length ? "没有匹配的规则" : "暂无规则，点击「新建规则」添加第一个入口。")}</div><div class="foot">共 ${list.length} 条<div class="pager"><button data-page="-1" aria-label="上一页" ${page === 1 ? "disabled" : ""}>‹</button><b>${page}</b><button data-page="1" aria-label="下一页" ${start + 10 >= list.length ? "disabled" : ""}>›</button></div></div>`,
  );
}
async function events(id) {
 if(view==="shield"&&wafUI.tab==="rules"){await wafUI.loadCatalog();if(id===request)render(wafUI.ruleTable());return}

  const q = new URLSearchParams({
    hours: filter.hours,
    domain: view === "shield" ? wafUI.domain : filter.domain,
    level: view === "log" ? filter.level : "",
    sourceIP: view === "shield" ? filter.sourceIP : "",
    kind: view === "shield" ? "waf" : view === "log" ? filter.kind : "access",
  });
  let { list, trend, cursor, process } = await api("journal?" + q);
  if (id !== request) return;
  state.process = process;
  if (view === "chart") {
    const total = (k) => trend.reduce((n, b) => n + b[k], 0),
      cards = series
        .map(([k, label]) => `<div>${label}<b>${total(k)}</b></div>`)
        .join("");
    render(
      `<div class="cards">${cards}</div>${trendChart(trend)}<p class="bottom">按所选时间统计保留的访问日志 · 悬停或点选图中时段查看详情</p>`,
    );
    return;
  }
  if (view === "log") {
    journalCursor = cursor;
    if (clearCursor !== null)
      list = list.filter((e) => (e.cursor || 0) > clearCursor);
  }
  if (view === "shield") {render(wafUI.hitTable(list));return}
  render(
      table(
        ["时间", "类型", "级别", "站点", "事件"],
        list.map(
          (e) =>
            `<tr data-event="${esc(JSON.stringify([e.time, e.kind, e.domain, e.detail, e.status, e.level]))}"><td>${timeText(e.time * 1000)}</td><td>${kindLabel[e.kind] || "其他"}</td><td>${esc(e.level)}</td><td>${esc(["caddy", "manager"].includes(e.kind) ? "Caddy" : e.domain || "—")}</td><td>${e.kind === "waf" ? wafUI.hitButton(e) : esc(translate(e.detail) ?? e.detail)} ${esc(e.status || "")}</td></tr>`,
        ),
        "所选时间内没有匹配记录",
      ),
  );
}
let journalCursor = 0,
  clearCursor = null;
let frameVisible = true;
let timer,
  loading = false,
  toolView = "",
  domainChoices = "";
function canPoll() {
  return (
    !document.hidden &&
    frameVisible && (view!=="shield" || wafUI.tab==="log") &&
    !["route", "cert"].includes(view) &&
    !["stopped", "exited"].includes(state?.process?.status)
  );
}
function schedule() {
  clearTimeout(timer);
  if (canPoll()) timer = setTimeout(() => refresh(true), 1000);
}
async function refresh(background = false) {
  if (document.hidden || !frameVisible) return;
  if (background && (saving || loading)) {
    schedule();
    return;
  }
  clearTimeout(timer);
  pageRead?.abort();
  pageRead = new AbortController();
  const id = ++request;
  loading = true;
  if (!background) {
    message();
    $("#waf-bar").hidden=view!=="shield";
    $("main").classList.toggle("waf-view",view==="shield");
    $("main").classList.toggle("overview-view", view === "overview");
    $("main").classList.toggle("journal-view", view === "log");
    document.querySelectorAll("[data-view]").forEach((b) => {
      const current = b.dataset.view === view;
      b.classList.toggle("sel", current);
      if (current) {
        b.setAttribute("aria-current", "page");
        $("#view-title").textContent =
          b.querySelector(".nav-title").textContent;
      } else b.removeAttribute("aria-current");
    });
    if (toolView !== view) {
      $("#tools").replaceChildren();
      render('<p class="empty">正在读取…</p>');
      toolView = "";
    }
    $("#action").hidden = view !== "route";
    $("#action").disabled = true;
  }
  let stateFresh = false;
  try {
    const result =
      background && state && view !== "overview" ? state : await api("state");
    if (id !== request) return;
    state = result;
    stateFresh = true;
    $("#count").textContent = state.list.length;
    $(".engine small").textContent = listenPortText();
    const domains = JSON.stringify(state.list.map((r) => r.site.domain));
    if (
      !background ||
      toolView !== view ||
      (domains !== domainChoices &&
        !["route", "cert", "overview"].includes(view) &&
        !$("#tools md-outlined-select[open]"))
    ) {
      tools();
      toolView = view;
      domainChoices = domains;
    }
    if (dialog.open && editRevision !== state.revision && !saving)
      $("#form-error").textContent =
        "规则已在其他位置更新。草稿仍保留，请重新打开后再保存。";
    if (view === "route" || view === "cert") siteList();
    else if (view === "overview")
      await overview(
        id,
        result.process?.status === "running" || (!serviceAction && !background),
      );
    else await events(id);
    if (id !== request) return;
    $("#sync").hidden = true;
  } catch (e) {
    if (id !== request) return;
    if (!stateFresh && view === "overview" && $("[data-health]")) {
      $("[data-health]").textContent = "状态待确认";
      const badge = $(".health-badge");
      badge.classList.remove("up");
      badge.textContent = "—";
      displayedHTML = "";
    }
    $("#sync").hidden = false;
    $("#sync").title = e.message;
    $("#sync").textContent = !canPoll()
      ? "更新失败，请重新进入本页。"
      : "更新失败，正在重试。";
    if (!$("#content").children.length || displayedHTML.includes("正在读取…"))
      render('<p class="empty">数据暂不可用。</p>');
  } finally {
    if (id === request) {
      loading = false;
      $("#action").disabled = !state;
      $("#action").innerHTML = icon("plus", "icon") + "新建规则";
      schedule();
    }
  }
  if (stateFresh && id === request) return state.process?.status;
}
function leavePage() {
  clearTimeout(timer);
  ++request;
  pageRead?.abort();
  loading = false;
}
document.addEventListener("visibilitychange", () =>
  document.hidden ? leavePage() : refresh(),
);
if (window.parent !== window) {
  new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting === frameVisible) return;
    frameVisible = entry.isIntersecting;
    if (frameVisible) refresh();
    else leavePage();
  }).observe(document.documentElement);
}
window.addEventListener("pagehide", leavePage);
window.addEventListener("pageshow", (e) => {
  if (e.persisted && !document.hidden) refresh();
});
$("#tools").onclick = (e) => {
  if (e.target.closest("#clear-log")) {
    clearCursor = journalCursor;
    $("#content tbody")?.replaceChildren();
    refresh();
  }
};
const numberFields = [
  ["dialSecond", "连接超时（秒）"],
  ["responseSecond", "等待响应头（秒）"],
  ["readSecond", "上游读取超时（秒）"],
  ["writeSecond", "上游写入超时（秒）"],
  ["requestBufferKiB", "请求缓冲（KiB）"],
  ["responseBufferKiB", "响应缓冲（KiB）"],
];
$("#connection-number").innerHTML = numberFields
  .map(
    ([key, title]) =>
      `<label>${title}<input type="number" name="${key}" step="1" min="0" max="${key.endsWith("KiB") ? 16384 : 86400}" placeholder="默认"></label>`,
  )
  .join("");
// Site and path rules use the same controls and serialization. The proxy target
// remains in its original field so existing saved rules need no migration.
let kindSequence = 0;
function actionFields(container, target, action = {}) {
  const group = "kind-" + ++kindSequence;
  container.innerHTML = `<fieldset class="kind-group"><legend>处理方式</legend><div>${Object.entries(
    actionLabel,
  )
    .map(
      ([k, v]) =>
        `<label><input type="radio" name="${group}" data-kind value="${k}"><span>${v}</span></label>`,
    )
    .join("")}</div></fieldset>
 <label>站点卷内目录<input data-field="directory" required pattern="[a-zA-Z0-9_\\-][a-zA-Z0-9._\\-]*(/[a-zA-Z0-9_\\-][a-zA-Z0-9._\\-]*)*" placeholder="frontend/dist"></label>
 <label>跳转到<input data-field="url" type="url" required placeholder="https://example.com/new"></label>
 <label>跳转状态<select data-field="redirectStatus"><option>302</option><option>301</option><option>307</option><option>308</option></select></label>
 <label>常用响应<select data-field="preset"><option value="200">200 · 健康检查</option><option value="204">204 · 无内容</option><option value="403">403 · 禁止访问</option><option value="503">503 · 服务维护</option><option value="custom">自定义</option></select></label>
 <label>返回状态<input data-field="status" type="number" min="200" max="599" value="200" required></label>
 <label>返回正文（纯文本，可留空）<textarea data-field="body" rows="3" maxlength="65536"></textarea></label>`;
  container.querySelector(
    `[data-kind][value="${action.kind || "proxy"}"]`,
  ).checked = true;
  for (const el of container.querySelectorAll("[data-field]")) {
    const k = el.dataset.field;
    if (k === "redirectStatus") {
      if (action.kind === "redirect") el.value = action.status;
    } else if (action[k] != null) el.value = action[k];
  }
  const preset = container.querySelector('[data-field="preset"]'),
    status = container.querySelector('[data-field="status"]'),
    body = container.querySelector('[data-field="body"]');
  const responseBody = {
    200: "OK",
    204: "",
    403: "Forbidden",
    503: "Service Unavailable",
  };
  if (action.kind === "respond")
    preset.value =
      Object.hasOwn(responseBody, action.status) &&
      responseBody[action.status] === (action.body || "")
        ? String(action.status)
        : "custom";
  else {
    preset.value = "200";
    body.value = "OK";
  }
  const sync = () => {
    const kind = container.querySelector("[data-kind]:checked");
    target.hidden = kind.value !== "proxy";
    if (target.closest("label")) target.closest("label").hidden = target.hidden;
    for (const el of container.querySelectorAll("[data-field]")) {
      const key = el.dataset.field;
      el.closest("label").hidden =
        kind.value !==
        {
          directory: "static",
          url: "redirect",
          redirectStatus: "redirect",
          preset: "respond",
          status: "respond",
          body: "respond",
        }[key];
    }
    if (kind.value === "respond") {
      status.closest("label").hidden = preset.value !== "custom";
      body.closest("label").hidden = [204, 205, 304].includes(+status.value);
    }
  };
  preset.onchange = () => {
    if (preset.value !== "custom") {
      status.value = preset.value;
      body.value = responseBody[preset.value];
    }
    sync();
  };
  status.oninput = sync;
  body.oninput = () => {
    preset.value = "custom";
    sync();
  };
  container.querySelector("fieldset").onchange = sync;
  sync();
}
function readAction(container) {
  const kind = container.querySelector("[data-kind]:checked").value,
    get = (k) => container.querySelector(`[data-field="${k}"]`).value;
  switch (kind) {
    case "static":
      return { kind, directory: get("directory").trim() };
    case "redirect":
      return { kind, url: get("url").trim(), status: +get("redirectStatus") };
    case "respond":
      return {
        kind,
        status: +get("status"),
        body: [204, 205, 304].includes(+get("status")) ? "" : get("body"),
      };
    default:
      return undefined;
  }
}
function ruleButton(label, click) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "rule-add";
  button.textContent = label;
  button.onclick = click;
  return button;
}
function inheritToggle(label, checked) {
  const el = document.createElement("label");
  el.className = "check";
  el.innerHTML = '<input type="checkbox">';
  el.append(label);
  el.firstChild.checked = checked;
  return el;
}
function actionValue(action, target) {
  const kind = action?.kind || "proxy";
  switch (kind) {
    case "static":
      return { kind, directory: action.directory };
    case "respond":
      return { kind, status: action.status, body: action.body || "" };
    case "redirect":
      return { kind, status: action.status, url: action.url };
    default:
      return { kind, target: target || "" };
  }
}
function pathActionValue(site, path) {
  const root = actionValue(site?.action, site?.upstream);
  if (!path) return root;
  const local = actionValue(path.action, path.target);
  if (!path.inheritAction) return local;
  if (root.kind === local.kind)
    for (const field of path.actionFieldList || []) root[field] = local[field];
  return root;
}
function renderRule(container, site, path) {
  const root = site?.forward || {},
    current = pathActionValue(site, path);
  container.innerHTML = `<div class="path-action" data-part="action"><div class="action-fields"></div><label>转发到<input required type="url" data-key="target" placeholder="http://nas:5000"></label></div><div data-list="request"></div><div data-list="response"></div>`;
  const fields = container.querySelector(".action-fields"),
    target = container.querySelector('[data-key="target"]');
  target.value = current.target || "";
  if (!path) {
    fields.id = "site-action";
    target.name = "upstream";
  }
  actionFields(fields, target, current);
  if (path) {
    container.insertAdjacentHTML("beforeend", `<details class="path-limit"><summary>单独设置此路径的请求体上限</summary><label>请求体上限（MiB）<input data-key="bodyMiB" type="number" step="1" min="0" max="1048576"></label><small>留空跟随站点，填 0 表示不额外限制。</small></details>`);
    const input = container.querySelector('[data-key="bodyMiB"]');
    input.placeholder = `跟随站点：${root.bodyMiB ? `${root.bodyMiB} MiB` : "不额外限制"}`;
    if (path.bodyMode) {
      input.value = path.bodyMiB || 0;
      input.closest("details").open = true;
    }
  }
  for (const direction of ["request", "response"]) {
    const section = container.querySelector(`[data-list="${direction}"]`);
    const title = direction === "request" ? "请求头" : "响应头";
    section.innerHTML = `<div class="rule-heading"><h3>${title}</h3></div><small class="header-note">仅用于反向代理。已保存的值不回显。</small>`;
    const mode = path?.[direction + "Mode"] || "";
    section.dataset.inheritDefault = String(mode === "" || mode === "merge");
    const localList = document.createElement("div");
    localList.dataset.localHeaders = "";
    for (const h of root.headerList || []) {
      if (h.direction !== direction) continue;
      if (!path) {
        addHeader(h, localList);
        continue;
      }
      const row = addHeader(h, section);
      row.dataset.source = "root";
      for (const field of row.querySelectorAll("[data-key]"))
        field.disabled = true;
      const key = h.name.toLowerCase();
      const choice = path.headerChoiceList?.find(
        (c) => c.direction === direction && c.name.toLowerCase() === key,
      );
      const toggle = inheritToggle(
        "使用根配置",
        choice?.enable ?? section.dataset.inheritDefault === "true",
      );
      row.querySelector("[data-header-control]").replaceChildren(toggle);
    }
    if (path)
      for (const h of path.headerList || [])
        if (h.direction === direction) addHeader(h, localList);
    const add = ruleButton(
      `＋ 添加${title}`,
      () =>
        addHeader({ direction }, localList)
          .querySelector('[data-key="name"]')
          .focus(),
    );
    add.dataset.add = direction;
    if (!path) {
      localList.id =
        direction === "request" ? "header-list" : "response-header-list";
      add.id = direction === "request" ? "add-header" : "add-response-header";
    }
    section.querySelector(".rule-heading").append(add);
    section.append(localList);
    if (path) {
      const sync = () => {
        const localNameSet = new Set(
          Array.from(localList.querySelectorAll('[data-key="name"]'), (el) =>
            el.value.trim().toLowerCase(),
          ),
        );
        for (const entry of section.querySelectorAll('[data-source="root"]')) {
          const same = localNameSet.has(
            entry.querySelector('[data-key="name"]').value.toLowerCase(),
          );
          const toggle = entry.querySelector('input[type="checkbox"]');
          toggle.disabled = same;
          toggle.parentNode.title = same
            ? "本路径的同名条目生效"
            : "启用此根路径条目";
        }
      };
      section.oninput = section.onchange = sync;
      sync();
    }
  }
}
function readRule(container) {
  const fields = container.querySelector('[data-part="action"]'),
    target = fields.querySelector('[data-key="target"]');
  return {
    action: readAction(fields),
    target: target.hidden ? "" : target.value.trim(),
    headerList: readHeaderList(container),
  };
}
function pathView(row) {
  const control = (k) => row.querySelector(`[data-key="${k}"]`),
    fields = row.querySelector('[data-part="action"]'),
    action = readAction(fields),
    prefix = control("prefix").value.replace(/\/$/, ""),
    target = fields
      .querySelector('[data-key="target"]')
      .value.replace(/\/$/, "");
  const rewrite = !action || action.kind === "static";
  control("mode").closest("label").hidden = !rewrite;
  control("replacement").closest("label").hidden =
    !rewrite || control("mode").value !== "replace";
  const base =
    control("mode").value === "keep"
      ? prefix
      : control("mode").value === "replace"
        ? control("replacement").value.replace(/\/$/, "")
        : "";
  row.querySelector("output").textContent = action
    ? `${prefix || "路径"} → ${actionText({ action })}`
    : prefix && target
      ? `示例：${prefix}/users → ${target}${base}/users`
      : "填写前缀和目标后可预览。";
}
function openPathForm(path) {
  const row = $("#path-editor");
  row.hidden = false;
  $("#path-overview").hidden = true;
  $("#save").hidden = false;
  $("#save").textContent = "保存并应用";
  $("#cancel").textContent = "取消";
  $("#form-error").textContent = "";
  $("#editor-title").textContent =
    `${path ? "编辑" : "添加"}子路径 · ${pathSite.domain}`;
  row.dataset.originalPrefix = path?.prefix || "";
  if (path?.prefix === "/") {
    $("#editor-title").textContent =
      `编辑根规则 / · ${pathSite.name || editing}`;
    row.oninput = row.onchange = null;
    renderRule(row, pathSite);
    $("#editor-body").scrollTop = 0;
    return;
  }
  path ??= { inheritAction: true };
  row.innerHTML = `<label class="check"><input type="checkbox" data-key="enable">启用此路径</label><label>路径前缀<input required data-key="prefix" placeholder="/api"></label><label>路径处理<select data-key="mode"><option value="keep">保留原路径</option><option value="strip">去掉匹配前缀</option><option value="replace">替换匹配前缀</option></select></label><label>替换前缀<input data-key="replacement" placeholder="/v1"></label><div class="rule-form"></div><footer><output></output></footer>`;
  for (const key of ["prefix", "mode", "replacement"])
    if (path[key] != null)
      row.querySelector(`[data-key="${key}"]`).value = path[key];
  row.querySelector('[data-key="enable"]').checked = path.enable !== false;
  renderRule(row.querySelector(".rule-form"), pathSite, path);
  row.oninput = row.onchange = () => pathView(row);
  pathView(row);
  $("#editor-body").scrollTop = 0;
  row.querySelector('[data-key="prefix"]').focus();
}
function addHeader(rule, list) {
  const row = document.createElement("div");
  row.className = "header-row";
  row.dataset.direction = rule.direction || "request";
  row.dataset.action = rule.action || "set";
  row.dataset.originalName = rule.name || "";
  row.innerHTML = `<label>名称<input data-key="name" required placeholder="X-Service"></label><label>值<input type="text" autocomplete="off" data-key="value"></label><span data-header-control><button type="button" class="mini" title="移除这条设置" aria-label="移除这条设置">${icon("trash")}</button></span>`;
  const name = row.querySelector('[data-key="name"]'),
    value = row.querySelector('[data-key="value"]');
  name.value = rule.name || "";
  value.value = rule.value || "";
  const sync = () => {
    row.dataset.keep = String(
      !!rule.keep &&
        name.value.trim().toLowerCase() ===
          row.dataset.originalName.toLowerCase(),
    );
    value.placeholder =
      row.dataset.keep === "true"
        ? "已设置，留空保留原值"
        : rule.action === "delete"
          ? "原规则移除此 HTTP 头"
          : "输入值";
  };
  if (rule.action === "add" || rule.action === "delete") {
    const note = document.createElement("small");
    note.textContent =
      rule.action === "add"
        ? "此条追加值"
        : "此条移除 HTTP 头；填写值则改为设置";
    row.append(note);
  }
  row.oninput = sync;
  row.querySelector("button").onclick = () => {
    row.remove();
    list.dispatchEvent(new Event("change", { bubbles: true }));
  };
  list.append(row);
  sync();
  return row;
}
function showPathList() {
  const list = pathSite?.forward?.pathList || [];
  $("#path-overview").hidden = false;
  $("#path-editor").replaceChildren();
  $("#path-editor").hidden = true;
  $("#save").hidden = true;
  $("#cancel").textContent = "关闭";
  $("#editor-title").textContent = `规则 · ${pathSite?.name || editing}`;
  $("#form-error").textContent = "";
  $("#add-path").disabled = !pathSite;
  $("#editor-body").scrollTop = 0;
  if (!pathSite) {
    $("#path-list").innerHTML =
      '<button type="button" class="rule-add" data-reload-path>重新读取列表</button>';
    return;
  }
  $("#path-list").innerHTML = table(
    ["路径", "处理方式", "目标 / 响应", "启用", "操作"],
    [null, ...list].map((path, index) => {
      const a = pathActionValue(pathSite, path),
        prefix = esc(path?.prefix || "/"),
        i = index - 1;
      const status = path
        ? `<input type="checkbox" data-path-toggle="${i}" aria-label="启用 ${prefix}" ${path.enable !== false ? "checked" : ""}>`
        : "随站点";
      return `<tr><td>${prefix}</td><td>${actionLabel[a.kind]}</td><td>${esc(a.target ?? a.directory ?? a.url ?? `HTTP ${a.status}`)}</td><td>${status}</td><td><button type="button" class="mini" ${path ? `data-path-edit="${i}"` : "data-root-edit"} aria-label="编辑 ${prefix}" title="编辑">${icon("edit")}</button>${path ? `<button type="button" class="mini" data-path-remove="${i}" aria-label="删除 ${prefix}" title="删除">${icon("trash")}</button>` : ""}</td></tr>`;
    }),
    "",
  );
}
async function reloadPathList() {
  const status = await refresh();
  pathSite = status
    ? state.list.find((r) => r.site.domain === editing)?.site
    : null;
  editRevision = state.revision;
  showPathList();
  return !!pathSite;
}
$("#add-path").onclick = () => {
  if (!saving && pathSite) openPathForm();
};
$("#path-list").onclick = async (e) => {
  if (saving) return;
  if (e.target.closest("[data-reload-path]")) {
    if (!(await reloadPathList()))
      $("#form-error").textContent = "无法读取本站规则，请重试或关闭窗口。";
    return;
  }
  if (e.target.closest("[data-root-edit]")) {
    openPathForm({ prefix: "/" });
    return;
  }
  const el = e.target.closest("[data-path-edit],[data-path-remove]");
  if (!el) return;
  const list = pathSite.forward.pathList,
    i = Number(el.dataset.pathEdit ?? el.dataset.pathRemove);
  if (el.hasAttribute("data-path-edit")) openPathForm(list[i]);
  else if (
    await confirmOperation(
      "删除子路径？",
      `仅移除 ${list[i].prefix}，其他路径和根规则不变。`,
      "删除",
    )
  )
    await change(
      "paths",
      editing,
      { forward: { pathList: list.filter((_, index) => index !== i) } },
      editRevision,
    );
};
$("#path-list").onchange = async (e) => {
  const el = e.target.closest("[data-path-toggle]");
  if (!el || saving) return;
  const list = pathSite.forward.pathList,
    i = Number(el.dataset.pathToggle),
    enable = el.checked;
  el.checked = list[i].enable !== false;
  await change(
    "paths",
    editing,
    {
      forward: {
        pathList: list.map((p, index) => (index === i ? { ...p, enable } : p)),
      },
    },
    editRevision,
  );
};
function canAutoTLS(host) {
  return (
    host.includes(".") &&
    !host.startsWith("*") &&
    !host.includes(":") &&
    !/^\d{1,3}(?:\.\d{1,3}){3}$/.test(host)
  );
}
function syncTLS() {
  const mode = form.elements.tls.value,
    hosts = inputHostList(),
    any = hosts.includes("*"),
    limited = !hosts.length || !hosts.every(canAutoTLS);
  form.elements.tls.querySelector('[value="auto"]').disabled = limited;
  form.elements.tls.querySelector('[value="manual"]').disabled = any;
  $("#tls-scope").hidden = !limited;
  $("#tls-scope").textContent = any
    ? "默认站点只接收 HTTP，不能为任意主机提供 HTTPS。"
    : "此入口不支持自动签发；要启用 HTTPS，请导入覆盖入口名称或 IP 的证书。";
  $("#pem").hidden = mode !== "manual";
  $("#http-entry").hidden = mode === "http";
}
form.elements.tls.onchange = syncTLS;
form.elements.domain.oninput = syncTLS;
function openEditor(domain = "", scope = "basic") {
  const row = state.list.find((r) => r.site.domain === domain);
  editing = domain;
  editRevision = state.revision;
  form.reset();

  editorScope = scope;
  for (const panel of form.querySelectorAll("#editor-body > section"))
    panel.hidden =
      scope === "basic"
        ? !["panel-basic", "panel-root"].includes(panel.id)
        : panel.id !== "panel-" + scope;
  $("#connection").open = false;
  $("#editor-body").scrollTop = 0;
  $("#cert-status").textContent = "";
  $("#form-error").textContent = "";
  $("#editor-title").textContent =
    scope !== "basic"
      ? `${{ tls: "TLS 证书", paths: "规则" }[scope]} · ${domain}`
      : row
        ? "编辑转发"
        : "添加转发";
  $("#cancel").textContent = "取消";
  $("#save").hidden = false;
  $("#save").textContent = row ? "保存并应用" : "创建并应用";
  $("#remove").hidden = !row || scope !== "basic";
  $("#path-editor").replaceChildren();
  $("#path-list").replaceChildren();
  $("#root-rule").replaceChildren();
  if (scope === "basic") renderRule($("#root-rule"), row?.site);
  if (row) {
    form.elements.siteName.value = row.site.name || "";
    form.elements.tls.value = row.site.tls;
    form.elements.domain.value = hostList(row.site).join(", ");
    if (
      scope === "tls" &&
      row.site.tls === "http" &&
      !hostList(row.site).includes("*")
    )
      form.elements.tls.value = "manual";
    const o = row.site.forward || {};
    form.elements.bodyMiB.value = o.bodyMiB || "";
    for (const key of [
      "host",
      "serverName",
      "httpEntry",
      "version",
      ...numberFields.map(([k]) => k),
    ])
      form.elements[key].value = o[key] ?? "";
    form.elements.stream.checked = !!o.stream;
    if (scope === "paths") {
      pathSite = row.site;
      showPathList();
    }
    $("#cert-status").textContent =
      "已保存规则的证书状态：" +
      (row.expiry ? "有效期至 " + timeText(row.expiry) : translate(row.note));
  }
  syncTLS();
  dialog.show();
  if (!row) form.elements.siteName.focus();
}
function readHeaderList(container) {
  const map = new Map();
  for (const row of container.querySelectorAll(
    "[data-local-headers] [data-direction]",
  )) {
    const name = row.querySelector('[data-key="name"]').value.trim(),
      value = row.querySelector('[data-key="value"]').value,
      direction = row.dataset.direction;
    const action =
      row.dataset.action === "delete" && value ? "set" : row.dataset.action;
    map.set(direction + ":" + name.toLowerCase(), {
      direction,
      name,
      action,
      value,
      keep: !value && row.dataset.keep === "true",
    });
  }
  return [...map.values()];
}
form.onsubmit = async (e) => {
  e.preventDefault();
  if (saving || (editorScope === "paths" && $("#path-editor").hidden)) return;
  const f = form.elements;
  syncTLS();
  if (
    editorScope !== "paths" &&
    f.tls.querySelector(`[value="${f.tls.value}"]`)?.disabled
  ) {
    $("#form-error").textContent = "当前证书模式不适用于此入口，请重新选择。";
    return;
  }
  const site = state.list.find((r) => r.site.domain === editing)?.site;
  if (
    editorScope === "tls" &&
    site?.tls === "manual" &&
    f.tls.value !== "manual" &&
    !(await confirmOperation(
      "更改证书模式？",
      "保存后本站不再保留已导入的证书和私钥。重新启用手动证书时，需要再次导入。",
    ))
  )
    return;
  if (editorScope === "tls") {
    const data = {
      tls: f.tls.value,
      forward: { httpEntry: f.tls.value === "http" ? "" : f.httpEntry.value },
    };
    if (data.tls === "manual") {
      data.certificate = f.certificate.value;
      data.key = f.key.value;
      if (
        (!data.certificate || !data.key) &&
        (site.tls !== "manual" || data.certificate || data.key)
      ) {
        $("#form-error").textContent = "请同时填写证书链和私钥。";
        return;
      }
    }
    return change("tls", editing, data, editRevision);
  }
  for (const panel of form.querySelectorAll(
    "#editor-body > section:not([hidden])",
  )) {
    for (const input of panel.querySelectorAll(
      "input,md-outlined-text-field",
    )) {
      if (
        input.hidden ||
        input.closest("[hidden]") ||
        !input.checkValidity ||
        input.checkValidity()
      )
        continue;
      if (input.closest("details")) input.closest("details").open = true;
      input.reportValidity();
      input.focus();
      return;
    }
  }
  if (editorScope === "paths") {
    const row = $("#path-editor"),
      list = pathSite.forward?.pathList || [],
      index = list.findIndex((p) => p.prefix === row.dataset.originalPrefix),
      original = list[index];
    const val = (k) => row.querySelector(`[data-key="${k}"]`).value.trim(),
      config = readRule(row);
    if (row.dataset.originalPrefix === "/")
      return change(
        "root",
        editing,
        {
          action: config.action,
          upstream: config.target,
          forward: { headerList: config.headerList },
        },
        editRevision,
      );
    const current = actionValue(config.action, config.target),
      root = pathActionValue(pathSite),
      previous = pathActionValue(pathSite, original);
    if (original && JSON.stringify(current) === JSON.stringify(previous)) {
      config.inheritAction = original.inheritAction;
      config.action = original.action;
      config.actionFieldList = original.actionFieldList;
      config.target = original.target || "";
    } else if (current.kind === root.kind) {
      config.inheritAction = true;
      const local = actionValue(original?.action, original?.target);
      const localFieldList =
        !original || local.kind !== current.kind
          ? []
          : original.inheritAction
            ? original.actionFieldList || []
            : Object.keys(local);
      config.actionFieldList = Object.keys(current).filter(
        (k) =>
          k !== "kind" &&
          (current[k] !== root[k] ||
            (current[k] === previous[k] && localFieldList.includes(k))),
      );
      if (!config.actionFieldList.length) {
        config.action = undefined;
        config.target = "";
      }
    }
    const limit = val("bodyMiB");
    config.bodyMiB = Number(limit);
    config.bodyMode = limit === "" ? "" : config.bodyMiB === 0 ? "off" : "override";
    const choices = new Map(
      (original?.headerChoiceList || []).map((h) => [
        h.direction + ":" + h.name.toLowerCase(),
        h,
      ]),
    );
    for (const section of row.querySelectorAll("[data-list]")) {
      const direction = section.dataset.list,
        defaultOn = section.dataset.inheritDefault === "true";
      const hasLocal = config.headerList.some((h) => h.direction === direction);
      config[direction + "Mode"] = defaultOn
        ? hasLocal
          ? "merge"
          : ""
        : hasLocal
          ? "override"
          : "off";
      for (const entry of section.querySelectorAll('[data-source="root"]')) {
        const name = entry.querySelector('[data-key="name"]').value,
          key = direction + ":" + name.toLowerCase(),
          enable = entry.querySelector('input[type="checkbox"]').checked;
        if (enable === defaultOn) choices.delete(key);
        else choices.set(key, { direction, name, enable });
      }
    }
    const mode = row.querySelector('[data-key="mode"]').closest("label").hidden
      ? "keep"
      : val("mode");
    const path = {
      enable: row.querySelector('[data-key="enable"]').checked,
      prefix: val("prefix"),
      ...config,
      mode,
      replacement: mode === "replace" ? val("replacement") : "",
      headerChoiceList: [...choices.values()],
    };
    if (
      path.prefix === "/" || list.some(
        (p, i) =>
          i !== index &&
          p.prefix.replace(/\/$/, "").toLowerCase() ===
            path.prefix.replace(/\/$/, "").toLowerCase(),
      )
    ) {
      $("#form-error").textContent = "此路径已存在。";
      return;
    }
    if (
      original &&
      path.prefix !== original.prefix &&
      path.headerList.some((h) => h.keep)
    ) {
      $("#form-error").textContent =
        "修改路径前缀时，请重新填写该路径已保存的头字段值。";
      return;
    }
    const pathList = list.slice();
    pathList[index < 0 ? list.length : index] = path;
    return change("paths", editing, { forward: { pathList } }, editRevision);
  }
  const hosts = inputHostList();
  if (!hosts.length || new Set(hosts).size !== hosts.length) {
    $("#form-error").textContent = "请填写至少一个访问主机，主机名不能重复。";
    f.domain.focus();
    return;
  }
  const name = f.siteName.value.trim();
  if (!name) {
    $("#form-error").textContent = "请填写规则名称。";
    f.siteName.focus();
    return;
  }
  const [domain, ...aliasList] = hosts;
  const config = readRule($("#root-rule"));
  const data = {
    domain,
    aliasList,
    name,
    action: config.action,
    upstream: config.target,
  };
  {
    const o = { bodyMiB: Number(f.bodyMiB.value), headerList: config.headerList };
    for (const key of ["version", "serverName", "host"])
      if (f[key].value.trim()) o[key] = f[key].value.trim();
    for (const key of numberFields.map(([k]) => k))
      if (f[key].value) o[key] = Number(f[key].value);
    if (f.stream.checked && o.responseBufferKiB) {
      $("#connection").open = true;
      $("#form-error").textContent = "即时传输不能同时启用响应缓冲。";
      f.responseBufferKiB.focus();
      return;
    }
    if (f.stream.checked) o.stream = true;
    data.forward = o;
  }
  change("basic", editing, data, editRevision);
};

async function change(action, original, record, revision) {
  if (saving) return;
  saving = true;
  form.inert = true;
  dialog
    .querySelectorAll("[slot=actions] > *")
    .forEach((b) => (b.disabled = true));
  try {
    await api("site", { action, original, record, revision });
    if (action === "paths" || action === "root") {
      if (!(await reloadPathList()))
        $("#form-error").textContent =
          "规则已保存，但未能读取最新列表。请重新读取。";
    } else {
      if (dialog.open) await dialog.close();
      await refresh();
    }
  } catch (e) {
    if (dialog.open) $("#form-error").textContent = e.message;
    else message(e.message);
  } finally {
    saving = false;
    form.inert = false;
    dialog
      .querySelectorAll("[slot=actions] > *")
      .forEach((b) => (b.disabled = false));
  }
}
document
  .querySelectorAll("[data-i]")
  .forEach((el) => (el.outerHTML = icon(el.dataset.i)));
const navigation = $("#navigation");
$("#menu").addEventListener("click", () => {
  navigation.popover = "auto";
});
matchMedia("(max-width: 520px)").addEventListener("change", ({ matches }) => {
  if (!matches) navigation.removeAttribute("popover");
});
document.querySelectorAll("[data-view]").forEach(
  (el) =>
    (el.onclick = () => {
      if (navigation.matches(":popover-open")) navigation.hidePopover();
      if (view === "log" && el.dataset.view !== "log") {
        clearCursor = null;
        if (filter.domain === "[caddy]") filter.domain = "";
      }
      if (el.dataset.view === "shield") wafUI.select();
      view = el.dataset.view;
      page = 1;
      refresh();
    }),
);
$("#action").onclick = () =>
  state && view === "route" ? openEditor() : refresh();
function entryAddress(site, host) {
  const tls = site.tls !== "http",
    port = tls ? state.https : state.http;
  return `${tls ? "https" : "http"}://${host.includes(":") ? "[" + host + "]" : host}${port === (tls ? 443 : 80) ? "" : ":" + port}`;
}
const addressDialog = $("#address-dialog"),
  addressValue = $("#address-value"),
  addressNote = $("#address-note");
let openSite = null,
  openHost = "",
  noticeTimer;
function addressForm(site, host) {
  openHost = host;
  openSite = site;
  addressValue.value = "";
  addressNote.textContent = `入口 ${host} 是匹配规则，请填写实际访问的主机名。`;
  if (!addressDialog.open) addressDialog.showModal();
  addressValue.focus();
  addressValue.select();
}
$("#address-cancel").onclick = () => addressDialog.close();
addressDialog.querySelector("form").onsubmit = (e) => {
  e.preventDefault();
  if (!openSite) return;
  const host = addressValue.value
    .trim()
    .toLowerCase()
    .replace(/^\[([^\]]+)\]$/, "$1");
  let valid = false;
  try {
    valid =
      !!host &&
      /^[a-z0-9.:-]+$/.test(host) &&
      new URL(entryAddress(openSite, host)).hostname.replace(/^\[|\]$/g, "") ===
        host;
  } catch {}
  const suffix = openHost.slice(1);
  if (
    !valid ||
    (openHost !== "*" &&
      (!host.endsWith(suffix) ||
        !host.slice(0, -suffix.length) ||
        host.slice(0, -suffix.length).includes(".")))
  ) {
    addressNote.textContent = "请输入能匹配此规则的具体主机名或 IP。";
    return;
  }
  const specific = state.list.some(
    ({ site: s }) =>
      s.enable &&
      s.domain !== openSite.domain &&
      (openSite.tls === "http" || s.tls !== "http") &&
      hostList(s).some(
        (d) =>
          d === host ||
          (openHost === "*" &&
            d.startsWith("*.") &&
            host.slice(host.indexOf(".")) === d.slice(1)),
      ),
  );
  if (specific) {
    addressNote.textContent =
      "这个主机会优先命中其他更具体的规则，请换一个主机名。";
    return;
  }
  const link = document.createElement("a");
  link.href = entryAddress(openSite, host);
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  link.click();
  addressDialog.close();
};
async function copyAddress(value) {
  try {
    await navigator.clipboard.writeText(value);
    notice("地址已复制");
  } catch {
    notice("复制失败：浏览器未允许访问剪贴板。");
  }
}
function notice(text) {
  $("#notice").textContent = text;
  clearTimeout(noticeTimer);
  $("#notice").hidden = false;
  noticeTimer = setTimeout(() => ($("#notice").hidden = true), 2400);
}
async function confirmOperation(title, impact, applyLabel = "确定", prompt = $("#operation-confirm")) {
  if (prompt.open) return false;
  prompt.querySelector("h2").textContent = title;
  prompt.querySelector("p").textContent = impact;
  prompt.querySelector("[value=apply]").textContent = applyLabel;
  prompt.returnValue = "cancel";
  if (prompt.localName === "md-dialog") prompt.show();
  else prompt.showModal();
  await new Promise((done) =>
    prompt.addEventListener("close", done, { once: true }),
  );
  return prompt.returnValue === "apply";
}
$("#content").onclick = async (e) => {
  const wafLink = e.target.closest(
    "[data-w-op],[data-w-ip],button[data-waf-event],[data-waf-request],[data-waf-rule]",
  );
  if (wafLink) {
    await wafUI.open(wafLink);
    return;
  }
  const settings = e.target.closest("[data-settings]");
  if (settings) {
    if (saving || settings.getAttribute("aria-disabled") === "true") return;
    const { settings: domain, tabTarget: feature } = settings.dataset;
    if (feature === "waf") {
      wafUI.select(domain);
      view = "shield";
      await refresh();
      return;
    }
    const { site } = state.list.find((row) => row.site.domain === domain);
    if (
      feature === "tls" &&
      site.tls === "http" &&
      hostList(site).every(canAutoTLS)
    )
      await change("tls", domain, { tls: "auto" }, state.revision);
    else openEditor(domain, feature);
    return;
  }
  const control = e.target.closest("[data-service]");
  if (control) {
    if (saving) return;
    const action = control.dataset.service;
    if (
      ["stop", "restart"].includes(action) &&
      !(await confirmOperation(
        `确定${control.textContent} Caddy？`,
        "所有站点的代理连接可能中断。管理页面仍可使用。",
        serviceTitle[action] + " Caddy",
      ))
    )
      return;
    leavePage();
    saving = true;
    serviceAction = action;
    message();
    $("#notice").hidden = true;
    updateServiceButtons();
    let failure;
    try {
      await api("service", { action });
    } catch (error) {
      failure = error.message;
    }
    try {
      const status = await refresh();
      if (failure) message(failure);
      else if (!status) notice("操作已提交，服务状态待确认。");
      else if (status !== (action === "stop" ? "stopped" : "running"))
        message("操作已提交，但 Caddy 未处于预期状态。");
      else notice(`Caddy 已${serviceTitle[action]}`);
    } finally {
      serviceAction = "";
      saving = false;
      updateServiceButtons();
    }
    return;
  }
  const range = e.target.closest("[data-window]");
  if (range) {
    if (windowMinutes !== Number(range.dataset.window)) {
      windowMinutes = Number(range.dataset.window);
      refresh();
    }
    return;
  }
  const copy = e.target.closest("[data-copy]"),
    op = e.target.closest("[data-open]");
  if (copy) {
    copyAddress(copy.dataset.copy);
    return;
  }
  if (op) {
    const site = state.list.find((r) =>
      hostList(r.site).includes(op.dataset.open),
    )?.site;
    if (!site?.enable) return;
    if (op.dataset.open.startsWith("*")) addressForm(site, op.dataset.open);

    return;
  }
  if (e.target.closest("[data-create]")) {
    openEditor();
    return;
  }
  const log = e.target.closest("[data-logs]");
  if (log) {
    Object.assign(filter, {
      domain: log.dataset.logs,
      kind: "access",
      hours: "24",
      level: "",
    });
    view = "log";
    refresh();
    return;
  }
  const b = e.target.closest(
    "[data-edit], [data-rules], [data-toggle], [data-page]",
  );
  if (!b || saving) return;
  if (b.dataset.rules) openEditor(b.dataset.rules, "paths");
  if (b.dataset.edit) openEditor(b.dataset.edit, b.dataset.tabTarget);

  if (b.dataset.page) {
    page += Number(b.dataset.page);
    siteList();
  }
};
$("#content").onchange = async (e) => {
  const control = e.target.closest("[data-toggle]");
  if (!control) return;
  const site = state.list.find(
    (row) => row.site.domain === control.dataset.toggle,
  ).site;
  control.selected = site.enable;
  if (!saving) await change("toggle", site.domain, {}, state.revision);
};
$("#content").ondblclick = (e) => {
  const row = e.target.closest("[data-site]");
  if (row && !e.target.closest("button,md-switch,a"))
    openEditor(row.dataset.site);
};
$("#tools").oninput = (e) => {
  if (e.target.id === "search") {
    filter.search = e.target.value;
    page = 1;
    siteList();
  }
};
$("#tools").onchange = (e) => {
  const name = e.target.dataset.filter;
  if (!name) return;
  filter[name] = e.target.value;
  page = 1;
  if (name === "status") siteList();
  else {
    render('<p class="empty">正在读取…</p>');
    refresh();
  }
};
$("#cancel").onclick = () =>
  editorScope === "paths" && !$("#path-editor").hidden
    ? showPathList()
    : dialog.close();
dialog.oncancel = (e) => {
  if (saving) e.preventDefault();
  else if (editorScope === "paths" && !$("#path-editor").hidden) {
    e.preventDefault();
    showPathList();
  }
};
dialog.addEventListener("closed", () => {
  if (!dialog.open) form.reset();
});
$("#remove").onclick = () => {
  const prompt = $("#delete-rule");
  prompt.querySelector("p").textContent =
    `删除后，${editing} 将不再通过这条规则转发。`;
  prompt.returnValue = "cancel";
  prompt.show();
};
$("#delete-rule").addEventListener("closed", (event) => {
  if (event.target.returnValue === "delete")
    change("delete", editing, {}, editRevision);
});
refresh();
