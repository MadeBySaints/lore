const esc = s => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const state = { status: null, file: "wiki.md", doc: "", browser: "", pick: "" };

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
  document.getElementById("projects").innerHTML = (data.projects || []).map(p =>
    '<button class="project' + (p.path === data.project ? " active" : "") + '" onclick="attach(' + JSON.stringify(p.path).replace(/"/g, "&quot;") + ')">' +
    esc(p.name) + '<small>' + esc(p.path) + '</small></button>').join("") ||
    '<div class="hint">No projects yet.</div>';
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
  if (!data.attached) {
    main.innerHTML = '<div class="empty"><h1>Your project\'s memory, kept silently.</h1>' +
      '<p>Choose a folder. Lore creates AGENTS.md, wiki.md and index.md if they are missing, installs the Claude Code hooks, registers its Freebuff MCP tools, and keeps the files current while you work.</p>' +
      '<button class="btn" onclick="openPicker()">Choose a project folder</button></div>';
    return;
  }
  const status = data.status || {};
  const result = data.result || {};
  const tabs = ["wiki.md", "index.md", "AGENTS.md"].map(name =>
    '<button class="tab' + (state.file === name ? " active" : "") + '" onclick="openProject(\'' + name + '\')">' + name + '</button>').join("");
  const banner = data.lastError ? '<div class="banner bad">' + esc(data.lastError) + '</div>' : "";
  const cloudNotice = status.cloudOnly
    ? '<div class="banner">' + status.cloudOnly + ' chat(s) ran in Freebuff Cloud and have no local transcript. Use a local/BYOK model for chats Lore should keep.</div>'
    : "";
  const issues = status.issues || [];
  const issueNotice = issues.length
    ? '<div class="banner bad">Could not read ' + issues.map(esc).join('<br>Could not read ') + '</div>'
    : "";
  main.innerHTML = banner + cloudNotice + issueNotice +
    '<header><div><h1>' + esc(status.name || "Project") + '</h1><div class="path">' + esc(data.project) + '</div></div>' +
    '<div class="actions"><button class="btn" id="handoffOpen" onclick="openHandoff()">Handoff</button>' +
    '<button class="btn ghost" onclick="syncNow()">Sync now</button>' +
    '<button class="btn ghost" onclick="detach()">Detach</button></div></header>' +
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
    ' · watching every 30s' + (data.watching ? "" : " (paused)") + '</footer>';
  document.getElementById("doc").innerHTML = markdown(state.doc) || '<p><em>Empty.</em></p>';
  if (!state.doc) openProject(state.file);
}

async function attach(path) {
  const data = await api("/api/project", { path });
  if (data.error) alert(data.error);
  closePicker();
  await refresh();
  await openProject(state.file);
}

async function detach() {
  await api("/api/detach", {});
  state.doc = "";
  await refresh();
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
  for (const id of ["handoffSummary", "handoffNext", "handoffAvoid"]) {
    document.getElementById(id).value = "";
  }
  document.getElementById("handoff").classList.add("open");
  document.getElementById("handoffSummary").focus();
}

function closeHandoff(returnFocus) {
  document.getElementById("handoff").classList.remove("open");
  if (returnFocus !== false) document.getElementById("handoffOpen").focus();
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
      avoid: document.getElementById("handoffAvoid").value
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
