"use strict";

const $ = id => document.getElementById(id);

function text(id, value) {
  $(id).textContent = value ?? "";
}

function setList(id, items) {
  const list = $(id);
  list.textContent = "";
  if (!items || !items.length) { list.hidden = true; return; }
  for (const item of items) {
    const li = document.createElement("li");
    li.textContent = item;
    list.appendChild(li);
  }
  list.hidden = false;
}

function when(value) {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return date.toLocaleString(undefined, {
    month: "short", day: "numeric", hour: "2-digit", minute: "2-digit"
  });
}

function showHealth(health, details) {
  const chip = $("health");
  chip.className = "chip " + (health.level || "ok");
  chip.textContent = health.level === "bad" ? "needs attention"
    : health.level === "warn" ? "check memory" : "healthy";
  const list = $("healthList");
  list.textContent = "";
  const all = (health.details || []).slice();
  if (health.summary) all.unshift(health.summary);
  for (const item of all) {
    const li = document.createElement("li");
    li.textContent = item;
    list.appendChild(li);
  }
  details.hidden = all.length === 0;
}

async function load() {
  const button = $("refresh");
  button.disabled = true;
  try {
    const response = await fetch("/api/mobile", { cache: "no-store" });
    if (!response.ok) throw new Error("HTTP " + response.status);
    const data = await response.json();
    $("empty").hidden = !!data.attached;
    $("content").hidden = !data.attached;
    text("emptyTitle", "No project attached");
    text("emptyText", "Open the dashboard and choose a project folder.");
    if (!data.attached) return;

    text("name", data.name);
    text("version", data.version);
    text("sessions", data.sessions);
    text("notes", data.notes);
    const last = when(data.lastSync);
    text("meta", last ? "Last sync " + last : "Not synced yet");
    showHealth(data.health || {}, $("healthDetails"));

    const handoff = data.handoff;
    $("handoff").hidden = !handoff;
    if (handoff) {
      text("summary", handoff.summary);
      text("when", when(handoff.at));
      setList("next", handoff.next);
      setList("avoid", handoff.avoid);
      setList("open", handoff.open);
      const link = $("card");
      if (handoff.card && handoff.card.indexOf("https://") === 0) {
        link.href = handoff.card;
        $("cardLink").hidden = false;
      } else {
        $("cardLink").hidden = true;
        link.removeAttribute("href");
      }
    }
  } catch (error) {
    $("empty").hidden = false;
    text("emptyTitle", "Lore is not reachable");
    text("emptyText", "Start the dashboard on this computer, then refresh.");
    $("content").hidden = true;
  } finally {
    button.disabled = false;
  }
}

$("refresh").addEventListener("click", load);
load();
setInterval(load, 30000);
