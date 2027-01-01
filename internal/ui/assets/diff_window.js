import { esc, fmtDelta, fmtInt, metricCell, passTag, renderViolationsTable, viewHeader } from "./format.js";

export function renderDiffView(root, meta, diffData, opts, handlers) {
  const refOptions = buildRefOptions(meta.refs || [], opts.base);
  const toolbar = (
    '<div class="toolbar">' +
      '<label class="mono muted" for="diff-base">base</label>' +
      '<select class="select" id="diff-base">' + refOptions + "</select>" +
      '<span class="mono muted">-></span>' +
      '<span class="tag off">working tree</span>' +
      '<button type="button" class="btn" id="diff-run">Compare</button>' +
    "</div>"
  );
  const header = viewHeader(
    meta.name,
    "PR Diff",
    "Regressions vs base",
    "Existing debt is grandfathered. Only new bloat, boundary violations, or over-cap growth fail CI.",
    diffData ? passTag(diffData.pass, diffData.warnings) : ""
  );
  if (!diffData) {
    root.innerHTML = header + toolbar + '<div class="loading-row">Computing diff…</div>';
    bindDiffControls(root, opts, handlers, []);
    return;
  }
  const baseRep = diffData.base_report;
  const headRep = diffData.head_report;
  const locDelta = (headRep.prod_loc || 0) - (baseRep.prod_loc || 0);
  const fileDelta = (headRep.file_count || 0) - (baseRep.file_count || 0);
  const dirDelta = (headRep.all_dirs || []).length - (baseRep.all_dirs || []).length;
  const strip = (
    '<div class="metrics-strip">' +
      metricCell("Prod LOC delta", fmtDelta(locDelta), fmtInt(baseRep.prod_loc) + " -> " + fmtInt(headRep.prod_loc), locDelta > 500 ? "warn" : "") +
      metricCell("Files delta", fmtDelta(fileDelta), fmtInt(baseRep.file_count) + " -> " + fmtInt(headRep.file_count), "") +
      metricCell("Dirs delta", fmtDelta(dirDelta), (baseRep.all_dirs || []).length + " -> " + (headRep.all_dirs || []).length, "") +
      metricCell("Blocking errors", fmtInt(diffData.errors), "CI gate", diffData.errors > 0 ? "err" : "ok") +
      metricCell("Warnings", fmtInt(diffData.warnings), "advisory", diffData.warnings > 0 ? "warn" : "") +
    "</div>"
  );
  const table = renderViolationsTable(diffData.violations, "No regressions introduced compared to " + diffData.base_ref + ".");
  root.innerHTML = header + toolbar + strip + '<section class="section"><h2>Diff findings</h2>' + table + "</section>";
  bindDiffControls(root, opts, handlers, diffData.violations || []);
}

function buildRefOptions(refs, selected) {
  const list = refs.slice();
  if (selected && list.indexOf(selected) < 0) {
    list.unshift(selected);
  }
  if (list.length === 0) {
    list.push("HEAD~1");
  }
  const out = [];
  for (let i = 0; i < list.length; i++) {
    const r = list[i];
    const sel = r === selected ? " selected" : "";
    out.push('<option value="' + esc(r) + '"' + sel + ">" + esc(r) + "</option>");
  }
  return out.join("");
}

function deletionRatioClass(rep) {
  if (rep.del_pct < 10 && rep.added >= 500) return "err";
  if (rep.del_pct >= 20) return "ok";
  return "warn";
}

function bindDiffControls(root, opts, handlers, viols) {
  const baseSel = root.querySelector("#diff-base");
  if (baseSel) {
    baseSel.onchange = function onBaseChange() {
      opts.base = baseSel.value;
      handlers.reloadDiff();
    };
  }
  root.onclick = function onDiffClick(event) {
    if (event.target.closest("#diff-run")) {
      handlers.reloadDiff();
      return;
    }
    const row = event.target.closest("[data-viol-idx]");
    if (row) {
      const idx = Number(row.getAttribute("data-viol-idx"));
      if (viols[idx]) handlers.openViolation(viols[idx]);
    }
  };
}

export function renderWindowView(root, meta, winData, opts, handlers) {
  const toolbar = (
    '<div class="toolbar">' +
      '<div class="seg-group">' +
        winBtn("commits:15", "15 merges", opts.mode) +
        winBtn("commits:30", "30 merges", opts.mode) +
        winBtn("since:24h", "24 hours", opts.mode) +
        winBtn("since:14d", "14 days", opts.mode) +
        winBtn("since:30d", "30 days", opts.mode) +
      "</div>" +
    "</div>"
  );
  const header = viewHeader(
    meta.name,
    "Window",
    "Sliding-window bloat watchdog",
    "Catches slow additive creep across merges when individual PRs stay under per-PR caps.",
    winData && winData.has_history ? passTag(winData.pass, winData.warnings) : ""
  );
  if (!winData) {
    root.innerHTML = header + toolbar + '<div class="loading-row">Evaluating git window…</div>';
    bindWindowControls(root, opts, handlers, []);
    return;
  }
  if (!winData.has_history) {
    root.innerHTML = header + toolbar + '<div class="empty-state">Fewer than 2 commits in this window span.</div>';
    bindWindowControls(root, opts, handlers, []);
    return;
  }
  const rep = winData.report;
  const delCls = deletionRatioClass(rep);
  const strip = (
    '<div class="metrics-strip">' +
      metricCell("Span", rep.base_sha + ".." + rep.head_sha, fmtInt(rep.commits) + " commits", "") +
      metricCell("Added", "+" + fmtInt(rep.added), "prod LOC", "") +
      metricCell("Deleted", "-" + fmtInt(rep.deleted), "prod LOC", "") +
      metricCell("Deletion ratio", rep.del_pct + "%", "target >= 10%", delCls) +
      metricCell("New / Del dirs", "+" + (rep.new_dirs || []).length + " / -" + (rep.deleted_dirs || []).length, "folder fan-out", "") +
    "</div>"
  );
  const churn = renderChurnTable(rep.churn_files || []);
  const viols = renderViolationsTable(rep.violations || [], "Sliding window is clean.");
  root.innerHTML =
    header + toolbar + strip +
    '<section class="section"><h2>Window findings</h2>' + viols + "</section>" +
    '<section class="section"><h2>Top growing files in window</h2>' + churn + "</section>";
  bindWindowControls(root, opts, handlers, rep.violations || []);
}

function winBtn(mode, label, current) {
  const cls = mode === current ? "btn active" : "btn";
  return '<button type="button" class="' + cls + '" data-win-mode="' + mode + '">' + esc(label) + "</button>";
}

function renderChurnTable(files) {
  if (!files || files.length === 0) {
    return '<div class="empty-state">No high-churn files in this window.</div>';
  }
  const rows = [];
  const limit = Math.min(15, files.length);
  for (let i = 0; i < limit; i++) {
    const f = files[i];
    rows.push(
      '<tr class="clickable" data-open-file="' + esc(f.path) + '">' +
        '<td class="mono">' + esc(f.path) + "</td>" +
        '<td class="num">' + fmtInt(f.base_loc) + " -> " + fmtInt(f.head_loc) + "</td>" +
        '<td class="num ' + (f.delta > 100 ? "warn-text" : "") + '">' + fmtDelta(f.delta) + "</td>" +
        '<td class="num">' + fmtInt(f.commits) + "</td>" +
      "</tr>"
    );
  }
  return (
    '<table class="data-table">' +
      "<thead><tr><th>File</th><th class=" + '"num"' + ">LOC</th><th class=" + '"num"' + ">Delta</th><th class=" + '"num"' + ">Growth commits</th></tr></thead>" +
      "<tbody>" + rows.join("") + "</tbody>" +
    "</table>"
  );
}

function bindWindowControls(root, opts, handlers, viols) {
  root.onclick = function onWinClick(event) {
    const modeBtn = event.target.closest("[data-win-mode]");
    if (modeBtn) {
      opts.mode = modeBtn.getAttribute("data-win-mode");
      handlers.reloadWindow();
      return;
    }
    const fileRow = event.target.closest("[data-open-file]");
    if (fileRow) {
      handlers.openFile(fileRow.getAttribute("data-open-file"), 1);
      return;
    }
    const vRow = event.target.closest("[data-viol-idx]");
    if (vRow) {
      const idx = Number(vRow.getAttribute("data-viol-idx"));
      if (viols[idx]) handlers.openViolation(viols[idx]);
    }
  };
}
