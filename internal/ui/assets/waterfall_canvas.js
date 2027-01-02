import { fmtDelta, fmtInt } from "./format.js";
import { changeMagnitude, fileIndexAtFrac, heatColor } from "./waterfall_model.js";

export const MARGIN_WIDTH = 276;

export function computeRowHeight(numRows) {
  if (numRows <= 36) return 15;
  if (numRows <= 65) return 12;
  if (numRows <= 120) return 9;
  if (numRows <= 220) return 7;
  return 6;
}

export function drawWaterfallCanvas(canvas, ctxState) {
  const { model, slice, hover, selectedRow, brush } = ctxState;
  const dpr = window.devicePixelRatio || 1;
  const totalW = Math.max(600, Math.floor(canvas.parentElement.clientWidth));
  const rowH = computeRowHeight(model.numRows);
  const totalH = Math.max(48, model.numRows * rowH);
  if (canvas.width !== Math.round(totalW * dpr) || canvas.height !== Math.round(totalH * dpr)) {
    canvas.width = Math.round(totalW * dpr);
    canvas.height = Math.round(totalH * dpr);
    canvas.style.width = totalW + "px";
    canvas.style.height = totalH + "px";
  }
  const specW = Math.max(240, totalW - MARGIN_WIDTH);
  const g = canvas.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  const theme = readCanvasTheme();
  const dims = { totalW, totalH, specW, rowH };
  const rc = { g, model, slice, dims, theme, hover, selectedRow, brush };

  g.fillStyle = theme.bg;
  g.fillRect(0, 0, totalW, totalH);
  drawSpectrogramBody(rc);
  drawSegmentGuides(rc);
  drawMarginColumns(rc);
  drawOverlays(rc);
  return dims;
}

function readCanvasTheme() {
  const isLight = document.documentElement.dataset.theme === "light";
  if (isLight) {
    return {
      isLight: true,
      bg: "#f8f8f6",
      silhouette: "#e5e6ea",
      guide: "rgba(0,0,0,0.075)",
      divider: "rgba(0,0,0,0.16)",
      muted: "#62626c",
      ink: "#151517",
      ok: "#1b8a5a",
      amber: "#976200",
      danger: "#c43b3b",
      cyan: "#006f8c",
      peakGlint: "rgba(255,255,255,0.85)",
      hoverRow: "rgba(0,0,0,0.045)",
      hoverCol: "rgba(0,0,0,0.06)",
      selRow: "rgba(151,98,0,0.14)",
      selBorder: "#976200",
      brushFill: "rgba(151,98,0,0.16)",
      brushStroke: "#976200",
    };
  }
  return {
    isLight: false,
    bg: "#0e0f13",
    silhouette: "#1d2029",
    guide: "rgba(255,255,255,0.06)",
    divider: "rgba(255,255,255,0.14)",
    muted: "#7e8a9a",
    ink: "#eef2f6",
    ok: "#3ec98c",
    amber: "#e4ab54",
    danger: "#e56464",
    cyan: "#4cd4f0",
    peakGlint: "rgba(255,245,235,0.72)",
    hoverRow: "rgba(255,255,255,0.055)",
    hoverCol: "rgba(255,255,255,0.07)",
    selRow: "rgba(228,171,84,0.14)",
    selBorder: "#e4ab54",
    brushFill: "rgba(228,171,84,0.18)",
    brushStroke: "#e4ab54",
  };
}

function drawSpectrogramBody(rc) {
  const { rowH } = rc.dims;
  const barH = rowH >= 10 ? rowH - 1 : rowH;
  for (let r = 0; r < rc.model.numRows; r++) {
    const y = r * rowH;
    drawRowSilhouette(rc, r, y, barH);
    drawRowDeltas(rc, r, y, barH);
  }
}

function drawRowSilhouette(rc, rowIdx, y, barH) {
  const { g, model, slice } = rc;
  const offset = rowIdx * model.numFiles;
  g.fillStyle = rc.theme.silhouette;
  let runStart = -1;
  for (let f = slice.lo; f <= slice.hi; f++) {
    const loc = model.locMatrix[offset + f];
    if (loc > 0) {
      if (runStart < 0) runStart = f;
    } else if (runStart >= 0) {
      fillFileRange(rc, runStart, f - 1, y, barH);
      runStart = -1;
    }
  }
  if (runStart >= 0) {
    fillFileRange(rc, runStart, slice.hi, y, barH);
  }
}

function fillFileRange(rc, firstFile, lastFile, y, barH) {
  const { slice, dims } = rc;
  const x0 = slice.spans[firstFile - slice.lo] * dims.specW;
  const x1 = slice.spans[lastFile - slice.lo + 1] * dims.specW;
  rc.g.fillRect(x0, y, Math.max(1, x1 - x0), barH);
}

function drawRowDeltas(rc, rowIdx, y, barH) {
  const { g, slice, dims, theme } = rc;
  const changes = rc.model.rows[rowIdx].changes;
  if (!changes || changes.length === 0) return;
  for (let i = 0; i < changes.length; i++) {
    const fIdx = changes[i][0];
    if (fIdx < slice.lo || fIdx > slice.hi) continue;
    const add = changes[i][2];
    const del = changes[i][3];
    if (changeMagnitude(add, del) <= 0) continue;
    const x0 = slice.spans[fIdx - slice.lo] * dims.specW;
    const x1 = slice.spans[fIdx - slice.lo + 1] * dims.specW;
    const w = Math.max(2, x1 - x0);
    const col = heatColor(add, del, slice.scaleCap, theme.isLight);
    g.fillStyle = col.fill;
    g.fillRect(x0, y, w, barH);
    if (col.over) {
      g.fillStyle = theme.peakGlint;
      g.fillRect(x0, y, w, Math.min(2, barH));
    }
  }
}

function drawSegmentGuides(rc) {
  const { g, slice, dims, theme } = rc;
  g.strokeStyle = theme.guide;
  g.lineWidth = 1;
  g.beginPath();
  for (let i = 1; i < slice.segments.length; i++) {
    const x = Math.round(slice.segments[i].startFrac * dims.specW) + 0.5;
    g.moveTo(x, 0);
    g.lineTo(x, dims.totalH);
  }
  g.stroke();
  g.strokeStyle = theme.divider;
  g.beginPath();
  const mx = Math.round(dims.specW) + 0.5;
  g.moveTo(mx, 0);
  g.lineTo(mx, dims.totalH);
  g.stroke();
}

function drawMarginColumns(rc) {
  const { g, model, dims, hover, selectedRow } = rc;
  const labelStride = dims.rowH >= 11 ? 1 : Math.ceil(12 / dims.rowH);
  const sqrtMax = Math.sqrt(model.maxRowNet);
  g.font = '10.5px "B612 Mono", ui-monospace, monospace';
  g.textBaseline = "middle";
  for (let r = 0; r < model.numRows; r++) {
    const row = model.rows[r];
    const y = r * dims.rowH;
    if (r > 0 && row.net !== 0) {
      drawNetBar(rc, row.net, sqrtMax, y);
    }
    const showText = r === 0 || r === model.numRows - 1 || r === hover.row || r === selectedRow || r % labelStride === 0;
    if (showText) {
      drawMarginText(rc, row, r, y + dims.rowH * 0.5);
    }
  }
}

function drawNetBar(rc, net, sqrtMax, y) {
  const { g, dims, theme } = rc;
  const centerX = dims.specW + 167;
  const len = Math.max(2, (Math.sqrt(Math.abs(net)) / sqrtMax) * 20);
  const bh = Math.max(3, Math.min(8, dims.rowH - 3));
  const by = y + (dims.rowH - bh) * 0.5;
  if (net < 0) {
    g.fillStyle = theme.ok;
    g.fillRect(centerX - len, by, len, bh);
  } else {
    g.fillStyle = net >= 500 ? theme.danger : theme.amber;
    g.fillRect(centerX, by, len, bh);
  }
}

function drawMarginText(rc, row, r, cy) {
  const { g, dims, theme } = rc;
  g.textAlign = "left";
  g.fillStyle = theme.muted;
  g.fillText(row.range, dims.specW + 8, cy);
  g.fillText(row.date, dims.specW + 66, cy);
  g.textAlign = "right";
  g.fillStyle = netTextColor(row, r, theme);
  g.fillText(r === 0 ? "—" : fmtDelta(row.net), dims.specW + 234, cy);
  g.fillStyle = row.errors > 0 ? theme.danger : theme.ok;
  g.fillText(fmtInt(row.errors), dims.specW + MARGIN_WIDTH - 8, cy);
}

function netTextColor(row, r, theme) {
  if (r === 0) return theme.muted;
  if (row.net === 0) return (row.added > 0 || row.deleted > 0) ? theme.cyan : theme.muted;
  if (row.net < 0) return theme.ok;
  return row.net >= 500 ? theme.danger : theme.amber;
}

function drawOverlays(rc) {
  const { g, slice, dims, theme, hover, selectedRow, brush } = rc;
  const { totalW, totalH, specW, rowH } = dims;
  if (selectedRow >= 0) {
    const sy = selectedRow * rowH;
    g.fillStyle = theme.selRow;
    g.fillRect(0, sy, totalW, rowH);
    g.strokeStyle = theme.selBorder;
    g.lineWidth = 1;
    g.strokeRect(0.5, sy + 0.5, totalW - 1, Math.max(1, rowH - 1));
  }
  if (hover.row >= 0 && !brush.active) {
    g.fillStyle = theme.hoverRow;
    g.fillRect(0, hover.row * rowH, totalW, rowH);
  }
  if (hover.fileIdx >= slice.lo && hover.fileIdx <= slice.hi && !brush.active) {
    const x0 = slice.spans[hover.fileIdx - slice.lo] * specW;
    const x1 = slice.spans[hover.fileIdx - slice.lo + 1] * specW;
    g.fillStyle = theme.hoverCol;
    g.fillRect(x0, 0, Math.max(2, x1 - x0), totalH);
  }
  if (brush.active) {
    const lo = Math.min(brush.startX, brush.endX);
    const hi = Math.max(brush.startX, brush.endX);
    g.fillStyle = theme.brushFill;
    g.fillRect(lo, 0, Math.max(2, hi - lo), totalH);
    g.strokeStyle = theme.brushStroke;
    g.lineWidth = 1;
    g.strokeRect(lo + 0.5, 0.5, Math.max(1, hi - lo - 1), totalH - 1);
  }
}

export function bindCanvasInteraction(state, callbacks) {
  const { canvas, wrap } = state;
  const redraw = () => {
    state.dims = drawWaterfallCanvas(canvas, state);
  };
  redraw();
  const ro = new ResizeObserver(redraw);
  ro.observe(wrap);
  canvas.onmousedown = event => startCanvasBrush(state, event, redraw, callbacks);
  canvas.onmousemove = event => moveCanvasPointer(state, event, redraw, callbacks);
  canvas.onmouseleave = () => leaveCanvasPointer(state, redraw, callbacks);
  const onMouseUp = () => endCanvasBrush(state, redraw, callbacks);
  window.addEventListener("mouseup", onMouseUp);
  wrap._cleanupWaterfall = () => {
    ro.disconnect();
    window.removeEventListener("mouseup", onMouseUp);
    callbacks.onHideTip();
  };
}

function canvasCoords(canvas, event) {
  const rect = canvas.getBoundingClientRect();
  return { x: event.clientX - rect.left, y: event.clientY - rect.top };
}

function startCanvasBrush(state, event, redraw, callbacks) {
  if (event.button !== 0 || !state.dims) return;
  const pt = canvasCoords(state.canvas, event);
  const clickRow = Math.floor(pt.y / state.dims.rowH);
  if (pt.x > state.dims.specW) {
    callbacks.onSelectRow(clickRow);
    return;
  }
  const x = Math.max(0, Math.min(state.dims.specW, pt.x));
  state.brush = { active: true, startX: x, endX: x, moved: false, clickRow };
  event.preventDefault();
  redraw();
}

function moveCanvasPointer(state, event, redraw, callbacks) {
  if (!state.dims) return;
  const pt = canvasCoords(state.canvas, event);
  if (state.brush.active) {
    const x = Math.max(0, Math.min(state.dims.specW, pt.x));
    if (Math.abs(x - state.brush.startX) > 6) state.brush.moved = true;
    state.brush.endX = x;
    callbacks.onHideTip();
    callbacks.onBrushMove();
    redraw();
    return;
  }
  const rowIdx = Math.floor(pt.y / state.dims.rowH);
  const validRow = rowIdx >= 0 && rowIdx < state.model.numRows ? rowIdx : -1;
  const fileIdx = pt.x <= state.dims.specW ? fileIndexAtFrac(state.slice, pt.x / state.dims.specW) : -1;
  if (validRow !== state.hover.row || fileIdx !== state.hover.fileIdx) {
    state.hover = { row: validRow, fileIdx };
    redraw();
    callbacks.onHoverChange();
  }
  callbacks.onPointerTip(event);
}

function leaveCanvasPointer(state, redraw, callbacks) {
  callbacks.onHideTip();
  if (state.brush.active) return;
  state.hover = { row: -1, fileIdx: -1 };
  callbacks.onHoverLeave();
  redraw();
}

function endCanvasBrush(state, redraw, callbacks) {
  if (!state.brush.active) return;
  const b = state.brush;
  state.brush = { active: false, startX: 0, endX: 0, moved: false, clickRow: -1 };
  if (!b.moved) {
    callbacks.onSelectRow(b.clickRow);
    return;
  }
  const lo = fileIndexAtFrac(state.slice, Math.min(b.startX, b.endX) / state.dims.specW);
  const hi = fileIndexAtFrac(state.slice, Math.max(b.startX, b.endX) / state.dims.specW);
  if (lo >= 0 && hi >= lo) {
    callbacks.onBrushZoom(lo, hi);
    return;
  }
  redraw();
}
