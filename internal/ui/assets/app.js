import { esc, fetchJSON, fmtInt, passTag } from "./format.js";
import { renderFindings, renderOverview } from "./overview.js";
import { renderDiffView, renderWindowView } from "./diff_window.js";
import { renderRulesView } from "./rules.js";
import { handleWaterfallEscape, handleWaterfallKey, renderWaterfallView } from "./waterfall.js";
import { initRepoPicker } from "./repo_picker.js";
import { initCodeDrawer } from "./drawer.js";

const VIEWS = ["overview", "findings", "diff", "window", "waterfall", "rules"];
const REPO_STORAGE_KEY = "ratchet-active-repo";

const state = {
  dir: resolveInitialDir(),
  view: "overview",
  overview: null,
  diff: null,
  window: null,
  waterfall: null,
  rules: null,
  findingFilter: { level: "all", rule: "", query: "" },
  rulesFilter: { scope: "", query: "" },
  diffOpts: { base: "" },
  windowOpts: { mode: "commits:15" },
  waterfallOpts: { step: 0, limit: 100, zoom: { prefix: "", range: null }, selectedRow: -1 },
};

const els = {
  root: document.getElementById("view-root"),
  repoName: document.getElementById("repo-name"),
  repoRef: document.getElementById("repo-ref"),
  topStatus: document.getElementById("top-status"),
  railMeta: document.getElementById("rail-meta"),
  keysModal: document.getElementById("keys-modal"),
  themeBtn: document.getElementById("theme-btn"),
  toast: document.getElementById("toast"),
};

let repoPicker = null;
let codeDrawer = null;

init();

function resolveInitialDir() {
  const params = new URLSearchParams(window.location.search);
  const fromURL = (params.get("repo") || "").trim();
  if (fromURL) return fromURL;
  return (localStorage.getItem(REPO_STORAGE_KEY) || "").trim();
}

function apiURL(endpoint) {
  if (!state.dir) return endpoint;
  const sep = endpoint.indexOf("?") >= 0 ? "&" : "?";
  return endpoint + sep + "dir=" + encodeURIComponent(state.dir);
}

function init() {
  initTheme();
  codeDrawer = initCodeDrawer({ apiURL, copyText: copyToClipboard });
  repoPicker = initRepoPicker({
    getCurrentDir: () => (state.overview ? state.overview.meta.path : state.dir),
    onSelect: selectRepo,
  });
  bindChrome();
  bindKeys();
  const hashView = window.location.hash.replace(/^#/, "");
  if (hashView === "history") {
    state.view = "waterfall";
  } else if (VIEWS.indexOf(hashView) >= 0) {
    state.view = hashView;
  }
  loadOverview(true);
}

function selectRepo(path) {
  state.dir = path;
  localStorage.setItem(REPO_STORAGE_KEY, path);
  const url = new URL(window.location.href);
  url.searchParams.set("repo", path);
  window.history.replaceState(null, "", url.toString());
  state.overview = null;
  state.diff = null;
  state.window = null;
  state.waterfall = null;
  state.rules = null;
  state.diffOpts.base = "";
  state.waterfallOpts.zoom = { prefix: "", range: null };
  state.waterfallOpts.selectedRow = -1;
  setCount("cnt-diff", 0);
  setCount("cnt-window", 0);
  els.root.innerHTML = '<div class="loading-row">Scanning repository…</div>';
  loadOverview(true);
}

function initTheme() {
  const saved = localStorage.getItem("ratchet-theme");
  const light = saved ? saved === "light" : false;
  applyTheme(light);
}

function applyTheme(light) {
  document.documentElement.dataset.theme = light ? "light" : "dark";
  els.themeBtn.textContent = light ? "Dark" : "Light";
  localStorage.setItem("ratchet-theme", light ? "light" : "dark");
  if (state.view === "waterfall" && state.overview) {
    renderCurrentView();
  }
}

function bindChrome() {
  document.getElementById("nav-list").onclick = function onNavClick(event) {
    const btn = event.target.closest("[data-view]");
    if (btn) switchView(btn.getAttribute("data-view"));
  };
  document.querySelector(".wordmark").onclick = function onLogoClick(event) {
    event.preventDefault();
    switchView("overview");
  };
  document.getElementById("repo-picker-btn").onclick = () => repoPicker.open();
  document.getElementById("rescan-btn").onclick = rescanAll;
  els.themeBtn.onclick = function onThemeToggle() {
    applyTheme(document.documentElement.dataset.theme !== "light");
  };
  document.getElementById("keys-btn").onclick = () => setModalOpen(true);
  document.getElementById("keys-close").onclick = () => setModalOpen(false);
  els.keysModal.onclick = event => {
    if (event.target === els.keysModal) setModalOpen(false);
  };
}

function bindKeys() {
  document.addEventListener("keydown", function onKeyDown(event) {
    if (event.key === "Escape") {
      handleEscape();
      return;
    }
    if (isTypingTarget(event.target)) return;
    if (event.key >= "1" && event.key <= "6") {
      switchView(VIEWS[Number(event.key) - 1]);
      return;
    }
    if (event.key === "g") {
      event.preventDefault();
      repoPicker.open();
      return;
    }
    if (event.key === "/") {
      const input = els.root.querySelector('input[type="search"]');
      if (input) {
        event.preventDefault();
        input.focus();
      }
      return;
    }
    if (event.key === "r") rescanAll();
    if (event.key === "t") applyTheme(document.documentElement.dataset.theme !== "light");
    if (event.key === "?") setModalOpen(!els.keysModal.classList.contains("open"));
    if (state.view === "waterfall") {
      handleWaterfallKey(event, state.waterfallOpts, state.waterfall, renderCurrentView);
    }
  });
}

function handleEscape() {
  if (codeDrawer && codeDrawer.isOpen()) {
    codeDrawer.close();
    return;
  }
  if (repoPicker && repoPicker.isOpen()) {
    repoPicker.close();
    return;
  }
  if (els.keysModal.classList.contains("open")) {
    setModalOpen(false);
    return;
  }
  if (state.view === "waterfall") {
    handleWaterfallEscape(state.waterfallOpts, renderCurrentView);
  }
}

function isTypingTarget(node) {
  if (!node) return false;
  const tag = node.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

function switchView(name) {
  state.view = name;
  window.location.hash = name;
  updateNavActive();
  renderCurrentView();
}

function updateNavActive() {
  const buttons = document.querySelectorAll(".nav-item");
  for (let i = 0; i < buttons.length; i++) {
    const b = buttons[i];
    b.classList.toggle("active", b.getAttribute("data-view") === state.view);
  }
}

async function rescanAll() {
  state.diff = null;
  state.window = null;
  state.waterfall = null;
  state.rules = null;
  await loadOverview(false);
  showToast("Rescanned working tree");
}

async function loadOverview(initial) {
  try {
    state.overview = await fetchJSON(apiURL("/api/overview"));
    if (!state.diffOpts.base && state.overview.meta.default_base) {
      state.diffOpts.base = state.overview.meta.default_base;
    }
    syncChrome(state.overview);
    updateNavActive();
    renderCurrentView();
  } catch (err) {
    if (state.dir) {
      state.dir = "";
      localStorage.removeItem(REPO_STORAGE_KEY);
      const url = new URL(window.location.href);
      url.searchParams.delete("repo");
      window.history.replaceState(null, "", url.toString());
      loadOverview(initial);
      return;
    }
    els.root.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

function syncChrome(data) {
  const meta = data.meta;
  document.title = "ratchet · " + meta.name;
  els.repoName.textContent = meta.name;
  els.repoRef.textContent = meta.is_git ? "@ " + meta.branch + " (" + meta.head_sha + ")" : "non-git directory";
  els.topStatus.innerHTML = passTag(data.pass);
  setCount("cnt-findings", data.errors);
  setCount("cnt-rules", data.quality_rules);
  els.railMeta.innerHTML =
    esc(meta.path) + "<br>" +
    (meta.config_file ? "config: " + esc(meta.config_file) : "config: defaults") +
    (meta.dirty_count > 0 ? "<br>dirty files: " + meta.dirty_count : "") +
    "<br>ratchet " + esc(meta.version);
}

function setCount(id, val) {
  const el = document.getElementById(id);
  if (el) el.textContent = val > 0 ? fmtInt(val) : "";
}

function renderCurrentView() {
  if (!state.overview) return;
  const oldWrap = els.root.querySelector("#wf-canvas-wrap");
  if (oldWrap && oldWrap._cleanupWaterfall) oldWrap._cleanupWaterfall();
  const meta = state.overview.meta;
  const common = {
    openFile: (path, line) => codeDrawer.open(path, line, null),
    openViolation: v => codeDrawer.open(v.file || v.target, v.line || 0, v),
    jumpRule: rule => {
      state.findingFilter = { level: "all", rule: rule, query: "" };
      switchView("findings");
    },
    rerender: renderCurrentView,
    reloadDiff: () => loadDiff(),
    reloadWindow: () => loadWindow(),
    reloadWaterfall: () => loadWaterfall(),
    copyText: copyToClipboard,
  };
  switch (state.view) {
    case "overview":
      renderOverview(els.root, state.overview, common);
      return;
    case "findings":
      renderFindings(els.root, state.overview, state.findingFilter, common);
      return;
    case "diff":
      renderDiffView(els.root, meta, state.diff, state.diffOpts, common);
      if (!state.diff) loadDiff();
      return;
    case "window":
      renderWindowView(els.root, meta, state.window, state.windowOpts, common);
      if (!state.window) loadWindow();
      return;
    case "waterfall":
      renderWaterfallView(els.root, meta, state.waterfall, state.waterfallOpts, common);
      if (!state.waterfall) loadWaterfall();
      return;
    case "rules":
      if (!state.rules) {
        els.root.innerHTML = '<div class="loading-row">Loading rules…</div>';
        loadRules();
      } else {
        renderRulesView(els.root, state.rules, state.rulesFilter, common);
      }
  }
}

async function loadDiff() {
  const base = encodeURIComponent(state.diffOpts.base || "");
  try {
    state.diff = await fetchJSON(apiURL("/api/diff?base=" + base));
    setCount("cnt-diff", state.diff.errors);
    if (state.view === "diff") renderCurrentView();
  } catch (err) {
    if (state.view === "diff") els.root.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

async function loadWindow() {
  const [kind, val] = state.windowOpts.mode.split(":");
  const qs = kind === "since" ? "since=" + encodeURIComponent(val) : "commits=" + encodeURIComponent(val);
  try {
    state.window = await fetchJSON(apiURL("/api/window?" + qs));
    setCount("cnt-window", state.window.errors);
    if (state.view === "window") renderCurrentView();
  } catch (err) {
    if (state.view === "window") els.root.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

async function loadWaterfall() {
  const qs = "step=" + state.waterfallOpts.step + "&limit=" + state.waterfallOpts.limit;
  try {
    state.waterfall = await fetchJSON(apiURL("/api/waterfall?" + qs));
    state.waterfallOpts.selectedRow = -1;
    if (state.view === "waterfall") renderCurrentView();
  } catch (err) {
    if (state.view === "waterfall") els.root.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

async function loadRules() {
  try {
    state.rules = await fetchJSON(apiURL("/api/rules"));
    if (state.view === "rules") renderCurrentView();
  } catch (err) {
    if (state.view === "rules") els.root.innerHTML = '<div class="error-banner">' + esc(err.message) + "</div>";
  }
}

function setModalOpen(open) {
  els.keysModal.classList.toggle("open", open);
  els.keysModal.setAttribute("aria-hidden", open ? "false" : "true");
}

function copyToClipboard(text, message) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(
      () => showToast(message),
      () => showToast("Copy failed")
    );
  }
}

let toastTimer = null;
function showToast(msg) {
  els.toast.textContent = msg;
  els.toast.classList.add("show");
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => els.toast.classList.remove("show"), 2000);
}
