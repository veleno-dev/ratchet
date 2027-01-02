export function esc(value) {
  return String(value == null ? "" : value).replace(/[&<>"']/g, escapeChar);
}

function escapeChar(ch) {
  switch (ch) {
    case "&": return "&amp;";
    case "<": return "&lt;";
    case ">": return "&gt;";
    case '"': return "&quot;";
    default: return "&#39;";
  }
}

export function fmtInt(num) {
  return Number(num || 0).toLocaleString("en-US");
}

export function fmtDelta(num) {
  const n = Number(num || 0);
  if (n > 0) return "+" + fmtInt(n);
  return fmtInt(n);
}

export function sevTag(severity) {
  if (severity === "warn") {
    return '<span class="tag warn">WARN</span>';
  }
  if (severity === "off") {
    return '<span class="tag off">OFF</span>';
  }
  return '<span class="tag err">FAIL</span>';
}

export function passTag(pass, warnings) {
  if (!pass) {
    return '<span class="tag err">FAIL</span>';
  }
  if (warnings > 0) {
    return '<span class="tag warn">PASS · ' + fmtInt(warnings) + " warn</span>";
  }
  return '<span class="tag ok">PASS</span>';
}

export function viewHeader(repoName, section, title, subtitle, rightHTML) {
  const right = rightHTML ? "<div>" + rightHTML + "</div>" : "";
  return (
    '<div class="breadcrumb">' + esc(repoName || "repo") + " / " + esc(section) + "</div>" +
    '<div class="view-head">' +
      "<div><h1>" + esc(title) + "</h1>" +
      (subtitle ? '<p class="view-sub">' + esc(subtitle) + "</p>" : "") +
      "</div>" + right +
    "</div>"
  );
}

export function renderViolationsTable(violations, emptyText) {
  if (!violations || violations.length === 0) {
    return '<div class="empty-state">' + esc(emptyText || "No findings.") + "</div>";
  }
  const rows = [];
  for (let i = 0; i < violations.length; i++) {
    const v = violations[i];
    const loc = violationLoc(v);
    const msg = stripLocPrefix(v.message || "", loc);
    const fix = v.fix ? '<div class="fix-hint">' + esc(v.fix) + "</div>" : "";
    rows.push(
      '<tr class="clickable" data-viol-idx="' + i + '">' +
        "<td>" + sevTag(v.severity || "error") + "</td>" +
        '<td class="mono">' + esc(v.rule) + "</td>" +
        '<td class="mono">' + esc(loc) + "</td>" +
        '<td class="msg-cell">' + esc(msg) + fix + "</td>" +
      "</tr>"
    );
  }
  return (
    '<table class="data-table">' +
      "<thead><tr><th>Level</th><th>Rule</th><th>Location</th><th>Detail</th></tr></thead>" +
      "<tbody>" + rows.join("") + "</tbody>" +
    "</table>"
  );
}

function violationLoc(v) {
  if (!v.file) return v.target;
  if (v.line) return v.file + ":" + v.line;
  return v.file;
}

function stripLocPrefix(msg, loc) {
  if (!loc) return msg;
  const prefix = loc + ": ";
  if (msg.indexOf(prefix) === 0) {
    return msg.slice(prefix.length);
  }
  return msg;
}

export function metricCell(label, val, sub, cls) {
  return (
    '<div class="metric-cell">' +
      '<div class="metric-label">' + esc(label) + "</div>" +
      '<div class="metric-val ' + (cls || "") + '">' + esc(val) + "</div>" +
      '<div class="metric-sub">' + esc(sub) + "</div>" +
    "</div>"
  );
}

export async function fetchJSON(url) {
  const res = await fetch(url, { cache: "no-store" });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data && data.error ? data.error : "HTTP " + res.status);
  }
  return data;
}
