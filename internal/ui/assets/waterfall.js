import { esc, fmtDelta, fmtInt, viewHeader } from "./format.js";

const DEFAULT_PROBE_TEXT = "Click a channel or drag across 0..z to zoom";

export function renderWaterfallView(root, meta, wfData, opts, handlers) {
  const header = viewHeader(
    meta.name,
    "Waterfall",
    wfData && wfData.zoomed
      ? "Channels " + wfData.zoom_start + ".." + wfData.zoom_end + " → 36 sub-channels"
      : "Tree-order channel waterfall",
    "36 base36 channels (0..z) laid out in directory tree order. Click a channel or drag across channels to zoom.",
    waterfallBadge(wfData)
  );
  const toolbar = buildWaterfallToolbar(opts, wfData);
  if (!wfData) {
    root.innerHTML = header + toolbar + '<div class="loading-row">Building waterfall…</div>';
    bindWaterfallToolbar(root, opts, handlers);
    return;
  }
  const rows = wfData.rows || [];
  if (rows.length === 0) {
    root.innerHTML = header + toolbar + '<div class="empty-state">No git commits found for waterfall.</div>';
    bindWaterfallToolbar(root, opts, handlers);
    return;
  }
  root.innerHTML =
    header +
    toolbar +
    '<div class="wf-probe mono muted" id="wf-probe">' + DEFAULT_PROBE_TEXT + "</div>" +
    '<div class="wf-panel" id="wf-panel">' + buildWaterfallTable(wfData) + "</div>" +
    buildWaterfallFooter(wfData) +
    (wfData.zoomed ? buildZoomedFilesSection(wfData.files || []) : "");
  bindWaterfallToolbar(root, opts, handlers);
  bindWaterfallGrid(root, wfData, opts, handlers);
}

function waterfallBadge(wfData) {
  if (!wfData) return "";
  if (wfData.end_errors > 0) {
    return '<span class="tag err">FAIL · ' + fmtInt(wfData.end_errors) + " errors</span>";
  }
  return '<span class="tag ok">PASS</span>';
}

function buildWaterfallToolbar(opts, wfData) {
  const zoomPill = opts.channels
    ? '<span class="tag wf-zoom-tag">ch ' + esc(opts.channels) + '</span>' +
      '<button type="button" class="btn" id="wf-reset-zoom">Reset zoom</button>'
    : "";
  const refreshLabel = wfData ? "Refresh" : "Load";
  return (
    '<div class="toolbar">' +
      '<label class="mono muted" for="wf-step">step</label>' +
      selectNum("wf-step", [0, 1, 3, 5, 10, 20], opts.step, "auto") +
      '<label class="mono muted" for="wf-limit">commits</label>' +
      selectNum("wf-limit", [50, 100, 250, 500, 0], opts.limit, "all") +
      '<button type="button" class="btn" id="wf-reload">' + refreshLabel + "</button>" +
      zoomPill +
    "</div>"
  );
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

function buildWaterfallTable(wf) {
  const ruler = buildChannelRuler(wf.channels);
  const rowsHTML = [];
  const rows = wf.rows || [];
  for (let r = 0; r < rows.length; r++) {
    rowsHTML.push(buildWaterfallRow(rows[r], r));
  }
  const rangeHdr = rows.some(r => r.range.indexOf("→") >= 0) ? "Range" : "#";
  return (
    '<table class="wf-table">' +
      "<thead><tr>" +
        '<th class="wf-ruler-cell">' + ruler + "</th>" +
        '<th class="wf-meta-h wf-left">' + rangeHdr + "</th>" +
        '<th class="wf-meta-h wf-left">Date</th>' +
        '<th class="wf-meta-h">Files</th>' +
        '<th class="wf-meta-h">LOC</th>' +
        '<th class="wf-meta-h">Net</th>' +
        '<th class="wf-meta-h">Err</th>' +
      "</tr></thead>" +
      "<tbody>" + rowsHTML.join("") + "</tbody>" +
      '<tfoot><tr><td class="wf-ruler-cell wf-ruler-bottom" colspan="7">' + ruler + "</td></tr></tfoot>" +
    "</table>"
  );
}

function buildChannelRuler(channels) {
  const spans = [];
  for (let c = 0; c < channels.length; c++) {
    spans.push('<span class="wf-ch-hdr" data-ch="' + c + '">' + esc(channels[c]) + "</span>");
  }
  return '<div class="wf-strip">' + spans.join("") + "</div>";
}

function buildWaterfallRow(row, rowIdx) {
  const cells = [];
  for (let c = 0; c < row.cells.length; c++) {
    const cell = row.cells[c];
    const cls = cellClass(cell);
    const ch = cell.ch || " ";
    cells.push('<span class="wf-cell ' + cls + '" data-r="' + rowIdx + '" data-ch="' + c + '">' + ch + "</span>");
  }
  const netCls = netCellClass(row, rowIdx);
  const netText = rowIdx === 0 ? "—" : fmtDelta(row.net);
  const errCls = row.errors > 0 ? "wf-err-bad" : "wf-err-ok";
  return (
    "<tr>" +
      '<td class="wf-strip-td"><div class="wf-strip">' + cells.join("") + "</div></td>" +
      '<td class="wf-meta wf-left">' + esc(row.range) + "</td>" +
      '<td class="wf-meta wf-left muted">' + esc(row.date) + "</td>" +
      '<td class="wf-meta muted">' + fmtInt(row.files) + "</td>" +
      '<td class="wf-meta">' + fmtInt(row.loc) + "</td>" +
      '<td class="wf-meta ' + netCls + '">' + netText + "</td>" +
      '<td class="wf-meta ' + errCls + '">' + fmtInt(row.errors) + "</td>" +
    "</tr>"
  );
}

function cellClass(cell) {
  if (!cell.kind) return "wf-empty";
  if (cell.kind === "dot") return "wf-dot";
  if (cell.kind === "over-grow") return "wf-over-grow";
  if (cell.kind === "over-shrink") return "wf-over-shrink";
  return "wf-" + cell.kind + "-" + (cell.tier || 0);
}

function netCellClass(row, rowIdx) {
  if (rowIdx === 0) return "muted";
  if (row.net === 0) return (row.added > 0 || row.deleted > 0) ? "wf-net-cyan" : "muted";
  if (row.net < 0) return "wf-net-green";
  return row.net >= 500 ? "wf-net-red" : "wf-net-amber";
}

function buildWaterfallFooter(wf) {
  const unit = wf.zoomed ? "sub-ch" : "ch";
  const netStr = fmtDelta(wf.net_loc);
  const clipPart = wf.scale_cap < wf.max_mag ? ", +/- >Z max " + fmtInt(wf.max_mag) : "";
  const scaleLine = wf.max_mag > 0
    ? "scale A..Z + / a..z - / = rewrite (sqrt, Z = " + fmtInt(wf.scale_cap) + " LOC/" + unit + clipPart + ", 1 " + unit + " = " + fmtInt(wf.chan_loc) + " LOC) · unchanged = ·"
    : "";
  return (
    '<div class="wf-footer mono">' +
      "<div>Total " + fmtInt(wf.start_files) + " → " + fmtInt(wf.end_files) + " files · " +
      fmtInt(wf.start_loc) + " → " + fmtInt(wf.end_loc) + " prod LOC (" + netStr + " net) · " +
      "errors " + fmtInt(wf.start_errors) + " → " + fmtInt(wf.end_errors) + "</div>" +
      (scaleLine ? '<div class="muted">' + esc(scaleLine) + "</div>" : "") +
    "</div>"
  );
}

function buildZoomedFilesSection(files) {
  if (files.length === 0) {
    return '<section class="section"><h2>Files in channel range</h2><div class="empty-state">No files in this channel range.</div></section>';
  }
  const rows = [];
  for (let i = 0; i < files.length; i++) {
    const f = files[i];
    const size = f.loc > 0 ? fmtInt(f.loc) + " LOC" : '<span class="muted">deleted</span>';
    const churn = (f.add > 0 || f.del > 0) ? "+" + fmtInt(f.add) + " / -" + fmtInt(f.del) : "—";
    const pathCell = f.loc > 0
      ? '<button type="button" class="link-btn mono" data-open-file="' + esc(f.path) + '">' + esc(f.path) + "</button>"
      : '<span class="mono muted">' + esc(f.path) + "</span>";
    rows.push(
      "<tr>" +
        '<td class="mono wf-span-col">' + esc(f.span) + "</td>" +
        "<td>" + pathCell + "</td>" +
        '<td class="mono wf-num">' + size + "</td>" +
        '<td class="mono muted wf-num">' + churn + "</td>" +
      "</tr>"
    );
  }
  return (
    '<section class="section">' +
      '<h2>Files in channel range <span class="hint">click living file to inspect source</span></h2>' +
      '<table class="data-table"><thead><tr><th>Sub-ch</th><th>File</th><th>Size</th><th>Churn</th></tr></thead>' +
      "<tbody>" + rows.join("") + "</tbody></table>" +
    "</section>"
  );
}

function bindWaterfallToolbar(root, opts, handlers) {
  const stepSel = root.querySelector("#wf-step");
  const limSel = root.querySelector("#wf-limit");
  const btn = root.querySelector("#wf-reload");
  const applyReload = () => {
    if (stepSel) opts.step = Number(stepSel.value);
    if (limSel) opts.limit = Number(limSel.value);
    if (btn) {
      btn.disabled = true;
      btn.textContent = "Loading…";
    }
    handlers.reloadWaterfall();
  };
  if (btn) btn.onclick = applyReload;
  if (stepSel) stepSel.onchange = applyReload;
  if (limSel) limSel.onchange = applyReload;
  const resetBtn = root.querySelector("#wf-reset-zoom");
  if (resetBtn) {
    resetBtn.onclick = () => {
      opts.channels = "";
      handlers.reloadWaterfall();
    };
  }
}

function bindWaterfallGrid(root, wf, opts, handlers) {
  const panel = root.querySelector("#wf-panel");
  if (!panel) return;
  const ctx = {
    panel,
    probe: root.querySelector("#wf-probe"),
    tip: document.getElementById("chart-tip"),
    wf,
    opts,
    handlers,
    drag: { active: false, startCh: -1, endCh: -1 },
    hoverCh: -1,
  };
  panel.onmousedown = event => startChannelDrag(ctx, event);
  panel.onmousemove = event => handleGridMove(ctx, event);
  panel.onmouseleave = () => handleGridLeave(ctx);
  const onMouseUp = () => finishChannelDrag(ctx);
  window.addEventListener("mouseup", onMouseUp);
  panel._cleanupMouseUp = () => window.removeEventListener("mouseup", onMouseUp);
  root.querySelectorAll("[data-open-file]").forEach(btn => {
    btn.onclick = () => handlers.openFile(btn.getAttribute("data-open-file"), 1);
  });
}

function highlightChannels(ctx) {
  const lo = ctx.drag.active ? Math.min(ctx.drag.startCh, ctx.drag.endCh) : -1;
  const hi = ctx.drag.active ? Math.max(ctx.drag.startCh, ctx.drag.endCh) : -1;
  ctx.panel.querySelectorAll("[data-ch]").forEach(el => {
    const ch = Number(el.getAttribute("data-ch"));
    el.classList.toggle("wf-col-hover", !ctx.drag.active && ch === ctx.hoverCh);
    el.classList.toggle("wf-col-sel", ctx.drag.active && ch >= lo && ch <= hi);
  });
}

function startChannelDrag(ctx, event) {
  const target = event.target.closest("[data-ch]");
  if (!target || event.button !== 0) return;
  event.preventDefault();
  const ch = Number(target.getAttribute("data-ch"));
  ctx.drag.active = true;
  ctx.drag.startCh = ch;
  ctx.drag.endCh = ch;
  highlightChannels(ctx);
  updateProbeForSelection(ctx.probe, ctx.wf, ch, ch);
}

function handleGridMove(ctx, event) {
  const target = event.target.closest("[data-ch]");
  if (!target) {
    if (ctx.tip) ctx.tip.style.display = "none";
    return;
  }
  const ch = Number(target.getAttribute("data-ch"));
  if (ctx.drag.active) {
    if (ch !== ctx.drag.endCh) {
      ctx.drag.endCh = ch;
      highlightChannels(ctx);
      updateProbeForSelection(ctx.probe, ctx.wf, ctx.drag.startCh, ctx.drag.endCh);
    }
    if (ctx.tip) ctx.tip.style.display = "none";
    return;
  }
  if (ch !== ctx.hoverCh) {
    ctx.hoverCh = ch;
    highlightChannels(ctx);
    updateProbeForChannel(ctx.probe, ctx.wf, ch);
  }
  updateCellTooltip(ctx.tip, event, target, ctx.wf);
}

function handleGridLeave(ctx) {
  if (ctx.tip) ctx.tip.style.display = "none";
  if (ctx.drag.active) return;
  ctx.hoverCh = -1;
  highlightChannels(ctx);
  ctx.probe.textContent = DEFAULT_PROBE_TEXT;
}

function finishChannelDrag(ctx) {
  if (!ctx.drag.active) return;
  ctx.drag.active = false;
  if (ctx.wf.zoomed) {
    highlightChannels(ctx);
    return;
  }
  const lo = Math.min(ctx.drag.startCh, ctx.drag.endCh);
  const hi = Math.max(ctx.drag.startCh, ctx.drag.endCh);
  const a = ctx.wf.channels[lo];
  const b = ctx.wf.channels[hi];
  ctx.opts.channels = a === b ? a : a + "-" + b;
  ctx.handlers.reloadWaterfall();
}

function updateProbeForSelection(probe, wf, startCh, endCh) {
  const lo = Math.min(startCh, endCh);
  const hi = Math.max(startCh, endCh);
  const label = lo === hi ? wf.channels[lo] : wf.channels[lo] + ".." + wf.channels[hi];
  probe.textContent = wf.zoomed
    ? "Already zoomed — click Reset zoom to pick a new top-level range"
    : "Zoom channels " + label + " — release mouse to inspect";
}

function updateProbeForChannel(probe, wf, ch) {
  const info = (wf.channel_info || [])[ch];
  if (!info || info.file_count === 0) {
    probe.textContent = "ch " + wf.channels[ch] + " · empty";
    return;
  }
  const extra = info.file_count > info.files.length ? " +" + (info.file_count - info.files.length) + " more" : "";
  probe.textContent = "ch " + info.label + " · " + info.top_dir + " (" + info.file_count + "f): " + info.files.slice(0, 3).join(", ") + extra;
}

function updateCellTooltip(tip, event, target, wf) {
  if (!tip) return;
  const rowAttr = target.getAttribute("data-r");
  if (rowAttr === null) {
    tip.style.display = "none";
    return;
  }
  const row = wf.rows[Number(rowAttr)];
  const ch = Number(target.getAttribute("data-ch"));
  const cell = row.cells[ch];
  if (!cell || (!cell.add && !cell.del)) {
    tip.style.display = "none";
    return;
  }
  const info = (wf.channel_info || [])[ch];
  const dirLabel = info && info.top_dir ? " · " + info.top_dir : "";
  const filesLine = info && info.files && info.files.length > 0 ? "\n" + info.files.slice(0, 3).join("\n") : "";
  tip.textContent =
    row.range + " · " + row.date + " (" + row.sha + ")\n" +
    "ch " + wf.channels[ch] + dirLabel + "\n" +
    "+" + fmtInt(cell.add || 0) + " / -" + fmtInt(cell.del || 0) + " LOC" +
    filesLine;
  tip.style.display = "block";
  tip.style.left = Math.min(window.innerWidth - 280, event.clientX + 14) + "px";
  tip.style.top = Math.max(12, event.clientY - 64) + "px";
}
