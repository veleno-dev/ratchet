import { esc, fmtInt, metricCell, passTag, renderViolationsTable, sevTag, viewHeader } from "./format.js";

const LANG_COLORS = ["#e4ab54", "#3ec98c", "#7ea8ff", "#d484c6", "#8895a6"];

export function renderOverview(root, data, handlers) {
  const rep = data.report;
  const tail = rep.func_tail || {};
  const subtitle = describeOverview(data);
  const parts = [
    viewHeader(data.meta.name, "Overview", "Repository health", subtitle, ""),
    renderMetricsStrip(data, rep, tail),
    renderLangAndDirs(data),
    renderHotspots(data),
    renderTopFindings(data),
  ];
  root.innerHTML = parts.join("");
  bindOverviewClicks(root, data, handlers);
}

function describeOverview(data) {
  if (data.errors > 0) {
    return data.errors + " blocking error(s) and " + data.warnings + " warning(s) across " + fmtInt(data.report.file_count) + " files.";
  }
  if (data.warnings > 0) {
    return "No blocking structural errors. " + data.warnings + " advisory warning(s) detected in the current working tree.";
  }
  return "Clean snapshot across " + fmtInt(data.report.file_count) + " source files and " + fmtInt((data.report.all_dirs || []).length) + " directories.";
}

function renderMetricsStrip(data, rep, tail) {
  const errCls = data.errors > 0 ? "err" : "ok";
  const warnCls = data.warnings > 0 ? "warn" : "";
  const testRatio = rep.prod_loc > 0 ? Math.round((rep.test_loc * 100) / rep.prod_loc) : 0;
  return (
    '<div class="metrics-strip">' +
      metricCell("Prod LOC", fmtInt(rep.prod_loc), fmtInt(rep.file_count) + " files", "") +
      metricCell("Test LOC", fmtInt(rep.test_loc), testRatio + "% of prod", "") +
      metricCell("Errors", fmtInt(data.errors), "blocking gate", errCls) +
      metricCell("Warnings", fmtInt(data.warnings), "advisory", warnCls) +
      metricCell("Func p95", fmtInt(tail.p95 || 0) + " LOC", "max " + fmtInt(tail.max || 0) + " (n=" + fmtInt(tail.count || 0) + ")", "") +
      metricCell("Directories", fmtInt((rep.all_dirs || []).length), "cap " + fmtInt(data.caps.file_loc) + " LOC/file", "") +
    "</div>"
  );
}

function fileCapBarClass(fileEntry, pct) {
  if (fileEntry.over) return "err";
  if (pct >= 80) return "";
  return "ok";
}

function renderLangAndDirs(data) {
  const langs = data.languages || [];
  const segs = [];
  const legend = [];
  for (let i = 0; i < langs.length; i++) {
    const item = langs[i];
    const color = LANG_COLORS[i % LANG_COLORS.length];
    const width = Math.max(2, item.pct);
    segs.push('<div class="prop-seg" style="width:' + width + "%;background:" + color + '"></div>');
    legend.push('<span><i class="swatch" style="background:' + color + '"></i>' + esc(item.lang) + " " + fmtInt(item.loc) + " (" + item.pct + "%)</span>");
  }
  const dirRows = buildDirRows(data.top_dirs || []);
  return (
    '<section class="section">' +
      '<h2>Codebase footprint <span class="hint">production lines by language and directory</span></h2>' +
      '<div class="prop-bar">' + segs.join("") + "</div>" +
      '<div class="prop-legend">' + legend.join("") + "</div>" +
      (dirRows ? '<table class="data-table" style="margin-top:16px"><thead><tr><th>Directory</th><th class="num">Prod LOC</th><th class="num">Share</th></tr></thead><tbody>' + dirRows + "</tbody></table>" : "") +
    "</section>"
  );
}

function buildDirRows(dirs) {
  const limit = Math.min(8, dirs.length);
  const rows = [];
  for (let i = 0; i < limit; i++) {
    const d = dirs[i];
    rows.push(
      "<tr>" +
        '<td class="mono">' + esc(d.dir) + "</td>" +
        '<td class="num">' + fmtInt(d.loc) + "</td>" +
        '<td class="num"><span class="bar-inline"><span class="bar-fill" style="width:' + Math.min(100, d.pct) + '%"></span></span>' + d.pct + "%</td>" +
      "</tr>"
    );
  }
  return rows.join("");
}

function renderHotspots(data) {
  const fileRows = [];
  const files = (data.top_files || []).slice(0, 8);
  for (let i = 0; i < files.length; i++) {
    const f = files[i];
    const pct = f.cap > 0 ? Math.min(100, Math.round((f.loc * 100) / f.cap)) : 0;
    const fillCls = fileCapBarClass(f, pct);
    fileRows.push(
      '<tr class="clickable" data-open-file="' + esc(f.path) + '" data-open-line="1">' +
        '<td class="mono">' + esc(f.path) + "</td>" +
        '<td class="num">' + fmtInt(f.loc) + " / " + fmtInt(f.cap) + "</td>" +
        '<td class="num"><span class="bar-inline"><span class="bar-fill ' + fillCls + '" style="width:' + pct + '%"></span></span>' + pct + "%</td>" +
      "</tr>"
    );
  }
  const fnRows = [];
  const funcs = (data.top_complex || []).slice(0, 8);
  for (let i = 0; i < funcs.length; i++) {
    const fn = funcs[i];
    fnRows.push(
      '<tr class="clickable" data-open-file="' + esc(fn.file) + '" data-open-line="' + fn.line + '">' +
        '<td class="mono">' + esc(fn.name) + '<div class="muted" style="font-size:11px">' + esc(fn.file) + ":" + fn.line + "</div></td>" +
        '<td class="num">' + fmtInt(fn.cognitive) + "</td>" +
        '<td class="num">' + fmtInt(fn.loc) + "</td>" +
      "</tr>"
    );
  }
  return (
    '<section class="section two-col">' +
      '<div><h2>Largest files <span class="hint">click to inspect</span></h2>' +
      (fileRows.length ? '<table class="data-table"><thead><tr><th>File</th><th class="num">LOC / Cap</th><th class="num">Used</th></tr></thead><tbody>' + fileRows.join("") + "</tbody></table>" : '<div class="empty-state">No production files found.</div>') +
      "</div>" +
      '<div><h2>Highest complexity functions <span class="hint">cognitive score</span></h2>' +
      (fnRows.length ? '<table class="data-table"><thead><tr><th>Function</th><th class="num">Cog</th><th class="num">LOC</th></tr></thead><tbody>' + fnRows.join("") + "</tbody></table>" : '<div class="empty-state">No function metrics recorded.</div>') +
      "</div>" +
    "</section>"
  );
}

function renderTopFindings(data) {
  const rules = data.rule_counts || [];
  if (rules.length === 0) {
    return '<section class="section"><h2>Findings by rule</h2><div class="empty-state">Zero findings in working tree.</div></section>';
  }
  const rows = [];
  for (let i = 0; i < rules.length; i++) {
    const r = rules[i];
    const badge = r.errors > 0 ? sevTag("error") : sevTag("warn");
    rows.push(
      '<tr class="clickable" data-jump-rule="' + esc(r.rule) + '">' +
        "<td>" + badge + "</td>" +
        '<td class="mono">' + esc(r.rule) + "</td>" +
        '<td class="num">' + fmtInt(r.errors) + "</td>" +
        '<td class="num">' + fmtInt(r.warnings) + "</td>" +
      "</tr>"
    );
  }
  return (
    '<section class="section">' +
      '<h2>Findings by rule <span class="hint">click a rule to filter Findings</span></h2>' +
      '<table class="data-table"><thead><tr><th>Level</th><th>Rule</th><th class="num">Errors</th><th class="num">Warnings</th></tr></thead><tbody>' + rows.join("") + "</tbody></table>" +
    "</section>"
  );
}

function bindOverviewClicks(root, data, handlers) {
  root.onclick = function onOverviewClick(event) {
    const fileRow = event.target.closest("[data-open-file]");
    if (fileRow) {
      const path = fileRow.getAttribute("data-open-file");
      const line = Number(fileRow.getAttribute("data-open-line") || 1);
      handlers.openFile(path, line);
      return;
    }
    const ruleRow = event.target.closest("[data-jump-rule]");
    if (ruleRow) {
      handlers.jumpRule(ruleRow.getAttribute("data-jump-rule"));
    }
  };
}

export function renderFindings(root, data, filter, handlers) {
  const filtered = filterViolations(data.violations || [], filter);
  const ruleOpts = buildRuleOptions(data.rule_counts || [], filter.rule);
  const toolbar = (
    '<div class="toolbar">' +
      '<input class="input" id="f-search" type="search" placeholder="Filter file, rule, or message (/)" value="' + esc(filter.query) + '">' +
      '<div class="seg-group">' +
        segButton("all", "All (" + (data.violations || []).length + ")", filter.level) +
        segButton("error", "Errors (" + data.errors + ")", filter.level) +
        segButton("warn", "Warnings (" + data.warnings + ")", filter.level) +
      "</div>" +
      '<select class="select" id="f-rule"><option value="">All rules</option>' + ruleOpts + "</select>" +
      (filter.query || filter.rule || filter.level !== "all" ? '<button type="button" class="btn" id="f-clear">Reset</button>' : "") +
    "</div>"
  );
  root.innerHTML =
    viewHeader(data.meta.name, "Findings", "All scan findings", "Click any row to inspect the source lines and fix guidance.", "") +
    toolbar +
    '<div id="findings-table-wrap">' + renderViolationsTable(filtered, "No findings match the current filter.") + "</div>";
  bindFindingsEvents(root, data, filtered, filter, handlers);
}

function segButton(value, label, active) {
  const cls = value === active ? "btn active" : "btn";
  return '<button type="button" class="' + cls + '" data-level="' + value + '">' + esc(label) + "</button>";
}

function buildRuleOptions(counts, selected) {
  const out = [];
  for (let i = 0; i < counts.length; i++) {
    const r = counts[i];
    const sel = r.rule === selected ? " selected" : "";
    out.push('<option value="' + esc(r.rule) + '"' + sel + ">" + esc(r.rule) + " (" + r.total + ")</option>");
  }
  return out.join("");
}

function filterViolations(list, filter) {
  const q = (filter.query || "").trim().toLowerCase();
  const out = [];
  for (let i = 0; i < list.length; i++) {
    const v = list[i];
    const sev = v.severity || "error";
    if (filter.level !== "all" && sev !== filter.level) continue;
    if (filter.rule && v.rule !== filter.rule) continue;
    if (q && !matchesQuery(v, q)) continue;
    out.push(v);
  }
  return out;
}

function matchesQuery(v, q) {
  const hay = (v.rule + " " + (v.file || "") + " " + (v.target || "") + " " + (v.message || "")).toLowerCase();
  return hay.indexOf(q) >= 0;
}

function bindFindingsEvents(root, data, initialFiltered, filter, handlers) {
  let current = initialFiltered;
  const search = root.querySelector("#f-search");
  if (search) {
    search.oninput = function onSearchInput() {
      filter.query = search.value;
      current = filterViolations(data.violations || [], filter);
      const wrap = root.querySelector("#findings-table-wrap");
      if (wrap) wrap.innerHTML = renderViolationsTable(current, "No findings match the current filter.");
    };
  }
  const ruleSel = root.querySelector("#f-rule");
  if (ruleSel) {
    ruleSel.onchange = function onRuleChange() {
      filter.rule = ruleSel.value;
      handlers.rerender();
    };
  }
  root.onclick = function onFindingsClick(event) {
    const lvlBtn = event.target.closest("[data-level]");
    if (lvlBtn) {
      filter.level = lvlBtn.getAttribute("data-level");
      handlers.rerender();
      return;
    }
    if (event.target.closest("#f-clear")) {
      filter.level = "all";
      filter.rule = "";
      filter.query = "";
      handlers.rerender();
      return;
    }
    const row = event.target.closest("[data-viol-idx]");
    if (row) {
      const idx = Number(row.getAttribute("data-viol-idx"));
      if (current[idx]) handlers.openViolation(current[idx]);
    }
  };
}
