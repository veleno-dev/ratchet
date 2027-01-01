import { esc, fmtInt, metricCell, sevTag, viewHeader } from "./format.js";

export function renderHistoryView(root, meta, replayData, opts, handlers) {
  const toolbar = (
    '<div class="toolbar">' +
      '<label class="mono muted" for="rep-step">step</label>' +
      selectNum("rep-step", [0, 1, 3, 5, 10, 20], opts.step, "auto") +
      '<label class="mono muted" for="rep-limit">commits</label>' +
      selectNum("rep-limit", [30, 80, 150, 300, 0], opts.limit, "all") +
      '<button type="button" class="btn" id="rep-reload">Run replay</button>' +
    "</div>"
  );
  const header = viewHeader(
    meta.name,
    "History",
    "Codebase growth trajectory",
    "Samples git first-parent history to track production LOC, merge velocity, deletion ratio, and structural debt.",
    replayData && replayData.bloat_alert ? '<span class="tag err">BLOAT ALERT</span>' : ""
  );
  if (!replayData) {
    root.innerHTML = header + toolbar + '<div class="loading-row">Sampling git history…</div>';
    bindReplayControls(root, opts, handlers);
    return;
  }
  const pts = replayData.points || [];
  if (pts.length < 2) {
    root.innerHTML = header + toolbar + '<div class="empty-state">Need at least 2 sampled commits to plot history.</div>';
    bindReplayControls(root, opts, handlers);
    return;
  }
  const strip = (
    '<div class="metrics-strip">' +
      metricCell("Sampled points", fmtInt(pts.length), pts[0].date + " .. " + pts[pts.length - 1].date, "") +
      metricCell("Peak prod LOC", fmtInt(replayData.peak_prod_loc), "end " + fmtInt(pts[pts.length - 1].prod_loc), "") +
      metricCell("Total churn", "+" + fmtInt(replayData.total_added), "-" + fmtInt(replayData.total_deleted) + " (" + replayData.total_del_pct + "% del)", "") +
      metricCell("Window alerts", fmtInt(replayData.alert_checkpoints || 0), replayData.first_alert ? "first @ " + replayData.first_alert.sha : "clean", "") +
    "</div>"
  );
  root.innerHTML =
    header + toolbar + strip +
    '<div class="chart-grid">' +
      chartBox("c-loc", "Production LOC", "dots mark window ALERT checkpoints") +
      chartBox("c-vel", "Velocity (LOC / commit)", "solid = moving average, dashed = raw") +
      chartBox("c-del", "Rolling deletion %", "dashed line = 10% healthy floor") +
      chartBox("c-debt", "Structural debt items", "big files + god types + unwired pkgs") +
    "</div>";
  drawAllCharts(root, pts);
  bindReplayControls(root, opts, handlers);
}

function selectNum(id, choices, current, zeroLabel) {
  const opts = [];
  for (let i = 0; i < choices.length; i++) {
    const val = choices[i];
    const label = val === 0 ? zeroLabel : String(val);
    const sel = val === current ? " selected" : "";
    opts.push('<option value="' + val + '"' + sel + ">" + label + "</option>");
  }
  return '<select class="select" id="' + id + '">' + opts.join("") + "</select>";
}

function chartBox(id, title, hint) {
  return '<div class="chart-box"><h2>' + esc(title) + ' <span class="hint">' + esc(hint) + '</span></h2><div class="chart-svg-wrap" id="' + id + '"></div></div>';
}

function drawAllCharts(root, pts) {
  renderLineChart(root.querySelector("#c-loc"), pts, {
    series: [{ get: p => p.prod_loc, color: "var(--accent)", solid: true }],
    alertDots: true,
    unit: " LOC",
  });
  renderLineChart(root.querySelector("#c-vel"), pts, {
    series: [
      { get: p => p.vel_per_commit || 0, color: "var(--muted)", solid: false },
      { get: p => p.ma_vel || 0, color: "var(--ok)", solid: true },
    ],
    unit: " LOC/c",
  });
  renderLineChart(root.querySelector("#c-del"), pts, {
    series: [{ get: p => p.ma_del_pct || p.del_pct || 0, color: "var(--ok)", solid: true }],
    refLine: 10,
    unit: "%",
  });
  renderLineChart(root.querySelector("#c-debt"), pts, {
    series: [{ get: p => (p.big_files || 0) + (p.god_types || 0) + (p.unwired || 0), color: "var(--danger)", solid: true }],
    unit: " items",
  });
}

function renderLineChart(container, pts, cfg) {
  if (!container) return;
  const w = 520;
  const h = 210;
  const pad = { l: 48, r: 14, t: 12, b: 26 };
  const plotW = w - pad.l - pad.r;
  const plotH = h - pad.t - pad.b;
  const maxVal = computeMaxVal(pts, cfg);
  const xAt = idx => pad.l + (pts.length <= 1 ? 0 : (idx / (pts.length - 1)) * plotW);
  const yAt = val => pad.t + plotH - (maxVal > 0 ? (Math.max(0, val) / maxVal) * plotH : 0);
  const grid = buildGridSVG(pad, plotW, plotH, maxVal, pts);
  const paths = buildSeriesSVG(pts, cfg.series, xAt, yAt);
  const refLine = cfg.refLine != null ? '<line x1="' + pad.l + '" x2="' + (w - pad.r) + '" y1="' + yAt(cfg.refLine) + '" y2="' + yAt(cfg.refLine) + '" stroke="var(--danger)" stroke-dasharray="4 4" stroke-width="1"/>' : "";
  const dots = buildInteractiveDots(pts, cfg, xAt, yAt);
  container.innerHTML = '<svg viewBox="0 0 ' + w + " " + h + '">' + grid + refLine + paths + dots + "</svg>";
  bindChartTooltip(container, pts, cfg);
}

function computeMaxVal(pts, cfg) {
  let maxVal = cfg.refLine || 0;
  for (let s = 0; s < cfg.series.length; s++) {
    const fn = cfg.series[s].get;
    for (let i = 0; i < pts.length; i++) {
      const v = Number(fn(pts[i]) || 0);
      if (v > maxVal) maxVal = v;
    }
  }
  if (maxVal < 3) return 3;
  return maxVal * 1.1;
}

function buildGridSVG(pad, plotW, plotH, maxVal, pts) {
  const parts = [];
  for (let step = 0; step <= 3; step++) {
    const y = pad.t + (plotH * step) / 3;
    const val = Math.round(maxVal * (1 - step / 3));
    parts.push('<line x1="' + pad.l + '" x2="' + (pad.l + plotW) + '" y1="' + y + '" y2="' + y + '" stroke="var(--line)"/>');
    parts.push('<text x="' + (pad.l - 6) + '" y="' + (y + 3) + '" text-anchor="end" fill="var(--muted)" font-size="10" font-family="B612 Mono">' + fmtInt(val) + "</text>");
  }
  const yAxisBottom = pad.t + plotH + 16;
  parts.push('<text x="' + pad.l + '" y="' + yAxisBottom + '" fill="var(--muted)" font-size="10" font-family="B612 Mono">' + esc(pts[0].date) + "</text>");
  parts.push('<text x="' + (pad.l + plotW) + '" y="' + yAxisBottom + '" text-anchor="end" fill="var(--muted)" font-size="10" font-family="B612 Mono">' + esc(pts[pts.length - 1].date) + "</text>");
  return parts.join("");
}

function buildSeriesSVG(pts, series, xAt, yAt) {
  const out = [];
  for (let s = 0; s < series.length; s++) {
    const item = series[s];
    const coords = [];
    for (let i = 0; i < pts.length; i++) {
      coords.push(xAt(i).toFixed(1) + "," + yAt(item.get(pts[i])).toFixed(1));
    }
    const dash = item.solid ? "" : ' stroke-dasharray="4 3"';
    out.push('<polyline fill="none" stroke="' + item.color + '" stroke-width="1.8"' + dash + ' points="' + coords.join(" ") + '"/>');
  }
  return out.join("");
}

function buildInteractiveDots(pts, cfg, xAt, yAt) {
  const primary = cfg.series[cfg.series.length - 1];
  const out = [];
  for (let i = 0; i < pts.length; i++) {
    const p = pts[i];
    const cx = xAt(i).toFixed(1);
    const cy = yAt(primary.get(p)).toFixed(1);
    const isAlert = cfg.alertDots && p.status === "ALERT";
    const fill = isAlert ? "var(--danger)" : primary.color;
    const r = isAlert ? "4" : "2.8";
    out.push('<circle cx="' + cx + '" cy="' + cy + '" r="' + r + '" fill="' + fill + '" data-pt-idx="' + i + '" style="cursor:pointer"/>');
  }
  return out.join("");
}

function bindChartTooltip(container, pts, cfg) {
  const tip = document.getElementById("chart-tip");
  if (!tip) return;
  const primary = cfg.series[cfg.series.length - 1];
  container.onmousemove = function onMove(event) {
    const dot = event.target.closest("[data-pt-idx]");
    if (!dot) {
      tip.style.display = "none";
      return;
    }
    const p = pts[Number(dot.getAttribute("data-pt-idx"))];
    const val = Number(primary.get(p) || 0).toFixed(1).replace(/\.0$/, "");
    tip.textContent = p.date + " (" + p.sha + ")\n" + val + cfg.unit + "\nLOC " + fmtInt(p.prod_loc) + " · del " + p.del_pct + "%" + (p.status ? " · " + p.status : "");
    tip.style.display = "block";
    tip.style.left = Math.min(window.innerWidth - 220, event.clientX + 12) + "px";
    tip.style.top = Math.max(12, event.clientY - 56) + "px";
  };
  container.onmouseleave = function onLeave() {
    tip.style.display = "none";
  };
}

function bindReplayControls(root, opts, handlers) {
  const stepSel = root.querySelector("#rep-step");
  const limSel = root.querySelector("#rep-limit");
  const btn = root.querySelector("#rep-reload");
  if (btn) {
    btn.onclick = function onReplayReload() {
      if (stepSel) opts.step = Number(stepSel.value);
      if (limSel) opts.limit = Number(limSel.value);
      handlers.reloadReplay();
    };
  }
}

export function renderRulesView(root, rulesData, filter, handlers) {
  const header = viewHeader(
    rulesData.meta.name,
    "Rules & Caps",
    "Active ratchet contract",
    rulesData.meta.config_file ? "Loaded from " + rulesData.meta.config_file + "." : "Using built-in defaults (no ratchet.yaml in repository root).",
    '<button type="button" class="btn" id="copy-digest">Copy AGENTS.md digest</button>'
  );
  const filtered = filterRules(rulesData.rules || [], filter);
  const toolbar = (
    '<div class="toolbar">' +
      '<input class="input" id="r-search" type="search" placeholder="Search rules (/)" value="' + esc(filter.query) + '">' +
      '<select class="select" id="r-scope">' +
        scopeOpt("", "All scopes", filter.scope) +
        scopeOpt("universal", "Universal", filter.scope) +
        scopeOpt("go", "Go", filter.scope) +
        scopeOpt("ts", "TS / JS", filter.scope) +
        scopeOpt("py", "Python", filter.scope) +
      "</select>" +
    "</div>"
  );
  root.innerHTML =
    header + toolbar +
    '<section class="section" id="rules-table-wrap">' + buildRulesTable(filtered) + "</section>" +
    '<section class="section"><h2>Contract digest preview <span class="hint">ratchet digest --write AGENTS.md</span></h2><pre class="code-block">' + esc(rulesData.digest) + "</pre></section>";
  bindRulesEvents(root, rulesData, filter, handlers);
}

function buildRulesTable(filtered) {
  const rows = [];
  for (let i = 0; i < filtered.length; i++) {
    const r = filtered[i];
    rows.push(
      "<tr>" +
        "<td>" + sevTag(r.active_mode) + "</td>" +
        '<td class="mono">' + esc(r.id) + "</td>" +
        '<td class="mono muted">' + esc(r.scope) + "</td>" +
        '<td class="mono">' + esc(r.threshold || "—") + "</td>" +
        "<td>" + esc(r.summary) + "</td>" +
      "</tr>"
    );
  }
  return '<table class="data-table"><thead><tr><th>Mode</th><th>Rule</th><th>Scope</th><th>Cap / Threshold</th><th>What it checks</th></tr></thead><tbody>' + rows.join("") + "</tbody></table>";
}

function scopeOpt(val, label, selected) {
  return '<option value="' + val + '"' + (val === selected ? " selected" : "") + ">" + esc(label) + "</option>";
}

function filterRules(list, filter) {
  const q = (filter.query || "").trim().toLowerCase();
  const out = [];
  for (let i = 0; i < list.length; i++) {
    const r = list[i];
    if (filter.scope && r.scope !== filter.scope) continue;
    if (q && (r.id + " " + r.summary + " " + r.category).toLowerCase().indexOf(q) < 0) continue;
    out.push(r);
  }
  return out;
}

function bindRulesEvents(root, rulesData, filter, handlers) {
  const search = root.querySelector("#r-search");
  if (search) {
    search.oninput = function onRulesSearch() {
      filter.query = search.value;
      const wrap = root.querySelector("#rules-table-wrap");
      if (wrap) wrap.innerHTML = buildRulesTable(filterRules(rulesData.rules || [], filter));
    };
  }
  const scope = root.querySelector("#r-scope");
  if (scope) {
    scope.onchange = function onRulesScope() {
      filter.scope = scope.value;
      handlers.rerender();
    };
  }
  const copyBtn = root.querySelector("#copy-digest");
  if (copyBtn) {
    copyBtn.onclick = function onCopyDigest() {
      handlers.copyText(rulesData.digest, "Digest copied to clipboard");
    };
  }
}
