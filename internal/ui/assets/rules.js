import { esc, sevTag, viewHeader } from "./format.js";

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
