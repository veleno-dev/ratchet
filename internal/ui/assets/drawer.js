import { esc, fetchJSON, sevTag } from "./format.js";

export function initCodeDrawer(opts) {
  const ui = {
    panel: document.getElementById("drawer"),
    backdrop: document.getElementById("drawer-backdrop"),
    meta: document.getElementById("drawer-meta"),
    title: document.getElementById("drawer-title"),
    body: document.getElementById("drawer-body"),
  };

  const close = () => {
    ui.panel.classList.remove("open");
    ui.backdrop.classList.remove("open");
    ui.panel.setAttribute("aria-hidden", "true");
  };
  document.getElementById("drawer-close").onclick = close;
  ui.backdrop.onclick = close;

  return {
    open: (filePath, line, violation) => openDrawerContent(ui, opts, filePath, line, violation),
    close,
    isOpen: () => ui.panel.classList.contains("open"),
  };
}

async function openDrawerContent(ui, opts, filePath, line, violation) {
  ui.meta.innerHTML = violation
    ? sevTag(violation.severity || "error") + ' <span class="mono muted">' + esc(violation.rule) + "</span>"
    : '<span class="tag off">FILE</span>';
  ui.title.textContent = filePath + (line > 0 ? ":" + line : "");
  ui.body.innerHTML = '<div class="loading-row">Loading source…</div>';
  ui.panel.classList.add("open");
  ui.backdrop.classList.add("open");
  ui.panel.setAttribute("aria-hidden", "false");

  const snippetHTML = await fetchSnippetHTML(opts.apiURL, filePath, line);
  const detailHTML = violation ? renderViolationDetail(violation) : "";
  ui.body.innerHTML = detailHTML + '<div class="drawer-section"><h2>Source excerpt</h2>' + snippetHTML + "</div>";
  const copyWaiver = ui.body.querySelector("#copy-waiver");
  if (copyWaiver && violation) {
    copyWaiver.onclick = () => {
      const yaml = "waivers:\n  - rule: " + JSON.stringify(violation.rule || "") + "\n    target: " + JSON.stringify(violation.target || "") + "\n    reason: \"TODO: explain why\"";
      opts.copyText(yaml, "Waiver YAML copied");
    };
  }
}

async function fetchSnippetHTML(apiURL, filePath, line) {
  if (!filePath || (filePath.indexOf("/") < 0 && filePath.indexOf(".") < 0)) {
    return "";
  }
  try {
    const snip = await fetchJSON(apiURL("/api/file?path=" + encodeURIComponent(filePath) + "&line=" + (line || 1)));
    return renderSnippet(snip);
  } catch (err) {
    return '<div class="empty-state">' + esc(err.message) + "</div>";
  }
}

function renderViolationDetail(v) {
  return (
    '<div class="drawer-section">' +
      "<p>" + esc(v.message) + "</p>" +
      (v.fix ? '<p class="muted"><strong>Fix:</strong> ' + esc(v.fix) + "</p>" : "") +
      '<button type="button" class="btn" id="copy-waiver">Copy waiver YAML</button>' +
    "</div>"
  );
}

function renderSnippet(snip) {
  const lines = [];
  for (let i = 0; i < snip.lines.length; i++) {
    const l = snip.lines[i];
    const cls = l.focus ? "code-line focus" : "code-line";
    lines.push('<div class="' + cls + '"><span class="line-no">' + l.number + "</span><span>" + esc(l.text) + "</span></div>");
  }
  return '<div class="code-view">' + lines.join("") + "</div>";
}
