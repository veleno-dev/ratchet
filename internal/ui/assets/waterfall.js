import { esc, fmtDelta, fmtInt, viewHeader } from "./format.js";
import { MARGIN_WIDTH, bindCanvasInteraction } from "./waterfall_canvas.js";
import { fileIndexAtFrac, findRowChange, prepareWaterfallModel, resolveSlice } from "./waterfall_model.js";

export function renderWaterfallView(root, meta, wfData, opts, handlers) {
  const header = viewHeader(
    meta.name,
    "Waterfall",
    "Codebase waterfall",
    "Commit-by-commit structural spectrogram in directory tree order. Click any directory or drag across the canvas to zoom.",
    waterfallBadge(wfData)
  );
  const toolbar = buildToolbar(opts, wfData);
  if (!wfData) {
    root.innerHTML = header + toolbar + '<div class="loading-row">Building waterfall…</div>';
    bindToolbar(root, opts, handlers);
    return;
  }
  const model = wfData._model || (wfData._model = prepareWaterfallModel(wfData));
  if (model.numRows === 0 || model.numFiles === 0) {
    root.innerHTML = header + toolbar + '<div class="empty-state">No production file history found for waterfall.</div>';
    bindToolbar(root, opts, handlers);
    return;
  }
  const slice = resolveSlice(model, opts.zoom);
  const selectedRow = clampRow(opts.selectedRow, model.numRows);
  opts.selectedRow = selectedRow;
  root.innerHTML =
    header +
    toolbar +
    buildBreadcrumbBar(meta.name, opts.zoom, slice) +
    '<div class="wf-frame"><div class="wf-frame-inner">' +
      buildAxisHeader(slice) +
      '<div class="wf-canvas-wrap" id="wf-canvas-wrap"><canvas id="wf-canvas"></canvas></div>' +
    "</div></div>" +
    '<div class="wf-probe mono muted" id="wf-probe">' + esc(buildIdleProbe(model, slice)) + "</div>" +
    '<div id="wf-inspector">' + buildInspectorHTML(model, slice, selectedRow) + "</div>";
  bindToolbar(root, opts, handlers);
  bindSpectrogram(root, model, slice, opts, handlers);
}

function clampRow(row, numRows) {
  if (row == null || row < 0 || row >= numRows) return -1;
  return row;
}

function waterfallBadge(wfData) {
  if (!wfData) return "";
  if (wfData.end_errors > 0) {
    return '<span class="tag err">FAIL · ' + fmtInt(wfData.end_errors) + " errors</span>";
  }
  return '<span class="tag ok">PASS</span>';
}

function buildToolbar(opts, wfData) {
  const refreshLabel = wfData ? "Refresh" : "Load";
  return (
    '<div class="toolbar">' +
      '<label class="mono muted" for="wf-step">step</label>' +
      selectNum("wf-step", [0, 1, 3, 5, 10, 20], opts.step, "auto") +
      '<label class="mono muted" for="wf-limit">commits</label>' +
      selectNum("wf-limit", [50, 100, 250, 500, 0], opts.limit, "all") +
      '<button type="button" class="btn" id="wf-reload">' + refreshLabel + "</button>" +
      '<div class="wf-legend mono muted">' +
        '<span><i class="wf-sw wf-sw-grow"></i>add</span>' +
        '<span><i class="wf-sw wf-sw-shrink"></i>del</span>' +
        '<span><i class="wf-sw wf-sw-rewrite"></i>rewrite</span>' +
        '<span><i class="wf-sw wf-sw-sil"></i>unchanged</span>' +
      "</div>" +
    "</div>"
  );
}

function selectNum(id, choices, current, zeroLabel) {
  const out = [];
  for (let i = 0; i < choices.length; i++) {
    const val = choices[i];
    const label = val === 0 ? zeroLabel : String(val);
    const sel = val === current ? " selected" : "";
    out.push('<option value="' + val + '"' + sel + ">" + label + "</option>");
  }
  return '<select class="select" id="' + id + '">' + out.join("") + "</select>";
}

function buildBreadcrumbBar(repoName, zoom, slice) {
  const zoomed = Boolean(zoom && (zoom.prefix || zoom.range));
  const crumbs = ['<button type="button" class="wf-crumb" data-zoom-prefix="">' + esc(repoName || "repo") + "</button>"];
  if (zoom && zoom.prefix) {
    const parts = zoom.prefix.split("/");
    let acc = "";
    for (let i = 0; i < parts.length; i++) {
      acc = acc ? acc + "/" + parts[i] : parts[i];
      crumbs.push('<span class="wf-crumb-sep">/</span><button type="button" class="wf-crumb" data-zoom-prefix="' + esc(acc) + '">' + esc(parts[i]) + "</button>");
    }
  } else if (zoom && zoom.range) {
    crumbs.push('<span class="wf-crumb-sep">/</span><span class="wf-crumb-static">selection (' + fmtInt(slice.count) + " files)</span>");
  }
  const resetBtn = zoomed ? '<button type="button" class="btn btn-mini" id="wf-reset-zoom">Reset zoom</button>' : "";
  const scaleTag = formatScaleNote(slice);
  return '<div class="wf-crumb-bar"><div class="wf-crumbs mono">' + crumbs.join("") + '</div><div class="wf-crumb-right">' + scaleTag + resetBtn + "</div></div>";
}

function formatScaleNote(slice) {
  if (slice.maxMag <= 0) return "";
  let text = "p95 cap " + fmtInt(slice.scaleCap);
  if (slice.scaleCap < slice.maxMag) {
    text += " · peak " + fmtInt(slice.maxMag);
  }
  return '<span class="mono muted wf-scale-note">' + text + " LOC</span>";
}

function buildAxisHeader(slice) {
  const items = [];
  for (let i = 0; i < slice.segments.length; i++) {
    const seg = slice.segments[i];
    const pct = ((seg.endFrac - seg.startFrac) * 100).toFixed(4);
    const kindCls = seg.isDir ? "wf-seg wf-seg-dir" : "wf-seg wf-seg-file";
    const dataAttr = seg.isDir
      ? 'data-zoom-prefix="' + esc(seg.prefix) + '"'
      : 'data-open-file="' + esc(seg.prefix) + '"';
    items.push(
      '<button type="button" class="' + kindCls + '" style="width:' + pct + '%" ' + dataAttr +
        ' title="' + esc(seg.prefix) + " (" + (seg.hi - seg.lo + 1) + 'f)">' +
        "<span>" + esc(seg.label) + "</span>" +
      "</button>"
    );
  }
  return (
    '<div class="wf-axis-head">' +
      '<div class="wf-axis-segs">' + items.join("") + "</div>" +
      '<div class="wf-axis-margin mono muted" style="width:' + MARGIN_WIDTH + 'px">' +
        '<span class="wf-mh-range">#</span>' +
        '<span class="wf-mh-date">Date</span>' +
        '<span class="wf-mh-net">Net LOC</span>' +
        '<span class="wf-mh-err">Err</span>' +
      "</div>" +
    "</div>"
  );
}

function buildIdleProbe(model, slice) {
  const raw = model.raw;
  return (
    fmtInt(slice.count) + " files in view · " +
    fmtInt(raw.start_loc) + " → " + fmtInt(raw.end_loc) + " prod LOC (" + fmtDelta(raw.net_loc) + " net) · " +
    "errors " + fmtInt(raw.start_errors) + " → " + fmtInt(raw.end_errors) +
    " · hover to probe, click row to inspect commit"
  );
}

function bindToolbar(root, opts, handlers) {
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
}

function bindSpectrogram(root, model, slice, opts, handlers) {
  const canvas = root.querySelector("#wf-canvas");
  const wrap = root.querySelector("#wf-canvas-wrap");
  const probe = root.querySelector("#wf-probe");
  const tip = document.getElementById("chart-tip");
  if (!canvas || !wrap) return;
  const state = {
    canvas,
    wrap,
    probe,
    tip,
    model,
    slice,
    opts,
    handlers,
    idleText: buildIdleProbe(model, slice),
    hover: { row: -1, fileIdx: -1 },
    selectedRow: opts.selectedRow,
    brush: { active: false, startX: 0, endX: 0, moved: false, clickRow: -1 },
    dims: null,
  };
  bindCanvasInteraction(state, {
    onHideTip: () => { if (tip) tip.style.display = "none"; },
    onBrushMove: () => updateBrushProbe(state),
    onHoverChange: () => updateHoverProbe(state),
    onHoverLeave: () => { probe.textContent = state.idleText; },
    onPointerTip: event => updateHoverTooltip(state, event),
    onSelectRow: rowIdx => selectCommitRow(state, rowIdx),
    onBrushZoom: (lo, hi) => {
      opts.zoom = { prefix: "", range: [lo, hi] };
      handlers.rerender();
    },
  });
  bindNavAndInspector(root, model, opts, handlers);
}

function bindNavAndInspector(root, model, opts, handlers) {
  const reset = root.querySelector("#wf-reset-zoom");
  if (reset) {
    reset.onclick = () => {
      opts.zoom = { prefix: "", range: null };
      handlers.rerender();
    };
  }
  root.querySelectorAll("[data-zoom-prefix]").forEach(el => {
    el.onclick = () => {
      opts.zoom = { prefix: el.getAttribute("data-zoom-prefix") || "", range: null };
      handlers.rerender();
    };
  });
  root.querySelectorAll("[data-open-file]").forEach(el => {
    el.onclick = () => handlers.openFile(el.getAttribute("data-open-file"), 1);
  });
  const unpin = root.querySelector("#wf-unpin");
  if (unpin) {
    unpin.onclick = () => {
      opts.selectedRow = -1;
      handlers.rerender();
    };
  }
  const prevBtn = root.querySelector("#wf-prev-row");
  if (prevBtn) {
    prevBtn.onclick = () => {
      if (opts.selectedRow > 0) {
        opts.selectedRow--;
        handlers.rerender();
      }
    };
  }
  const nextBtn = root.querySelector("#wf-next-row");
  if (nextBtn) {
    nextBtn.onclick = () => {
      if (opts.selectedRow >= 0 && opts.selectedRow < model.numRows - 1) {
        opts.selectedRow++;
        handlers.rerender();
      }
    };
  }
}

function selectCommitRow(state, rowIdx) {
  if (rowIdx < 0 || rowIdx >= state.model.numRows) return;
  state.opts.selectedRow = state.opts.selectedRow === rowIdx ? -1 : rowIdx;
  state.handlers.rerender();
}

function updateBrushProbe(state) {
  const lo = fileIndexAtFrac(state.slice, Math.min(state.brush.startX, state.brush.endX) / state.dims.specW);
  const hi = fileIndexAtFrac(state.slice, Math.max(state.brush.startX, state.brush.endX) / state.dims.specW);
  if (lo < 0 || hi < lo) return;
  const count = hi - lo + 1;
  state.probe.textContent = "Zoom selection: " + count + " files (" + state.model.files[lo].path + " .. " + state.model.files[hi].path + ")";
}

function updateHoverProbe(state) {
  const { row: r, fileIdx: f } = state.hover;
  if (r < 0) {
    state.probe.textContent = state.idleText;
    return;
  }
  const row = state.model.rows[r];
  const subj = row.subject ? " — " + row.subject : "";
  if (f < 0) {
    state.probe.textContent = row.range + " · " + row.date + " (" + row.sha + ")" + subj;
    return;
  }
  const file = state.model.files[f];
  const loc = state.model.locMatrix[r * state.model.numFiles + f];
  const ch = findRowChange(row.changes, f);
  const delta = ch ? "  +" + fmtInt(ch[2]) + "/-" + fmtInt(ch[3]) : "";
  state.probe.textContent = file.path + " (" + fmtInt(loc) + " LOC" + delta + ")  ·  " + row.date + " " + row.sha + subj;
}

function updateHoverTooltip(state, event) {
  const tip = state.tip;
  const { row: r, fileIdx: f } = state.hover;
  if (!tip || r < 0 || f < 0) {
    if (tip) tip.style.display = "none";
    return;
  }
  const row = state.model.rows[r];
  const ch = findRowChange(row.changes, f);
  if (!ch || (ch[2] === 0 && ch[3] === 0)) {
    tip.style.display = "none";
    return;
  }
  const file = state.model.files[f];
  const subjLine = row.subject ? "\n" + row.subject : "";
  tip.textContent =
    file.path + "\n" +
    "+" + fmtInt(ch[2]) + " / -" + fmtInt(ch[3]) + " LOC (now " + fmtInt(ch[1]) + ")\n" +
    row.range + " · " + row.date + " (" + row.sha + ")" + subjLine;
  tip.style.display = "block";
  tip.style.left = Math.min(window.innerWidth - 320, event.clientX + 14) + "px";
  tip.style.top = Math.max(12, event.clientY - 72) + "px";
}

function buildInspectorHTML(model, slice, selectedRow) {
  if (selectedRow >= 0) {
    return buildCommitInspector(model, slice, selectedRow);
  }
  return buildSliceTopFiles(model, slice);
}

function buildCommitInspector(model, slice, rowIdx) {
  const row = model.rows[rowIdx];
  const items = [];
  const changes = row.changes || [];
  for (let i = 0; i < changes.length; i++) {
    const [fIdx, curLOC, add, del] = changes[i];
    if (fIdx < slice.lo || fIdx > slice.hi) continue;
    if (add === 0 && del === 0) continue;
    items.push({ file: model.files[fIdx], curLOC, add, del, churn: add + del });
  }
  items.sort((a, b) => b.churn - a.churn);
  const rowsHTML = items.map(it => inspectorFileRow(it.file.path, it.curLOC, it.add, it.del, it.file.end_loc > 0));
  const title = row.range + " · " + row.sha + " · " + row.date + (row.subject ? " — " + row.subject : "");
  const controls =
    '<span class="wf-insp-actions">' +
      '<button type="button" class="btn btn-mini" id="wf-prev-row"' + (rowIdx === 0 ? " disabled" : "") + ">← Prev</button>" +
      '<button type="button" class="btn btn-mini" id="wf-next-row"' + (rowIdx >= model.numRows - 1 ? " disabled" : "") + ">Next →</button>" +
      '<button type="button" class="btn btn-mini" id="wf-unpin">Close</button>' +
    "</span>";
  const body = rowsHTML.length > 0
    ? '<table class="data-table"><thead><tr><th>File</th><th class="num">LOC at commit</th><th class="num">Added</th><th class="num">Deleted</th></tr></thead><tbody>' + rowsHTML.join("") + "</tbody></table>"
    : '<div class="empty-state">No file edits inside the zoomed slice on this commit.</div>';
  return '<section class="section"><h2><span>' + esc(title) + "</span>" + controls + "</h2>" + body + "</section>";
}

function buildSliceTopFiles(model, slice) {
  const items = [];
  for (let f = slice.lo; f <= slice.hi; f++) {
    const file = model.files[f];
    const churn = (file.total_add || 0) + (file.total_del || 0);
    if (churn > 0) items.push({ file, churn });
  }
  items.sort((a, b) => b.churn - a.churn);
  const shown = items.slice(0, 20);
  if (shown.length === 0) return "";
  const rowsHTML = shown.map(it => inspectorFileRow(it.file.path, it.file.end_loc, it.file.total_add, it.file.total_del, it.file.end_loc > 0));
  return (
    '<section class="section">' +
      '<h2>Most active files in view <span class="hint">top ' + shown.length + " of " + fmtInt(items.length) + " by churn · click commit row above to pin</span></h2>" +
      '<table class="data-table"><thead><tr><th>File</th><th class="num">Current LOC</th><th class="num">Total +</th><th class="num">Total -</th></tr></thead><tbody>' +
        rowsHTML.join("") +
      "</tbody></table>" +
    "</section>"
  );
}

function inspectorFileRow(path, loc, add, del, canOpen) {
  const nameCell = canOpen
    ? '<button type="button" class="link-btn mono" data-open-file="' + esc(path) + '">' + esc(path) + "</button>"
    : '<span class="mono muted">' + esc(path) + "</span>";
  const locText = loc > 0 ? fmtInt(loc) : '<span class="muted">deleted</span>';
  const addText = add > 0 ? '<span class="wf-add-txt">+' + fmtInt(add) + "</span>" : '<span class="muted">0</span>';
  const delText = del > 0 ? '<span class="wf-del-txt">-' + fmtInt(del) + "</span>" : '<span class="muted">0</span>';
  return "<tr><td>" + nameCell + '</td><td class="num">' + locText + '</td><td class="num">' + addText + '</td><td class="num">' + delText + "</td></tr>";
}

export function handleWaterfallKey(event, opts, wfData, rerender) {
  if (!wfData || opts.selectedRow < 0) return;
  const rows = wfData.rows || [];
  if (event.key === "ArrowUp" && opts.selectedRow > 0) {
    event.preventDefault();
    opts.selectedRow--;
    rerender();
  } else if (event.key === "ArrowDown" && opts.selectedRow < rows.length - 1) {
    event.preventDefault();
    opts.selectedRow++;
    rerender();
  }
}

export function handleWaterfallEscape(opts, rerender) {
  if (opts.selectedRow >= 0) {
    opts.selectedRow = -1;
    rerender();
    return;
  }
  const zoom = opts.zoom;
  if (zoom && zoom.range) {
    opts.zoom = { prefix: "", range: null };
    rerender();
    return;
  }
  if (zoom && zoom.prefix) {
    const slash = zoom.prefix.lastIndexOf("/");
    opts.zoom = { prefix: slash > 0 ? zoom.prefix.slice(0, slash) : "", range: null };
    rerender();
  }
}
