import { esc, fetchJSON } from "./format.js";

const RECENT_KEY = "ratchet-recent-repos";

export function initRepoPicker(opts) {
  const modal = document.getElementById("repo-modal");
  const search = document.getElementById("repo-search");
  const body = document.getElementById("repo-modal-body");
  const tabList = document.getElementById("repo-tab-list");
  const tabBrowse = document.getElementById("repo-tab-browse");
  const ctx = {
    mode: "list",
    repos: [],
    browse: null,
    opts,
    modal,
    search,
    body,
    tabList,
    tabBrowse,
  };
  bindPickerChrome(ctx);
  return {
    open: () => openPicker(ctx),
    close: () => closePicker(ctx),
    isOpen: () => modal.classList.contains("open"),
  };
}

function bindPickerChrome(ctx) {
  document.getElementById("repo-close").onclick = () => closePicker(ctx);
  ctx.modal.onclick = event => {
    if (event.target === ctx.modal) closePicker(ctx);
  };
  ctx.tabList.onclick = () => switchTab(ctx, "list");
  ctx.tabBrowse.onclick = () => switchTab(ctx, "browse");
  ctx.search.oninput = () => renderPickerBody(ctx);
  ctx.search.onkeydown = event => {
    if (event.key === "Enter") handleEnter(ctx);
  };
  ctx.body.onclick = event => handleBodyClick(ctx, event);
}

async function openPicker(ctx) {
  ctx.modal.classList.add("open");
  ctx.modal.setAttribute("aria-hidden", "false");
  ctx.search.value = "";
  switchTab(ctx, "list");
  ctx.search.focus();
  if (ctx.repos.length === 0) {
    ctx.body.innerHTML = '<div class="loading-row">Discovering local repositories…</div>';
  }
  try {
    const data = await fetchJSON("/api/repos");
    ctx.repos = data.repos || [];
    renderPickerBody(ctx);
  } catch (err) {
    ctx.body.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

function closePicker(ctx) {
  ctx.modal.classList.remove("open");
  ctx.modal.setAttribute("aria-hidden", "true");
}

function switchTab(ctx, mode) {
  ctx.mode = mode;
  ctx.tabList.classList.toggle("active", mode === "list");
  ctx.tabBrowse.classList.toggle("active", mode === "browse");
  if (mode === "browse") {
    loadBrowseDir(ctx, ctx.opts.getCurrentDir() || "");
    return;
  }
  renderPickerBody(ctx);
}

async function loadBrowseDir(ctx, dirPath) {
  ctx.body.innerHTML = '<div class="loading-row">Loading folder…</div>';
  try {
    ctx.browse = await fetchJSON("/api/repos?browse=" + encodeURIComponent(dirPath));
    renderPickerBody(ctx);
  } catch (err) {
    ctx.body.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

function handleEnter(ctx) {
  const raw = ctx.search.value.trim();
  if (!raw) return;
  if (raw.startsWith("/") || raw.startsWith("~")) {
    pickPath(ctx, raw);
    return;
  }
  if (ctx.mode === "list") {
    const matches = filterRepoItems(ctx.repos, raw);
    if (matches.length > 0) pickPath(ctx, matches[0].path);
  }
}

function handleBodyClick(ctx, event) {
  const openBtn = event.target.closest("[data-open-dir]");
  if (openBtn) {
    pickPath(ctx, openBtn.getAttribute("data-open-dir"));
    return;
  }
  const navBtn = event.target.closest("[data-browse-dir]");
  if (navBtn) {
    loadBrowseDir(ctx, navBtn.getAttribute("data-browse-dir"));
  }
}

function pickPath(ctx, path) {
  saveRecentRepo(path);
  closePicker(ctx);
  ctx.opts.onSelect(path);
}

function renderPickerBody(ctx) {
  if (ctx.mode === "browse") {
    ctx.body.innerHTML = renderBrowseHTML(ctx.browse, ctx.search.value);
    return;
  }
  ctx.body.innerHTML = renderRepoListHTML(ctx.repos, ctx.search.value, ctx.opts.getCurrentDir());
}

function filterRepoItems(repos, rawQuery) {
  const q = (rawQuery || "").trim().toLowerCase();
  if (!q) return repos;
  return repos.filter(r => (r.group + "/" + r.name + " " + r.path).toLowerCase().indexOf(q) >= 0);
}

function renderRepoListHTML(repos, query, activePath) {
  const filtered = filterRepoItems(repos, query);
  const recentSet = loadRecentRepos();
  if (filtered.length === 0) {
    return '<div class="empty-state">No matching repositories. Paste an absolute or ~/ path and press Enter.</div>';
  }
  const rows = [];
  if (!query.trim()) {
    const recentItems = filtered.filter(r => recentSet.indexOf(r.path) >= 0);
    if (recentItems.length > 0) {
      rows.push('<div class="repo-group-head">Recent</div>');
      for (let i = 0; i < recentItems.length; i++) {
        rows.push(repoRowHTML(recentItems[i], activePath));
      }
    }
  }
  let lastGroup = "";
  for (let i = 0; i < filtered.length; i++) {
    const item = filtered[i];
    if (item.group !== lastGroup) {
      lastGroup = item.group;
      rows.push('<div class="repo-group-head">' + esc(lastGroup) + "</div>");
    }
    rows.push(repoRowHTML(item, activePath));
  }
  return '<div class="repo-list">' + rows.join("") + "</div>";
}

function repoRowHTML(item, activePath) {
  const isActive = item.path === activePath;
  const cls = isActive ? "repo-row active" : "repo-row";
  const badges = (item.has_config ? '<span class="tag ok">yaml</span>' : "") +
    (isActive ? '<span class="tag">active</span>' : "");
  return (
    '<button type="button" class="' + cls + '" data-open-dir="' + esc(item.path) + '">' +
      '<span class="repo-row-main"><span class="repo-row-name">' + esc(item.name) + '</span>' +
      '<span class="repo-row-path mono muted">' + esc(item.group) + "</span></span>" +
      '<span class="repo-row-badges">' + badges + "</span>" +
    "</button>"
  );
}

function renderBrowseHTML(data, query) {
  if (!data) return '<div class="loading-row">Loading folder…</div>';
  const q = (query || "").trim().toLowerCase();
  const entries = (data.entries || []).filter(e => !q || e.name.toLowerCase().indexOf(q) >= 0);
  const head = (
    '<div class="browse-bar">' +
      '<span class="mono browse-path">' + esc(data.current) + "</span>" +
      '<button type="button" class="btn" data-open-dir="' + esc(data.current) + '">Open folder</button>' +
    "</div>"
  );
  const rows = [];
  if (data.parent) {
    rows.push(
      '<button type="button" class="repo-row" data-browse-dir="' + esc(data.parent) + '">' +
        '<span class="mono muted">.. (parent folder)</span>' +
      "</button>"
    );
  }
  for (let i = 0; i < entries.length; i++) {
    rows.push(browseEntryHTML(entries[i]));
  }
  if (rows.length === 0) {
    rows.push('<div class="empty-state">No subfolders here.</div>');
  }
  return head + '<div class="repo-list">' + rows.join("") + "</div>";
}

function browseEntryHTML(entry) {
  const badges = (entry.is_git ? '<span class="tag">git</span>' : "") +
    (entry.has_config ? '<span class="tag ok">yaml</span>' : "");
  const openBtn = entry.is_git
    ? '<button type="button" class="btn btn-mini" data-open-dir="' + esc(entry.path) + '">Open</button>'
    : "";
  return (
    '<div class="browse-row">' +
      '<button type="button" class="repo-row browse-enter" data-browse-dir="' + esc(entry.path) + '">' +
        '<span class="repo-row-name mono">' + esc(entry.name) + '/</span>' +
        '<span class="repo-row-badges">' + badges + "</span>" +
      "</button>" +
      openBtn +
    "</div>"
  );
}

function loadRecentRepos() {
  try {
    const parsed = JSON.parse(localStorage.getItem(RECENT_KEY) || "[]");
    return Array.isArray(parsed) ? parsed : [];
  } catch (_) {
    return [];
  }
}

function saveRecentRepo(path) {
  const prev = loadRecentRepos().filter(p => p !== path);
  prev.unshift(path);
  localStorage.setItem(RECENT_KEY, JSON.stringify(prev.slice(0, 6)));
}
