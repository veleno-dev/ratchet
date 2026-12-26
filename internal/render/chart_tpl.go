package render

const chartHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{
  --bg:#0d1117;--panel:#161b22;--border:#30363d;--text:#e6edf3;--muted:#8b949e;
  --accent:#58a6ff;--good:#3fb950;--bad:#f85149;--warn:#d29922;--grid:#21262d;--tip:#1c2128;
}
:root.light{
  --bg:#f6f8fa;--panel:#ffffff;--border:#d0d7de;--text:#1f2328;--muted:#57606a;
  --accent:#0969da;--good:#1a7f37;--bad:#cf222e;--warn:#9a6700;--grid:#eaeef2;--tip:#ffffff;
}
*{box-sizing:border-box}
body{margin:0;padding:20px;background:var(--bg);color:var(--text);font:13px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif}
header{display:flex;flex-wrap:wrap;gap:12px;align-items:center;justify-content:space-between;margin-bottom:16px}
h1{margin:0;font-size:18px;font-weight:600}
h2{margin:0 0 8px;font-size:13px;font-weight:600;color:var(--text);display:flex;justify-content:space-between;align-items:center}
h2 span{font-weight:400;color:var(--muted);font-size:11px}
.controls{display:flex;flex-wrap:wrap;gap:8px;align-items:center}
.seg{display:inline-flex;border:1px solid var(--border);border-radius:6px;overflow:hidden;background:var(--panel)}
button{background:var(--panel);color:var(--text);border:1px solid var(--border);border-radius:6px;padding:5px 10px;font-size:12px;cursor:pointer}
.seg button{border:0;border-radius:0}
button:hover{background:var(--grid)}
button.active{background:var(--accent);color:#fff;border-color:var(--accent)}
.card{background:var(--panel);border:1px solid var(--border);border-radius:8px;padding:12px 14px;margin-bottom:14px}
.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}
@media(max-width:960px){.grid{grid-template-columns:1fr}}
table{width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums}
th,td{padding:6px 8px;border-bottom:1px solid var(--border);text-align:right;white-space:nowrap}
th:first-child,td:first-child{text-align:left}
th{color:var(--muted);font-weight:600;font-size:11px;text-transform:uppercase}
tr:last-child td{border-bottom:0}
.swatch{display:inline-block;width:9px;height:9px;border-radius:2px;margin-right:6px;vertical-align:middle}
.legend{display:flex;flex-wrap:wrap;gap:12px;font-size:11px;color:var(--muted);margin-bottom:8px}
.chart-wrap{position:relative;width:100%;height:240px}
svg{width:100%;height:100%;display:block}
.tabs{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:10px}
.badge{display:inline-block;padding:1px 6px;border-radius:10px;font-size:11px;font-weight:600}
.badge.alert{background:rgba(248,81,73,.18);color:var(--bad)}
.badge.ok{background:rgba(63,185,80,.18);color:var(--good)}
.split{display:grid;grid-template-columns:2fr 1fr;gap:14px}
@media(max-width:960px){.split{grid-template-columns:1fr}}
.scroll{max-height:260px;overflow:auto}
#tip{position:fixed;pointer-events:none;z-index:20;background:var(--tip);border:1px solid var(--border);border-radius:6px;padding:7px 9px;font-size:11px;box-shadow:0 4px 14px rgba(0,0,0,.35);display:none;max-width:280px;white-space:pre-line}
.muted{color:var(--muted)}
.pos{color:var(--good)}.neg{color:var(--bad)}
</style>
</head>
<body>
<header>
  <h1>{{TITLE}}</h1>
  <div class="controls">
    <div class="seg" role="group" aria-label="X axis">
      <button id="x-norm" class="active">Progress 0-100%</button>
      <button id="x-date">Date</button>
    </div>
    <div class="seg" role="group" aria-label="Y scale">
      <button id="y-lin" class="active">Linear</button>
      <button id="y-log">Log</button>
    </div>
    <button id="theme-btn">Light</button>
  </div>
</header>

<section class="card">
  <h2>Summary <span>click a repo tab below for structural debt &amp; alert log</span></h2>
  <div class="scroll"><table id="summary-tbl"></table></div>
</section>

<div class="legend" id="legend"></div>

<section class="grid">
  <div class="card"><h2>Prod LOC <span>dots = window ALERT</span></h2><div class="chart-wrap" id="c-loc"></div></div>
  <div class="card"><h2>Velocity &amp; MA <span>solid = MA, dashed = vel/commit</span></h2><div class="chart-wrap" id="c-vel"></div></div>
  <div class="card"><h2>Acceleration <span>MA delta per checkpoint (diverging bars)</span></h2><div class="chart-wrap" id="c-acc"></div></div>
  <div class="card"><h2>Rolling Deletion % <span>weighted MA, dashed = 10% threshold</span></h2><div class="chart-wrap" id="c-del"></div></div>
</section>

<section class="card">
  <h2>Repo Drilldown <span id="dd-meta"></span></h2>
  <div class="tabs" id="dd-tabs"></div>
  <div class="split">
    <div class="scroll"><table id="dd-debt"></table></div>
    <div class="scroll"><table id="dd-alerts"></table></div>
  </div>
</section>

<div id="tip"></div>

<script>
const DATA = {{DATA_JSON}};
const PALETTE = ["#58a6ff","#3fb950","#d29922","#f778ba","#a371f7","#39c5cf","#ff7b72","#79c0ff"];
const state = {
  xMode: "norm",
  yMode: "lin",
  active: 0,
  hidden: new Set(),
  light: window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches
};
if (state.light) document.documentElement.classList.add("light");

const $ = id => document.getElementById(id);
const tip = $("tip");
const fmtInt = n => Number(n || 0).toLocaleString();
const fmt1 = n => Number(n || 0).toFixed(1);
const fmtS1 = n => (n >= 0 ? "+" : "") + Number(n || 0).toFixed(1);
const esc = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const pTime = p => {
  if (p.unix > 0) return p.unix * 1000;
  const ms = Date.parse(p.date || "");
  return isFinite(ms) ? ms : 0;
};
const fmtDate = ms => new Date(ms).toISOString().slice(0, 10);

function colorOf(i) { return PALETTE[i % PALETTE.length]; }

function xVal(repo, p, idx) {
  if (state.xMode === "date") return pTime(p);
  const n = repo.points.length;
  return n <= 1 ? 0 : (idx / (n - 1)) * 100;
}

function visibleRepos() {
  return DATA.map((r, i) => ({r, i})).filter(x => !state.hidden.has(x.i));
}

function renderSummary() {
  const head = "<thead><tr><th>Repo</th><th>Pts</th><th>Prod LOC</th><th>Peak LOC</th><th>Add / Del</th><th>Del %</th><th>Peak Vel/c</th><th>End MA</th><th>End Acc</th><th>End MA Del%</th><th>Alerts</th></tr></thead>";
  const rows = DATA.map((r, i) => {
    const pts = r.points || [];
    const last = pts.length ? pts[pts.length - 1] : {prod_loc: 0};
    const alerts = r.alert_checkpoints || 0;
    const badge = alerts > 0 ? '<span class="badge alert">' + alerts + '</span>' : '<span class="badge ok">0</span>';
    return '<tr><td><span class="swatch" style="background:' + colorOf(i) + '"></span>' + esc(r.repo || ("repo-" + (i+1))) + '</td>' +
      '<td>' + pts.length + '</td><td>' + fmtInt(last.prod_loc) + '</td><td>' + fmtInt(r.peak_prod_loc || last.prod_loc) + '</td>' +
      '<td>+' + fmtInt(r.total_added) + '/-' + fmtInt(r.total_deleted) + '</td><td>' + (r.total_del_pct || 0) + '%</td>' +
      '<td>' + fmt1(r.peak_vel) + '</td><td>' + fmt1(r.end_vel) + '</td>' +
      '<td class="' + ((r.end_accel || 0) > 0 ? 'pos' : (r.end_accel || 0) < 0 ? 'neg' : '') + '">' + fmtS1(r.end_accel) + '</td>' +
      '<td>' + fmt1(r.end_ma_del_pct) + '%</td><td>' + badge + '</td></tr>';
  }).join("");
  $("summary-tbl").innerHTML = head + "<tbody>" + rows + "</tbody>";
}

function renderLegend() {
  $("legend").innerHTML = DATA.map((r, i) => {
    const off = state.hidden.has(i) ? "opacity:.35;text-decoration:line-through;" : "";
    return '<span data-idx="' + i + '" style="cursor:pointer;' + off + '"><span class="swatch" style="background:' + colorOf(i) + '"></span>' + esc(r.repo || ("repo-" + (i+1))) + '</span>';
  }).join("");
  $("legend").querySelectorAll("span[data-idx]").forEach(el => {
    el.onclick = () => {
      const i = Number(el.dataset.idx);
      if (state.hidden.has(i)) state.hidden.delete(i);
      else if (state.hidden.size < DATA.length - 1) state.hidden.add(i);
      renderAllCharts();
      renderLegend();
    };
  });
}

function showTip(ev, text) {
  tip.textContent = text;
  tip.style.display = "block";
  const x = Math.min(window.innerWidth - 295, ev.clientX + 12);
  const y = Math.min(window.innerHeight - 130, ev.clientY + 12);
  tip.style.left = Math.max(6, x) + "px";
  tip.style.top = Math.max(6, y) + "px";
}
function hideTip() { tip.style.display = "none"; }

function svgShell(W, H, pad, xMin, xMax, yMin, yMax, mapY, xFmt, yFmt) {
  const pw = W - pad.l - pad.r, ph = H - pad.t - pad.b;
  const xPos = x => xMax === xMin ? pad.l + pw/2 : pad.l + ((x - xMin) / (xMax - xMin)) * pw;
  let g = "";
  for (let i = 0; i <= 4; i++) {
    const frac = i / 4;
    const yv = yMin + (yMax - yMin) * frac;
    const y = pad.t + ph - frac * ph;
    g += '<line x1="' + pad.l + '" y1="' + y + '" x2="' + (W-pad.r) + '" y2="' + y + '" stroke="var(--grid)" stroke-width="1"/>';
    g += '<text x="' + (pad.l-6) + '" y="' + (y+3) + '" fill="var(--muted)" font-size="10" text-anchor="end">' + esc(yFmt(yv)) + '</text>';
  }
  for (let i = 0; i <= 4; i++) {
    const frac = i / 4;
    const xv = xMin + (xMax - xMin) * frac;
    const x = pad.l + frac * pw;
    g += '<text x="' + x + '" y="' + (H-6) + '" fill="var(--muted)" font-size="10" text-anchor="middle">' + esc(xFmt(xv)) + '</text>';
  }
  return {svg: g, xPos, yPos: v => pad.t + ph - ((mapY(v) - yMin) / ((yMax - yMin) || 1)) * ph, pw, ph};
}

function xBounds(vis) {
  let xMin = Infinity, xMax = -Infinity;
  vis.forEach(({r}) => (r.points || []).forEach((p, idx) => {
    const x = xVal(r, p, idx);
    if (x < xMin) xMin = x;
    if (x > xMax) xMax = x;
  }));
  if (!isFinite(xMin)) return [0, 100];
  if (xMin === xMax) return state.xMode === "norm" ? [0, 100] : [xMin - 86400000, xMax + 86400000];
  return [xMin, xMax];
}

function makeXFmt() {
  return state.xMode === "date" ? v => fmtDate(v) : v => Math.round(v) + "%";
}

function bindHover(wrap) {
  wrap.querySelectorAll("[data-tip]").forEach(el => {
    el.addEventListener("mouseenter", ev => showTip(ev, el.getAttribute("data-tip")));
    el.addEventListener("mousemove", ev => showTip(ev, el.getAttribute("data-tip")));
    el.addEventListener("mouseleave", hideTip);
  });
}

function renderLineChart(containerId, opts) {
  const wrap = $(containerId);
  const vis = visibleRepos();
  const W = 620, H = 240, pad = {t: 14, r: 16, b: 24, l: 52};
  const [xMin, xMax] = xBounds(vis);
  const useLog = opts.allowLog && state.yMode === "log";
  const mapY = useLog ? v => Math.log10(Math.max(1, v)) : v => v;

  let vals = [];
  vis.forEach(({r}) => (r.points || []).forEach((p, idx) => {
    opts.series.forEach(s => {
      if (s.skip && s.skip(idx, p)) return;
      const v = s.get(p);
      if (isFinite(v)) vals.push(mapY(v));
    });
  }));
  if (opts.refLine != null) vals.push(mapY(opts.refLine));
  if (opts.zero && !useLog) vals.push(0);
  if (!vals.length) vals = [0, 1];
  let yMin = Math.min(...vals), yMax = Math.max(...vals);
  if (yMin === yMax) { yMin -= 1; yMax += 1; }
  const margin = (yMax - yMin) * 0.08;
  if (!useLog && opts.clampZero) yMin = Math.max(0, yMin - margin); else yMin -= margin;
  yMax += margin;

  const yFmt = useLog ? v => fmtInt(Math.round(Math.pow(10, v))) : (opts.yFmt || (v => fmt1(v)));
  const sh = svgShell(W, H, pad, xMin, xMax, yMin, yMax, mapY, makeXFmt(), yFmt);
  let body = sh.svg;

  if (opts.refLine != null) {
    const ry = sh.yPos(opts.refLine);
    body += '<line x1="' + pad.l + '" y1="' + ry + '" x2="' + (W-pad.r) + '" y2="' + ry + '" stroke="var(--warn)" stroke-width="1.2" stroke-dasharray="4,3"/>';
    body += '<text x="' + (W-pad.r-4) + '" y="' + (ry-4) + '" fill="var(--warn)" font-size="10" text-anchor="end">' + esc(opts.refLabel || "") + '</text>';
  }

  vis.forEach(({r, i}) => {
    const col = colorOf(i);
    const pts = r.points || [];
    opts.series.forEach(s => {
      let d = "";
      pts.forEach((p, idx) => {
        if (s.skip && s.skip(idx, p)) return;
        const x = sh.xPos(xVal(r, p, idx));
        const y = sh.yPos(s.get(p));
        d += (d ? "L" : "M") + x.toFixed(1) + "," + y.toFixed(1);
      });
      if (d) {
        const dash = s.dashed ? ' stroke-dasharray="4,3" opacity="0.55"' : '';
        const sw = s.dashed ? 1.3 : 2.1;
        body += '<path d="' + d + '" fill="none" stroke="' + col + '" stroke-width="' + sw + '"' + dash + '/>';
      }
      if (s.dots) {
        pts.forEach((p, idx) => {
          if (s.skip && s.skip(idx, p)) return;
          const x = sh.xPos(xVal(r, p, idx));
          const y = sh.yPos(s.get(p));
          const isAlert = opts.alertDots && p.status === "ALERT";
          const fill = isAlert ? "var(--bad)" : col;
          const rad = isAlert ? 4.2 : 2.6;
          const tipTxt = esc(opts.tip(r, p, idx));
          body += '<circle cx="' + x.toFixed(1) + '" cy="' + y.toFixed(1) + '" r="' + rad + '" fill="' + fill + '" stroke="var(--panel)" stroke-width="1" data-tip="' + tipTxt + '"/>';
        });
      }
    });
  });

  wrap.innerHTML = '<svg viewBox="0 0 ' + W + ' ' + H + '">' + body + '</svg>';
  bindHover(wrap);
}

function renderAccelChart() {
  const wrap = $("c-acc");
  const vis = visibleRepos();
  const W = 620, H = 240, pad = {t: 14, r: 16, b: 24, l: 52};
  const [xMin, xMax] = xBounds(vis);
  let vals = [0];
  vis.forEach(({r}) => (r.points || []).forEach((p, idx) => {
    if (idx >= 2) vals.push(p.accel || 0);
  }));
  let yMin = Math.min(...vals), yMax = Math.max(...vals);
  if (yMin === yMax) { yMin = -1; yMax = 1; }
  const margin = (yMax - yMin) * 0.12;
  yMin -= margin; yMax += margin;
  const sh = svgShell(W, H, pad, xMin, xMax, yMin, yMax, v => v, makeXFmt(), v => fmtS1(v));
  let body = sh.svg;
  const y0 = sh.yPos(0);
  body += '<line x1="' + pad.l + '" y1="' + y0.toFixed(1) + '" x2="' + (W-pad.r) + '" y2="' + y0.toFixed(1) + '" stroke="var(--muted)" stroke-width="1"/>';

  const groupW = Math.max(3, Math.min(18, sh.pw / Math.max(8, vis.reduce((a, x) => a + (x.r.points || []).length, 0))));
  vis.forEach(({r, i}, vi) => {
    const pts = r.points || [];
    const bw = Math.max(2, groupW / Math.max(1, vis.length));
    pts.forEach((p, idx) => {
      if (idx < 2) return;
      const v = p.accel || 0;
      const x = sh.xPos(xVal(r, p, idx)) - (groupW/2) + vi * bw;
      const y = sh.yPos(v);
      const top = Math.min(y, y0), h = Math.max(1.2, Math.abs(y - y0));
      const fill = v >= 0 ? "var(--good)" : "var(--bad)";
      const tipTxt = esc((r.repo || ("repo-"+(i+1))) + "\n" + p.date + " " + p.sha + "\naccel: " + fmtS1(v) + " (MA=" + fmt1(p.ma_vel) + ")");
      body += '<rect x="' + x.toFixed(1) + '" y="' + top.toFixed(1) + '" width="' + bw.toFixed(1) + '" height="' + h.toFixed(1) + '" fill="' + fill + '" opacity="0.82" data-tip="' + tipTxt + '"/>';
    });
  });

  wrap.innerHTML = '<svg viewBox="0 0 ' + W + ' ' + H + '">' + body + '</svg>';
  bindHover(wrap);
}

function renderAllCharts() {
  renderLineChart("c-loc", {
    allowLog: true, clampZero: true, alertDots: true,
    yFmt: v => fmtInt(Math.round(v)),
    series: [{get: p => p.prod_loc || 0, dots: true}],
    tip: (r, p) => (r.repo || "") + "\n#" + p.index + " " + p.date + " " + p.sha + "\nprod LOC: " + fmtInt(p.prod_loc) + (p.status === "ALERT" ? "\nALERT: " + Object.keys(p.alert_rules || {}).join(", ") : "")
  });
  renderLineChart("c-vel", {
    zero: true,
    series: [
      {get: p => p.vel_per_commit || 0, dashed: true, skip: idx => idx === 0},
      {get: p => p.ma_vel || 0, dots: true, skip: idx => idx === 0}
    ],
    tip: (r, p) => (r.repo || "") + "\n" + p.date + " " + p.sha + "\nvel/commit: " + fmt1(p.vel_per_commit) + "\nMA vel: " + fmt1(p.ma_vel)
  });
  renderAccelChart();
  renderLineChart("c-del", {
    clampZero: true, refLine: 10, refLabel: "10%",
    yFmt: v => Math.round(v) + "%",
    series: [{get: p => p.ma_del_pct || 0, dots: true, skip: idx => idx === 0}],
    tip: (r, p) => (r.repo || "") + "\n" + p.date + " " + p.sha + "\nrolling del%: " + fmt1(p.ma_del_pct) + "%\nstep +" + fmtInt(p.added) + "/-" + fmtInt(p.deleted)
  });
}

function renderDrilldown() {
  $("dd-tabs").innerHTML = DATA.map((r, i) => {
    const cls = i === state.active ? "active" : "";
    return '<button class="' + cls + '" data-tab="' + i + '">' + esc(r.repo || ("repo-" + (i+1))) + '</button>';
  }).join("");
  $("dd-tabs").querySelectorAll("button").forEach(b => {
    b.onclick = () => { state.active = Number(b.dataset.tab); renderDrilldown(); };
  });

  const r = DATA[state.active] || DATA[0];
  const pts = r.points || [];
  $("dd-meta").textContent = (r.ref ? r.ref + " · " : "") + "MA window " + (r.ma_window || 3) + " · " + pts.length + " checkpoints";

  const debtHead = "<thead><tr><th>Date</th><th>SHA</th><th>LOC</th><th>Dirs</th><th>MaxCmd</th><th>BigF</th><th>God</th><th>TOnly</th><th>Para</th><th>Unwr</th></tr></thead>";
  const debtRows = pts.map(p =>
    '<tr><td>' + esc(p.date) + '</td><td>' + esc(p.sha) + '</td><td>' + fmtInt(p.prod_loc) + '</td><td>' + (p.dirs||0) + '</td>' +
    '<td>' + (p.max_cmd_loc||0) + '</td><td>' + (p.big_files||0) + '</td><td>' + (p.god_types||0) + '</td>' +
    '<td>' + (p.test_only||0) + '</td><td>' + (p.parallels||0) + '</td><td>' + (p.unwired||0) + '</td></tr>'
  ).join("");
  $("dd-debt").innerHTML = debtHead + "<tbody>" + debtRows + "</tbody>";

  const alerts = pts.filter(p => p.status === "ALERT");
  const alertHead = "<thead><tr><th>Alert Date</th><th>SHA</th><th>Rules</th></tr></thead>";
  const alertRows = alerts.length ? alerts.map(p => {
    const rules = Object.entries(p.alert_rules || {}).map(([k, v]) => k + "=" + v).join(", ");
    return '<tr><td>' + esc(p.date) + '</td><td>' + esc(p.sha) + '</td><td style="text-align:left">' + esc(rules || "-") + '</td></tr>';
  }).join("") : '<tr><td colspan="3" class="muted" style="text-align:center">No window alerts</td></tr>';
  $("dd-alerts").innerHTML = alertHead + "<tbody>" + alertRows + "</tbody>";
}

function wireControls() {
  $("x-norm").onclick = () => { state.xMode = "norm"; $("x-norm").classList.add("active"); $("x-date").classList.remove("active"); renderAllCharts(); };
  $("x-date").onclick = () => { state.xMode = "date"; $("x-date").classList.add("active"); $("x-norm").classList.remove("active"); renderAllCharts(); };
  $("y-lin").onclick = () => { state.yMode = "lin"; $("y-lin").classList.add("active"); $("y-log").classList.remove("active"); renderAllCharts(); };
  $("y-log").onclick = () => { state.yMode = "log"; $("y-log").classList.add("active"); $("y-lin").classList.remove("active"); renderAllCharts(); };
  const tb = $("theme-btn");
  const syncTheme = () => { tb.textContent = state.light ? "Dark" : "Light"; };
  syncTheme();
  tb.onclick = () => {
    state.light = !state.light;
    document.documentElement.classList.toggle("light", state.light);
    syncTheme();
  };
}

wireControls();
renderSummary();
renderLegend();
renderAllCharts();
renderDrilldown();
</script>
</body>
</html>
`
