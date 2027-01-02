export function prepareWaterfallModel(raw) {
  const files = raw.files || [];
  const rows = raw.rows || [];
  const numFiles = files.length;
  const numRows = rows.length;
  const locMatrix = new Int32Array(numRows * numFiles);
  if (numRows > 0 && numFiles > 0) {
    const init = raw.init || [];
    for (let i = 0; i < init.length; i++) {
      locMatrix[init[i][0]] = init[i][1];
    }
    for (let r = 1; r < numRows; r++) {
      locMatrix.copyWithin(r * numFiles, (r - 1) * numFiles, r * numFiles);
      const changes = rows[r].changes || [];
      for (let i = 0; i < changes.length; i++) {
        locMatrix[r * numFiles + changes[i][0]] = changes[i][1];
      }
    }
  }
  let maxRowNet = 1;
  for (let r = 1; r < numRows; r++) {
    const absNet = Math.abs(rows[r].net || 0);
    if (absNet > maxRowNet) maxRowNet = absNet;
  }
  return { raw, files, rows, numFiles, numRows, locMatrix, maxRowNet };
}

export function resolveSlice(model, zoom) {
  const bounds = resolveFileBounds(model.files, zoom);
  const lo = bounds.lo;
  const hi = bounds.hi;
  const count = Math.max(0, hi - lo + 1);
  const spans = new Float64Array(count + 1);
  let totalPeak = 0;
  for (let f = lo; f <= hi; f++) {
    totalPeak += Math.max(1, model.files[f].peak_loc || 1);
  }
  if (totalPeak < 1) totalPeak = 1;
  let acc = 0;
  for (let f = lo; f <= hi; f++) {
    acc += Math.max(1, model.files[f].peak_loc || 1);
    spans[f - lo + 1] = acc / totalPeak;
  }
  const scale = computeSliceScale(model.rows, lo, hi);
  const basePrefix = zoom && zoom.prefix ? zoom.prefix : commonDirPrefix(model.files, lo, hi);
  const segments = buildAxisSegments(model.files, lo, hi, spans, basePrefix);
  return {
    lo,
    hi,
    count,
    spans,
    totalPeak,
    basePrefix,
    segments,
    scaleCap: scale.scaleCap,
    maxMag: scale.maxMag,
  };
}

function resolveFileBounds(files, zoom) {
  if (files.length === 0) return { lo: 0, hi: -1 };
  if (zoom && zoom.range) {
    const lo = Math.max(0, Math.min(files.length - 1, zoom.range[0]));
    const hi = Math.max(lo, Math.min(files.length - 1, zoom.range[1]));
    return { lo, hi };
  }
  if (zoom && zoom.prefix) {
    const pref = zoom.prefix + "/";
    let lo = -1;
    let hi = -1;
    for (let i = 0; i < files.length; i++) {
      const p = files[i].path;
      if (p === zoom.prefix || p.indexOf(pref) === 0) {
        if (lo < 0) lo = i;
        hi = i;
      }
    }
    if (lo >= 0) return { lo, hi };
  }
  return { lo: 0, hi: files.length - 1 };
}

export function fileIndexAtFrac(slice, frac) {
  if (slice.count <= 0) return -1;
  const clamped = Math.max(0, Math.min(0.999999999, frac));
  let lo = 0;
  let hi = slice.count - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (slice.spans[mid + 1] <= clamped) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }
  return slice.lo + lo;
}

export function findRowChange(changes, fileIdx) {
  if (!changes || changes.length === 0) return null;
  let lo = 0;
  let hi = changes.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const cur = changes[mid][0];
    if (cur === fileIdx) return changes[mid];
    if (cur < fileIdx) {
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return null;
}

export function changeMagnitude(add, del) {
  if (add === 0 && del === 0) return 0;
  const net = add - del;
  if (net !== 0) return Math.abs(net);
  return add;
}

function computeSliceScale(rows, lo, hi) {
  const mags = [];
  let maxMag = 0;
  for (let r = 0; r < rows.length; r++) {
    const changes = rows[r].changes;
    if (!changes) continue;
    for (let i = 0; i < changes.length; i++) {
      const idx = changes[i][0];
      if (idx < lo || idx > hi) continue;
      const mag = changeMagnitude(changes[i][2], changes[i][3]);
      if (mag <= 0) continue;
      mags.push(mag);
      if (mag > maxMag) maxMag = mag;
    }
  }
  if (mags.length < 20 || maxMag <= 1) {
    return { scaleCap: maxMag, maxMag };
  }
  mags.sort((a, b) => a - b);
  const p95Idx = Math.min(mags.length - 1, Math.max(0, Math.ceil(mags.length * 0.95) - 1));
  const p95 = Math.max(1, mags[p95Idx]);
  const scaleCap = maxMag >= p95 * 1.5 ? p95 : maxMag;
  return { scaleCap, maxMag };
}

function commonDirPrefix(files, lo, hi) {
  if (lo > hi) return "";
  const firstParts = dirParts(files[lo].path);
  let shared = firstParts.length;
  for (let i = lo + 1; i <= hi && shared > 0; i++) {
    const parts = dirParts(files[i].path);
    const limit = Math.min(shared, parts.length);
    let k = 0;
    while (k < limit && firstParts[k] === parts[k]) k++;
    shared = k;
  }
  return firstParts.slice(0, shared).join("/");
}

function dirParts(filePath) {
  const slash = filePath.lastIndexOf("/");
  if (slash <= 0) return [];
  return filePath.slice(0, slash).split("/");
}

function buildAxisSegments(files, lo, hi, spans, basePrefix) {
  if (lo > hi) return [];
  let segs = groupChildren(files, lo, hi, spans, basePrefix);
  for (let pass = 0; pass < 3; pass++) {
    const idx = findDominantDir(segs);
    if (idx < 0) break;
    const dom = segs[idx];
    const expanded = groupChildren(files, dom.lo, dom.hi, spans, dom.prefix);
    if (expanded.length <= 1) break;
    segs = segs.slice(0, idx).concat(expanded, segs.slice(idx + 1));
  }
  const baseCounts = countSegmentBasenames(segs);
  for (let i = 0; i < segs.length; i++) {
    segs[i].label = formatSegmentLabel(segs[i], basePrefix, baseCounts);
  }
  return segs;
}

function countSegmentBasenames(segs) {
  const counts = {};
  for (let i = 0; i < segs.length; i++) {
    const base = pathBase(segs[i].prefix);
    counts[base] = (counts[base] || 0) + 1;
  }
  return counts;
}

function pathBase(p) {
  const slash = p.lastIndexOf("/");
  return slash >= 0 ? p.slice(slash + 1) : p;
}

function findDominantDir(segs) {
  for (let i = 0; i < segs.length; i++) {
    const s = segs[i];
    if (s.isDir && (s.endFrac - s.startFrac) > 0.62 && (s.hi - s.lo) >= 1) {
      return i;
    }
  }
  return -1;
}

function groupChildren(files, lo, hi, spans, basePrefix) {
  const pref = basePrefix ? basePrefix + "/" : "";
  const out = [];
  let cur = null;
  for (let f = lo; f <= hi; f++) {
    const path = files[f].path;
    const rel = pref && path.indexOf(pref) === 0 ? path.slice(pref.length) : path;
    const slash = rel.indexOf("/");
    const isDir = slash >= 0;
    const childKey = isDir ? (pref + rel.slice(0, slash)) : path;
    const startFrac = spans[f - lo];
    const endFrac = spans[f - lo + 1];
    if (cur && cur.isDir && isDir && cur.prefix === childKey) {
      cur.hi = f;
      cur.endFrac = endFrac;
    } else {
      cur = { prefix: childKey, isDir, lo: f, hi: f, startFrac, endFrac, label: "" };
      out.push(cur);
    }
  }
  return out;
}

function formatSegmentLabel(seg, basePrefix, baseCounts) {
  const base = pathBase(seg.prefix);
  if (baseCounts[base] === 1) return base;
  if (!basePrefix) return seg.prefix;
  const pref = basePrefix + "/";
  if (seg.prefix.indexOf(pref) === 0) {
    return seg.prefix.slice(pref.length);
  }
  return seg.prefix;
}

export function heatColor(add, del, scaleCap, isLight) {
  const mag = changeMagnitude(add, del);
  const over = scaleCap > 0 && mag > scaleCap;
  let t = 0.5;
  if (over) {
    t = 1;
  } else if (scaleCap > 1) {
    t = Math.min(1, Math.max(0.14, Math.sqrt(mag) / Math.sqrt(scaleCap)));
  }
  const net = add - del;
  if (net > 0) {
    const stops = isLight
      ? [[201, 136, 26], [217, 84, 30], [201, 29, 43]]
      : [[212, 160, 62], [240, 114, 48], [255, 61, 71]];
    return { fill: sampleRamp(stops, t), over, kind: "grow" };
  }
  if (net < 0) {
    const stops = isLight
      ? [[66, 152, 102], [24, 138, 78], [13, 117, 60]]
      : [[54, 154, 98], [38, 198, 114], [46, 245, 146]];
    return { fill: sampleRamp(stops, t), over, kind: "shrink" };
  }
  const stops = isLight
    ? [[32, 134, 166], [0, 111, 140], [0, 92, 120]]
    : [[58, 168, 204], [58, 212, 242], [96, 238, 255]];
  return { fill: sampleRamp(stops, t), over, kind: "rewrite" };
}

function sampleRamp(stops, t) {
  const scaled = t * (stops.length - 1);
  const i = Math.min(stops.length - 2, Math.floor(scaled));
  const local = scaled - i;
  const a = stops[i];
  const b = stops[i + 1];
  const r = Math.round(a[0] + (b[0] - a[0]) * local);
  const g = Math.round(a[1] + (b[1] - a[1]) * local);
  const bl = Math.round(a[2] + (b[2] - a[2]) * local);
  return "rgb(" + r + "," + g + "," + bl + ")";
}
