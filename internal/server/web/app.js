const esc = s => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const state = { status: null, file: "wiki.md", doc: "", browser: "", pick: "", portfolio: false, healthOpen: false };

async function api(path, body) {
  const options = body === undefined ? {} : {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body)
  };
  const response = await fetch(path, options);
  const data = await response.json().catch(() => ({}));
  if (!response.ok && !data.error) data.error = "Request failed (" + response.status + ")";
  return data;
}

function timeAgo(value) {
  if (!value) return "—";
  const then = new Date(value).getTime();
  if (!then) return "—";
  const s = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return new Date(value).toLocaleDateString();
}

function inline(text) {
  return text
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/(^|\s)_([^_]+)_/g, "$1<em>$2</em>");
}

function markdown(src) {
  const lines = String(src || "").split("\n");
  const out = [];
  let list = false, code = false, fence = [];
  const closeList = () => { if (list) { out.push("</ul>"); list = false; } };
  for (const raw of lines) {
    if (raw.trim().startsWith("```")) {
      if (code) { out.push("<pre><code>" + esc(fence.join("\n")) + "</code></pre>"); fence = []; code = false; }
      else { closeList(); code = true; }
      continue;
    }
    if (code) { fence.push(raw); continue; }
    // Lore's managed-block markers are bookkeeping, not prose. Check this after
    // the fence branch so a comment inside a code block is preserved.
    if (/^\s*<!--.*-->\s*$/.test(raw)) continue;
    const line = raw.trim();
    if (!line) { closeList(); continue; }
    let m;
    if ((m = line.match(/^(#{1,4})\s+(.*)$/))) {
      closeList();
      const level = m[1].length;
      out.push("<h" + level + ">" + inline(esc(m[2])) + "</h" + level + ">");
    } else if ((m = line.match(/^[-*]\s+(.*)$/))) {
      if (!list) { out.push("<ul>"); list = true; }
      out.push("<li>" + inline(esc(m[1])) + "</li>");
    } else if ((m = line.match(/^>\s?(.*)$/))) {
      closeList(); out.push("<p><em>" + inline(esc(m[1])) + "</em></p>");
    } else {
      closeList(); out.push("<p>" + inline(esc(line)) + "</p>");
    }
  }
  if (code) out.push("<pre><code>" + esc(fence.join("\n")) + "</code></pre>");
  closeList();
  return out.join("\n");
}

async function refresh() {
  const draft = document.getElementById("note") ? document.getElementById("note").value : "";
  const data = await api("/api/status");
  state.status = data;
  // The 15-second status refresh must not rebuild the composer under a
  // keyboard user and drop what they are typing. Keep the draft too for the
  // click that blurs the input just as the timer fires.
  const active = document.activeElement;
  if (active && active.id === "note") return;
  const listed = data.portfolio && data.portfolio.length ? data.portfolio : (data.projects || []);
  document.getElementById("projects").innerHTML = listed.map(p => {
    const active = p.active || p.path === data.project;
    const detail = p.error ? p.error : (p.sessions || 0) + " session(s) · " + timeAgo(p.lastSync);
    const dot = p.error ? " bad" : p.watching ? " ok" : "";
    return '<button class="project' + (active ? " active" : "") + '" onclick="attach(' + JSON.stringify(p.path).replace(/"/g, "&quot;") + ')">' +
      '<span class="dot' + dot + '"></span>' + esc(p.name) + '<small>' + esc(p.error || detail) + '</small></button>';
  }).join("") || '<div class="hint">No projects yet.</div>';
  render();
  const input = document.getElementById("note");
  if (input && draft) input.value = draft;
}

async function openProject(name) {
  const data = await api("/api/file?name=" + encodeURIComponent(name));
  state.doc = data.text || "";
  state.file = name;
  render();
}

function render() {
  const data = state.status || {};
  const main = document.getElementById("main");
  const attached = data.portfolio && data.portfolio.length;
  if (!data.attached && !attached) {
    main.innerHTML = '<div class="empty"><h1>Your project\'s memory, kept silently.</h1>' +
      '<p>Choose a folder. Lore creates AGENTS.md, wiki.md and index.md if they are missing, installs the Claude Code hooks, registers its Freebuff MCP tools, and keeps the files current while you work.</p>' +
      '<button class="btn" onclick="openPicker()">Choose a project folder</button></div>';
    return;
  }
  if (!data.attached || state.portfolio) {
    renderPortfolio(data);
    return;
  }
  const status = data.status || {};
  const result = data.result || {};
  const health = data.health || { level: "ok", summary: "Memory is current", details: [] };
  const healthDetails = (health.details || []).map(item => '<li>' + esc(item) + '</li>').join("");
  const tabs = ["wiki.md", "index.md", "AGENTS.md"].map(name =>
    '<button class="tab' + (state.file === name ? " active" : "") + '" onclick="openProject(\'' + name + '\')">' + name + '</button>').join("");
  const banner = data.lastError ? '<div class="banner bad">' + esc(data.lastError) + '</div>' : "";
  const suppressCloud = !!(data.settings && data.settings.suppressCloudWarnings);
  const cloudNotice = status.cloudOnly && !suppressCloud
    ? '<div class="banner">' + status.cloudOnly + ' chat(s) ran in Freebuff Cloud and have no local transcript. Use a local/BYOK model for chats Lore should keep.</div>'
    : "";
  const conflictNotice = status.conflictCount
    ? '<div class="banner">' + status.conflictCount + ' preserved block(s) need review. <button class="btn ghost" onclick="openConflicts()">Review</button></div>'
    : "";
  const issues = status.issues || [];
  const issueNotice = issues.length
    ? '<div class="banner bad">Could not read ' + issues.map(esc).join('<br>Could not read ') + '</div>'
    : "";
  main.innerHTML = banner + cloudNotice + conflictNotice + issueNotice +
    '<header><div><h1>' + esc(status.name || "Project") + '</h1><div class="path">' + esc(data.project) + '</div>' +
    '<button class="health ' + esc(health.level || "ok") + '" id="healthChip" onclick="toggleHealth()" aria-expanded="' + (state.healthOpen ? "true" : "false") + '">' + esc(health.summary) + '</button></div>' +
    '<div class="actions"><button class="btn ghost" onclick="showPortfolio()">All projects</button>' +
    '<button class="btn ghost" onclick="openSettings()">Settings</button>' +
    '<a class="btn ghost" href="/mobile" target="_blank" rel="noreferrer">Mobile</a>' +
    '<button class="btn" id="handoffOpen" onclick="openHandoff()">Handoff</button>' +
    '<button class="btn ghost" onclick="syncNow()">Sync now</button>' +
    '<button class="btn ghost" onclick="detach()">Detach</button></div></header>' +
    '<div class="health-panel' + (state.healthOpen ? " open" : "") + '" id="healthPanel"><h3>Project health</h3>' +
      (healthDetails ? '<ul>' + healthDetails + '</ul>' : '<p>No warnings: the memory files are present and the last sync is current.</p>') + '</div>' +
    '<div class="stats">' +
      '<div class="stat"><b>' + (status.sessions || 0) + '</b><span>Sessions</span></div>' +
      '<div class="stat"><b>' + (status.notes || 0) + '</b><span>Notes</span></div>' +
      '<div class="stat"><b>' + (result.files || 0) + '</b><span>Files indexed</span></div>' +
      '<div class="stat"><b>' + timeAgo(status.lastSync) + '</b><span>Last sync</span></div>' +
    '</div>' +
    '<div class="panel"><div class="tabs">' + tabs + '</div><div class="doc" id="doc"></div></div>' +
    '<div class="composer"><input id="note" placeholder="Record a decision, fact or gotcha in wiki.md…" onkeydown="if(event.key===\'Enter\')addNote()">' +
    '<button class="btn" onclick="addNote()">Remember</button></div>' +
    '<footer>Claude hooks: ' + (status.claude ? "on" : "off") + ' · Claude MCP: ' + (status.claudeMCP ? "on" : "off") +
    ' · Freebuff MCP: ' + (status.freebuff ? "on" : "off") +
    ' · watching ' + (data.watchingCount || 0) + ' project(s) every 30s' + (data.watching ? "" : " (paused)") + '</footer>';
  document.getElementById("doc").innerHTML = markdown(state.doc) || '<p><em>Empty.</em></p>';
  if (!state.doc) openProject(state.file);
}

async function attach(path) {
  const data = await api("/api/project", { path });
  if (data.error) alert(data.error);
  closePicker();
  state.portfolio = false;
  await refresh();
  await openProject(state.file);
}

async function detach() {
  await api("/api/detach", {});
  state.doc = "";
  state.portfolio = true;
  await refresh();
}

function showPortfolio() {
  state.portfolio = true;
  render();
}

function showProject() {
  state.portfolio = false;
  render();
}

function openSettings() {
  const settings = (state.status && state.status.settings) || {};
  document.getElementById("suppressCloud").checked = !!settings.suppressCloudWarnings;
  document.getElementById("settings").classList.add("open");
}

function closeSettings() {
  document.getElementById("settings").classList.remove("open");
}

async function saveSettings() {
  const data = await api("/api/settings", {
    suppressCloudWarnings: document.getElementById("suppressCloud").checked
  });
  if (data.error) { alert(data.error); return; }
  closeSettings();
  await refresh();
  if (state.file) await openProject(state.file);
}

async function openConflicts() {
  document.getElementById("conflicts").classList.add("open");
  const list = document.getElementById("conflictList");
  list.innerHTML = '<p class="hint">Loading…</p>';
  const data = await api("/api/conflicts");
  if (data.error) { list.innerHTML = '<p class="hint">' + esc(data.error) + '</p>'; return; }
  const conflicts = data.conflicts || [];
  list.innerHTML = conflicts.length ? conflicts.map(c =>
    '<div class="conflict"><div class="chead"><b>' + esc(c.name) + '</b>' +
    '<div class="cactions">' +
    '<button class="btn ghost" onclick="openResolve(' + JSON.stringify(c.name).replace(/"/g, "&quot;") + ')">Resolve…</button>' +
    '<button class="btn ghost" onclick="dismissConflict(' + JSON.stringify(c.name).replace(/"/g, "&quot;") + ')">Dismiss</button>' +
    '</div></div>' +
    '<pre>' + esc(c.text) + '</pre></div>').join("") : '<p class="hint">No preserved blocks.</p>';
}

let resolveName = "";

async function openResolve(name) {
  const data = await api("/api/conflicts?prompt=" + encodeURIComponent(name));
  if (data.error) { alert(data.error); return; }
  closeConflicts();
  resolveName = name;
  document.getElementById("resolveTitle").textContent = data.target ? "Resolve " + data.target : "Resolve preserved block";
  document.getElementById("resolveTarget").textContent = data.target ? "Live file: " + data.target : "Copy: " + name;
  document.getElementById("resolvePrompt").value = data.prompt;
  document.getElementById("resolveCopy").textContent = "Copy prompt";
  document.getElementById("resolve").classList.add("open");
}

function closeResolve() {
  document.getElementById("resolve").classList.remove("open");
}

async function copyResolvePrompt() {
  const area = document.getElementById("resolvePrompt");
  const button = document.getElementById("resolveCopy");
  let copied = false;
  try {
    await navigator.clipboard.writeText(area.value);
    copied = true;
  } catch (err) {}
  if (!copied) {
    area.focus();
    area.select();
    try { copied = document.execCommand("copy"); } catch (err) { copied = false; }
  }
  button.textContent = copied ? "Copied" : "Select and copy";
  setTimeout(() => { button.textContent = "Copy prompt"; }, 1800);
}

async function dismissResolved() {
  if (!resolveName) return;
  if (!confirm("Dismiss " + resolveName + "?\n\nDo this only after the agent has moved anything worth keeping.")) return;
  const data = await api("/api/conflicts", { name: resolveName });
  if (data.error) { alert(data.error); return; }
  resolveName = "";
  closeResolve();
  await refresh();
  const remaining = state.status && state.status.status ? state.status.status.conflictCount : 0;
  if (remaining) await openConflicts();
}

function closeConflicts() {
  document.getElementById("conflicts").classList.remove("open");
}

async function dismissConflict(name) {
  if (!confirm("Delete " + name + "?\n\nMove anything worth keeping into your notes first.")) return;
  const data = await api("/api/conflicts", { name });
  if (data.error) { alert(data.error); return; }
  await refresh();
  const remaining = state.status && state.status.status ? state.status.status.conflictCount : 0;
  if (!remaining) closeConflicts(); else await openConflicts();
}

function toggleHealth() {
  const panel = document.getElementById("healthPanel");
  const chip = document.getElementById("healthChip");
  if (!panel) return;
  const open = panel.classList.toggle("open");
  state.healthOpen = open;
  if (chip) chip.setAttribute("aria-expanded", open ? "true" : "false");
}

// renderPortfolio is the read-only overview of every attached project. It uses
// only the memory and state each project already has; the watcher keeps the
// numbers current in the background.
function renderPortfolio(data) {
  const entries = data.portfolio || [];
  const main = document.getElementById("main");
  const cards = entries.map(p => {
    const active = p.active || p.path === data.project;
    const stateLabel = p.error ? "unreadable" : p.watching ? "watching" : "idle";
    const handoff = p.handoff ? '<div class="phandoff">' + esc(p.handoff) + '</div>' : "";
    const conflicts = p.conflicts ? '<div class="warn">' + p.conflicts + ' preserved block(s) need review</div>' : "";
    const problem = p.error || p.lastError;
    const error = problem ? '<div class="warn">' + esc(problem) + '</div>' : "";
    return '<button class="pcard' + (active ? " active" : "") + '" onclick="attach(' + JSON.stringify(p.path).replace(/"/g, "&quot;") + ')">' +
      '<div class="phead"><span class="dot ' + (p.error ? "bad" : p.watching ? "ok" : "") + '"></span>' +
      '<span class="name">' + esc(p.name) + '</span><span class="pill">' + stateLabel + '</span></div>' +
      '<div class="ppath">' + esc(p.path) + '</div>' +
      '<div class="pstats"><span><b>' + (p.sessions || 0) + '</b> sessions</span>' +
      '<span><b>' + (p.notes || 0) + '</b> notes</span>' +
      '<span>synced ' + timeAgo(p.lastSync) + '</span></div>' +
      error + handoff + conflicts + '</button>';
  }).join("");
  main.innerHTML = '<header><div><h1>Projects</h1><div class="path">' + entries.length +
    ' attached · ' + (data.watchingCount || 0) + ' watched every 30s</div></div><div class="actions">' +
    (data.attached ? '<button class="btn" onclick="showProject()">Back to project</button>' : '') +
    '<button class="btn ghost" onclick="openPicker()">Choose a folder…</button></div></header>' +
    (entries.length ? '<div class="portfolio">' + cards + '</div>' :
      '<div class="empty"><h1>No projects attached yet.</h1><p>Choose a folder to start its memory.</p>' +
      '<button class="btn" onclick="openPicker()">Choose a project folder</button></div>') +
    '<p class="hint" style="margin-top:16px">Each project keeps its own AGENTS.md, wiki.md and index.md. The portfolio reads only what each project already recorded.</p>';
}

async function syncNow() {
  const data = await api("/api/sync", {});
  if (data.error) alert(data.error);
  await refresh();
  await openProject(state.file);
}

async function addNote() {
  const input = document.getElementById("note");
  if (!input || !input.value.trim()) return;
  const data = await api("/api/note", { text: input.value });
  if (data.error) { alert(data.error); return; }
  input.value = "";
  await refresh();
  state.file = "wiki.md";
  await openProject("wiki.md");
}

function openHandoff() {
  for (const id of ["handoffSummary", "handoffNext", "handoffAvoid", "handoffCard"]) {
    document.getElementById(id).value = "";
  }
  document.getElementById("handoff").classList.add("open");
  document.getElementById("handoffSummary").focus();
}

function closeHandoff() {
  document.getElementById("handoff").classList.remove("open");
  document.getElementById("handoffOpen").focus();
}

async function saveHandoff() {
  const summary = document.getElementById("handoffSummary").value.trim();
  if (!summary) {
    alert("A handoff needs a summary.");
    document.getElementById("handoffSummary").focus();
    return;
  }
  const button = document.getElementById("handoffSave");
  button.disabled = true;
  try {
    const data = await api("/api/handoff", {
      summary,
      next: document.getElementById("handoffNext").value,
      avoid: document.getElementById("handoffAvoid").value,
      card: document.getElementById("handoffCard").value.trim()
    });
    if (data.error) { alert(data.error); return; }
    closeHandoff();
    await refresh();
    state.file = "wiki.md";
    await openProject("wiki.md");
  } catch (error) {
    alert("Could not save the handoff: " + error.message);
  } finally {
    button.disabled = false;
  }
}

document.addEventListener("keydown", event => {
  if (event.key !== "Escape") return;
  if (document.getElementById("handoff").classList.contains("open")) closeHandoff();
  else if (document.getElementById("resolve").classList.contains("open")) closeResolve();
  else if (document.getElementById("settings").classList.contains("open")) closeSettings();
  else if (document.getElementById("conflicts").classList.contains("open")) closeConflicts();
  else if (document.getElementById("picker").classList.contains("open")) closePicker();
});

async function openPicker() {
  document.getElementById("picker").classList.add("open");
  await browse(state.status && state.status.project ? state.status.project : "");
}

function closePicker() { document.getElementById("picker").classList.remove("open"); }

async function browse(path) {
  const data = await api("/api/browse?path=" + encodeURIComponent(path || ""));
  state.browser = data.path || "";
  state.pick = data.path || "";
  document.getElementById("crumbs").textContent = data.path || "Choose a drive";
  document.getElementById("pickPath").textContent = data.path || "";
  document.getElementById("roots").innerHTML = (data.roots || []).map(r =>
    '<button class="root" onclick="browse(' + JSON.stringify(r.path).replace(/"/g, "&quot;") + ')">' + esc(r.name) + '</button>').join("");
  const entries = data.entries || [];
  document.getElementById("dirs").innerHTML = (data.parent ?
    '<button class="dir" onclick="browse(' + JSON.stringify(data.parent).replace(/"/g, "&quot;") + ')"><span class="ic">↑</span> ..</button>' : "") +
    entries.map(e => '<button class="dir" onclick="browse(' + JSON.stringify(e.path).replace(/"/g, "&quot;") + ')"><span class="ic">▸</span>' + esc(e.name) + '</button>').join("") +
    (data.error ? '<div class="hint" style="padding:12px">' + esc(data.error) + '</div>' : "");
}

function useFolder() {
  if (state.pick) attach(state.pick);
}

refresh();
setInterval(refresh, 15000);
