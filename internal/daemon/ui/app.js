"use strict";
// laman dashboard. Every request carries X-Laman-Client, which other web
// pages cannot send, so the API stays closed to cross-site requests.

const $ = (id) => document.getElementById(id);
let status = null, vers = null, logName = "php";
// Each section redraws only when its own data changes. Redrawing replaces
// buttons, and a click that lands while its button is replaced is lost;
// service uptimes change every poll, so they must not redraw the rest.
let drawn = {};
const changed = (name, data) => {
  const key = JSON.stringify(data);
  if (drawn[name] === key) return false;
  drawn[name] = key;
  return true;
};
const avail = {};       // kind -> release lines the source offers (fetched once)
let pending = null;     // upgrade waiting for its second click: {kind, line, until}
let exts = null;        // GET /api/ext for the chosen PHP version
let apps = null;        // GET /api/apps
let removing = null;    // app waiting for its second "Remove" click: {name, until}
let extPHP = "";        // chosen PHP version ("" = the default)
let opening = {};       // site host -> true while its tunnel opens
let copied = "";        // host whose share link was just copied
let shareOpts = "";     // host whose "▾" share options are open
const devOpen = new Set(); // Node sites whose dev server output is shown
const devOut = {};        // host -> latest output text
let devBusy = {};         // host -> true while a start/stop request runs
let devAsk = "";          // site named by ?start= (from a site's "start it" page), waiting for a click
let flashSite = "";       // site named by ?site=, highlighted once

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: { "X-Laman-Client": "1", ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  if (!res.ok) throw new Error(text.trim() || res.statusText);
  return text && res.headers.get("Content-Type")?.includes("json") ? JSON.parse(text) : text;
}

function el(tag, props = {}, ...children) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") n.className = v;
    else if (k.startsWith("on")) n.addEventListener(k.slice(2), v);
    else if (v !== undefined && v !== false) n.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat(Infinity)) if (c != null) n.append(c.nodeType ? c : document.createTextNode(String(c)));
  return n;
}

const short = (v) => (v || "").replace(/-\d+$/, "");
// tidy shortens the home folder to ~ (paths may use / or \).
const tidy = (p) => {
  const norm = (x) => x.replace(/\//g, "\\");
  const path = norm(p || ""), home = norm(status.userHome || "");
  return home && path.toLowerCase().startsWith(home.toLowerCase()) ? "~" + path.slice(home.length) : path;
};

// shortPath keeps the start and the last folders of a long path, where
// the name that matters is: ~\…\Sites\myproject.
const shortPath = (p) => {
  const parts = p.split("\\");
  return parts.length > 5 ? [parts[0], "…", ...parts.slice(-3)].join("\\") : p;
};

// The hosts job runs `laman hosts`, which raises the Windows admin prompt.
// Returns that job while it is the current one, else null.
function hostsJobOf() {
  const job = vers?.job || {};
  return /hosts file/.test(job.message || "") || (job.error && /hosts|elevation|admin/i.test(job.error)) ? job : null;
}

function siteURL(host) {
  const https = status.httpsPort > 0 && status.httpsTrusted;
  const port = https ? status.httpsPort : status.httpPort;
  const def = https ? 443 : 80;
  return `${https ? "https" : "http"}://${host}${port === def ? "" : ":" + port}/`;
}

// Redraws replace elements; if the focused one goes, focus moves to the
// element at the same place in the new markup, so keyboard users keep theirs.
function focusPath(node) {
  const path = [];
  while (node && !node.id && node.parentElement) {
    path.unshift([...node.parentElement.children].indexOf(node));
    node = node.parentElement;
  }
  return node?.id ? { root: node.id, path } : null;
}
function render(force) {
  if (!status) return;
  // Leave the tables alone while the user has a dropdown open; one in the
  // New project form still lets its job line and Create button update.
  if (document.activeElement?.tagName === "SELECT") {
    if ($("newproj").contains(document.activeElement)) drawNew();
    return;
  }
  const had = document.activeElement;
  const where = had && had !== document.body && $("main").contains(had) ? focusPath(had) : null;
  draw(force);
  if (where && !had.isConnected) {
    let n = $(where.root);
    for (const i of where.path) n = n?.children[i];
    if (n && n.tabIndex >= 0) n.focus({ preventScroll: true });
  }
}

function draw(force) {
  if (force) drawn = {};

  const problems = status.services.filter((s) => s.state !== "running" && s.state !== "stopped");
  const httpsNag = status.httpsNote || (status.httpsPort > 0 && !status.httpsTrusted);
  const notesCount = (status.hostsStale ? 1 : 0) + (status.notes || []).length + (httpsNag ? 1 : 0);
  const warn = problems.length || notesCount;
  $("dot").className = "dot " + (warn ? "warn" : "ok");
  $("state").textContent = problems.length ? `${problems[0].name} is ${problems[0].state}` : warn ? "running, see notes" : "running";
  if (changed("home", [status.services.map((s) => [s.name, s.state]), status.off, status.php, status.node, status.mariadb, status.postgres,
    status.redis, status.mailpit, status.sites.map((s) => [s.name, s.app]), problems.length, notesCount, status.sitesDir, status.sitesDirs])) renderHome(problems, notesCount);

  $("mail").hidden = !status.mailUrl;
  if (status.mailUrl) $("mail").href = status.mailUrl;

  // Standing notes (hosts, HTTPS, port clashes) live on Home; messages
  // from actions show wherever you are.
  const onHome = currentView() === "home";
  const job = vers?.job || {};
  const hostsJob = !!hostsJobOf();
  const up = status.update || {};
  if (changed("ver", [up, checkingUpdate])) {
    const v = $("ver");
    v.hidden = !up.current;
    const dev = up.current === "dev";
    v.textContent = dev ? "dev build" : up.available ? `v${up.current} → ${up.available}` : `v${up.current}`;
    v.className = "ver" + (up.available ? " new" : "");
    v.disabled = dev || checkingUpdate;
    v.title = dev ? "A local build: it doesn't look for updates"
      : up.available ? `laman ${up.available} is available. Click to check again.`
      : up.error ? `Last update check failed: ${up.error}. Click to try again.`
      : up.checked ? `Up to date (checked ${ago(up.checked)}). Click to check again.` : "Click to check for updates";
    v.onclick = checkUpdate;
  }

  const laragon = status.laragon || {};
  const notesData = [onHome, status.hostsStale, status.notes, status.httpsNote, status.httpsPort, status.httpsTrusted, hostsJob && job, up.available, up.running, laragon.notice];
  if (changed("notes", notesData)) {
    const notes = [];
    if (onHome && up.available) {
      notes.push(up.running
        ? [`Updating laman to ${up.available}… laman restarts, and this page reconnects by itself. Progress is in Logs > Upgrade.`]
        : [`laman ${up.available} is available (you have ${up.current}). `,
          el("button", { class: "inline", onclick: () => act(async () => {
            await api("POST", "/api/update");
            alertNote(`Updating to ${up.available}. laman restarts; the page reconnects by itself.`, "note info");
          }) }, "Update now"),
          " ", el("a", { href: up.url, target: "_blank", rel: "noopener" }, "What's new")]);
    }
    if (onHome) {
      if (status.hostsStale) {
        const waiting = hostsJob && job.running;
        notes.push(["Some sites are missing from the Windows hosts file, so their addresses do not open yet. ",
          el("button", { class: "inline", disabled: waiting || job.running,
            onclick: () => act(() => api("POST", "/api/hosts/sync")) },
            waiting ? "Approve the Windows prompt…" : "Update hosts file"),
          hostsJob && job.error ? el("span", { class: "why" }, ` ${job.error}`) : null]);
      }
      for (const n of status.notes || []) notes.push([n]);
      if (status.httpsNote) notes.push([status.httpsNote]);
      else if (status.httpsPort > 0 && !status.httpsTrusted) notes.push(["HTTPS works, but browsers will warn until you run ", el("code", {}, "laman trust"), "."]);
    }
    // An offer, not a problem: it doesn't count as a note in the summary.
    const offer = onHome && laragon.notice ? el("div", { class: "note info" },
      el("span", {}, "Laragon found — bring your projects and databases into laman? ",
        el("button", { class: "inline", onclick: () => { location.hash = "#import"; } }, "Import"), " ",
        el("button", { class: "inline", title: "Hide this; Import from Laragon stays under Project folders",
          onclick: () => act(() => api("POST", "/api/import/laragon/dismiss")) }, "Not now"))) : null;
    $("notes").replaceChildren(...notes.map((parts) => el("div", { class: "note" }, parts)), ...(offer ? [offer] : []));
  }

  const installed = vers?.versions.find((v) => v.kind === "php")?.installed || [];
  const ownSites = status.sites.filter((s) => !s.app);
  const shares = status.shares || [];
  $("sitefind").hidden = ownSites.length < 8;
  // Dev server uptimes and output change every poll; they are updated in
  // place below so the rows (and their buttons) stay put.
  const devShape = (status.dev || []).map(({ uptime, ...rest }) => rest);
  if (!(status.workers || []).length) workersOnly = false; // before drawing: "Show" with none left would list nothing
  if (changed("sites", [ownSites, status.php, installed, status.httpsPort, status.httpsTrusted, status.httpPort, shares, opening, copied, shareOpts,
    status.shareDomain, shareCfg?.pattern, status.folders, status.editor, siteQuery(), [...folded], devShape, status.devAuto, [...devOpen], devBusy, devAsk, flashSite, status.workers, workersOnly, hostsPopKey()])) renderSites(ownSites, installed, shares);
  if (changed("wkbar", [status.workers, workersOnly, stopAllAsk, stopAllBusy])) renderWorkerBar();
  const wks = status.workers || [];
  const wkBadge = $("nav-wk");
  wkBadge.hidden = !wks.length;
  wkBadge.textContent = String(wks.length);
  wkBadge.classList.toggle("bad", wks.some((w) => w.state === "crashed"));
  wkBadge.title = wks.length ? `${wks.length} worker${wks.length === 1 ? "" : "s"} switched on` : "";
  for (const pre of document.querySelectorAll("[data-devout]")) {
    const text = devOut[pre.dataset.devout] ?? "Loading…";
    if (pre.textContent !== text) {
      const atEnd = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
      pre.textContent = text;
      if (atEnd) pre.scrollTop = pre.scrollHeight;
    }
  }
  if (!(naming && document.activeElement?.classList.contains("fprefix")) && changed("folders", [status.folders, status.sites.map((s) => [s.path, s.app, s.linked, s.folder]), unfolding, picking, naming])) renderFolders();
  if (currentView() === "site") {
    const host = siteHost();
    const qrows = (queues?.queues || []).filter((q) => q.site === host);
    // Only what the Queue card shows: running jobs come and go every poll.
    const qn = (k) => qrows.reduce((n, q) => n + (q[k] || 0), 0);
    const qsum = [qn("waiting") + qn("delayed"), qn("failed")];
    if (changed("site", [host, parseSiteHash(location.hash).tab, detailShape(detail), detailErr, wkBusy, [...wkOpen], [...cargoAsk], status.sites.find((x) => x.host === host), status.php, installed, shares, opening, copied, shareOpts,
      status.shareDomain, status.editor, devShape.find((x) => x.host === host), devBusy[host], qsum, vers?.job, status.mailUrl, status.httpsTrusted, status.httpsPort, status.httpPort, hostsPopKey()]))
      renderSiteDetail(installed, shares, qrows);
    // Worker uptimes and logs change every poll: updated in place.
    const wk = detail?.workers;
    for (const n of document.querySelectorAll("[data-wkup]")) {
      const up = wk?.[n.dataset.wkup.split("|")[1]]?.status.uptime;
      const text = up ? ` · ${goSpan(up)}` : "";
      if (n.textContent !== text) n.textContent = text;
    }
    for (const pre of document.querySelectorAll("[data-wkout]")) {
      const text = wkOut[pre.dataset.wkout] ?? "Loading…";
      if (pre.textContent !== text) {
        const atEnd = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
        pre.textContent = text;
        if (atEnd) pre.scrollTop = pre.scrollHeight;
      }
    }
  }
  $("sites").hidden = ownSites.length === 0;
  $("nosites").hidden = ownSites.length > 0;

  // Uptimes change every poll; redrawing for them would replace the
  // switches under the cursor, so they are updated in place instead.
  const shape = status.services.map(({ uptime, ...rest }) => rest);
  if (changed("services", [shape, status.off, [...expanded], svcBusy])) renderServices();
  for (const s of status.services) {
    const cell = document.querySelector(`[data-up="${s.name}"]`);
    if (cell && s.state === "running") cell.textContent = s.uptime || "";
  }

  if (vers && changed("versions", [vers, avail, pending])) renderVersions();
  drawNew();
  if (editors && changed("editors", [editors, status.editor])) renderEditors();
  if (apps && changed("apps", [apps, removing, status.httpsPort, status.httpsTrusted, status.httpPort, hostsPopKey()])) renderApps();
  if (shareCfg && changed("sharing", [shareCfg, shareEditing])) renderSharing();
  if (queues && changed("queues", [queues, [...openQueues], queueJobs, clearing, [...othersOpen], $("qfind").value])) renderQueues();
  if (exts && changed("exts", [exts, $("extfilter").value, vers?.versions.find((v) => v.kind === "php")?.installed])) renderExts();
  drawImport();
}

// Job messages ("Installed PHP 8.4") stay 10 seconds after the job ends;
// errors stay until the next job.
const jobSeen = {};
// A finished job's message shows only if this page saw it running or the
// user just did something, so an old "Updated the hosts file" from hours
// ago doesn't greet every visit.
const jobRan = {};
let lastAct = 0;
function jobText(key, job) {
  if (job.error) return job.error;
  if (job.running) { jobRan[key] = true; delete jobSeen[key]; return job.message || ""; }
  if (!job.message) return "";
  if (jobSeen[key]?.msg !== job.message) {
    const fresh = jobRan[key] || Date.now() - lastAct < 60000;
    jobSeen[key] = { msg: job.message, at: fresh ? Date.now() : 0 };
    delete jobRan[key];
    if (fresh) setTimeout(() => render(true), 10100);
  }
  return Date.now() - jobSeen[key].at < 10000 ? job.message : "";
}

// Sites, grouped by the project folder they are in (links last). With one
// group there are no headers; a group can be folded away, and the search
// box narrows every group at once.
let folded = new Set(); // folder paths folded away (kept in this browser)
let foldChosen = false;  // false until the user folds or opens a group
try {
  const saved = localStorage.getItem("laman.folded");
  if (saved) { folded = new Set(JSON.parse(saved)); foldChosen = true; }
} catch { /* private window */ }
const siteQuery = () => ($("sitefind")?.value || "").trim().toLowerCase();

// Switched-on queue workers and Reverb servers, seen from Home (status.workers).
let workersOnly = false;  // "Show": list only the sites with workers on
let stopAllAsk = false;   // "Stop all" asked once; a second click does it
let stopAllBusy = false;
const WK_RANK = { crashed: 3, waiting: 2, starting: 2, running: 1 };
const wkClass = (state) => state === "running" ? "running" : state === "crashed" ? "crashed" : WK_RANK[state] === 2 ? "starting" : "stopped";
const worstState = (list) => list.reduce((a, w) => (WK_RANK[w.state] || 0) > (WK_RANK[a] || 0) ? w.state : a, "off");
const workersOf = (host) => (status.workers || []).filter((w) => w.host === host);

function renderWorkerBar() {
  const bar = $("wkbar");
  const wks = status.workers || [];
  if (!wks.length) { workersOnly = false; stopAllAsk = false; bar.hidden = true; bar.replaceChildren(); return; }
  const sitesOn = new Set(wks.map((w) => w.host)).size;
  const count = (st) => wks.filter((w) => st.includes(w.state)).length;
  const crashed = count(["crashed"]), waiting = count(["waiting", "starting"]);
  const running = count(["running"]);
  const stopAll = async () => {
    if (!stopAllAsk) {
      stopAllAsk = true;
      render();
      setTimeout(() => { if (stopAllAsk && !stopAllBusy) { stopAllAsk = false; render(); } }, 4000);
      return;
    }
    stopAllBusy = true;
    render();
    const failed = [];
    for (const w of [...wks]) {
      try { await api("POST", `/api/workers/${w.kind}/switch`, { site: w.host, on: false }); }
      catch (e) { failed.push(`${w.host} ${w.kind}: ${e.message}`); }
    }
    stopAllBusy = false;
    stopAllAsk = false;
    workersOnly = false;
    if (failed.length) alertNote(`Could not switch off ${failed.length === 1 ? "a worker" : `${failed.length} workers`}: ${failed.join("; ")}`);
    else alertNote(`Switched off ${wks.length} worker${wks.length === 1 ? "" : "s"}.`, "note info");
    await refresh();
  };
  bar.hidden = false;
  bar.replaceChildren(
    el("span", { class: "wksum" },
      running === wks.length ? "Workers running: " : "Workers on: ",
      el("b", {}, `${wks.length}`), ` on ${sitesOn} site${sitesOn === 1 ? "" : "s"}`,
      crashed ? el("span", { class: "wkbad" }, ` · ${crashed} crashed`) : null,
      waiting ? el("span", { class: "wkwarn" }, ` · ${waiting} waiting`) : null),
    el("button", { class: "inline", "aria-pressed": workersOnly ? "true" : "false",
      title: workersOnly ? "List every site again" : "List only the sites with workers switched on",
      onclick: () => { workersOnly = !workersOnly; render(true); } }, workersOnly ? "Show all" : "Show"),
    el("button", { class: "inline", disabled: stopAllBusy,
      title: "Switch off every queue worker and Reverb server (they stay off when laman restarts)",
      onclick: stopAll }, stopAllBusy ? "Switching off…" : stopAllAsk ? `Switch off ${wks.length} worker${wks.length === 1 ? "" : "s"}?` : "Stop all"));
}

// A row's worker marks: one per switched-on worker, linking to the site's page.
function workerMarks(host) {
  const list = workersOf(host);
  if (!list.length) return null;
  return el("span", { class: "wkmarks" }, list.map((w) =>
    el("a", { class: `wkmark devstate ${wkClass(w.state)}`, href: siteHash(host, "workers"),
      title: `${w.kind === "queue" ? "Queue worker" : "Reverb"}: ${w.state}` }, w.kind)));
}

function renderSites(ownSites, installed, shares) {
  const q = siteQuery();
  const withWorkers = new Set((status.workers || []).map((w) => w.host));
  const match = (s) => (!q || s.host.toLowerCase().includes(q) || s.path.toLowerCase().includes(q)) && (!workersOnly || withWorkers.has(s.host));
  const groups = (status.folders || []).map((f) => ({ key: f.dir, title: f.dir, prefix: f.prefix, list: [] }));
  const linked = { key: "", title: "Linked", list: [] };
  // Folders with nothing a browser can open go last, folded unless opened
  // (for this group, being in `folded` means open).
  const none = { key: NONE, title: "Not websites", list: [] };
  for (const s of ownSites) {
    if (s.kind === "none") { none.list.push(s); continue; }
    const g = groups.find((x) => s.folder && normDir(x.key) === normDir(s.folder)) || linked;
    g.list.push(s);
  }
  if (linked.list.length) groups.push(linked);
  if (none.list.length) groups.push(none);
  const used = groups.filter((g) => g.list.length);
  const flat = used.length < 2;
  // A long list starts with every group but the first folded, so Home
  // opens as an overview; Find still searches all of them.
  if (!foldChosen && !flat && ownSites.length > 30) {
    for (const g of used.slice(1)) if (g.key !== NONE) folded.add(g.key);
    foldChosen = true;
  }
  const out = [];
  for (const g of used) {
    const shown = g.list.filter(match);
    if ((q || workersOnly) && !shown.length) continue;
    const isFolded = !q && !workersOnly && !flat && (g.key === NONE ? !folded.has(g.key) : folded.has(g.key));
    const gw = (status.workers || []).filter((w) => g.list.some((s) => s.host === w.host));
    if (!flat) {
      out.push(el("button", { class: "grp", "aria-expanded": isFolded ? "false" : "true",
        title: isFolded ? "Show these sites" : "Hide these sites",
        onclick: () => {
          if (q) return;
          folded.has(g.key) ? folded.delete(g.key) : folded.add(g.key);
          foldChosen = true;
          try { localStorage.setItem("laman.folded", JSON.stringify([...folded])); } catch { /* private window */ }
          render(true);
        } },
        el("span", { class: "chev", "aria-hidden": "true" }, "▸"),
        el("span", { class: "gname" }, g.key === NONE ? g.title : g.key ? g.title.split(/[\\/]/).filter(Boolean).pop() : "Linked"),
        g.key === NONE ? el("span", { class: "gpath" }, "no index.php, index.html or dev script: infra, docs, notes")
          : g.key ? el("span", { class: "gpath mono" }, shortPath(tidy(g.title))) : el("span", { class: "gpath" }, "folders served with laman link"),
        gw.length ? el("span", { class: `gwk devstate ${wkClass(worstState(gw))}`, title: gw.map((w) => `${w.host} ${w.kind}: ${w.state}`).join(", ") },
          `${gw.length} worker${gw.length === 1 ? "" : "s"}`) : null,
        el("span", { class: "gcount" }, q || workersOnly ? `${shown.length} of ${g.list.length}` : `${g.list.length} site${g.list.length === 1 ? "" : "s"}`)));
    }
    if (!isFolded) out.push(...shown.map((s) => siteRow(s, installed, shares)));
  }
  if (q && !out.length) out.push(el("div", { class: "empty-state" }, `No site matches “${q}”.`));
  $("sites").replaceChildren(...out);
}

const NONE = "\u0000none"; // the "Not websites" group's key

// Icons. Line icons: Tabler Icons (MIT, tabler.io/icons). Brand marks:
// Simple Icons (CC0, simpleicons.org); the marks belong to their owners and
// only name the software (the Go and Rust marks are our own drawings, not
// the official logos). el() makes HTML elements, which can't draw SVG.
const LINE_ICONS = {
  share: "<path d=\"M6 12m-3 0a3 3 0 1 0 6 0a3 3 0 1 0 -6 0\" /><path d=\"M18 6m-3 0a3 3 0 1 0 6 0a3 3 0 1 0 -6 0\" /><path d=\"M18 18m-3 0a3 3 0 1 0 6 0a3 3 0 1 0 -6 0\" /><path d=\"M8.7 10.7l6.6 -3.4\" /><path d=\"M8.7 13.3l6.6 3.4\" />",
  shared: "<path d=\"M20.94 13.045a9 9 0 1 0 -8.953 7.955\" /><path d=\"M3.6 9h16.8\" /><path d=\"M3.6 15h9.4\" /><path d=\"M11.5 3a17 17 0 0 0 0 18\" /><path d=\"M12.5 3a16.991 16.991 0 0 1 2.529 10.294\" /><path d=\"M16 22l5 -5\" /><path d=\"M21 21.5v-4.5h-4.5\" />",
  loader: "<path d=\"M12 3a9 9 0 1 0 9 9\" />",
  folder: "<path d=\"M5 4h4l3 3h7a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-14a2 2 0 0 1 -2 -2v-11a2 2 0 0 1 2 -2\" />",
  code: "<path d=\"M7 8l-4 4l4 4\" /><path d=\"M17 8l4 4l-4 4\" /><path d=\"M14 4l-4 16\" />",
  open: "<path d=\"M12 6h-6a2 2 0 0 0 -2 2v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2 -2v-6\" /><path d=\"M11 13l9 -9\" /><path d=\"M15 4h5v5\" />",
  chevron: "<path d=\"M6 9l6 6l6 -6\" />",
  globe: "<path d=\"M3 12a9 9 0 1 0 18 0a9 9 0 0 0 -18 0\" /><path d=\"M3.6 9h16.8\" /><path d=\"M3.6 15h16.8\" /><path d=\"M11.5 3a17 17 0 0 0 0 18\" /><path d=\"M12.5 3a17 17 0 0 1 0 18\" />",
  shield: "<path d=\"M12 3a12 12 0 0 0 8.5 3a12 12 0 0 1 -8.5 15a12 12 0 0 1 -8.5 -15a12 12 0 0 0 8.5 -3\" />",
  refresh: "<path d=\"M20 11a8.1 8.1 0 0 0 -15.5 -2m-.5 -4v4h4\" /><path d=\"M4 13a8.1 8.1 0 0 0 15.5 2m.5 4v-4h-4\" />",
  database: "<path d=\"M4 6a8 3 0 1 0 16 0a8 3 0 1 0 -16 0\" /><path d=\"M4 6v6a8 3 0 0 0 16 0v-6\" /><path d=\"M4 12v6a8 3 0 0 0 16 0v-6\" />",
  stack: "<path d=\"M12 4l-8 4l8 4l8 -4l-8 -4\" /><path d=\"M4 12l8 4l8 -4\" /><path d=\"M4 16l8 4l8 -4\" />",
  box: "<path d=\"M12 3l8 4.5l0 9l-8 4.5l-8 -4.5l0 -9l8 -4.5\" /><path d=\"M12 12l8 -4.5\" /><path d=\"M12 12l0 9\" /><path d=\"M12 12l-8 -4.5\" />",
  back: "<path d=\"M15 6l-6 6l6 6\" />",
  eye: "<path d=\"M10 12a2 2 0 1 0 4 0a2 2 0 0 0 -4 0\" /><path d=\"M21 12c-2.4 4 -5.4 6 -9 6c-3.6 0 -6.6 -2 -9 -6c2.4 -4 5.4 -6 9 -6c3.6 0 6.6 2 9 6\" />",
  eyeOff: "<path d=\"M10.585 10.587a2 2 0 0 0 2.829 2.828\" /><path d=\"M16.681 16.673a8.717 8.717 0 0 1 -4.681 1.327c-3.6 0 -6.6 -2 -9 -6c1.272 -2.12 2.712 -3.678 4.32 -4.674m2.86 -1.146a9.055 9.055 0 0 1 1.82 -.18c3.6 0 6.6 2 9 6c-.666 1.11 -1.379 2.067 -2.138 2.87\" /><path d=\"M3 3l18 18\" />",
  pencil: "<path d=\"M4 20h4l10.5 -10.5a2.828 2.828 0 1 0 -4 -4l-10.5 10.5v4\" /><path d=\"M13.5 6.5l4 4\" />",
  trash: "<path d=\"M4 7l16 0\" /><path d=\"M10 11l0 6\" /><path d=\"M14 11l0 6\" /><path d=\"M5 7l1 12a2 2 0 0 0 2 2h8a2 2 0 0 0 2 -2l1 -12\" /><path d=\"M9 7v-3a1 1 0 0 1 1 -1h4a1 1 0 0 1 1 1v3\" />",
  check: "<path d=\"M5 12l5 5l10 -10\" />",
  inbox: "<path d=\"M4 4m0 2a2 2 0 0 1 2 -2h12a2 2 0 0 1 2 2v12a2 2 0 0 1 -2 2h-12a2 2 0 0 1 -2 -2z\" /><path d=\"M4 13h3l3 3h4l3 -3h3\" />",
};
const BRAND_ICONS = {
  caddy: "<path d=\"M11.094.47c-.842 0-1.696.092-2.552.288a11.37 11.37 0 0 0-4.87 2.423 10.632 10.632 0 0 0-2.36 2.826A10.132 10.132 0 0 0 .305 8.582c-.398 1.62-.4 3.336-.043 5.048.085.405.183.809.31 1.212a11.85 11.85 0 0 0 1.662 3.729 3.273 3.273 0 0 0-.086.427 3.323 3.323 0 0 0 2.848 3.71 3.279 3.279 0 0 0 1.947-.346c1.045.51 2.17.864 3.339 1.04a11.66 11.66 0 0 0 4.285-.155 11.566 11.566 0 0 0 4.936-2.485 10.643 10.643 0 0 0 2.352-2.894 11.164 11.164 0 0 0 1.356-4.424 11.214 11.214 0 0 0-.498-4.335c.175-.077.338-.175.486-.293a.444.444 89.992 0 0 .001 0c.402-.322.693-.794.777-1.342a2.146 2.146 0 0 0-1.79-2.434 2.115 2.115 0 0 0-1.205.171c-.038-.043-.078-.086-.113-.13a11.693 11.693 0 0 0-3.476-2.93 13.348 13.348 0 0 0-1.76-.81 13.55 13.55 0 0 0-2.06-.613A12.121 12.121 0 0 0 11.093.47Zm.714.328c.345-.004.688.01 1.028.042a9.892 9.892 0 0 1 2.743.639c.984.39 1.89.958 2.707 1.632.803.662 1.502 1.45 2.091 2.328.026.039.048.08.07.12a2.12 2.12 0 0 0-.435 2.646c-.158.114-.97.692-1.634 1.183-.414.308-.733.557-.733.557l.581.68s.296-.276.665-.638c.572-.562 1.229-1.233 1.395-1.403a2.122 2.122 0 0 0 1.907.677 11.229 11.229 0 0 1-.013 4.046 11.41 11.41 0 0 1-1.475 3.897 12.343 12.343 0 0 1-2.079 2.587c-1.19 1.125-2.633 2.022-4.306 2.531a10.826 10.826 0 0 1-3.973.484 11.04 11.04 0 0 1-3.057-.652 3.304 3.304 0 0 0 1.417-2.294 3.275 3.275 0 0 0-.294-1.842c.18-.162.403-.363.656-.6 1.015-.955 2.353-2.303 2.353-2.303l-.47-.599s-1.63.972-2.801 1.728c-.307.198-.573.378-.777.517a3.273 3.273 0 0 0-1.516-.611c-1.507-.198-2.927.672-3.487 2.017a10.323 10.323 0 0 1-.695-1.078A10.92 10.92 0 0 1 .728 14.8a10.35 10.35 0 0 1-.2-1.212c-.164-1.653.103-3.258.629-4.754a12.95 12.95 0 0 1 1.087-2.288c.57-.968 1.248-1.872 2.069-2.656A11.013 11.013 0 0 1 11.808.797Zm-.147 3.257a3.838 3.838 0 0 0-3.82 3.82v2.36h-.94c-.751 0-1.377.625-1.377 1.377v3.8h1.46v-3.718h9.354v6.264H10.02v1.46h6.4c.751 0 1.377-.625 1.377-1.377v-6.43c0-.751-.626-1.377-1.377-1.377h-.94v-2.36a3.838 3.838 0 0 0-3.82-3.819zm0 1.46a2.371 2.371 0 0 1 2.36 2.36v2.36H9.3v-2.36a2.372 2.372 0 0 1 2.36-2.36zm10.141.392a1.253 1.253 0 0 1 1.296 1.434c-.049.319-.217.59-.453.78-.266.213-.61.318-.968.264a1.253 1.253 0 0 1-1.045-1.42 1.255 1.255 0 0 1 1.17-1.058zM5.384 17.425a2.02 2.02 0 0 1 1.917 1.298c.116.3.159.628.114.967a2.015 2.015 0 0 1-2.249 1.728 2.016 2.016 0 0 1-1.727-2.25 2.017 2.017 0 0 1 1.945-1.743z\"/>",
  php: "<path d=\"M7.01 10.207h-.944l-.515 2.648h.838c.556 0 .97-.105 1.242-.314.272-.21.455-.559.55-1.049.092-.47.05-.802-.124-.995-.175-.193-.523-.29-1.047-.29zM12 5.688C5.373 5.688 0 8.514 0 12s5.373 6.313 12 6.313S24 15.486 24 12c0-3.486-5.373-6.312-12-6.312zm-3.26 7.451c-.261.25-.575.438-.917.551-.336.108-.765.164-1.285.164H5.357l-.327 1.681H3.652l1.23-6.326h2.65c.797 0 1.378.209 1.744.628.366.418.476 1.002.33 1.752a2.836 2.836 0 0 1-.305.847c-.143.255-.33.49-.561.703zm4.024.715l.543-2.799c.063-.318.039-.536-.068-.651-.107-.116-.336-.174-.687-.174H11.46l-.704 3.625H9.388l1.23-6.327h1.367l-.327 1.682h1.218c.767 0 1.295.134 1.586.401s.378.7.263 1.299l-.572 2.944h-1.389zm7.597-2.265a2.782 2.782 0 0 1-.305.847c-.143.255-.33.49-.561.703a2.44 2.44 0 0 1-.917.551c-.336.108-.765.164-1.286.164h-1.18l-.327 1.682h-1.378l1.23-6.326h2.649c.797 0 1.378.209 1.744.628.366.417.477 1.001.331 1.751zM17.766 10.207h-.943l-.516 2.648h.838c.557 0 .971-.105 1.242-.314.272-.21.455-.559.551-1.049.092-.47.049-.802-.125-.995s-.524-.29-1.047-.29z\"/>",
  node: "<path d=\"M11.998,24c-0.321,0-0.641-0.084-0.922-0.247l-2.936-1.737c-0.438-0.245-0.224-0.332-0.08-0.383 c0.585-0.203,0.703-0.25,1.328-0.604c0.065-0.037,0.151-0.023,0.218,0.017l2.256,1.339c0.082,0.045,0.197,0.045,0.272,0l8.795-5.076 c0.082-0.047,0.134-0.141,0.134-0.238V6.921c0-0.099-0.053-0.192-0.137-0.242l-8.791-5.072c-0.081-0.047-0.189-0.047-0.271,0 L3.075,6.68C2.99,6.729,2.936,6.825,2.936,6.921v10.15c0,0.097,0.054,0.189,0.139,0.235l2.409,1.392 c1.307,0.654,2.108-0.116,2.108-0.89V7.787c0-0.142,0.114-0.253,0.256-0.253h1.115c0.139,0,0.255,0.112,0.255,0.253v10.021 c0,1.745-0.95,2.745-2.604,2.745c-0.508,0-0.909,0-2.026-0.551L2.28,18.675c-0.57-0.329-0.922-0.945-0.922-1.604V6.921 c0-0.659,0.353-1.275,0.922-1.603l8.795-5.082c0.557-0.315,1.296-0.315,1.848,0l8.794,5.082c0.57,0.329,0.924,0.944,0.924,1.603 v10.15c0,0.659-0.354,1.273-0.924,1.604l-8.794,5.078C12.643,23.916,12.324,24,11.998,24z M19.099,13.993 c0-1.9-1.284-2.406-3.987-2.763c-2.731-0.361-3.009-0.548-3.009-1.187c0-0.528,0.235-1.233,2.258-1.233 c1.807,0,2.473,0.389,2.747,1.607c0.024,0.115,0.129,0.199,0.247,0.199h1.141c0.071,0,0.138-0.031,0.186-0.081 c0.048-0.054,0.074-0.123,0.067-0.196c-0.177-2.098-1.571-3.076-4.388-3.076c-2.508,0-4.004,1.058-4.004,2.833 c0,1.925,1.488,2.457,3.895,2.695c2.88,0.282,3.103,0.703,3.103,1.269c0,0.983-0.789,1.402-2.642,1.402 c-2.327,0-2.839-0.584-3.011-1.742c-0.02-0.124-0.126-0.215-0.253-0.215h-1.137c-0.141,0-0.254,0.112-0.254,0.253 c0,1.482,0.806,3.248,4.655,3.248C17.501,17.007,19.099,15.91,19.099,13.993z\"/>",
  mariadb: "<path d=\"M23.157 4.412c-.676.284-.79.31-1.673.372-.65.045-.757.057-1.212.209-.75.246-1.395.75-2.02 1.59-.296.398-1.249 1.913-1.249 1.988 0 .057-.65.998-.915 1.32-.574.713-1.08 1.079-2.14 1.59-.77.36-1.224.524-4.102 1.477-1.073.353-2.133.738-2.367.864-.852.449-1.515 1.036-2.203 1.938-1.003 1.32-.972 1.313-3.042.947a12.264 12.264 0 00-.675-.063c-.644-.05-1.023.044-1.332.334L0 17.193l.177.088c.094.05.353.234.561.398.215.17.461.347.55.391.088.044.17.088.183.101.012.013-.089.17-.228.353-.435.581-.593.871-.574 1.048.019.164.032.17.43.17.517-.006.826-.056 1.261-.208.65-.233 2.058-.94 2.784-1.4.776-.5 1.717-.998 1.956-1.042.082-.02.354-.07.594-.114.58-.107 1.464-.095 2.587.05.108.013.373.045.6.064.227.025.43.057.454.076.026.012.474.037.998.056.934.026 1.104.007 1.3-.189.126-.133.385-.631.498-.985.209-.643.417-.921.366-.492-.113.966-.322 1.692-.713 2.411-.259.499-.663 1.092-.934 1.395-.322.347-.315.36.088.315.619-.063 1.471-.397 2.096-.82.827-.562 1.647-1.691 2.19-3.03.107-.27.22-.22.183.083-.013.094-.038.315-.057.498l-.031.328.353-.202c.833-.48 1.414-1.262 2.127-2.884.227-.518.877-2.922 1.073-3.976a9.64 9.64 0 01.271-1.042c.127-.429.196-.555.48-.858.183-.19.625-.555.978-.808.72-.505.953-.75 1.187-1.205.208-.417.284-1.13.132-1.357-.132-.202-.284-.196-.763.006Z\"/>",
  postgres: "<path d=\"M23.5594 14.7228a.5269.5269 0 0 0-.0563-.1191c-.139-.2632-.4768-.3418-1.0074-.2321-1.6533.3411-2.2935.1312-2.5256-.0191 1.342-2.0482 2.445-4.522 3.0411-6.8297.2714-1.0507.7982-3.5237.1222-4.7316a1.5641 1.5641 0 0 0-.1509-.235C21.6931.9086 19.8007.0248 17.5099.0005c-1.4947-.0158-2.7705.3461-3.1161.4794a9.449 9.449 0 0 0-.5159-.0816 8.044 8.044 0 0 0-1.3114-.1278c-1.1822-.0184-2.2038.2642-3.0498.8406-.8573-.3211-4.7888-1.645-7.2219.0788C.9359 2.1526.3086 3.8733.4302 6.3043c.0409.818.5069 3.334 1.2423 5.7436.4598 1.5065.9387 2.7019 1.4334 3.582.553.9942 1.1259 1.5933 1.7143 1.7895.4474.1491 1.1327.1441 1.8581-.7279.8012-.9635 1.5903-1.8258 1.9446-2.2069.4351.2355.9064.3625 1.39.3772a.0569.0569 0 0 0 .0004.0041 11.0312 11.0312 0 0 0-.2472.3054c-.3389.4302-.4094.5197-1.5002.7443-.3102.064-1.1344.2339-1.1464.8115-.0025.1224.0329.2309.0919.3268.2269.4231.9216.6097 1.015.6331 1.3345.3335 2.5044.092 3.3714-.6787-.017 2.231.0775 4.4174.3454 5.0874.2212.5529.7618 1.9045 2.4692 1.9043.2505 0 .5263-.0291.8296-.0941 1.7819-.3821 2.5557-1.1696 2.855-2.9059.1503-.8707.4016-2.8753.5388-4.1012.0169-.0703.0357-.1207.057-.1362.0007-.0005.0697-.0471.4272.0307a.3673.3673 0 0 0 .0443.0068l.2539.0223.0149.001c.8468.0384 1.9114-.1426 2.5312-.4308.6438-.2988 1.8057-1.0323 1.5951-1.6698zM2.371 11.8765c-.7435-2.4358-1.1779-4.8851-1.2123-5.5719-.1086-2.1714.4171-3.6829 1.5623-4.4927 1.8367-1.2986 4.8398-.5408 6.108-.13-.0032.0032-.0066.0061-.0098.0094-2.0238 2.044-1.9758 5.536-1.9708 5.7495-.0002.0823.0066.1989.0162.3593.0348.5873.0996 1.6804-.0735 2.9184-.1609 1.1504.1937 2.2764.9728 3.0892.0806.0841.1648.1631.2518.2374-.3468.3714-1.1004 1.1926-1.9025 2.1576-.5677.6825-.9597.5517-1.0886.5087-.3919-.1307-.813-.5871-1.2381-1.3223-.4796-.839-.9635-2.0317-1.4155-3.5126zm6.0072 5.0871c-.1711-.0428-.3271-.1132-.4322-.1772.0889-.0394.2374-.0902.4833-.1409 1.2833-.2641 1.4815-.4506 1.9143-1.0002.0992-.126.2116-.2687.3673-.4426a.3549.3549 0 0 0 .0737-.1298c.1708-.1513.2724-.1099.4369-.0417.156.0646.3078.26.3695.4752.0291.1016.0619.2945-.0452.4444-.9043 1.2658-2.2216 1.2494-3.1676 1.0128zm2.094-3.988-.0525.141c-.133.3566-.2567.6881-.3334 1.003-.6674-.0021-1.3168-.2872-1.8105-.8024-.6279-.6551-.9131-1.5664-.7825-2.5004.1828-1.3079.1153-2.4468.079-3.0586-.005-.0857-.0095-.1607-.0122-.2199.2957-.2621 1.6659-.9962 2.6429-.7724.4459.1022.7176.4057.8305.928.5846 2.7038.0774 3.8307-.3302 4.7363-.084.1866-.1633.3629-.2311.5454zm7.3637 4.5725c-.0169.1768-.0358.376-.0618.5959l-.146.4383a.3547.3547 0 0 0-.0182.1077c-.0059.4747-.054.6489-.115.8693-.0634.2292-.1353.4891-.1794 1.0575-.11 1.4143-.8782 2.2267-2.4172 2.5565-1.5155.3251-1.7843-.4968-2.0212-1.2217a6.5824 6.5824 0 0 0-.0769-.2266c-.2154-.5858-.1911-1.4119-.1574-2.5551.0165-.5612-.0249-1.9013-.3302-2.6462.0044-.2932.0106-.5909.019-.8918a.3529.3529 0 0 0-.0153-.1126 1.4927 1.4927 0 0 0-.0439-.208c-.1226-.4283-.4213-.7866-.7797-.9351-.1424-.059-.4038-.1672-.7178-.0869.067-.276.1831-.5875.309-.9249l.0529-.142c.0595-.16.134-.3257.213-.5012.4265-.9476 1.0106-2.2453.3766-5.1772-.2374-1.0981-1.0304-1.6343-2.2324-1.5098-.7207.0746-1.3799.3654-1.7088.5321a5.6716 5.6716 0 0 0-.1958.1041c.0918-1.1064.4386-3.1741 1.7357-4.4823a4.0306 4.0306 0 0 1 .3033-.276.3532.3532 0 0 0 .1447-.0644c.7524-.5706 1.6945-.8506 2.802-.8325.4091.0067.8017.0339 1.1742.081 1.939.3544 3.2439 1.4468 4.0359 2.3827.8143.9623 1.2552 1.9315 1.4312 2.4543-1.3232-.1346-2.2234.1268-2.6797.779-.9926 1.4189.543 4.1729 1.2811 5.4964.1353.2426.2522.4522.2889.5413.2403.5825.5515.9713.7787 1.2552.0696.087.1372.1714.1885.245-.4008.1155-1.1208.3825-1.0552 1.717-.0123.1563-.0423.4469-.0834.8148-.0461.2077-.0702.4603-.0994.7662zm.8905-1.6211c-.0405-.8316.2691-.9185.5967-1.0105a2.8566 2.8566 0 0 0 .135-.0406 1.202 1.202 0 0 0 .1342.103c.5703.3765 1.5823.4213 3.0068.1344-.2016.1769-.5189.3994-.9533.6011-.4098.1903-1.0957.333-1.7473.3636-.7197.0336-1.0859-.0807-1.1721-.151zm.5695-9.2712c-.0059.3508-.0542.6692-.1054 1.0017-.055.3576-.112.7274-.1264 1.1762-.0142.4368.0404.8909.0932 1.3301.1066.887.216 1.8003-.2075 2.7014a3.5272 3.5272 0 0 1-.1876-.3856c-.0527-.1276-.1669-.3326-.3251-.6162-.6156-1.1041-2.0574-3.6896-1.3193-4.7446.3795-.5427 1.3408-.5661 2.1781-.463zm.2284 7.0137a12.3762 12.3762 0 0 0-.0853-.1074l-.0355-.0444c.7262-1.1995.5842-2.3862.4578-3.4385-.0519-.4318-.1009-.8396-.0885-1.2226.0129-.4061.0666-.7543.1185-1.0911.0639-.415.1288-.8443.1109-1.3505.0134-.0531.0188-.1158.0118-.1902-.0457-.4855-.5999-1.938-1.7294-3.253-.6076-.7073-1.4896-1.4972-2.6889-2.0395.5251-.1066 1.2328-.2035 2.0244-.1859 2.0515.0456 3.6746.8135 4.8242 2.2824a.908.908 0 0 1 .0667.1002c.7231 1.3556-.2762 6.2751-2.9867 10.5405zm-8.8166-6.1162c-.025.1794-.3089.4225-.6211.4225a.5821.5821 0 0 1-.0809-.0056c-.1873-.026-.3765-.144-.5059-.3156-.0458-.0605-.1203-.178-.1055-.2844.0055-.0401.0261-.0985.0925-.1488.1182-.0894.3518-.1226.6096-.0867.3163.0441.6426.1938.6113.4186zm7.9305-.4114c.0111.0792-.049.201-.1531.3102-.0683.0717-.212.1961-.4079.2232a.5456.5456 0 0 1-.075.0052c-.2935 0-.5414-.2344-.5607-.3717-.024-.1765.2641-.3106.5611-.352.297-.0414.6111.0088.6356.1851z\"/>",
  go: "<path fill=\"none\" stroke=\"currentColor\" stroke-width=\"2.4\" stroke-linecap=\"round\" stroke-linejoin=\"round\" d=\"M19.5 7.5A8.5 8.5 0 1 0 20.5 12.5H12.5\"/>",
  rust: "<path fill=\"none\" stroke=\"currentColor\" stroke-width=\"2\" stroke-linecap=\"round\" stroke-linejoin=\"round\" d=\"M12 2.5l8.2 4.75v9.5L12 21.5l-8.2-4.75v-9.5zM9.5 16.5v-9h3.2a2.4 2.4 0 0 1 0 4.8H9.5m3.2 0l2.3 4.2\"/>",
  redis: "<path d=\"M22.71 13.145c-1.66 2.092-3.452 4.483-7.038 4.483-3.203 0-4.397-2.825-4.48-5.12.701 1.484 2.073 2.685 4.214 2.63 4.117-.133 6.94-3.852 6.94-7.239 0-4.05-3.022-6.972-8.268-6.972-3.752 0-8.4 1.428-11.455 3.685C2.59 6.937 3.885 9.958 4.35 9.626c2.648-1.904 4.748-3.13 6.784-3.744C8.12 9.244.886 17.05 0 18.425c.1 1.261 1.66 4.648 2.424 4.648.232 0 .431-.133.664-.365a100.49 100.49 0 0 0 5.54-6.765c.222 3.104 1.748 6.898 6.014 6.898 3.819 0 7.604-2.756 9.33-8.965.2-.764-.73-1.361-1.261-.73zm-4.349-5.013c0 1.959-1.926 2.922-3.685 2.922-.941 0-1.664-.247-2.235-.568 1.051-1.592 2.092-3.225 3.21-4.973 1.972.334 2.71 1.43 2.71 2.619z\"/>",
};
function svg(body, attrs) {
  const t = document.createElement("template");
  t.innerHTML = `<svg viewBox="0 0 24 24" ${attrs} aria-hidden="true" focusable="false">${body}</svg>`;
  return t.content.firstChild;
}
const icon = (name) => svg(LINE_ICONS[name], 'fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"');
// Sites that run their own dev server process: Node, Go and Rust apps.
const hasDevServer = (s) => s.kind === "node" || s.kind === "go" || s.kind === "rust";
const DEV_NAMES = { node: "Node", go: "Go", rust: "Rust" };
const brandIcon = (name) => BRAND_ICONS[name] ? svg(BRAND_ICONS[name], 'fill="currentColor"') : icon(name);

// The end of a row, one icon toolbar: share, folder, editor | open.
function rowEnds(s, open = true, share = null) {
  return el("span", { class: "ends" },
    share,
    s.path ? el("button", { class: "icon", title: `Open ${tidy(s.path)} in Explorer`, "aria-label": `Open ${s.host}'s folder`,
      onclick: () => act(() => api("POST", "/api/sites/reveal", { site: s.host, in: "folder" })) }, icon("folder")) : null,
    s.path && status.editor ? el("button", { class: "icon", title: `Open in ${status.editor}`, "aria-label": `Open ${s.host} in ${status.editor}`,
      onclick: () => act(async () => {
        await api("POST", "/api/sites/reveal", { site: s.host, in: "editor" });
        alertNote(`Opening ${s.name} in ${status.editor}…`, "note info");
      }) }, icon("code")) : null,
    open ? el("span", { class: "sep", "aria-hidden": "true" }) : null,
    open ? openLink(s.host, { class: "icon open", title: `Open ${s.host}`, "aria-label": `Open ${s.host}` }, icon("open")) : null);
}

// Open buttons: a plain link, unless the site is missing from the hosts
// file; then a button with an amber dot that opens a popover offering to
// add it. The popover's state lives here because every poll redraws.
let hostsPop = null;   // host whose popover is open
let hostsPopFrom = ""; // id of the Open button that opened it
const hostMissing = (host) => (status.missingHosts || []).includes(host);
// What the Open buttons draw from, for the sections' redraw checks.
const hostsPopKey = () => [status.missingHosts, hostsPop, hostsPopFrom, hostsPop ? hostsJobOf() : null];

function openLink(host, attrs, ...children) {
  const missing = hostMissing(host);
  const id = attrs.id || `open-${host}`;
  if (!missing && hostsPop !== host) return el("a", { ...attrs, id, href: siteURL(host), target: "_blank", rel: "noopener" }, ...children);
  const shown = hostsPop === host && hostsPopFrom === id;
  const label = attrs["aria-label"];
  return el("span", { class: "openwrap" },
    el("button", { ...attrs, type: "button", id, "data-hostspop": "",
      title: missing ? `${host} isn't in the hosts file yet` : attrs.title,
      "aria-label": label && missing ? `${label} (not in the hosts file)` : label,
      "aria-haspopup": "dialog", "aria-expanded": shown ? "true" : "false", "aria-controls": shown ? `${id}-pop` : undefined,
      onclick: () => { hostsPop = shown ? null : host; hostsPopFrom = id; render(true); } },
      ...children, missing ? el("span", { class: "hostsmiss", "aria-hidden": "true" }) : null),
    shown ? hostsPopover(host, id) : null);
}

function hostsPopover(host, id = `open-${host}`) {
  if (hostsPop !== host) return null;
  const job = hostsJobOf() || {};
  const busy = !!job.running;
  // Done: the link sits where the button sat (second child, first inside),
  // so a redraw moves focus from the button to it.
  const body = !hostMissing(host) && !busy
    ? [el("p", {}, "Added."), el("div", {}, el("a", { href: siteURL(host), target: "_blank", rel: "noopener" }, `Open ${host}`))]
    : [el("p", {}, `${host} isn't in the hosts file yet, so the browser can't find it.`),
      el("div", { class: "hostspop-acts" },
        el("button", { type: "button", class: "primary", disabled: busy || !!vers?.job?.running,
          onclick: () => act(() => api("POST", "/api/hosts/sync")) }, busy ? "Approve the Windows prompt…" : "Add to hosts file"),
        el("span", { class: "hint" }, "Windows asks once")),
      job.error ? el("p", { class: "err" }, job.error) : null];
  return el("div", { class: "hostspop", id: `${id}-pop`, role: "dialog", "aria-label": `${host} is not in the hosts file` }, body);
}

function closeHostsPop(refocus) {
  const from = hostsPopFrom;
  hostsPop = null;
  render(true);
  if (refocus) $(from)?.focus();
}
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || !hostsPop || e.defaultPrevented) return;
  e.preventDefault();
  closeHostsPop(true);
});
// A click elsewhere closes it; focus goes back to the Open button unless
// the click landed on another control.
document.addEventListener("click", (e) => {
  if (!hostsPop || e.target.closest?.(".hostspop, [data-hostspop]")) return;
  closeHostsPop(!e.target.closest?.("a, button, input, select, textarea, label, [tabindex]:not([tabindex='-1'])"));
});

// A running dev server's port, as a link straight to it (past Caddy).
const portLink = (port, text = `:${port}`) => el("a", { class: "portlink", href: `http://localhost:${port}`, target: "_blank", rel: "noopener", title: "Open the dev server directly" }, text);
const devLabel = (d) => d.state === "running" && d.port ? ["running · ", portLink(d.port)]
  : { running: "running", starting: "starting…", crashed: "crashed", stopped: "stopped" }[d.state] || d.state;

// The PHP-fit warning for a site whose composer.json rules out the PHP it
// runs on: a mark with the reason, and the one action that fixes it (use an
// installed PHP, install one, or a note that none fits). Reused by the
// Laragon import.
function phpFitAction(siteName, fit) {
  const tip = `${fit.from} asks for PHP ${fit.needs}; it runs on ${short(fit.runsOn)}`;
  const action = fit.use
    ? el("button", { class: "inline", title: tip, onclick: () => setSitePHP(siteName, fit.use) }, `Use PHP ${short(fit.use)}`)
    : fit.install
      ? el("button", { class: "inline", title: tip, onclick: () => act(() => api("POST", "/api/versions/install", { kind: "php", line: fit.install })) }, `Install PHP ${fit.install}`)
      : el("span", { class: "fitnone", title: tip }, `No installed PHP fits ${fit.needs} `, el("a", { href: "#versions" }, "Versions"));
  return el("span", { class: "phpfit" }, el("span", { class: "fitmark", title: tip, "aria-label": tip }, "!"), action);
}

function siteRow(s, installed, shares) {
    if (hasDevServer(s)) return nodeRow(s, shares);
    if (s.kind === "proxy" || s.kind === "group" || s.kind === "none") return plainRow(s);
    const sel = el("select", { "aria-label": `PHP version for ${s.name}`, onchange: (e) => setSitePHP(s.name, e.target.value) },
      el("option", { value: "", selected: !s.isolated }, `PHP ${short(status.php)} (default)`),
      installed.map((v) => el("option", { value: v, selected: s.isolated && s.php === v }, `PHP ${short(v)}`)));
    const url = siteURL(s.host);
    const sh = shares.find((x) => x.host === s.host);
    return el("div", { class: "site" },
      el("div", { class: "who" },
        el("a", { class: "host", href: siteHash(s.host), title: `${s.host}: details` }, s.host),
        s.linked ? el("span", { class: "tag" }, "linked") : null,
        workerMarks(s.host),
        el("span", { class: "path", title: s.root }, shortPath(tidy(s.path)))),
      sel,
      s.phpFit ? phpFitAction(s.name, s.phpFit) : el("span"),
      rowEnds(s, true, shareGroup(s, sh, false)),
      shareBlock(s, sh));
}

// What sits under a row while it is shared or being shared.
function shareBlock(s, sh) {
  return sh ? el("div", { class: "shared" },
        el("span", { class: "live" }, "Public"),
        el("a", { href: sh.url, target: "_blank", rel: "noopener" }, sh.url.replace(/^https:\/\//, "")),
        el("span", { class: "acts" },
          el("button", { onclick: () => copyLink(s.host, sh.url) }, copied === s.host ? "Copied" : "Copy link"),
          el("button", { onclick: () => act(() => api("POST", "/api/share/stop", { site: s.host })) }, "Stop sharing")),
        el("span", { class: "why" }, "Anyone with the link can open this site until you stop sharing or laman stops. " + (sh.own ? "The address stays the same next time." : "The link changes each time.")))
      : opening[s.host] ? el("div", { class: "shared" }, el("span", { class: "why" }, status.shareDomain
        ? `Sharing at ${shareAddress(s.host)}…` : "Opening a Cloudflare tunnel… this takes up to half a minute (longer the first time, to download cloudflared)."))
      : shareOpts === s.host && status.shareDomain ? shareOptions(s)
      : null;
}

// Share, as an icon: share → spinner while the tunnel opens → a Genting
// globe while public (the bar under the row has the link and Stop).
function shareGroup(s, sh, disabled) {
  const busy = opening[s.host];
  const tip = sh ? `${s.host} is public: the link is below`
    : busy ? "Sharing…"
    : disabled ? "Start the dev server first, then share it"
    : status.shareDomain ? `Share at ${shareAddress(s.host)}` : "Share: a public https link anyone can open (Cloudflare)";
  return el("span", { class: "sharegrp" },
    el("button", { class: "icon share" + (sh ? " on" : "") + (busy ? " busy" : ""), disabled: disabled || !!sh || busy,
      title: tip, "aria-label": sh ? `${s.host} is shared` : busy ? `Sharing ${s.host}` : `Share ${s.host}`,
      onclick: () => shareSite(s.host) }, icon(busy ? "loader" : sh ? "shared" : "share")),
    status.shareDomain && !sh && !busy && !disabled
      ? el("button", { class: "icon more", title: "More ways to share", "aria-label": `More ways to share ${s.host}`, "aria-expanded": shareOpts === s.host ? "true" : "false",
        onclick: () => { shareOpts = shareOpts === s.host ? "" : s.host; render(true); } }, icon("chevron"))
      : null);
}

const devOf = (host) => (status.dev || []).find((d) => d.host === host) || { state: "stopped" };

async function devAction(host, path) {
  devBusy = { ...devBusy, [host]: true };
  render();
  try { await api("POST", path, { site: host }); } catch (e) { alertNote(e.message); }
  const { [host]: _, ...rest } = devBusy;
  devBusy = rest;
  if (devAsk && status.sites.find((s) => s.name === devAsk)?.host === host) devAsk = "";
  await refresh();
}

// A Node app: its dev server's state, Start/Stop, its output, and
// "start with laman".
function nodeRow(s, shares) {
  const d = devOf(s.host);
  const busy = devBusy[s.host];
  const up = d.state === "running" || d.state === "starting";
  const sh = shares.find((x) => x.host === s.host);
  const url = siteURL(s.host);
  const open = devOpen.has(s.host);
  const label = devLabel(d);
  const asked = devAsk === s.name;
  return el("div", { class: "site node" + (asked || flashSite === s.name ? " flash" : ""), id: `site-${s.name}` },
    el("div", { class: "who" },
      el("a", { class: "host", href: siteHash(s.host), title: `${s.host}: details` }, s.host),
      el("span", { class: "tag" }, s.framework || DEV_NAMES[s.kind] || "Node"),
      el("span", { class: "path", title: s.path }, shortPath(tidy(s.path)))),
    el("span", { class: "devctl" },
      el("span", { class: `devstate ${d.state}`, title: d.state === "running" ? `${s.devCmd}, up ${d.uptime || ""}` : s.devCmd }, label),
      el("button", { class: up ? "" : "primary", disabled: !!busy,
        title: up ? "Stop the dev server and everything it started" : `Run ${s.devCmd} in ${s.path}`,
        onclick: () => devAction(s.host, up ? "/api/dev/stop" : "/api/dev/start") }, busy ? "…" : up ? "Stop" : "Start"),
      el("button", { class: "linkish", "aria-expanded": open ? "true" : "false",
        onclick: () => { open ? devOpen.delete(s.host) : devOpen.add(s.host); loadDevOut(); render(true); } }, open ? "Hide output" : "Output")),
    el("span"),
    rowEnds(s, true, shareGroup(s, sh, d.state !== "running")),
    asked && !up ? el("div", { class: "shared" },
      el("span", {}, `Start ${s.host}'s dev server? It runs `, el("code", {}, s.devCmd), "."),
      el("span", { class: "acts" },
        el("button", { class: "primary", onclick: () => devAction(s.host, "/api/dev/start") }, "Start"),
        el("button", { onclick: () => { devAsk = ""; render(true); } }, "Not now"))) : null,
    open ? el("div", { class: "devout" },
      el("pre", { "data-devout": s.host, tabindex: "0", "aria-label": `${s.host} dev server output` }),
      el("div", { class: "devfoot" },
        el("label", { class: "devauto" },
          el("input", { type: "checkbox", checked: !!(status.devAuto || {})[s.name],
            onchange: (e) => act(() => api("POST", "/api/dev/auto", { site: s.host, on: e.target.checked })) }),
          "Start with laman"),
        el("span", { class: "fine" }, el("code", {}, s.devCmd), d.port ? [" on port ", d.state === "running" ? portLink(d.port, String(d.port)) : d.port] : ""))) : null,
    shareBlock(s, sh));
}

// Proxies, folders of projects, and folders that are not websites.
function plainRow(s) {
  const url = siteURL(s.host);
  let tag, middle, sub = null;
  if (s.kind === "proxy") {
    tag = `proxy → ${s.proxy}`;
    middle = el("button", { title: `${s.host} stops forwarding; nothing else changes`,
      onclick: () => act(() => api("POST", "/api/proxy", { name: s.name, target: "" })) }, "Remove");
  } else if (s.kind === "group") {
    tag = "projects inside";
    middle = el("button", { class: flashSite === s.name ? "primary" : "",
      title: `Serve each folder inside ${s.path} as ${s.name}-<folder>.test`,
      onclick: () => act(async () => { await api("POST", "/api/folders/add", { path: s.path }); flashSite = ""; }) }, "Serve the projects inside");
    sub = el("span", { class: "path" }, "Each folder inside gets its own address, such as ", el("b", {}, `${s.name}-app.test`), ".");
  } else {
    tag = "not a website";
    middle = el("span");
  }
  return el("div", { class: "site" + (flashSite === s.name ? " flash" : ""), id: `site-${s.name}` },
    el("div", { class: "who" },
      el("a", { class: "host", href: siteHash(s.host), title: `${s.host}: details` }, s.host),
      el("span", { class: "tag" }, tag),
      s.path ? el("span", { class: "path", title: s.path }, shortPath(tidy(s.path))) : null,
      sub),
    middle, el("span"),
    rowEnds(s, s.kind !== "none"));
}

async function loadDevOut() {
  for (const host of devOpen) {
    try { devOut[host] = String(await api("GET", `/api/dev/log?site=${encodeURIComponent(host)}`)).replace(/^\s*\n|\s+$/g, ""); } catch { /* next poll */ }
  }
  render();
}


// ---- Site detail: #site/<host> ----
// What one project runs on, drawn as a graph: the site card on the left,
// a card per service on the right, joined by curves.
let detail = null;       // GET /api/sites/detail for siteHost()
let detailErr = "";      // why it couldn't be read (e.g. the site is gone)
let detailTimer = 0;
// The page has tabs: #site/<host> is Overview, #site/<host>/env and
// #site/<host>/workers the others. The host is encoded, so it has no "/".
const siteHash = (host, tab = "") => `#site/${encodeURIComponent(host)}${tab ? `/${tab}` : ""}`;
function parseSiteHash(hash) {
  if (!hash.startsWith("#site/")) return { host: "", tab: "" };
  const rest = hash.slice(6), cut = rest.indexOf("/");
  const tab = cut < 0 ? "" : rest.slice(cut + 1);
  try { return { host: decodeURIComponent(cut < 0 ? rest : rest.slice(0, cut)), tab }; } catch { return { host: "", tab }; } // a mistyped link, e.g. #site/50%
}
const siteHost = () => parseSiteHash(location.hash).host;
const SD_TABS = [["overview", "Overview"], ["env", "Environment"], ["workers", "Workers"]];
// The tabs this site has: no Environment for laman's apps, Workers only for Laravel.
const siteTabs = (s) => SD_TABS.filter(([t]) => t === "overview" || (t === "env" ? !s.app && !!s.path : !!detail?.workers?.laravel));
// The open tab; one this site doesn't have (or a mistyped one) is Overview.
function siteTab(s) {
  const t = parseSiteHash(location.hash).tab;
  return siteTabs(s).some(([k]) => k === t) ? t : "overview";
}
let siteJobHost = ""; // site whose Install button started the current job

async function loadDetail() {
  clearTimeout(detailTimer);
  const host = siteHost();
  if (currentView() !== "site") return;
  if (!host) { detail = null; detailErr = "no site"; render(); return; } // #site/ with a bad name
  try {
    const d = await api("GET", `/api/sites/detail?site=${encodeURIComponent(host)}`);
    if (host !== siteHost()) return;
    detail = d;
    detailErr = "";
    if (d.facts.queue) loadQueues(); // renders itself
    if (parseSiteHash(location.hash).tab === "workers") loadWorkerLogs(host); // in the background: a slow log never holds up the page
  } catch (e) {
    if (host !== siteHost()) return;
    detail = null;
    detailErr = e.message;
  }
  render();
  detailTimer = setTimeout(loadDetail, detail?.size.state === "measuring" ? 1000 : 3000);
}

function fmtBytes(n) {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
  return `${n >= 100 ? Math.round(n) : n.toFixed(1)} ${units[i]}`;
}

const DB_NAMES = { mariadb: "MariaDB", postgres: "PostgreSQL", sqlite: "SQLite" };
const MAILERS = { log: "Written to the app's log", array: "Kept in memory (tests)", sendmail: "Sent with sendmail" };

function serviceState(sf) {
  const [cls, text] = sf.off ? ["", "Off"] : sf.running ? ["ok", "Running"] : ["warn", "Stopped"];
  return el("span", { class: "sd-state" }, el("span", { class: `sd-dot ${cls}` }), text);
}

// The cards on the right, in the order the page shows them.
function detailNodes(s, installed, qrows) {
  const f = detail.facts, svc = detail.services, nodes = [];
  if (s.kind === "php") {
    const sel = el("select", { "aria-label": `PHP version for ${s.name}`, onchange: (e) => setSitePHP(s.name, e.target.value) },
      el("option", { value: "", selected: !s.isolated }, `Default (PHP ${short(status.php)})`),
      installed.map((v) => el("option", { value: v, selected: s.isolated && s.php === v }, `PHP ${short(v)}`)));
    nodes.push({ tile: brandIcon("php"), title: "PHP", badge: short(s.php),
      sub: [s.isolated ? "Pinned for this site" : "laman's default", s.phpFit ? phpFitAction(s.name, s.phpFit) : null], right: sel });
  }
  if (f.db) {
    const db = f.db, sf = svc[db.kind];
    const sub = db.kind === "sqlite" ? db.name
      : db.local ? `database ${db.name} · :${db.port}`
      : `External · ${db.host}:${db.port}${db.name ? ` · ${db.name}` : ""}`;
    nodes.push({ tile: BRAND_ICONS[db.kind] ? brandIcon(db.kind) : icon("database"), title: DB_NAMES[db.kind] || db.kind,
      badge: db.local && sf ? sf.version : "", sub, right: db.local && sf ? serviceState(sf) : null });
  }
  if (f.redis) {
    const r = f.redis, roles = (r.roles || []).join(" · ");
    nodes.push({ tile: brandIcon("redis"), title: "Redis", badge: r.local ? svc.redis.version : "",
      sub: r.local ? [roles, `:${r.port}`].filter(Boolean).join(" · ") : `External · ${r.host}:${r.port}`,
      right: r.local ? serviceState(svc.redis) : null });
  }
  if (f.mail) {
    const m = f.mail;
    nodes.push(m.mailpit
      ? { tile: icon("inbox"), title: "Mailpit", sub: `Mail lands in the local inbox · SMTP :${m.port}`,
        right: status.mailUrl ? el("a", { class: "btn", href: status.mailUrl, target: "_blank", rel: "noopener" }, "Inbox ↗") : serviceState(svc.mailpit) }
      : { tile: icon("inbox"), title: "Mail", badge: m.mailer,
        sub: m.mailer === "smtp" ? `SMTP ${m.host}:${m.port}` : MAILERS[m.mailer] || `${m.mailer} mailer` });
  }
  if (f.queue) {
    const sum = (k) => qrows.reduce((n, q) => n + (q[k] || 0), 0);
    const waiting = sum("waiting") + sum("delayed"), failed = sum("failed");
    const jobs = waiting || failed ? [`${waiting} waiting`, failed ? `${failed} failed` : ""].filter(Boolean).join(" · ") : "Nothing waiting";
    // The worker laman runs for it (Laravel sites; see Workers below).
    const wq = detail.workers?.laravel && !goRustKind(detail.workers.kind) ? detail.workers.queue : null;
    const ws = wq?.status?.state;
    const worker = !wq ? null : !wq.on ? (wq.inline ? null : "no worker")
      : ws === "running" ? "worker running" : ws === "waiting" ? `worker waiting: ${wq.status.waiting || ""}` : `worker ${ws || "off"}`;
    const sub = worker ? [jobs, worker].join(" · ") : jobs;
    nodes.push({ tile: icon("stack"), title: "Queue", badge: f.queue.driver, sub,
      right: el("a", { class: "btn", href: "#queues" }, "Queues →") });
  }
  if (detail.toolchain) {
    const t = detail.toolchain, key = t.name.toLowerCase();
    const missing = t.missing === "build-tools" ? "Laravel for Rust needs the Visual Studio Build Tools (C++)."
      : t.version ? `Laravel for ${t.name} needs ${t.name} ${t.need} or newer.` : `${t.name} isn't installed. Laravel for ${t.name} needs ${t.name} ${t.need} or newer.`;
    const busy = !!(vers?.job || {}).running;
    nodes.push({ tile: brandIcon(key), title: t.name, badge: t.version, missing: !t.ok,
      sub: t.ok ? "Toolchain" : missing,
      right: t.ok ? null : el("button", { class: "primary", disabled: busy, title: busy ? `Wait: ${vers.job.message}` : `Install ${t.name} with laman`,
        onclick: () => { siteJobHost = s.host; act(() => api("POST", "/api/toolchain/install", { name: key })); } },
        t.missing === "build-tools" ? "Install Build Tools" : `Install ${t.name}`) });
  }
  if (detail.node) {
    const n = detail.node;
    nodes.push({ tile: brandIcon("node"), title: "Node", badge: n.version, sub: n.from ? `${n.pm} · from ${n.from}` : n.pm });
  }
  const job = vers?.job || {};
  const measured = detail.size.state === "done" || detail.size.at;
  for (const p of detail.packages) {
    const name = p.kind === "composer" ? "vendor" : "node_modules";
    const pm = detail.node?.pm || "npm";
    if (p.present) {
      nodes.push({ tile: icon("box"), title: name,
        sub: `${p.kind === "composer" ? "Composer packages" : `${pm} packages`} · ${measured ? fmtBytes(p.size) : "measuring…"}` });
    } else {
      const cmd = p.kind === "composer" ? "composer install" : `${pm} install`;
      nodes.push({ tile: icon("box"), title: name, sub: "Not installed yet", missing: true,
        right: el("button", { class: "primary", disabled: !!job.running, title: job.running ? `Wait: ${job.message}` : `Run ${cmd} in ${s.path}`,
          onclick: () => { siteJobHost = s.host; act(() => api("POST", "/api/sites/install", { site: s.host, kind: p.kind })); } }, cmd) });
    }
  }
  return nodes;
}

function renderSiteDetail(installed, shares, qrows) {
  const box = $("sitedetail"), host = siteHost();
  const back = el("a", { class: "sd-back", href: "#home" }, icon("back"), "Sites");
  if (!detail) {
    box.replaceChildren(detailErr
      ? el("div", { class: "view-head" }, el("div", {}, back, el("h1", { id: "site-title" }, host),
        el("p", {}, /^no site/.test(detailErr) ? "This site no longer exists. Its folder may have been renamed or removed." : detailErr)))
      : el("div", { class: "sd-gone" }, back, el("p", { class: "muted" }, "Loading…")));
    return;
  }
  const s = status.sites.find((x) => x.host === host) || detail.site;
  const url = siteURL(s.host);
  const sh = shares.find((x) => x.host === s.host);
  const dev = devOf(s.host);
  const head = el("div", { class: "view-head" },
    el("div", {}, back, el("h1", { id: "site-title" }, s.host), el("p", { class: "mono sd-path", title: s.path }, tidy(s.path))),
    el("div", { class: "tools sd-tools" },
      openLink(s.host, { class: "btn primary", id: `opensite-${s.host}` }, icon("open"), "Open site"),
      rowEnds(s, false, shareGroup(s, sh, hasDevServer(s) && dev.state !== "running"))));

  const size = detail.size;
  const sizeText = size.state === "done" || size.at ? fmtBytes(size.sizes.total) : "measuring…";
  const p = detail.ports;
  const web = p.https > 0 ? `${p.http} · SSL ${p.https}` : String(p.http);
  const kindName = { php: "PHP site", static: "Static site", node: "Node app", go: "Go app", rust: "Rust app", proxy: "Proxy", group: "Group of projects", none: "Not a website" }[s.kind] || s.kind;
  const framework = [detail.facts.framework || s.framework, detail.toolchain?.framework].filter(Boolean).join(" ");
  let devBox = null;
  if (hasDevServer(s) && s.devCmd) {
    const up = dev.state === "running" || dev.state === "starting";
    devBox = el("div", { class: "sd-dev" },
      el("span", { class: `devstate ${dev.state}` }, devLabel(dev)),
      el("button", { class: up ? "" : "primary", disabled: !!devBusy[s.host], title: up ? "Stop the dev server" : `Run ${s.devCmd}`,
        onclick: () => devAction(s.host, up ? "/api/dev/stop" : "/api/dev/start") }, devBusy[s.host] ? "…" : up ? "Stop" : "Start"));
  }
  const card = el("section", { class: "sd-site", "aria-label": `${s.host} site` },
    el("div", { class: "sd-site-top" },
      el("div", { class: "sd-site-name" }, icon("globe"), s.host),
      el("a", { class: "sd-url mono", href: url, target: "_blank", rel: "noopener" }, icon("shield"), url.replace(/\/$/, ""))),
    el("div", { class: "sd-site-body" },
      el("div", { class: "sd-tags" },
        el("span", { class: "tag" }, framework || kindName),
        framework ? el("span", { class: "tag" }, kindName) : null,
        s.linked ? el("span", { class: "tag" }, "linked") : null),
      el("div", { class: "sd-stats" },
        el("div", {}, el("span", { class: "sd-k" }, "On disk"),
          el("span", { class: "sd-v" }, sizeText,
            el("button", { class: "icon", title: "Measure again", "aria-label": "Measure the folder again", disabled: size.state === "measuring",
              onclick: () => act(() => api("POST", "/api/sites/sizes", { site: s.host })) }, icon("refresh")))),
        el("div", {}, el("span", { class: "sd-k" }, "Web server"),
          el("span", { class: "sd-v" }, el("span", { class: "sd-dot ok" }), web))),
      devBox));

  const nodes = detailNodes(s, installed, qrows);
  const wires = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  wires.setAttribute("class", "sd-wires");
  wires.setAttribute("aria-hidden", "true");
  const graph = el("div", { class: "sd-graph" }, wires, card,
    nodes.length
      ? el("div", { class: "sd-nodes" }, nodes.map((n) => el("div", { class: "sd-node" + (n.missing ? " missing" : "") },
        el("span", { class: "sd-tile" }, n.tile),
        el("div", { class: "sd-text" },
          el("div", { class: "sd-title" }, n.title, n.badge ? el("span", { class: "sd-badge" }, n.badge) : null),
          el("div", { class: "sd-sub" }, n.sub)),
        n.right ? el("div", { class: "sd-right" }, n.right) : null)))
      : el("p", { class: "sd-empty" }, "Nothing else to show for this site."));
  // The install this page started: progress, then what happened.
  const job = vers?.job || {};
  const ours = siteJobHost === s.host || (job.running && (job.message || "").includes(` for ${s.host}`));
  const jobLine = el("p", { class: "job" + (ours && job.error ? " err" : ""), role: "status" }, ours ? jobText("site", job) : "");
  const tab = siteTab(s);
  if (parseSiteHash(location.hash).tab !== (tab === "overview" ? "" : tab)) {
    history.replaceState(null, "", siteHash(s.host)); // a tab this site doesn't have
    envHash = location.hash;
  }
  const hadFocus = !!document.activeElement?.dataset?.sdtab;
  const panel = tab === "overview" ? [sdAttention(s, qrows), graph, jobLine] : tab === "workers" ? [workersBlock(s)] : [];
  const parts = [head, ...(sh || opening[s.host] || shareOpts === s.host ? [shareBlock(s, sh)] : []), sdTabBar(s, tab),
    ...(tab === "env" ? [] : [el("div", { class: "sd-panel", id: `sd-panel-${tab}`, role: "tabpanel", "aria-labelledby": `sd-tab-${tab}` }, panel)])];
  // The Environment section is moved, never rebuilt: it holds typing and
  // pending edits, and taking it out of the page would drop its focus. It is
  // made the first time its tab opens, then only hidden while another is.
  const env = tab === "env" ? envFor(s) : envState[s.host] || null;
  for (const c of [...box.children]) if (c !== env?.node) c.remove();
  if (env) {
    if (env.node.parentNode !== box) box.append(env.node);
    env.node.hidden = tab !== "env";
    env.node.id = "sd-panel-env"; // the Environment tab's panel
    env.node.setAttribute("role", "tabpanel");
    env.node.before(...parts);
  } else box.append(...parts);
  if (hadFocus) box.querySelector('[data-sdtab][aria-selected="true"]')?.focus();
  sdTabsSync();
  wireObs.disconnect();
  if (tab === "overview") {
    wireObs.observe(graph);
    drawWires();
  }
}

// The tab bar under the page's header. Buttons change the hash, so Back and
// Forward move between tabs and a link opens one.
function sdTabBar(s, tab) {
  const tabs = siteTabs(s);
  const go = (t) => { location.hash = siteHash(s.host, t === "overview" ? "" : t); };
  const bar = el("div", { class: "sd-tabs", role: "tablist", "aria-label": `${s.host} sections` },
    tabs.map(([t, label]) => el("button", { type: "button", role: "tab", id: `sd-tab-${t}`, "data-sdtab": t,
      "aria-selected": t === tab ? "true" : "false", "aria-controls": `sd-panel-${t}`, tabindex: t === tab ? "0" : "-1",
      onclick: () => go(t) }, el("span", { class: "sd-tab-label" }, label), el("span", { class: "sd-tab-mark", hidden: true }),
      t === "workers" ? el("span", { class: "sd-tab-badge", hidden: true }) : null)));
  bar.onkeydown = (e) => {
    const i = tabs.findIndex(([t]) => t === tab), n = tabs.length;
    const j = { ArrowRight: (i + 1) % n, ArrowLeft: (i - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
    if (j === undefined) return;
    e.preventDefault();
    if (j !== i) go(tabs[j][0]);
  };
  return bar;
}

// The marks on the tabs, updated in place: the Environment section redraws
// itself without the rest of the page.
function sdTabsSync() {
  const bar = document.querySelector(".sd-tabs");
  if (!bar) return;
  const host = siteHost();
  const envTab = bar.querySelector('[data-sdtab="env"]');
  if (envTab) {
    const dirty = envDirty(envState[host]);
    envTab.querySelector(".sd-tab-mark").hidden = !dirty;
    envTab.classList.toggle("dirty", dirty);
    envTab.setAttribute("aria-label", dirty ? "Environment, unsaved changes" : "Environment");
  }
  const wkTab = bar.querySelector('[data-sdtab="workers"]');
  if (wkTab) {
    const { crashed, off } = workerAttention(detail?.workers);
    const badge = wkTab.querySelector(".sd-tab-badge");
    const text = crashed.length ? "crashed" : off.length ? `${off.length} off` : "";
    badge.hidden = !text;
    badge.textContent = text;
    badge.classList.toggle("bad", crashed.length > 0);
    const names = crashed.length ? `${crashed.join(" and ")} crashed` : off.length ? `${off.join(" and ")} switched off` : "";
    badge.title = names;
    wkTab.setAttribute("aria-label", names ? `Workers, ${names}` : "Workers");
  }
}

// Workers that need a look: crashed while on, or off while the site uses them.
function workerAttention(w) {
  const crashed = [], off = [];
  if (!w?.laravel) return { crashed, off };
  for (const kind of ["queue", "reverb"]) {
    const x = w[kind];
    if (!x) continue;
    if (x.on && x.status?.state === "crashed") crashed.push(WK_NAMES[kind]);
    else if (!x.on && x.suggest && !goRustKind(w.kind)) off.push(WK_NAMES[kind]); // Go and Rust apps always "have" Reverb: no nagging
  }
  return { crashed, off };
}

// Reverb runs but the site's .env sends its clients somewhere else (the Workers row offers Set up .env).
const reverbEnvOff = (w) => !!(w?.laravel && w.reverb?.on && w.reverb.url && !w.reverb.envOK && !w.reverb.needsInstall);

// One line above the map when something is wrong, with a link to the tab that fixes it.
function sdAttention(s, qrows) {
  const { crashed, off } = workerAttention(detail.workers);
  const failed = qrows.reduce((n, q) => n + (q.failed || 0), 0);
  const queueOff = off.includes(WK_NAMES.queue);
  const text = crashed.length ? `${crashed.join(" and ")} crashed`
    : queueOff && failed > 0 ? `Queue worker is off: ${failed} failed job${failed === 1 ? "" : "s"}`
    : queueOff ? "This site queues jobs but no worker is running"
    : off.length ? "Reverb is installed but not running"
    : reverbEnvOff(detail.workers) ? "Reverb is running, but the site's .env points elsewhere"
    : "";
  if (!text) return null;
  return el("p", { class: "sd-attn" + (crashed.length ? " bad" : ""), role: "status" },
    el("span", {}, text), el("a", { href: siteHash(s.host, "workers") }, "Workers →"));
}

// On narrow windows the rail is a sticky top bar whose height changes as it
// wraps; the site page's sticky tabs sit just under it (--rail-h).
new ResizeObserver(([e]) => document.documentElement.style.setProperty("--rail-h", `${Math.ceil(e.borderBoxSize[0].blockSize)}px`))
  .observe(document.querySelector(".rail"));

// The curves from the dot on the site card to each service card.
const wireObs = new ResizeObserver(() => drawWires());
function drawWires() {
  const g = document.querySelector(".sd-graph");
  const svgEl = g?.querySelector(".sd-wires");
  if (!svgEl || getComputedStyle(svgEl).display === "none") return;
  const gr = g.getBoundingClientRect(), sr = g.querySelector(".sd-site").getBoundingClientRect();
  const x0 = sr.right - gr.left, y0 = sr.top - gr.top + sr.height / 2;
  const paths = [...g.querySelectorAll(".sd-node")].map((n) => {
    const r = n.getBoundingClientRect();
    const x1 = r.left - gr.left, y1 = r.top - gr.top + r.height / 2, dx = (x1 - x0) / 2;
    return `<path${n.classList.contains("missing") ? ' class="miss"' : ""} d="M${x0} ${y0} C${x0 + dx} ${y0} ${x1 - dx} ${y1} ${x1} ${y1}"/>`;
  });
  svgEl.innerHTML = paths.length ? paths.join("") + `<circle cx="${x0}" cy="${y0}" r="4.5"/>` : "";
}

// ---- Site detail: Workers (Laravel sites) ----
// The queue worker and Reverb laman runs for a site when switched on.
const wkOpen = new Set();  // "host|kind" whose log is shown
const wkOut = {};          // "host|kind" -> last lines of output
let wkBusy = {};           // "host|kind" -> true while a request runs
const WK_NAMES = { queue: "Queue worker", reverb: "Reverb" };
const goRustKind = (k) => k === "go" || k === "rust";
const cargoAsk = new Set(); // hosts whose Reverb switch asked to add the Cargo feature

// Go durations ("1h2m3s") as the short spans used elsewhere ("1h", "12m").
function goSpan(d) {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:([\d.]+)s)?$/.exec(d || "");
  if (!m || !d) return d || "";
  return fmtSpan(Math.round((+m[1] || 0) * 3600 + (+m[2] || 0) * 60 + (+m[3] || 0)));
}
// The detail as the page draws it: uptimes are updated in place instead.
const detailShape = (d) => {
  if (!d?.workers) return d;
  const noUp = (w) => ({ ...w, status: { ...w.status, uptime: undefined } });
  return { ...d, workers: { ...d.workers, queue: noUp(d.workers.queue), reverb: noUp(d.workers.reverb) } };
};

// Open logs load on their own, one request per log at a time; each fills
// its <pre> in place when it returns.
const wkLoading = new Set(); // "host|kind" whose log request is in flight
function loadWorkerLogs(host) {
  for (const key of wkOpen) {
    const [h, kind] = key.split("|");
    if (h !== host || wkLoading.has(key)) continue;
    wkLoading.add(key);
    api("GET", `/api/workers/${kind}/log?site=${encodeURIComponent(h)}`)
      .then((t) => { wkOut[key] = String(t).replace(/^\s*\n|\s+$/g, ""); }, (e) => { wkOut[key] = e.message; })
      .finally(() => { wkLoading.delete(key); render(); });
  }
}

async function workerAction(host, kind, path, body, done) {
  const key = `${host}|${kind}`;
  wkBusy = { ...wkBusy, [key]: true };
  render();
  lastAct = Date.now();
  try {
    const out = await api("POST", path, { site: host, ...body });
    if (done) await done(out); // a failure in done is reported below like the request's own
  } catch (e) { alertNote(e.message); }
  const { [key]: _, ...rest } = wkBusy;
  wkBusy = rest;
  await loadDetail();
}

async function setupReverbEnv(host) {
  await workerAction(host, "reverb", "/api/reverb/env", {}, (r) => {
    const changed = r.changed || [];
    alertNote(changed.length
      ? `Set up ${host}'s .env for Reverb: ${changed.length > 3 ? `${changed.length} lines` : changed.join(", ")} changed.${r.backup ? ` Previous .env saved to ${r.backup}.` : ""} Restart Vite (npm run dev) or rebuild so the browser picks up the new values.`
      : `${host}'s .env was already set up for laman.`, "note info");
    // The Environment section's table and Raw text are stale now: read both
    // again (unsaved Raw edits stay, with the "changed on disk" note).
    if (envState[host]) envReload(envState[host]);
    if (r.configCached) alertNote(`${host}'s config is cached — run php artisan config:clear so Laravel reads the new .env.`, "note warn");
  });
}

// One worker's state, as the state dot and text (uptime updated in place).
function workerState(host, kind, w, hint) {
  const st = w.status || {};
  if (!w.on) return hint ? el("span", { class: "wk-hint" }, hint) : el("span", { class: "devstate stopped" }, w.installed === false ? "not in this project" : "off");
  const text = { running: "running", starting: "starting…", waiting: st.waiting || "waiting", crashed: "crashed", stopped: "stopped", off: "off" }[st.state] || st.state || "off";
  return el("span", { class: `devstate ${st.state === "waiting" ? "starting" : st.state || "stopped"}`, title: st.command || "" }, text,
    st.state === "running" ? el("span", { "data-wkup": `${host}|${kind}` }, st.uptime ? ` · ${goSpan(st.uptime)}` : "") : null);
}

function workerRow(s, kind, w) {
  const host = s.host, key = `${host}|${kind}`, st = w.status || {};
  const busy = !!wkBusy[key];
  const open = wkOpen.has(key);
  const queue = kind === "queue";
  const installed = queue || w.installed;
  const inline = queue && w.inline;
  const driver = detail.facts.queue?.driver;
  // What the switch would do while it is off.
  const rustAsk = !queue && !installed && s.kind === "rust"; // Cargo.toml lacks the reverb feature: the switch offers to add it
  const canOn = (installed || rustAsk) && !inline;
  const tip = queue
    ? inline ? w.note : `Run php artisan queue:listen for ${host} while laman runs; it picks up code changes per job`
    : rustAsk ? `${host}'s Cargo.toml has no reverb feature yet: switching on offers to add it`
    : !installed ? `laravel/reverb isn't in ${host}'s composer.json`
    : goRustKind(s.kind) ? `Run Reverb for ${host} while laman runs, and send ${host}/app/* to it (a route of your own under /app stops working while this is on)`
    : `Run php artisan reverb:start for ${host} while laman runs, and send ${host}/app/* to it (a route of your own under /app stops working while this is on)`;
  const input = el("input", { type: "checkbox", role: "switch", "aria-label": `${WK_NAMES[kind]} for ${host} runs with laman`, checked: !!w.on, disabled: busy || (!w.on && !canOn) });
  input.onchange = () => {
    if (rustAsk && input.checked) { input.checked = false; cargoAsk.add(host); render(true); return; }
    input.disabled = true;
    workerAction(host, kind, `/api/workers/${kind}/switch`, { on: input.checked });
  };
  const hint = !w.on && w.suggest
    ? queue ? `This site queues jobs${driver ? ` (${driver})` : ""}: switch on to run them` : "Reverb is installed: switch on to run it"
    : "";
  const cmd = (st.command || "").replace(/^php artisan /, "");
  const what = queue
    ? el("span", { class: "wk-what mono", title: st.command || "php artisan queue:listen --tries=1 --timeout=0" }, `${(cmd.split(" ")[0]) || "queue:listen"}${driver ? ` (${driver})` : ""}`)
    : el("span", { class: "wk-what mono", title: st.command || "" }, [w.port ? `port ${w.port}` : "", w.on ? w.url : ""].filter(Boolean).join(" · "));
  const subs = [];
  if (w.on && st.state === "crashed" && st.error) subs.push(el("span", { class: "err" }, st.error));
  const note = w.note || st.note;
  if (queue && note) subs.push(el("span", { class: "muted" }, note));
  // queue:listen loads the code per job (also for Horizon projects); Reverb keeps it in memory.
  if (rustAsk && cargoAsk.has(host)) subs.push(el("span", { class: "wk-env warn" },
    "This app doesn't include Reverb yet. laman can add the ", el("code", {}, "reverb"), " feature to Cargo.toml (a backup is kept).",
    el("button", { class: "inline", disabled: busy, onclick: () => addCargoFeature(host) }, "Add to Cargo.toml"),
    el("button", { class: "linkish", onclick: () => { cargoAsk.delete(host); render(true); } }, "Not now")));
  if (!queue && !installed && !goRustKind(s.kind)) subs.push(el("span", { class: "muted" }, "To use Reverb: run ",
    el("code", {}, "laman php artisan install:broadcasting --reverb"), " in the project, then switch this on, click Set up .env and restart Vite."));
  if (w.on && !queue) subs.push(el("span", { class: "muted" }, "Restart after code changes: it keeps your code in memory."));
  if (!queue && w.on) {
    if (w.needsInstall) subs.push(el("span", { class: "wk-env" }, "Run ", el("code", {}, "laman php artisan install:broadcasting --reverb"), " first"));
    else if (w.envOK) subs.push(el("span", { class: "wk-env ok" }, ".env ✓ set up for laman"));
    else if (w.url) subs.push(el("span", { class: "wk-env warn", title: (w.envMismatch || []).join(", ") }, ".env points elsewhere",
      el("button", { class: "inline", disabled: busy, title: `Write the Reverb lines in ${host}'s .env (the old one is first copied to laman's data folder): ${(w.envMismatch || []).join(", ")}`,
        onclick: () => setupReverbEnv(host) }, "Set up .env")));
  }
  return el("div", { class: "wk" },
    el("div", { class: "wk-name" }, WK_NAMES[kind], el("span", { class: "muted" }, queue ? "Runs queued jobs" : "WebSockets server")),
    el("label", { class: "switch", title: tip }, input),
    el("div", { class: "wk-info" }, workerState(host, kind, w, hint), w.on ? what : null),
    !w.on && !open ? el("span") : el("div", { class: "wk-acts" },
      el("button", { disabled: busy || !w.on, title: `Restart ${host}'s ${WK_NAMES[kind].toLowerCase()}`,
        onclick: () => workerAction(host, kind, `/api/workers/${kind}/restart`, {}) }, busy ? "…" : "Restart"),
      el("button", { class: "linkish", "aria-expanded": open ? "true" : "false", disabled: !w.on && !open,
        onclick: () => { open ? wkOpen.delete(key) : wkOpen.add(key); render(true); if (!open) loadWorkerLogs(host); } }, open ? "Hide log" : "Log")),
    subs.length ? el("div", { class: "wk-sub" }, subs) : null,
    open ? el("div", { class: "devout" }, el("pre", { "data-wkout": key, tabindex: "0", "aria-label": `${host} ${WK_NAMES[kind].toLowerCase()} log` })) : null);
}

// Rust app without the reverb feature: add it to Cargo.toml, then switch Reverb on.
async function addCargoFeature(host) {
  await workerAction(host, "reverb", "/api/reverb/cargo-feature", {}, async (r) => {
    cargoAsk.delete(host);
    await api("POST", "/api/workers/reverb/switch", { site: host, on: true });
    alertNote(r.changed ? `Added the reverb feature to ${host}'s Cargo.toml.${r.backup ? ` Previous Cargo.toml saved (${r.backup}).` : ""}` : `${host}'s Cargo.toml already had the reverb feature.`, "note info");
  });
}

// Go and Rust apps: the queue runs inside the dev server, so there is no switch.
function devQueueRow(s) {
  return el("div", { class: "wk" },
    el("div", { class: "wk-name" }, WK_NAMES.queue, el("span", { class: "muted" }, "Runs queued jobs")),
    el("span"),
    el("div", { class: "wk-info" }, el("span", { class: "wk-hint" }, "The queue worker runs with the dev server (",
      el("code", {}, s.devCmd || "npm run dev"), ").")));
}

function workersBlock(s) {
  const w = detail.workers;
  if (!w?.laravel) return null;
  return el("section", { class: "sd-workers", "aria-labelledby": "wk-title" },
    el("div", { class: "sect-head" }, el("h2", { id: "wk-title" }, "Workers"),
      el("span", { class: "hint" }, "Background processes laman runs for this site while it runs")),
    el("div", { class: "panel" },
      goRustKind(w.kind) ? (w.queue.mode === "dev" ? devQueueRow(s) : null) : workerRow(s, "queue", w.queue),
      workerRow(s, "reverb", w.reverb)));
}

// ---- Site detail: Environment (.env) ----
// The project's .env as a table of keys. The section keeps its own state
// per site (pending edits, revealed values, open inputs, the tab) and its
// own node: renderSiteDetail rebuilds the rest of the page around that node
// without touching it, so a poll's redraw never takes focus, typing or a
// click from it. Only keys the user changed are sent. Secret values come
// one at a time on a reveal click, or all at once behind "Show raw file".
const envState = {}; // host -> the section's state (envNew)
const ENV_KEY = /^[A-Za-z_][A-Za-z0-9_]*$/;
const ENV_MASK = "••••••••";
const ENV_FILTER_AT = 20; // more rows than this get a filter box
const envQ = (host) => `site=${encodeURIComponent(host)}`;

function envNew(host) {
  return {
    host, data: null, err: "", gone: false, busy: "", tab: "table",
    edits: new Map(),   // key -> value typed, for keys in the file and new ones
    added: [],          // new keys, in the order they were added
    deletes: new Set(), // keys to remove
    open: new Set(),    // keys whose value input is open
    values: new Map(),  // key -> secret value fetched by a reveal
    shown: new Set(),   // revealed keys (Hide re-masks, keeping the value)
    adding: null,       // "+ Add a key" form: {key, value, err}
    filter: "",
    raw: null,          // Raw tab, once shown: {orig, norm, text, fingerprint}
    rawSeen: false,     // the user asked for the raw file on this visit
    ask: null,          // inline question in the bar: {kind: "tab"|"leave", to}
    notes: null,        // after a save: {configCached, workers, devRunning}
    backupsOpen: false, backups: null, backupsErr: "",
    restoreAsk: null,   // backup id waiting for its second click: {id, until}
    needsKey: false,    // created from .env.example with an empty APP_KEY
    focus: "",          // data-f of the element to focus after the next draw
    node: el("section", { class: "env", "aria-labelledby": "env-title" }),
    bar: null, barKey: "",
  };
}

// The live row of a key: the last assignment (phpdotenv's last one wins).
function envLive(st, key) {
  const rows = st.data?.rows || [];
  for (let i = rows.length - 1; i >= 0; i--) if (rows[i].key === key) return rows[i];
  return null;
}
// What the file holds for a row; undefined for a secret nobody revealed.
const envOrig = (st, r) => r.masked ? st.values.get(r.key) : r.value;
// An edit that ends equal to the file is no change. A masked value nobody
// revealed is unknown: an empty input there means "leave it".
function envChanged(st, key) {
  const r = envLive(st, key);
  if (!r) return st.added.includes(key);
  if (st.deletes.has(key)) return true;
  if (!st.edits.has(key)) return false;
  const v = st.edits.get(key), o = envOrig(st, r);
  return o === undefined ? v !== "" : v !== o;
}
function envChanges(st) {
  const out = [];
  for (const r of st.data?.rows || []) {
    if (r.ignored || r.multiline) continue;
    if (st.deletes.has(r.key)) out.push({ op: "delete", key: r.key });
    else if (envChanged(st, r.key)) out.push({ op: "set", key: r.key, value: st.edits.get(r.key) });
  }
  for (const k of st.added) out.push({ op: "set", key: k, value: st.edits.get(k) ?? "" });
  return out;
}
const envRawDirty = (st) => !!st.raw && st.raw.text !== st.raw.norm;
const envDirty = (st) => !!st && (envChanges(st).length > 0 || envRawDirty(st));

// A textarea hands back \n line ends. Lines the user didn't touch at the
// start and end keep the file's own ends; the edited middle gets the
// file's usual one, so a CRLF file stays CRLF.
function envRawOut(raw) {
  const orig = raw.orig.split(/(?<=\n)/), next = raw.text.split(/(?<=\n)/);
  const bare = (l) => l.replace(/\r?\n$/, "");
  const same = (a, b) => bare(a) === bare(b) && a.endsWith("\n") === b.endsWith("\n");
  let head = 0;
  while (head < orig.length && head < next.length && same(orig[head], next[head])) head++;
  let tail = 0;
  while (tail < orig.length - head && tail < next.length - head && same(orig[orig.length - 1 - tail], next[next.length - 1 - tail])) tail++;
  const crlf = (raw.orig.match(/\r\n/g) || []).length, lf = (raw.orig.match(/\n/g) || []).length - crlf;
  const eol = crlf > lf ? "\r\n" : "\n";
  const mid = next.slice(head, next.length - tail).map((l) => l.endsWith("\n") ? bare(l) + eol : l);
  return [...orig.slice(0, head), ...mid, ...orig.slice(orig.length - tail)].join("");
}

// The section on the detail page: created once per visit, then moved, not rebuilt.
function envFor(s) {
  if (s.app) return null; // laman manages its apps' .env
  let st = envState[s.host];
  if (!st) {
    st = envState[s.host] = envNew(s.host);
    envDraw(s.host);
    envLoad(s.host);
  }
  return st;
}

async function envLoad(host, keep) {
  const st = envState[host];
  if (!st) return;
  try {
    const d = await api("GET", `/api/env?${envQ(host)}`);
    if (envState[host] !== st) return;
    st.data = d;
    st.err = "";
    st.values.clear(); // revealed values may be old now
    st.shown.clear();
    if (keep) envRebase(st); else envClear(st);
  } catch (e) {
    if (envState[host] !== st) return;
    if (/^no site/.test(e.message)) st.gone = true; else st.err = e.message;
  }
  envDraw(host);
}

function envClear(st) {
  st.edits.clear();
  st.added = [];
  st.deletes.clear();
  st.open.clear();
  st.adding = null;
  st.ask = null;
  if (st.raw) st.raw.text = st.raw.norm;
  st.rawStale = false;
}

// After a reload, keep what the user typed, against the file as it is now.
function envRebase(st) {
  for (const k of st.added.filter((k) => envLive(st, k))) st.added.splice(st.added.indexOf(k), 1); // now in the file: an edit of its row
  for (const k of [...st.deletes]) if (!envLive(st, k)) st.deletes.delete(k);
  for (const k of [...st.edits.keys()]) {
    const r = envLive(st, k);
    if (r ? r.multiline : !st.added.includes(k)) { st.edits.delete(k); st.open.delete(k); }
    else if (r && !st.open.has(k) && !envChanged(st, k)) st.edits.delete(k);
  }
  for (const k of [...st.open]) if (!envLive(st, k) && !st.added.includes(k)) st.open.delete(k);
}

// Redraws the section from its state, keeping focus and the caret on the
// element with the same data-f (or moving it to st.focus).
function envDraw(host) {
  const st = envState[host];
  if (!st) return;
  const node = st.node, had = document.activeElement;
  const f = had && node.contains(had) ? had.dataset.f || "" : "";
  let sel = null;
  try { if (f && typeof had.selectionStart === "number") sel = [had.selectionStart, had.selectionEnd]; } catch { /* not a text field */ }
  const rawScroll = node.querySelector(".env-raw");
  const scroll = rawScroll ? [rawScroll.scrollTop, rawScroll.scrollLeft] : null;
  node.replaceChildren(...envBody(st));
  node.hidden = siteHost() !== host || parseSiteHash(location.hash).tab !== "env"; // only on its own tab
  envBarDraw(st, true);
  sdTabsSync();
  envFilter(st);
  const ta = node.querySelector(".env-raw");
  if (ta && scroll) [ta.scrollTop, ta.scrollLeft] = scroll;
  const want = st.focus || f;
  const moved = !!st.focus;
  st.focus = "";
  if (!want) return;
  const n = node.querySelector(`[data-f="${CSS.escape(want)}"]`);
  if (!n) return;
  n.focus({ preventScroll: !moved });
  try {
    if (!moved && sel) n.setSelectionRange(sel[0], sel[1]);
    else if (moved && n.tagName === "INPUT") n.setSelectionRange(n.value.length, n.value.length);
  } catch { /* not a text field */ }
}

function envBody(st) {
  const d = st.data;
  if (st.gone) return [];
  const title = el("h2", { id: "env-title" }, "Environment");
  if (d && !d.exists && !d.exampleExists) return [el("div", { class: "sect-head env-head" }, title),
    el("div", { class: "panel env-msg" }, el("span", { class: "muted" }, "This project has no .env or .env.example file."))];
  if (!d) return [el("div", { class: "sect-head env-head" }, title),
    el("div", { class: "panel env-msg" }, st.err ? el("span", { class: "err" }, `Couldn't read .env: ${st.err}`) : el("span", { class: "muted" }, "Loading…"))];
  if (d.tooBig) return [el("div", { class: "sect-head env-head" }, title),
    el("div", { class: "panel env-msg" }, "This .env is over 256 KB — edit it in your editor.")];
  if (!d.exists) return [el("div", { class: "sect-head env-head" }, title, el("span", { class: "hint" }, "This project has a .env.example but no .env yet")),
    el("div", { class: "panel env-msg" },
      el("span", {}, "Copy the example to start the project's settings."),
      el("button", { class: "primary", "data-f": "create", disabled: !!st.busy, onclick: () => envCreate(st) }, st.busy === "create" ? "Creating…" : "Create .env from .env.example"))];

  const busy = !!st.busy;
  const tabs = el("div", { class: "env-tabs", role: "group", "aria-label": "Show .env as" },
    ["table", "raw"].map((t) => el("button", { "aria-pressed": String(st.tab === t), "data-f": `tab:${t}`, onclick: () => envTab(st, t) }, t === "table" ? "Table" : "Raw")));
  const find = st.tab === "table" && d.rows.length > ENV_FILTER_AT
    ? el("input", { type: "search", class: "env-find", placeholder: "Filter keys", "aria-label": "Filter .env keys", value: st.filter, "data-f": "filter",
      oninput: (e) => { st.filter = e.target.value; envFilter(st); },
      onkeydown: (e) => { if (e.key === "Escape" && e.target.value) { e.preventDefault(); e.stopPropagation(); e.target.value = st.filter = ""; envFilter(st); } } })
    : null;
  const bk = el("button", { class: "linkish env-bkbtn", "aria-expanded": String(st.backupsOpen), "data-f": "backups", onclick: () => envBackupsToggle(st) },
    "Backups", el("span", { class: "chev", "aria-hidden": "true" }, icon("chevron")));
  const head = el("div", { class: "sect-head env-head" }, title,
    el("span", { class: "hint" }, "The project's .env file"),
    el("div", { class: "env-tools" }, find, tabs, bk));
  const out = [head];
  if (st.backupsOpen) out.push(envBackupsPane(st));
  out.push(st.tab === "raw" ? envRawPane(st) : envTable(st, busy));
  st.bar = el("div", { class: "env-bar", role: "region", "aria-label": "Unsaved .env changes", hidden: true });
  out.push(st.bar);
  const notes = envNotes(st);
  if (notes) out.push(notes);
  return out;
}

const envEmpty = (v) => v === "" ? el("span", { class: "env-none" }, "(empty)") : v;

function envTable(st, busy) {
  const d = st.data, rows = [];
  const ak = envLive(st, "APP_KEY");
  const keyNote = ak && !ak.masked && !ak.multiline && ak.value === "" && !st.edits.has("APP_KEY") && !st.deletes.has("APP_KEY") && (st.needsKey || detail?.workers?.laravel)
    ? el("div", { class: "note env-keynote" }, el("span", {}, "APP_KEY is empty: Laravel can't encrypt sessions and cookies without it. ",
      el("button", { class: "inline", "data-f": "appkey", disabled: busy, onclick: () => envAppKey(st) }, st.busy === "key" ? "Generating…" : "Generate APP_KEY")))
    : null;
  for (const r of d.rows) rows.push(envRowEl(st, r, busy));
  for (const k of st.added) rows.push(envRowEl(st, null, busy, k));
  const missing = d.missing.filter((m) => !st.added.includes(m.key));
  return el("div", { class: "env-tablebox" },
    keyNote,
    el("div", { class: "panel env-table" },
      rows.length ? rows : el("p", { class: "env-msg muted" }, "This .env has no keys yet."),
      envAddForm(st, busy)),
    missing.length ? el("div", { class: "env-missing" },
      el("h3", {}, `Missing from .env.example (${missing.length})`),
      el("div", { class: "panel env-table" }, missing.map((m) => el("div", { class: "env-row miss", "data-key": m.key },
        el("span", { class: "env-k mono" }, el("span", { class: "env-name" }, m.key)),
        el("span", { class: "env-v" }, el("span", { class: "env-val mono plain", title: m.masked ? "" : m.value }, m.masked ? el("span", { class: "env-none" }, "(secret — not shown)") : envEmpty(m.value))),
        el("span", { class: "env-acts" }, m.multiline
          ? el("button", { class: "linkish", "data-f": `rawlink:${m.key}`, title: "The example's value has a line break", onclick: () => envTab(st, "raw") }, "add it in Raw")
          : el("button", { class: "env-addbtn", "data-f": `miss:${m.key}`, disabled: busy, title: `Add ${m.key} to .env${m.masked ? "" : " with the example's value"}`,
          onclick: () => {
            st.added.push(m.key);
            st.edits.set(m.key, m.value);
            st.open.add(m.key);
            st.focus = `in:${m.key}`;
            envDraw(st.host);
          } }, "Add")))))) : null);
}

// One row: a key of the file (r), or a key being added (r null, key).
function envRowEl(st, r, busy, key = r.key) {
  if (r && r.ignored) {
    return el("div", { class: "env-row ign" + (st.deletes.has(key) ? " del" : ""), "data-key": key },
      el("span", { class: "env-k mono" }, el("span", { class: "env-name" }, key)),
      el("span", { class: "env-v" },
        el("span", { class: "env-val mono plain" }, r.masked ? ENV_MASK : envEmpty(r.value)),
        el("span", { class: "env-why" }, `ignored — set again on line ${r.ignored}`)),
      el("span", { class: "env-acts" }));
  }
  if (r && r.multiline) {
    return el("div", { class: "env-row" + (st.deletes.has(key) ? " del" : ""), "data-key": key },
      el("span", { class: "env-k mono" }, el("span", { class: "env-name" }, key)),
      el("span", { class: "env-v" },
        el("span", { class: "env-val mono plain" }, r.masked ? ENV_MASK : `${r.value.split("\n")[0]} …`),
        el("button", { class: "linkish", "data-f": `rawlink:${key}`, onclick: () => envTab(st, "raw") }, "edit in Raw")),
      el("span", { class: "env-acts" }));
  }
  const isNew = !r, del = !isNew && st.deletes.has(key), open = st.open.has(key) && !del;
  const masked = !!r?.masked, shown = st.shown.has(key), hidden = masked && !shown;
  const chg = isNew || (!del && envChanged(st, key));
  let val;
  if (open) {
    const start = st.edits.has(key) ? st.edits.get(key) : hidden ? "" : envOrig(st, r) ?? "";
    val = el("input", { type: "text", class: "env-in mono", value: start, placeholder: hidden ? "new value" : isNew ? "value" : "", "aria-label": `Value of ${key}`,
      spellcheck: "false", autocomplete: "off", "data-f": `in:${key}`,
      oninput: (e) => { st.edits.set(key, e.target.value); envMarks(st); },
      onkeydown: (e) => {
        if (e.key === "Enter") { e.preventDefault(); envDone(st, key); }
        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); envCancel(st, key); }
      } });
  } else {
    const cur = st.edits.has(key) ? st.edits.get(key) : isNew ? "" : envOrig(st, r);
    val = el("button", { class: "env-val mono", disabled: del || busy, "data-f": `val:${key}`, title: hidden || del ? "" : `${cur}`,
      "aria-label": hidden ? `${key}: hidden value, edit` : undefined, onclick: () => envEdit(st, key) }, hidden ? ENV_MASK : envEmpty(cur ?? ""));
  }
  const acts = del
    ? [el("button", { class: "linkish", "data-f": `undo:${key}`, onclick: () => { st.deletes.delete(key); st.focus = `del:${key}`; envDraw(st.host); } }, "Undo")]
    : [masked ? el("button", { class: "icon", "data-f": `eye:${key}`, title: shown ? "Hide" : "Show value", "aria-label": `${shown ? "Hide" : "Show"} ${key}`,
        "aria-pressed": String(shown), onclick: () => envReveal(st, key) }, icon(shown ? "eyeOff" : "eye")) : null,
      open
        ? el("button", { class: "icon", "data-f": `edit:${key}`, title: "Done", "aria-label": `Done editing ${key}`, onclick: () => envDone(st, key) }, icon("check"))
        : el("button", { class: "icon", "data-f": `edit:${key}`, title: "Edit", "aria-label": `Edit ${key}`, disabled: busy, onclick: () => envEdit(st, key) }, icon("pencil")),
      el("button", { class: "icon", "data-f": `del:${key}`, title: isNew ? "Don't add" : "Delete", "aria-label": `${isNew ? "Don't add" : "Delete"} ${key}`, disabled: busy,
        onclick: () => envDelete(st, key) }, icon("trash"))];
  return el("div", { class: "env-row" + (isNew ? " new" : del ? " del" : chg ? " chg" : ""), "data-key": key },
    el("span", { class: "env-k mono" }, el("span", { class: "env-name" }, key),
      el("span", { class: "env-tag", hidden: !chg && !del }, isNew ? "new" : del ? "to delete" : "changed")),
    el("span", { class: "env-v" }, val),
    el("span", { class: "env-acts" }, acts));
}

// Typing changes no markup but the row's mark and the bar.
function envMarks(st) {
  for (const n of st.node.querySelectorAll(".env-row[data-key]")) {
    if (/\b(ign|new|del|miss)\b/.test(n.className)) continue;
    const on = envChanged(st, n.dataset.key);
    n.classList.toggle("chg", on);
    const tag = n.querySelector(".env-tag");
    if (tag) tag.hidden = !on;
  }
  envBarDraw(st);
}

function envFilter(st) {
  const q = st.tab === "table" && st.data?.rows.length > ENV_FILTER_AT ? st.filter.trim().toLowerCase() : "";
  for (const n of st.node.querySelectorAll(".env-row[data-key]")) n.hidden = !!q && !n.dataset.key.toLowerCase().includes(q);
}

function envEdit(st, key) {
  st.open.add(key);
  st.focus = `in:${key}`;
  envDraw(st.host);
}
function envDone(st, key) {
  st.open.delete(key);
  if (envLive(st, key) && !envChanged(st, key)) st.edits.delete(key);
  st.focus = `edit:${key}`;
  envDraw(st.host);
}
function envCancel(st, key) {
  st.open.delete(key);
  if (envLive(st, key)) st.edits.delete(key);
  st.focus = `edit:${key}`;
  envDraw(st.host);
}
function envDelete(st, key) {
  st.open.delete(key);
  if (!envLive(st, key)) {
    st.added = st.added.filter((k) => k !== key);
    st.edits.delete(key);
    st.focus = "add";
  } else {
    st.deletes.add(key);
    st.focus = `undo:${key}`;
  }
  envDraw(st.host);
}

async function envReveal(st, key) {
  if (st.shown.has(key)) {
    st.shown.delete(key);
    return envDraw(st.host);
  }
  if (!st.values.has(key)) {
    try {
      const r = await api("GET", `/api/env/value?${envQ(st.host)}&key=${encodeURIComponent(key)}`);
      if (envState[st.host] !== st) return;
      st.values.set(key, r.value);
      // An empty input typed blind meant "leave it": show the real value instead.
      if (st.edits.get(key) === "") st.edits.delete(key);
    } catch (e) { return alertNote(e.message); }
  }
  st.shown.add(key);
  envDraw(st.host);
}

function envAddForm(st, busy) {
  const a = st.adding;
  if (!a) return el("div", { class: "env-addrow" }, el("button", { class: "linkish", "data-f": "add", disabled: busy,
    onclick: () => { st.adding = { key: "", value: "", err: "" }; st.focus = "add-key"; envDraw(st.host); } }, "+ Add a key"));
  const cancel = () => { st.adding = null; st.focus = "add"; envDraw(st.host); };
  const esc = (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); cancel(); } };
  return el("form", { class: "env-row env-adding", novalidate: true, onsubmit: (e) => { e.preventDefault(); envAddKey(st); } },
    el("span", { class: "env-k" }, el("input", { type: "text", class: "env-in mono", placeholder: "KEY_NAME", value: a.key, "aria-label": "New key name",
      spellcheck: "false", autocomplete: "off", "data-f": "add-key", oninput: (e) => { a.key = e.target.value; }, onkeydown: esc })),
    el("span", { class: "env-v" }, el("input", { type: "text", class: "env-in mono", placeholder: "value", value: a.value, "aria-label": "New key's value",
      spellcheck: "false", autocomplete: "off", "data-f": "add-val", oninput: (e) => { a.value = e.target.value; }, onkeydown: esc })),
    el("span", { class: "env-acts" }, el("button", { type: "submit", "data-f": "add-ok" }, "Add"),
      el("button", { type: "button", class: "linkish", onclick: cancel }, "Cancel")),
    a.err ? el("span", { class: "env-why err env-err", role: "alert" }, a.err) : null);
}

function envAddKey(st) {
  const a = st.adding, k = a.key.trim();
  if (!ENV_KEY.test(k)) {
    a.err = k ? `${k} isn't a valid key: use letters, digits and _, not starting with a digit.` : "Type a key name.";
    st.focus = "add-key";
    return envDraw(st.host);
  }
  const r = envLive(st, k);
  if (r?.multiline) {
    a.err = `${k} spans several lines: edit it in Raw.`;
    st.focus = "add-key";
    return envDraw(st.host);
  }
  st.deletes.delete(k);
  st.edits.set(k, a.value);
  if (!r && !st.added.includes(k)) st.added.push(k);
  st.adding = null;
  st.focus = r ? `val:${k}` : "add";
  envDraw(st.host);
}

// The bar under the table: the count with Discard and Save, or a question.
// Redrawn only when what it shows changes, so typing doesn't replace it.
function envBarDraw(st, force) {
  const bar = st.bar;
  if (!bar) return;
  const n = st.tab === "table" ? envChanges(st).length : 0, raw = envRawDirty(st);
  const key = JSON.stringify([n, raw, st.ask, st.busy]);
  if (!force && key === st.barKey) return;
  st.barKey = key;
  sdTabsSync(); // the tab's unsaved mark follows the bar
  const had = document.activeElement, f = had && bar.contains(had) ? had.dataset.f : "";
  const busy = !!st.busy;
  if (st.ask) {
    const what = raw ? "your edits to the raw file" : `${plural(n, "unsaved change")} to .env`;
    bar.className = "env-bar ask";
    bar.replaceChildren(
      el("span", { class: "env-count" }, st.ask.kind === "leave"
        ? `Leave this page? ${what[0].toUpperCase()}${what.slice(1)} will be lost.`
        : `Switch to ${st.ask.to === "raw" ? "Raw" : "Table"}? First discard ${what}.`),
      el("button", { "data-f": "ask-no", onclick: () => { st.ask = null; st.focus = "save"; envDraw(st.host); } }, st.ask.kind === "leave" ? "Stay" : "Keep editing"),
      el("button", { class: "confirm", "data-f": "ask-yes", onclick: () => envAskYes(st) }, st.ask.kind === "leave" ? "Leave without saving" : "Discard and switch"));
  } else if (n || raw) {
    bar.className = "env-bar";
    bar.replaceChildren(
      el("span", { class: "env-count" }, raw ? "Unsaved edits to the raw file" : plural(n, "unsaved change")),
      el("button", { "data-f": "discard", disabled: busy, onclick: () => { envClear(st); st.focus = st.tab === "raw" ? "raw" : "add"; envDraw(st.host); } }, "Discard"),
      el("button", { class: "primary", "data-f": "save", disabled: busy, onclick: () => envSave(st) }, st.busy === "save" ? "Saving…" : "Save .env"));
  } else {
    bar.replaceChildren();
  }
  bar.hidden = !bar.firstChild;
  if (f) bar.querySelector(`[data-f="${f}"]`)?.focus({ preventScroll: true });
}

function envAsk(st, ask) {
  st.ask = ask;
  st.focus = "ask-no";
  if (parseSiteHash(location.hash).tab !== "env") {
    // Asked from another tab: the question is in the Environment tab's bar.
    history.replaceState(null, "", siteHash(st.host, "env"));
    envHash = location.hash;
    render();
  }
  envDraw(st.host);
  st.bar?.scrollIntoView({ block: "nearest", behavior: "smooth" });
}

function envAskYes(st) {
  const ask = st.ask;
  st.ask = null;
  if (ask.kind === "leave") {
    envDrop(st.host);
    location.hash = ask.to;
    return;
  }
  envClear(st);
  envSwitch(st, ask.to);
}

function envTab(st, t) {
  if (st.tab === t) return;
  const dirty = t === "raw" ? envChanges(st).length > 0 : envRawDirty(st);
  if (dirty) return envAsk(st, { kind: "tab", to: t });
  envSwitch(st, t);
}
function envSwitch(st, t) {
  st.tab = t;
  st.ask = null;
  st.focus = `tab:${t}`;
  envDraw(st.host);
  if (t === "raw" && !st.raw && st.rawSeen) envRawLoad(st);
}

function envRawPane(st) {
  if (!st.raw) {
    return el("div", { class: "panel env-msg env-rawask" },
      el("span", { class: "muted" }, "The whole file as text, for pasting or bulk edits. It shows every value, secrets included."),
      el("button", { "data-f": "showraw", disabled: !!st.busy, onclick: () => envRawLoad(st) }, st.busy === "raw" ? "Loading…" : "Show raw file (shows secrets)"));
  }
  const lines = st.raw.text.split("\n").length;
  const stale = st.rawStale && envRawDirty(st)
    ? el("div", { class: "note warn env-stale" }, el("span", {}, "The file changed on disk. Saving now replaces it with your text. "),
      el("button", { class: "inline", "data-f": "stalesave", disabled: !!st.busy, onclick: () => envSave(st) }, "Save"),
      " ",
      el("button", { class: "inline", "data-f": "staledrop", disabled: !!st.busy, onclick: () => { st.raw.text = st.raw.norm; st.rawStale = false; st.focus = "raw"; envDraw(st.host); } }, "Discard my edits"))
    : null;
  const ta = el("textarea", { class: "env-raw mono", spellcheck: "false", autocomplete: "off", wrap: "off", "aria-label": ".env file", "data-f": "raw",
    rows: String(Math.min(30, Math.max(8, lines + 1))), disabled: st.busy === "save",
    oninput: (e) => { st.raw.text = e.target.value; envBarDraw(st); } });
  ta.value = st.raw.text;
  return el("div", { class: "env-rawbox" }, stale, ta,
    el("p", { class: "env-fine" }, "Save writes this text as the whole file; the current one goes to Backups first."));
}

async function envRawLoad(st) {
  st.busy = "raw";
  envDraw(st.host);
  try {
    const r = await api("GET", `/api/env/raw?${envQ(st.host)}`);
    if (envState[st.host] !== st) return;
    st.raw = { orig: r.text, norm: r.text.replace(/\r\n?/g, "\n"), text: r.text.replace(/\r\n?/g, "\n"), fingerprint: r.fingerprint };
    st.rawSeen = true;
    if (st.tab === "raw") st.focus = "raw";
    // The file changed since the table was read: read that again too.
    if (st.data && r.fingerprint !== st.data.fingerprint) envLoad(st.host, true);
  } catch (e) { alertNote(e.message); }
  st.busy = "";
  envDraw(st.host);
}

async function envSave(st) {
  if (st.busy) return;
  const raw = st.tab === "raw" && envRawDirty(st) ? envRawOut(st.raw) : null;
  const changes = raw === null ? envChanges(st) : null;
  if (raw === null && !changes.length) return;
  const body = raw !== null ? { site: st.host, fingerprint: st.raw.fingerprint, raw } : { site: st.host, fingerprint: st.data.fingerprint, changes };
  st.busy = "save";
  envDraw(st.host);
  let r;
  try { r = await api("POST", "/api/env/save", body); } catch (e) {
    st.busy = "";
    envDraw(st.host);
    return envFail(st, e);
  }
  const what = raw !== null ? "the raw file" : plural(changes.length, "change");
  envAfter(st, r, r.changed ? `Saved ${st.host}'s .env (${what}).` : `Nothing to save: ${st.host}'s .env already says that.`, false,
    raw !== null ? { orig: raw, norm: raw.replace(/\r\n?/g, "\n"), text: raw.replace(/\r\n?/g, "\n"), fingerprint: r.fingerprint } : null);
}

// After any write: say so, note what still holds the old values, and read
// the file (and the page's facts) again. keep: pending table edits stay.
async function envAfter(st, r, msg, keep, raw) {
  st.busy = "";
  if (r.changed) st.notes = { configCached: !!r.configCached, workers: r.workers || [], devRunning: !!r.devRunning };
  alertNote(msg, "note info");
  if (!keep) envClear(st);
  st.rawStale = false;
  st.raw = raw || null; // the raw text is the file's again, or read anew when Raw opens
  if (!st.raw && st.rawSeen && st.tab === "raw") envRawLoad(st);
  if (st.backupsOpen) envBackupsLoad(st);
  await envLoad(st.host, keep);
  loadDetail(); // DB, Redis, mail and queue may point elsewhere now
}

// 409: the file changed on disk after the page read it. Reload keeps
// table edits (they are per key) but the raw text is read again.
function envFail(st, e) {
  if (!/changed on disk/.test(e.message)) return alertNote(e.message);
  const msg = ".env changed on disk since you opened it — reload";
  alertNote(msg, "note warn", [el("code", {}, ".env"), " changed on disk since you opened it — ",
    el("button", { class: "inline", onclick: () => { dropToast(msg); envReload(st); } }, st.tab === "raw" && envRawDirty(st) ? "Reload (keeps your raw edits)" : "Reload")]);
}
async function envReload(st) {
  if (envState[st.host] !== st) return;
  if (st.raw && st.tab === "raw" && envRawDirty(st)) {
    // Unsaved raw edits: keep the text, take the file's new fingerprint and text.
    try {
      const r = await api("GET", `/api/env/raw?${envQ(st.host)}`);
      if (envState[st.host] !== st || !st.raw) return;
      const norm = r.text.replace(/\r\n?/g, "\n");
      Object.assign(st.raw, { orig: r.text, norm, fingerprint: r.fingerprint });
      st.rawStale = true;
      st.focus = "raw";
    } catch (e) { alertNote(e.message); }
    envLoad(st.host, true);
    return;
  }
  st.rawStale = false;
  if (st.raw) { st.raw = null; if (st.tab === "raw") envRawLoad(st); }
  envLoad(st.host, true);
}

async function envCreate(st) {
  st.busy = "create";
  envDraw(st.host);
  try {
    const r = await api("POST", "/api/env/create", { site: st.host });
    st.needsKey = !!r.needsKey;
    alertNote(`Created ${st.host}'s .env from .env.example.`, "note info");
  } catch (e) { alertNote(e.message); }
  st.busy = "";
  await envLoad(st.host);
  loadDetail();
}

async function envAppKey(st) {
  st.busy = "key";
  envDraw(st.host);
  try {
    const r = await api("POST", "/api/env/appkey", { site: st.host, fingerprint: st.data.fingerprint });
    st.needsKey = false;
    envAfter(st, r, `Generated an APP_KEY for ${st.host}.`, true);
  } catch (e) {
    st.busy = "";
    envDraw(st.host);
    envFail(st, e);
  }
}

// After a save: what still runs with the old values, and the fix.
function envNotes(st) {
  const n = st.notes;
  if (!n) return null;
  const busy = !!st.busy, items = [];
  if (n.configCached) items.push(["Laravel is using cached config; changes apply after clearing it. ",
    el("button", { class: "inline", "data-f": "cfgclear", disabled: busy, onclick: () => envNoteAction(st, "cfg") }, st.busy === "cfg" ? "Clearing…" : "Clear config cache")]);
  if (n.workers.length) items.push(["Workers still have the old values. ",
    el("button", { class: "inline", "data-f": "wkrestart", disabled: busy, onclick: () => envNoteAction(st, "wk") }, st.busy === "wk" ? "Restarting…" : "Restart workers")]);
  if (n.devRunning) items.push(["Restart the dev server to pick this up. ",
    el("button", { class: "inline", "data-f": "devrestart", disabled: busy, onclick: () => envNoteAction(st, "dev") }, st.busy === "dev" ? "Restarting…" : "Restart dev server")]);
  if (!items.length) return null;
  return el("div", { class: "env-notes", role: "status" }, items.map((parts) => el("div", { class: "note" }, el("span", {}, parts))));
}

async function envNoteAction(st, what) {
  const host = st.host;
  st.busy = what;
  envDraw(host);
  try {
    if (what === "cfg") {
      await api("POST", "/api/env/config-clear", { site: host });
      st.notes.configCached = false;
      alertNote(`Cleared ${host}'s config cache: Laravel reads .env again.`, "note info");
    } else if (what === "wk") {
      await api("POST", "/api/env/restart-workers", { site: host });
      st.notes.workers = [];
      alertNote(`Restarted ${host}'s workers.`, "note info");
    } else {
      await api("POST", "/api/dev/stop", { site: host });
      await api("POST", "/api/dev/start", { site: host });
      st.notes.devRunning = false;
      alertNote(`Restarting ${host}'s dev server.`, "note info");
    }
  } catch (e) { alertNote(e.message); }
  st.busy = "";
  envDraw(host);
  if (what === "wk") loadDetail();
  if (what === "dev") refresh();
}

function envBackupsToggle(st) {
  st.backupsOpen = !st.backupsOpen;
  st.restoreAsk = null;
  st.focus = "backups";
  envDraw(st.host);
  if (st.backupsOpen) envBackupsLoad(st);
}
async function envBackupsLoad(st) {
  try {
    const list = await api("GET", `/api/env/backups?${envQ(st.host)}`);
    if (envState[st.host] !== st) return;
    st.backups = list || [];
    st.backupsErr = "";
  } catch (e) { st.backupsErr = e.message; }
  envDraw(st.host);
}
const envWhen = (t) => new Date(t).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });

function envBackupsPane(st) {
  const list = st.backups, dirty = envDirty(st), busy = !!st.busy;
  const asking = st.restoreAsk && Date.now() < st.restoreAsk.until ? st.restoreAsk.id : "";
  return el("div", { class: "panel env-backups" },
    el("p", { class: "env-fine" }, "Copies of .env from before each change, newest first (laman keeps 10). Restoring backs up the current file first."),
    list === null ? el("p", { class: st.backupsErr ? "err" : "muted" }, st.backupsErr || "Loading…")
      : !list.length ? el("p", { class: "muted" }, "No backups yet: laman makes one before the first change.")
      : list.map((b) => el("div", { class: "env-bk" },
        el("span", { class: "env-bk-when" }, envWhen(b.time)),
        el("span", { class: "env-bk-size mono" }, fmtBytes(b.size)),
        el("button", { class: asking === b.id ? "confirm" : "", "data-f": `restore:${b.id}`, disabled: busy,
          title: asking === b.id ? "Click again to restore" : `Put this copy back as ${st.host}'s .env`,
          onclick: () => envRestoreClick(st, b) },
        st.busy === "restore" && asking === b.id ? "Restoring…" : asking === b.id ? (dirty ? "Restore and discard edits?" : "Restore?") : "Restore"))));
}

function envRestoreClick(st, b) {
  if (!(st.restoreAsk?.id === b.id && Date.now() < st.restoreAsk.until)) {
    st.restoreAsk = { id: b.id, until: Date.now() + 6000 };
    st.focus = `restore:${b.id}`;
    envDraw(st.host);
    setTimeout(() => { if (st.restoreAsk?.id === b.id && Date.now() >= st.restoreAsk.until) { st.restoreAsk = null; envDraw(st.host); } }, 6050);
    return;
  }
  envRestore(st, b);
}
async function envRestore(st, b) {
  st.busy = "restore";
  envDraw(st.host);
  try {
    const r = await api("POST", "/api/env/restore", { site: st.host, fingerprint: st.data.fingerprint, backup: b.id });
    st.restoreAsk = null;
    if (st.tab === "raw") st.raw = null;
    envAfter(st, r, r.changed ? `Restored ${st.host}'s .env from ${envWhen(b.time)}. The file it replaced is in Backups.` : `${st.host}'s .env already matches that backup.`, false);
  } catch (e) {
    st.busy = "";
    st.restoreAsk = null;
    envDraw(st.host);
    envFail(st, e);
  }
}

// Leaving a site page with unsaved .env edits asks first, in the bar. Links
// are stopped before they navigate; anything else (Back, a typed address)
// is put back and asked about.
let envHash = location.hash;
// Forgets a site's section: its state, and its node with any revealed values.
// The site page must redraw on the next visit to mount a fresh one.
function envDrop(host) {
  envState[host]?.node.remove();
  delete envState[host];
  delete drawn.site;
}
// A tab change on the same site is not leaving it.
const envHostOf = (hash) => parseSiteHash(hash).host;
function envGuard() {
  const prev = envHash, now = location.hash;
  if (prev === now) return false;
  const host = envHostOf(prev), st = host ? envState[host] : null;
  if (st && envHostOf(now) !== host) {
    if (envDirty(st)) {
      history.replaceState(null, "", prev);
      envAsk(st, { kind: "leave", to: now || "#home" });
      return true;
    }
    envDrop(host); // the next visit reads the file again; revealed values are forgotten
  }
  envHash = now;
  return false;
}
document.addEventListener("click", (e) => {
  const a = e.target.closest?.('a[href^="#"]');
  if (!a || e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  const host = envHostOf(location.hash), st = host ? envState[host] : null, to = a.getAttribute("href");
  if (!st || !envDirty(st) || envHostOf(to) === host) return;
  e.preventDefault();
  envAsk(st, { kind: "leave", to });
}, true);


// Home: the prompt line, the stack rack, and counts in the rail.
const isWorker = (name) => /^php\d/.test(name);
function renderHome(problems, notesCount) {
  const running = status.services.filter((s) => s.state === "running").length;
  $("headline").textContent = problems.length ? `laman: ${problems[0].name} is ${problems[0].state}` : "laman is running";
  const n = status.sites.filter((s) => !s.app).length;
  const dbSite = status.sites.find((s) => s.name === "db" && s.app);
  $("dblink").hidden = !dbSite;
  if (dbSite) { $("dblink").href = siteURL(dbSite.host); $("dblink").title = `${dbSite.host}: your database app`; }
  const redisSite = status.sites.find((s) => s.name === "redis" && s.app);
  $("redislink").hidden = !redisSite || !status.redis;
  if (redisSite) { $("redislink").href = siteURL(redisSite.host); $("redislink").title = `${redisSite.host}: browse Redis keys`; }
  $("summary").replaceChildren(
    el("b", {}, `${n} site${n === 1 ? "" : "s"}`), " on ", el("span", { class: "mono" }, ".test"),
    ` · ${running} process${running === 1 ? "" : "es"} running`,
    notesCount ? ` · ${notesCount} note${notesCount === 1 ? "" : "s"} above` : "");
  const dirs = status.sitesDirs || [status.sitesDir];
  $("sitesdirlabel").textContent = dirs.length > 1 ? "Project folders:" : "Sites folder:";
  $("sitesdir").textContent = dirs.length > 1 ? String(dirs.length) : status.sitesDir ? shortPath(tidy(status.sitesDir)) : "";
  $("nav-folders").textContent = String(dirs.length);
  $("opensites").title = dirs.length > 1 ? "Show your project folders" : status.sitesDir ? `Open ${tidy(status.sitesDir)} in Explorer` : "";
  $("sitecount").textContent = n ? String(n) : "";
  $("nav-sites").textContent = n ? String(n) : "";
  const pools = new Set(status.services.filter((s) => isWorker(s.name)).map((s) => s.name.split("-")[0]));
  $("nav-services").textContent = String(status.services.filter((s) => !isWorker(s.name)).length + pools.size);

  const svc = (name) => status.services.find((s) => s.name === name);
  const line = short(status.php).split(".").slice(0, 2).join(".");
  const php = status.services.filter((s) => s.name.startsWith(`php${line}-`));
  const stateOf = (name) => ((status.off || []).includes(name) ? "off" : svc(name)?.state || "none");
  const MARK = { Web: "caddy", PHP: "php", Node: "node", MariaDB: "mariadb", PostgreSQL: "postgres", Redis: "redis", Mailpit: "inbox" };
  const item = (label, version, port, state, view) => el("li", { class: state === "off" ? "is-off" : "" },
    el("a", { href: "#" + view },
      el("span", { class: "k" }, brandIcon(MARK[label]), label,
        el("span", { class: "dot " + (state === "running" ? "ok" : state === "off" || state === "none" || state === "stopped" ? "" : "warn"), title: state === "running" ? "running" : state })),
      el("span", { class: "v" }, version),
      el("span", { class: "p" }, port)));
  const items = [
    item("Web", status.webServer || "Caddy", status.httpsPort ? `:${status.httpPort} · :${status.httpsPort}` : `:${status.httpPort}`, svc("caddy")?.state || "none", "services"),
    item("PHP", short(status.php), php.length ? `${php.filter((w) => w.state === "running").length} of ${php.length} workers` : "idle",
      php.every((w) => w.state === "running") ? "running" : "warn", "versions"),
  ];
  if (status.node) items.push(item("Node", status.node, "default", "running", "versions"));
  const db = (label, kind, version, port) => {
    const st = stateOf(kind);
    if (st === "none" && !version) return;
    items.push(item(label, st === "off" ? "off" : version || "—", st === "off" ? "turned off" : st === "stopped" ? "stopped" : `:${port}`, st, "services"));
  };
  db("MariaDB", "mariadb", status.mariadb, status.mysqlPort);
  db("PostgreSQL", "postgres", status.postgres, status.postgresPort);
  db("Redis", "redis", status.redis, status.redisPort);
  db("Mailpit", "mailpit", status.mailpit, status.smtpPort);
  $("rack").replaceChildren(...items);
}

// Apps: install, open, update, pick the db.test app, remove (two clicks,
// because removing deletes what the app stored).
function renderApps() {
  const busy = apps.job.running;
  const host = (name) => `${name}.${apps.tld}`;
  const installedCount = apps.apps.filter((a) => a.installed).length;
  $("nav-apps").textContent = installedCount ? String(installedCount) : "";
  $("dbhost").textContent = host("db");
  $("apps").replaceChildren(...apps.apps.map((a) => {
    const actions = [];
    if (!a.installed) {
      actions.push(el("button", { class: "primary", disabled: busy, onclick: () => act(() => api("POST", "/api/apps/install", { name: a.name })) }, "Install"));
    } else {
      actions.push(openLink(host(a.name), { class: "btn primary", id: `openapp-${host(a.name)}` }, "Open ↗"));
      if (a.latest && a.latest !== a.installed) {
        actions.push(el("button", { disabled: busy, onclick: () => act(() => api("POST", "/api/apps/update", { name: a.name })) }, `Update to ${a.latest}`));
      }
      if (a.category === "database" && !a.default) {
        actions.push(el("button", { disabled: busy, title: `Make ${host("db")} open ${a.title}`, onclick: () => act(() => api("POST", "/api/apps/default", { name: a.name })) }, `Use for ${host("db")}`));
      }
      const waiting = removing && removing.name === a.name && Date.now() < removing.until;
      actions.push(el("button", {
        class: waiting ? "confirm" : "linkish", disabled: busy,
        onclick: () => {
          if (!waiting) {
            removing = { name: a.name, until: Date.now() + 6000 };
            render(true);
            setTimeout(() => render(true), 6100);
            return;
          }
          removing = null;
          act(() => api("POST", "/api/apps/remove", { name: a.name }));
        },
      }, waiting ? `Confirm: remove ${a.title} and its data` : "Remove"));
    }
    return el("div", { class: "app" },
      el("div", {},
        el("h3", {}, a.title,
          a.installed ? el("span", { class: "ver" }, a.installed) : null,
          a.default ? el("span", { class: "tag default" }, host("db")) : null),
        el("p", {}, a.about),
        el("span", { class: "src" }, a.installed ? host(a.name) : `from ${a.source} · PHP ${a.php}`)),
      el("div", { class: "actions" }, actions));
  }));
  $("appjob").className = "job " + (apps.job.error ? "err" : "");
  $("appjob").textContent = jobText("apps", apps.job);
}

// Queues: Laravel jobs in laman's Redis. Polled only while the view is open;
// a queue's jobs are fetched when it is opened, and refreshed with it.
let queues = null;        // GET /api/queues
const openQueues = new Set();   // ids of queues showing their jobs
const queueJobs = {};     // id -> {waiting, delayed, reserved, failed}: lists, or {error}
let clearing = null;      // Redis queue waiting for its second "Clear" click: {id, until}
const othersOpen = new Set(); // blocks below whose full site list is shown

// A queue's id: Redis queues by key, database ones by site and name.
const qid = (q) => `${q.driver}|${q.site || ""}|${q.name}|${q.key || ""}`;
const qsite = (q) => q.site || (q.prefix ? q.prefix.replace(/_database_$/, "") : "(no site)");
const bare = (h) => h.replace(/\.test$/, "");

async function loadQueues() {
  try { queues = await api("GET", "/api/queues"); } catch { return; }
  for (const id of openQueues) {
    const q = queues.queues.find((x) => qid(x) === id);
    if (!q) { openQueues.delete(id); continue; }
    await loadJobs(q);
  }
  render();
}

// The lists behind a queue row. Redis keeps waiting/delayed/running jobs;
// failures (any driver) and database queues are read from the site's database.
async function loadJobs(q) {
  const redis = (part) => api("GET", `/api/queues/jobs?db=${q.db}&key=${encodeURIComponent(q.key)}&part=${part}`);
  const db = (part) => api("GET", `/api/queues/dbjobs?site=${encodeURIComponent(q.site)}&queue=${encodeURIComponent(q.name)}&part=${part}`);
  const get = (part, n) => !n ? Promise.resolve([]) : (q.driver === "redis" && part !== "failed" ? redis(part) : db(part)).catch((e) => ({ error: e.message }));
  const [waiting, delayed, reserved, failed] = await Promise.all([
    get("waiting", q.waiting || q.driver === "database"), get("delayed", q.delayed), get("reserved", q.reserved), get("failed", q.failed)]);
  queueJobs[qid(q)] = { waiting, delayed, reserved, failed };
}

const ago = (t) => {
  if (!t) return "";
  const s = Math.round(Date.now() / 1000 - t);
  if (s < 0) return `in ${fmtSpan(-s)}`;
  return `${fmtSpan(s)} ago`;
};
const fmtSpan = (s) => s < 60 ? `${s}s` : s < 3600 ? `${Math.round(s / 60)}m` : s < 86400 ? `${Math.round(s / 3600)}h` : `${Math.round(s / 86400)}d`;

// What the other queue drivers mean for someone looking for their jobs.
const DRIVERS = {
  sync: ["Run immediately", "Jobs run inside the request that dispatches them, so nothing ever waits. Nothing to watch here."],
  null: ["Switched off", "Dispatched jobs are thrown away."],
};

function renderQueues() {
  const list = queues.queues || [];
  const sum = (k) => list.reduce((n, q) => n + (q[k] || 0), 0);
  const pending = sum("waiting") + sum("delayed") + sum("reserved");
  const failed = sum("failed");
  // The rail shows what needs you: failed jobs first, else work waiting.
  const nq = $("nav-queues");
  nq.textContent = failed ? String(failed) : pending ? String(pending) : "";
  nq.className = "count" + (failed ? " bad" : "");
  nq.title = failed ? `${failed} failed job${failed === 1 ? "" : "s"}` : pending ? `${pending} job${pending === 1 ? "" : "s"} waiting or running` : "";
  const stat = (n, label, bad) => el("span", { class: "stat" }, el("b", { class: n ? (bad ? "bad" : "") : "zero" }, String(n)), el("span", {}, label));
  $("qtotals").replaceChildren(el("span", { class: "qcap" }, "All sites:"), stat(sum("waiting"), "waiting"), stat(sum("delayed"), "delayed"), stat(sum("reserved"), "running"), stat(failed, "failed", true));

  const idle = queues.idle || [], unchecked = queues.unchecked || [], other = queues.other || [];
  const known = new Set([...list.map((q) => q.site).filter(Boolean), ...idle, ...unchecked.map((u) => u.site), ...other.map((o) => o.site)]);
  $("qfind").hidden = known.size < 8;
  const q = ($("qfind").value || "").trim().toLowerCase();
  const hit = (host) => !q || host.toLowerCase().includes(q);

  const rows = list.filter((x) => hit(qsite(x)) || (q && x.name.toLowerCase().includes(q)));
  const siteCount = new Set(list.map(qsite)).size;
  $("qhint").textContent = list.length ? `${list.length} queue${list.length === 1 ? "" : "s"} in ${siteCount} site${siteCount === 1 ? "" : "s"} with work or failures` : "";
  qPerSite = new Map();
  for (const x of list) qPerSite.set(qsite(x), (qPerSite.get(qsite(x)) || 0) + 1);
  const box = $("queues");
  if (rows.length) box.replaceChildren(...rows.map(queueRow));
  else box.replaceChildren(el("div", { class: "qempty" },
    el("h3", {}, q ? `No busy queue matches “${q}”` : "All quiet"),
    el("p", {}, q ? "Idle and unchecked sites are listed below."
      : `Nothing is waiting, running or failed${idle.length ? ` in ${idle.length} site${idle.length === 1 ? "" : "s"} checked` : ""}. This page refreshes every few seconds.`)));

  // Below: idle sites, sites laman couldn't check (grouped by reason), and
  // other drivers. Long lists show 12 names until opened.
  const chips = (key, hosts, title) => {
    const shown = hosts.filter(hit);
    const open = othersOpen.has(key) || q;
    const cut = open ? shown : shown.slice(0, 12);
    return el("div", { class: "chips" },
      cut.map((h) => el("a", { class: "chip", href: siteURL(h), target: "_blank", rel: "noopener", title: title ? title(h) : `Open ${h}` }, bare(h))),
      shown.length > 12 && !q ? el("button", { class: "linkish more", onclick: () => { othersOpen.has(key) ? othersOpen.delete(key) : othersOpen.add(key); render(true); } },
        open ? "Show fewer" : `+${shown.length - 12} more`) : null);
  };
  const block = (key, title, count, text, hosts, tip) => hosts.some(hit) ? el("div", { class: "driver" },
    el("h3", {}, title, el("span", { class: "n" }, count)), text ? el("p", {}, text) : null, chips(key, hosts, tip)) : null;
  const blocks = [];
  if (idle.length) blocks.push(block("idle", "Idle", `${idle.length} site${idle.length === 1 ? "" : "s"}`, "Checked: nothing waiting, running or failed.", idle));
  const byWhy = new Map();
  const detail = new Map(unchecked.map((u) => [u.site, u.detail]));
  for (const u of unchecked) byWhy.set(u.why, [...(byWhy.get(u.why) || []), u.site]);
  if (unchecked.length) {
    const reasons = [...byWhy.entries()].sort((a, b) => b[1].length - a[1].length);
    if (reasons.some(([, hosts]) => hosts.some(hit))) blocks.push(el("div", { class: "driver" },
      el("h3", {}, "Not checked", el("span", { class: "n" }, `${unchecked.length} site${unchecked.length === 1 ? "" : "s"}`)),
      reasons.filter(([, hosts]) => hosts.some(hit)).map(([why, hosts]) => el("div", { class: "why-group" },
        el("p", {}, why.charAt(0).toUpperCase() + why.slice(1)),
        chips(`why:${why}`, hosts, (h) => detail.get(h) ? `${h}: ${detail.get(h)}` : `Open ${h}`)))));
  }
  const byDriver = new Map();
  for (const o of other) byDriver.set(o.driver, [...(byDriver.get(o.driver) || []), o.site]);
  for (const [driver, hosts] of [...byDriver.entries()].sort()) {
    const [title, text] = DRIVERS[driver] || [driver, `Jobs go to ${driver}, which laman can't read.`];
    blocks.push(block(`drv:${driver}`, title, `${hosts.length} site${hosts.length === 1 ? "" : "s"} · QUEUE_CONNECTION=${driver}`, text, hosts));
  }
  const shown = blocks.filter(Boolean);
  $("qother").replaceChildren(
    ...(queues.error ? [el("div", { class: "note err" }, queues.error)] : []),
    ...(shown.length ? [el("div", { class: "sect-head spaced" }, el("h2", {}, "Everything else")), el("div", { class: "panel" }, shown)] : []));
}

let qPerSite = new Map(); // site -> number of busy queues (names the queue when > 1)
function queueRow(q) {
  const id = qid(q);
  const open = openQueues.has(id);
  const stat = (n, label, bad) => el("span", { class: "stat" }, el("b", { class: n ? (bad ? "bad" : "") : "zero" }, String(n || 0)), el("span", {}, label));
  const waiting = clearing && clearing.id === id && Date.now() < clearing.until;
  const pending = q.waiting + q.delayed;
  const row = el("div", { class: "row" },
    el("div", { class: "who" },
      el("span", { class: "qsite" }, q.site ? el("a", { href: siteURL(q.site), target: "_blank", rel: "noopener" }, bare(q.site)) : qsite(q),
        qPerSite.get(qsite(q)) > 1 ? el("span", { class: "qn" }, ` · ${q.name}`) : null),
      el("span", { class: "qname" }, `${q.driver === "redis" ? "redis" : `database · ${q.conn}`} · queue ${q.name}`),
      q.noWorker && q.site ? el("a", { class: "noworker", href: siteHash(q.site, "workers"), title: `Switch on ${q.site}'s queue worker on its page` }, "No worker running →") : null),
    el("div", { class: "counts" }, stat(q.waiting, "waiting"), stat(q.delayed, "delayed"), stat(q.reserved, "running"), stat(q.failed, "failed", true)),
    el("div", { class: "acts" },
      el("button", { "aria-expanded": open ? "true" : "false", onclick: () => toggleQueue(q) }, open ? "Hide jobs" : "Show jobs"),
      q.driver === "redis" && q.key ? el("button", {
        class: waiting ? "confirm" : "", disabled: !pending,
        title: "Delete the waiting and delayed jobs (running ones finish)",
        onclick: () => {
          if (!waiting) {
            clearing = { id, until: Date.now() + 6000 };
            render(true);
            setTimeout(() => render(true), 6100);
            return;
          }
          clearing = null;
          act(async () => { await api("POST", "/api/queues/clear", { db: q.db, key: q.key }); await loadQueues(); });
        },
      }, waiting ? `Confirm: delete ${pending} job${pending === 1 ? "" : "s"}` : "Clear") : null));
  const out = el("div", { class: "queue" + (q.failed ? " has-failed" : "") }, row);
  if (open) {
    const jobs = queueJobs[id];
    const part = (title, data, when) => [
      el("h4", {}, title),
      !data ? el("div", { class: "none" }, "Loading…")
        : data.error ? el("div", { class: "none err" }, data.error)
        : !data.length ? el("div", { class: "none" }, "None")
        : data.map((j) => el("div", { class: "job-row" + (when === "failed" ? " failed" : "") },
          el("span", { class: "cls", title: `job ${j.id}` }, j.name),
          el("span", { class: "meta" }, j.attempts ? `attempt ${j.attempts}` : ""),
          el("span", { class: "meta" },
            when === "pushed" ? ago(j.pushed)
            : when === "due" ? `runs ${ago(j.due)}`
            : when === "failed" ? `failed ${ago(j.failedAt)}`
            : j.started ? `started ${ago(j.started)}`
            : j.due * 1000 > Date.now() ? `times out ${ago(j.due)}` : `timed out ${ago(j.due)}`),
          when === "failed" ? failActs(q, j) : null,
          when === "failed" && j.error ? el("span", { class: "trace" }, j.error) : null)),
    ];
    out.append(el("div", { class: "jobs" },
      q.failed ? part("Failed (newest first)", jobs?.failed, "failed") : null,
      q.failed && q.site ? failBar(q) : null,
      q.waiting || q.driver === "database" ? part("Next up", jobs?.waiting, "pushed") : null,
      q.delayed ? part("Delayed", jobs?.delayed, "due") : null,
      q.reserved ? part("Running", jobs?.reserved, "run") : null));
  }
  return out;
}

// Failed jobs: Retry puts a job back on its queue through the project's
// own `php artisan queue:retry`; Delete removes it from failed_jobs.
// Deleting more than one job asks for a second click.
let failBusy = {};       // key -> true while a request runs
let failAsk = null;      // {key, until}: "Delete all" waiting for its second click
const failKey = (q, what) => `${qid(q)}|${what}`;

function failActs(q, j) {
  if (!q.site) return null;
  const k = failKey(q, j.id);
  const busy = failBusy[k];
  return el("span", { class: "jacts" },
    el("button", { disabled: busy, title: "Put this job back on the queue (php artisan queue:retry)",
      onclick: () => failAction(q, "retry", [j.uuid || j.id], k) }, "Retry"),
    el("button", { disabled: busy, title: "Delete this failed job",
      onclick: () => failAction(q, "forget", [j.id], k) }, "Delete"));
}

function failBar(q) {
  const k = failKey(q, "*");
  const busy = failBusy[k];
  const n = q.failed;
  const asking = failAsk && failAsk.key === k && Date.now() < failAsk.until;
  const all = n === 1 ? "the failed job" : `all ${n} failed jobs`;
  return el("div", { class: "failbar" },
    el("button", { disabled: busy, title: `php artisan queue:retry --queue=${q.name}`,
      onclick: () => failAction(q, "retry", null, k) }, n === 1 ? "Retry" : `Retry all ${n}`),
    el("button", { class: asking ? "confirm" : "", disabled: busy,
      onclick: () => {
        if (!asking && n > 1) {
          failAsk = { key: k, until: Date.now() + 6000 };
          render(true);
          setTimeout(() => render(true), 6100);
          return;
        }
        failAsk = null;
        failAction(q, "forget", null, k);
      } }, asking ? `Confirm: delete ${n}` : n === 1 ? "Delete" : `Delete all ${n}`),
    busy ? el("span", { class: "fine" }, "Working…") : el("span", { class: "fine" }, `Retry sends ${all} back to queue ${q.name}; a worker has to be running to pick them up.`));
}

async function failAction(q, action, ids, key) {
  failBusy = { ...failBusy, [key]: true };
  render(true);
  try {
    const res = await api("POST", "/api/queues/failed", { site: q.site, queue: q.name, action, ids: ids || [], all: !ids });
    const n = ids ? ids.length : q.failed;
    const jobs = `${n} job${n === 1 ? "" : "s"}`;
    alertNote(action === "retry" ? `${bare(q.site)}: ${jobs} back on queue ${q.name}.`
      : `${bare(q.site)}: deleted ${res.Removed} failed job${res.Removed === 1 ? "" : "s"}.`, "note info");
  } catch (e) { alertNote(e.message); }
  const { [key]: _, ...rest } = failBusy;
  failBusy = rest;
  await loadQueues();
  render(true);
}

async function toggleQueue(q) {
  const id = qid(q);
  if (openQueues.has(id)) { openQueues.delete(id); render(true); return; }
  openQueues.add(id);
  render(true);
  await loadJobs(q);
  render(true);
}

$("qfind").addEventListener("input", () => render(true));
$("qfind").addEventListener("keydown", (e) => { if (e.key === "Escape") { e.target.value = ""; render(true); } });

setInterval(() => { if (!document.querySelector('[data-view="queues"]').hidden) loadQueues(); }, 3000);

// The address a site gets on the user's domain (the default name).
function shareAddress(host, as) {
  const label = as || host.replace(/\.[^.]+$/, "");
  return `${(shareCfg?.pattern || "{site}").replace("{site}", label)}.${status.shareDomain}`;
}

// The "▾" panel on a site row: share under another name, or on a random link.
function shareOptions(s) {
  const input = el("input", { type: "text", class: "asname", placeholder: s.host.replace(/\.[^.]+$/, ""),
    "aria-label": `Address name for ${s.host}`, maxlength: "63", spellcheck: "false", autocomplete: "off" });
  const preview = el("span", { class: "mono preview" }, shareAddress(s.host));
  input.oninput = () => { input.value = input.value.toLowerCase(); preview.textContent = shareAddress(s.host, input.value.trim()); };
  input.onkeydown = (e) => { if (e.key === "Enter") go(); };
  const go = () => { shareOpts = ""; shareSite(s.host, { as: input.value.trim() }); };
  return el("div", { class: "shared opts" },
    el("label", { class: "aslabel" }, "Share as ", input),
    preview,
    el("span", { class: "acts" },
      el("button", { class: "primary", onclick: go }, "Share"),
      el("button", { onclick: () => { shareOpts = ""; shareSite(s.host, { quick: true }); } }, "Random link instead"),
      el("button", { class: "linkish", onclick: () => { shareOpts = ""; render(true); } }, "Cancel")));
}

// Services → Sharing: connect `laman share` to the user's own domain.
let shareCfg = null;     // GET /api/share/setup
let shareEditing = false; // the connect form is open while already connected
let shareTyped = "";      // the domain last submitted, kept if setup fails

async function loadShareSetup() {
  try { shareCfg = await api("GET", "/api/share/setup"); } catch { return; }
  render();
}

function renderSharing() {
  const c = shareCfg;
  const sharing = $("sharing");
  const box = { replaceChildren: (...kids) => sharing.replaceChildren(...kids.filter(Boolean)) };
  if (c.running) {
    box.replaceChildren(
      el("p", { class: "step" }, el("span", { class: "spin", "aria-hidden": "true" }), c.step || "Working…"),
      c.loginUrl ? el("p", {}, "Cloudflare's sign-in should have opened in your browser. Approve it there and choose ",
        el("b", {}, c.domain || "your domain"), ". If nothing opened, ",
        el("a", { href: c.loginUrl, target: "_blank", rel: "noopener" }, "open the sign-in page ↗"), ".") : null,
      el("div", { class: "row-acts" }, el("button", { onclick: () => act(async () => { await api("POST", "/api/share/setup/cancel"); await loadShareSetup(); }) }, "Cancel")));
    return;
  }
  const err = c.error ? el("p", { class: "err" }, c.error) : null;
  if (c.connected && !shareEditing) {
    box.replaceChildren(
      el("p", {}, "Shared sites get fixed addresses on ", el("b", {}, c.domain), ", like ",
        el("span", { class: "mono" }, `https://${status.shareDomain ? shareAddress(status.sites.find((x) => !x.app)?.host || "blog.test") : c.example}`), ". The Share button on each site uses it; its ▾ menu can share under another name or on a random link."),
      err,
      el("div", { class: "row-acts" },
        el("button", { onclick: () => { shareEditing = true; render(true); } }, "Change"),
        el("button", { class: "linkish", onclick: () => act(async () => { shareEditing = false; shareCfg = await api("POST", "/api/share/setup/off"); }) }, "Use random links instead")));
    return;
  }
  const domain = el("input", { type: "text", id: "sharedomain", placeholder: "example.com", value: shareTyped || c.domain || "",
    "aria-label": "Your domain", spellcheck: "false", autocomplete: "off" });
  // One of the user's own sites makes the example concrete.
  const sample = (status.sites.find((x) => !x.app)?.host || "blog.test").replace(/\.[^.]+$/, "");
  const dev = el("input", { type: "checkbox", checked: c.pattern === "{site}-dev" });
  const preview = el("span", { class: "mono" });
  const sync = () => {
    const d = domain.value.trim().toLowerCase() || "example.com";
    preview.textContent = `https://${sample}${dev.checked ? "-dev" : ""}.${d}`;
  };
  domain.oninput = sync;
  dev.onchange = sync;
  sync();
  const connect = () => {
    const d = domain.value.trim().toLowerCase();
    if (!d) { domain.focus(); return; }
    shareEditing = false;
    shareTyped = d;
    act(async () => { shareCfg = await api("POST", "/api/share/setup", { domain: d, pattern: dev.checked ? "{site}-dev" : "{site}" }); });
  };
  domain.onkeydown = (e) => { if (e.key === "Enter") connect(); };
  box.replaceChildren(
    el("p", {}, c.connected ? "Switch to another domain, or change how addresses are named." :
      "Shares get random trycloudflare.com links that change each time. With your own domain they get fixed addresses, handy for webhooks and links you send to clients. The domain's DNS must be on Cloudflare; the free plan is enough."),
    el("div", { class: "form" },
      el("label", {}, el("span", {}, "Your domain"), domain)),
    el("p", { class: "example" }, `Each site gets its own address. ${sample}.test would be shared at `, preview),
    el("label", { class: "check" }, dev,
      el("span", {}, "Add ", el("span", { class: "mono" }, "-dev"), " to every address, to keep them apart from subdomains you already use on this domain")),
    el("div", { class: "row-acts" },
      el("button", { class: "primary", onclick: connect }, "Connect to Cloudflare"),
      c.connected ? el("button", { class: "linkish", onclick: () => { shareEditing = false; render(true); } }, "Cancel") : null),
    el("p", { class: "fine" }, "Your browser opens Cloudflare's sign-in: approve it there and choose the domain. laman never sees your password, and keeps this sign-in apart from any cloudflared setup of your own."),
    err);
}

setInterval(() => {
  if (!document.querySelector('[data-view="services"]').hidden || shareCfg?.running) loadShareSetup();
}, 2000);

// Project folders: every folder inside one becomes a site. Removing only
// stops serving it, but asks twice since its sites disappear.
let unfolding = null;   // folder waiting for its second "Remove" click: {path, until}
let picking = false;    // Windows' folder picker is open
let naming = "";        // folder whose name prefix is being edited

const normDir = (p) => (p || "").replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
const slug = (v) => v.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");

// New project: a form above the sites list that runs `laman new` as the
// background job. It is static markup, so polling redraws leave it alone;
// its choices live in newForm and are copied onto the markup, and the
// selects are filled in when it opens and when the starter changes.
const LARAVEL = /^laravel$/;                // the PHP Laravel starter, with the installer's choices
const GORUST = /^laravel-(go|rust)$/;       // Laravel for Go / Rust: PostgreSQL only, no PHP
const NEW_KITS = ["react", "vue", "svelte", "livewire"];
const NEW_USING = /^[a-z0-9][a-z0-9_.-]*\/[a-z0-9][a-z0-9_.-]*$/; // a community kit's vendor/package
// The choices and the values each may take; the first is the default.
const NEW_CHOICES = {
  starter: ["laravel", "wordpress", "php", "vite", "laravel-go", "laravel-rust"],
  kit: ["", ...NEW_KITS, "community"],
  auth: ["laravel", "workos", "none"],
  teams: [false, true],
  livewireClass: [false, true],
  tests: ["pest", "phpunit"],
  boost: ["yes", "no"],
};
const newDefaults = () => Object.fromEntries(Object.entries(NEW_CHOICES).map(([k, v]) => [k, v[0]]));
const newForm = { ...newDefaults(), using: "" };
// The last choices, saved on Create; anything no longer valid falls back to the default.
function newRestore() {
  let saved = {};
  try { saved = JSON.parse(localStorage.getItem("laman.newproj") || "{}") || {}; } catch { /* bad JSON or private window */ }
  Object.assign(newForm, newDefaults(), { using: "" });
  for (const [k, vals] of Object.entries(NEW_CHOICES)) if (vals.includes(saved[k])) newForm[k] = saved[k];
  if (typeof saved.using === "string" && NEW_USING.test(saved.using)) newForm.using = saved.using;
}
function newSave() {
  const { starter, kit, auth, teams, livewireClass, using, tests, boost } = newForm;
  try { localStorage.setItem("laman.newproj", JSON.stringify({ starter, kit, auth, teams, livewireClass, using, tests, boost })); } catch { /* private window */ }
}
// A segment's data-v is a string; teams and livewireClass are booleans.
const newSegVal = (k, v) => (typeof NEW_CHOICES[k][0] === "boolean" ? v === "yes" : v);
const newSegStr = (k) => (typeof newForm[k] === "boolean" ? (newForm[k] ? "yes" : "no") : newForm[k]);
// Copies newForm onto the list, the segments and the Laravel rows' visibility.
function newSync() {
  const mark = (group, v) => {
    for (const b of group.querySelectorAll('[role="radio"]')) {
      const on = b.dataset.v === v;
      b.setAttribute("aria-checked", String(on));
      b.tabIndex = on ? 0 : -1;
    }
  };
  mark($("nlist"), newForm.starter);
  for (const g of $("newproj").querySelectorAll(".nseg")) mark(g, newSegStr(g.dataset.k));
  if ($("nusing").value !== newForm.using) $("nusing").value = newForm.using;
  const lar = LARAVEL.test(newForm.starter), kitted = NEW_KITS.includes(newForm.kit);
  for (const id of ["nkitf", "ntestsf", "nboostf"]) $(id).hidden = !lar;
  $("nauthf").hidden = !lar || !kitted;
  $("nteamsf").hidden = !lar || !kitted || newForm.auth === "none";
  $("nlwf").hidden = !lar || newForm.kit !== "livewire";
  $("nusingf").hidden = !lar || newForm.kit !== "community";
}
// The request's Laravel fields: only what the visible rows show.
function newLaravelFields() {
  const f = { kit: "", auth: "", teams: false, livewireClass: false, using: "", tests: "", boost: "" };
  if (!LARAVEL.test(newForm.starter)) return f;
  f.kit = NEW_KITS.includes(newForm.kit) ? newForm.kit : "";
  f.tests = newForm.tests;
  f.boost = newForm.boost;
  if (!$("nauthf").hidden) f.auth = newForm.auth;
  if (!$("nteamsf").hidden) f.teams = newForm.teams;
  if (!$("nlwf").hidden) f.livewireClass = newForm.livewireClass;
  if (!$("nusingf").hidden) f.using = newForm.using;
  return f;
}
let newTool = null;      // /api/toolchain: {go, rust} facts, for the Go and Rust starters
let newToolErr = false;  // /api/toolchain failed
let newToolBusy = false; // the install button was clicked on this form
const newToolFact = () => (GORUST.test(newForm.starter) && newTool ? newTool[newForm.starter.slice(8)] : null);
// Create is off while a job runs, and for a Go or Rust starter until its toolchain is OK.
function newCreateState() {
  const tf = newToolFact();
  $("ncreate").disabled = !!vers?.job?.running || (GORUST.test(newForm.starter) && !(tf && tf.ok));
}
async function loadNewTool() {
  try { newTool = await api("GET", "/api/toolchain"); newToolErr = false; } catch { newTool = null; newToolErr = true; }
  drawNewTool();
}
// The line under the form for Go and Rust starters: the database they use, and the toolchain.
function drawNewTool() {
  const box = $("ntool"), starter = newForm.starter;
  box.hidden = !GORUST.test(starter);
  newCreateState();
  if (box.hidden) return;
  const t = newToolFact(), busy = !!vers?.job?.running;
  const name = starter === "laravel-go" ? "Go" : "Rust";
  const kids = [el("span", {}, "Database: PostgreSQL. ")];
  if (newToolErr) kids.push(el("span", { class: "wk-env warn" }, `Could not check ${name}; try again.`,
    el("button", { type: "button", class: "inline", onclick: () => { newToolErr = false; loadNewTool(); } }, "Retry")));
  if (t && !t.ok) {
    kids.push(el("span", { class: "wk-env warn" },
      t.missing === "build-tools" ? "Laravel for Rust needs the Visual Studio Build Tools (C++)."
        : t.version ? `Laravel for ${name} needs ${name} ${t.need} or newer.` : `${name} isn't installed. Laravel for ${name} needs ${name} ${t.need} or newer.`,
      el("button", { type: "button", class: "inline", disabled: busy, onclick: () => {
        newToolBusy = true;
        act(() => api("POST", "/api/toolchain/install", { name: name.toLowerCase() }).then((j) => { vers.job = j; }));
      } }, t.missing === "build-tools" ? "Install Build Tools" : `Install ${name}`)));
  }
  box.replaceChildren(...kids);
}
let newName = "";      // the project being created, until its job ends
const serverReady = (kind) => {
  const v = vers?.versions.find((x) => x.kind === kind);
  return !!(v && v.installed?.length && v.enabled);
};
function newOptions() {
  newSync();
  const starter = newForm.starter;
  const gr = GORUST.test(starter);
  if (gr) { newTool = null; newToolErr = false; loadNewTool(); } else drawNewTool();
  newCreateState(); // right away, not on the next poll
  const fill = (sel, opts, keep) => {
    const was = keep ? sel.value : "";
    sel.replaceChildren(...opts.map(([value, text, off]) => el("option", { value, disabled: !!off }, text)));
    const ok = opts.find(([v, , off]) => v === was && !off) || opts.find(([, , off]) => !off);
    if (ok) sel.value = ok[0];
  };
  // Database: what the starter can use, from what is installed and on.
  const dbs = [];
  if (LARAVEL.test(starter) || starter === "wordpress") {
    dbs.push(["mariadb", serverReady("mariadb") ? "MariaDB" : "MariaDB (not installed or off)", !serverReady("mariadb")]);
    if (LARAVEL.test(starter)) {
      dbs.push(["postgres", serverReady("postgres") ? "PostgreSQL" : "PostgreSQL (not installed or off)", !serverReady("postgres")]);
      dbs.push(["sqlite", "SQLite (a file in the project)"]);
    }
  }
  $("ndbf").hidden = dbs.length === 0 || gr;
  fill($("ndb"), dbs, true);
  // PHP: the default, or pin the project to another installed version.
  const php = vers?.versions.find((v) => v.kind === "php");
  const def = short(status.php || php?.active || "");
  const lines = [...new Set((php?.installed || []).map((v) => short(v).split(".").slice(0, 2).join(".")))].reverse();
  const old = (v) => LARAVEL.test(starter) && newer("8.3", v);
  $("nphpf").hidden = starter === "vite" || gr || lines.length < 2;
  fill($("nphp"), [["", `${def.split(".").slice(0, 2).join(".")} (default)`],
    ...lines.filter((l) => !def.startsWith(l + ".")).map((l) => [l, old(l) ? `${l} (Laravel needs 8.3+)` : l, old(l)])], true);
  // Folder: only when there is more than one project folder.
  const folders = status.folders || [{ dir: status.sitesDir }];
  $("nfolderf").hidden = folders.length < 2;
  fill($("nfolder"), folders.map((f, i) => [i === 0 ? "" : f.dir, tidy(f.dir)]), true);
  newAddress();
}
function newAddress() {
  const box = $("nname"), line = $("naddr");
  const raw = box.value.trim();
  const name = slug(raw);
  const folders = status.folders || [{ dir: status.sitesDir }];
  const folder = folders.find((f) => normDir(f.dir) === normDir($("nfolder").value)) || folders[0];
  const host = `${folder.prefix ? folder.prefix + "-" : ""}${name}.${apps?.tld || "test"}`;
  line.className = "naddr";
  box.removeAttribute("aria-invalid");
  if (!raw) { line.textContent = "Lowercase letters, digits and dashes; it becomes the folder and the address."; return; }
  if (raw !== name) {
    box.setAttribute("aria-invalid", "true");
    line.className = "naddr err";
    line.replaceChildren(name ? `Use lowercase letters, digits and dashes, e.g. ` : "Use lowercase letters, digits and dashes.", name ? el("span", { class: "mono" }, name) : "");
    return;
  }
  const taken = status.sites.some((s) => s.host === host);
  if (taken) {
    box.setAttribute("aria-invalid", "true");
    line.className = "naddr err";
    line.replaceChildren(el("span", { class: "mono" }, host), " is already a site.");
    return;
  }
  const s = newForm.starter;
  const slow = GORUST.test(s) ? ". The first build takes a few minutes."
    : LARAVEL.test(s) ? ". The Laravel installer, Composer and npm take a minute or two."
    : s === "vite" ? ". npm takes a minute or two." : ".";
  line.replaceChildren("Creates ", el("span", { class: "mono" }, `${tidy(folder.dir)}\\${name}`), " at ",
    el("span", { class: "mono" }, siteURL(host).replace(/\/$/, "")), slow);
}
// The community package: vendor/package, said under the field.
function newUsingCheck() {
  const box = $("nusing"), bad = !$("nusingf").hidden && !NEW_USING.test(newForm.using);
  if (bad) box.setAttribute("aria-invalid", "true"); else box.removeAttribute("aria-invalid");
  $("nusinge").textContent = !bad ? "" : newForm.using ? "Use vendor/package, in lowercase, e.g. acme/starter-kit." : "Type the kit's Composer package, e.g. acme/starter-kit.";
  return !bad;
}
function openNew(on) {
  $("newproj").hidden = !on;
  $("newbtn").setAttribute("aria-expanded", String(on));
  if (on) {
    newRestore();
    $("nusing").removeAttribute("aria-invalid");
    $("nusinge").textContent = "";
    newOptions();
    $("nname").focus();
  } else $("newbtn").focus();
}
$("newbtn").addEventListener("click", () => openNew($("newproj").hidden));
$("ncancel").addEventListener("click", () => openNew(false));
// A radio in the starter list or a segment: pick it.
function newPick(b) {
  const g = b.closest('[role="radiogroup"]');
  if (g === $("nlist")) {
    if (newForm.starter === b.dataset.v) return;
    newForm.starter = b.dataset.v;
    newOptions();
    return;
  }
  newForm[g.dataset.k] = newSegVal(g.dataset.k, b.dataset.v);
  newSync();
}
$("newproj").addEventListener("click", (e) => {
  const b = e.target.closest('[role="radio"]');
  if (b && !newName) { newPick(b); b.focus(); }
});
$("newproj").addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !newName) { openNew(false); return; }
  // Arrow keys move and select within the starter list (Up and Down) or a segment
  // (all four); Home and End go to the ends. Only the selected radio is a tab stop.
  const b = e.target.closest?.('[role="radio"]');
  if (!b || e.altKey || e.ctrlKey || e.metaKey) return;
  if (/^(Arrow(Up|Down|Left|Right)|Home|End)$/.test(e.key)) e.preventDefault(); // no page scroll, even while a job runs
  if (newName) return;
  const g = b.closest('[role="radiogroup"]'), list = g === $("nlist");
  const back = ["ArrowUp", ...(list ? [] : ["ArrowLeft"])], fwd = ["ArrowDown", ...(list ? [] : ["ArrowRight"])];
  const all = [...g.querySelectorAll('[role="radio"]')], i = all.indexOf(b);
  let j = -1;
  if (back.includes(e.key)) j = (i - 1 + all.length) % all.length;
  else if (fwd.includes(e.key)) j = (i + 1) % all.length;
  else if (e.key === "Home") j = 0;
  else if (e.key === "End") j = all.length - 1;
  if (j < 0) return;
  newPick(all[j]);
  all[j].focus();
});
$("nfolder").addEventListener("change", newAddress);
$("nname").addEventListener("input", newAddress);
$("nusing").addEventListener("input", () => {
  newForm.using = $("nusing").value.trim();
  if ($("nusing").hasAttribute("aria-invalid")) newUsingCheck();
});
$("newproj").addEventListener("submit", (e) => {
  e.preventDefault();
  const name = $("nname").value.trim();
  if (!name || slug(name) !== name || $("nname").getAttribute("aria-invalid")) { newAddress(); $("nname").focus(); return; }
  if (!newUsingCheck()) { $("nusing").focus(); return; }
  newName = name;
  newSave();
  act(async () => {
    try {
      vers.job = await api("POST", "/api/new", { name, starter: newForm.starter,
        db: $("ndbf").hidden ? "" : $("ndb").value, php: $("nphpf").hidden ? "" : $("nphp").value, folder: $("nfolder").value,
        ...newLaravelFields() });
    } catch (err) { newName = ""; throw err; }
  });
});
// Each poll: show the job's progress; when it ends, say so and reset.
function drawNew() {
  if (!vers) return;
  const job = vers.job;
  const mine = newName && (job.running || job.error || job.message);
  newCreateState();
  // A job started or ended: the toolchain line redraws (its button) or reads the toolchain again.
  const wasBusy = $("ntool").dataset.busy === "1";
  $("ntool").dataset.busy = job.running ? "1" : "";
  if (wasBusy !== !!job.running && !$("ntool").hidden) { if (job.running) drawNewTool(); else loadNewTool(); }
  $("nname").readOnly = !!(newName && job.running);
  if (!mine) {
    // A toolchain install started from this form shows its progress and any error.
    if (newToolBusy && !job.running && !job.error) newToolBusy = false;
    $("newjob").className = "job" + (newToolBusy && job.error ? " err" : "");
    $("newjob").textContent = job.running ? (newToolBusy ? job.message || "Installing…" : "Another install is running…") : newToolBusy ? job.error : "";
    return;
  }
  if (job.running) { $("newjob").className = "job"; $("newjob").textContent = `Creating ${newName}…`; return; }
  const name = newName;
  newName = "";
  if (job.error) { $("newjob").className = "job err"; $("newjob").textContent = job.error; return; }
  $("newjob").textContent = "";
  const site = status.sites.find((s) => s.path && /[\/]/.test(s.path) && s.path.split(/[\/]/).pop() === name && !s.app);
  alertNote(site ? `Created ${name} at ${siteURL(site.host)}` : `Created ${name}`, "note info");
  $("nname").value = "";
  openNew(false);
  if (site) { flashSite = site.name; render(true); setTimeout(() => { flashSite = ""; render(true); }, 6000); }
}

function renderFolders() {
  const folders = status.folders || (status.sitesDirs || [status.sitesDir]).map((dir) => ({ dir }));
  const dirs = folders.map((f) => f.dir);
  const count = (dir) => status.sites.filter((s) => !s.app && s.folder && normDir(s.folder) === normDir(dir)).length;
  const rows = folders.map(({ dir, prefix }, i) => {
    const n = count(dir);
    const waiting = unfolding && unfolding.path === dir && Date.now() < unfolding.until;
    const example = status.sites.find((s) => !s.app && s.folder && normDir(s.folder) === normDir(dir));
    const base = example ? (prefix ? example.name.slice(prefix.length + 1) : example.name) : "<folder>";
    let names;
    if (naming === dir) {
      const box = el("input", { type: "text", class: "fadd fprefix", value: prefix || slug(dir.split(/[\\/]/).filter(Boolean).pop() || ""),
        "aria-label": `Name prefix for sites in ${dir}`, spellcheck: "false", autocomplete: "off", maxlength: "40" });
      const preview = el("span", { class: "mono" });
      const show = () => { const p = slug(box.value); preview.textContent = `${p ? p + "-" : ""}${base}.test`; };
      const save = () => { naming = ""; box.blur(); act(() => api("POST", "/api/folders/prefix", { path: dir, prefix: box.value })); };
      box.oninput = show;
      box.onkeydown = (e) => { if (e.key === "Enter") save(); if (e.key === "Escape") { naming = ""; box.blur(); render(true); } };
      show();
      setTimeout(() => { box.focus(); box.select(); });
      names = el("div", { class: "fnames editing" },
        el("label", {}, "Put in front of every name: ", box), el("span", { class: "why" }, "e.g. ", preview),
        el("button", { onclick: save }, "Save"),
        el("button", { class: "linkish", onclick: () => { naming = ""; render(true); } }, "Cancel"));
    } else {
      names = el("div", { class: "fnames" },
        "Sites are named ", el("span", { class: "mono" }, `${prefix ? prefix + "-" : ""}${base}.test`),
        el("button", { class: "linkish", onclick: () => { naming = dir; render(true); } }, prefix ? "Change" : "Add a prefix"),
        prefix ? el("button", { class: "linkish", onclick: () => act(() => api("POST", "/api/folders/prefix", { path: dir, prefix: "" })) }, `Use ${base}.test`) : null);
    }
    return el("div", { class: "folder" },
      el("div", { class: "fpath" },
        el("span", { class: "mono", title: dir }, tidy(dir)),
        i === 0 ? el("span", { class: "tag" }, "main") : null),
      el("span", { class: "fcount" }, `${n} site${n === 1 ? "" : "s"}`),
      el("span", { class: "facts" },
        el("button", { class: "linkish", onclick: () => act(() => api("POST", "/api/folders/open", { path: dir })) }, "Open"),
        dirs.length > 1 ? el("button", {
          class: waiting ? "confirm" : "linkish",
          onclick: () => {
            if (!waiting) {
              unfolding = { path: dir, until: Date.now() + 6000 };
              render(true);
              setTimeout(() => render(true), 6100);
              return;
            }
            unfolding = null;
            act(() => api("POST", "/api/folders/remove", { path: dir }));
          },
        }, waiting ? `Confirm: stop serving ${n} site${n === 1 ? "" : "s"}` : "Remove") : null),
      names);
  });
  const typed = el("input", { type: "text", class: "fadd", placeholder: "or paste a folder path, e.g. C:\\laragon\\www",
    "aria-label": "Folder path to add", spellcheck: "false", autocomplete: "off" });
  const addTyped = () => {
    const path = typed.value.trim().replace(/^"(.*)"$/, "$1");
    if (!path) { typed.focus(); return; }
    act(() => api("POST", "/api/folders/add", { path }));
  };
  typed.onkeydown = (e) => { if (e.key === "Enter") addTyped(); };
  $("folders").replaceChildren(...rows,
    el("div", { class: "folder add" },
      el("button", { disabled: picking, onclick: pickFolder }, picking ? "Choose a folder in the window that opened…" : "Add folder…"),
      typed,
      el("button", { class: "linkish", onclick: addTyped }, "Add")));
}

async function pickFolder() {
  picking = true;
  render(true);
  try {
    const { Path } = await api("POST", "/api/folders/pick");
    if (Path) await api("POST", "/api/folders/add", { path: Path });
  } catch (e) { alertNote(e.message); }
  picking = false;
  drawn = {};
  refresh();
}

// Code editor: the one the </> button on each site opens.
let editors = null; // GET /api/editors: {found: [{id, name}], choice}
async function loadEditors() {
  try { editors = await api("GET", "/api/editors"); } catch { return; }
  render();
}

function renderEditors() {
  const box = $("editorpick");
  if (!editors.found.length) {
    box.replaceChildren(el("p", { class: "muted" }, "No code editor found. laman looks for VS Code, Cursor, Windsurf, Zed, PhpStorm and Sublime Text; install one and it shows up here within a minute."));
    return;
  }
  const first = editors.found[0].name;
  const sel = el("select", { "aria-label": "Code editor",
    onchange: (e) => { const id = e.target.value; e.target.blur(); act(async () => { await api("POST", "/api/editor", { id }); await loadEditors(); }); } },
    el("option", { value: "", selected: !editors.choice }, `Automatic (${first})`),
    editors.found.map((x) => el("option", { value: x.id, selected: editors.choice === x.id }, x.name)));
  box.replaceChildren(el("div", { class: "editor-pick" },
    el("label", {}, "Open projects in", sel),
    el("span", { class: "fine", style: "margin:0" }, "Also ", el("code", {}, "laman editor <name>"), " in a terminal.")));
}

// Import from Laragon (#import): what the import would do, the databases to
// copy, then the run (`laman import laragon` as the background job, like New
// project) with its progress, and what it did. The plan is only read here;
// the command works it out again when it runs.
const imp = {
  from: "",           // folder typed under "Laragon is somewhere else" ("" = C:\laragon)
  plan: null,         // GET /api/import/laragon
  error: "",          // why the plan could not be read
  loading: false,
  loadedAt: 0,
  picked: new Set(),  // databases to copy
  phase: "plan",      // plan, running or done
  startedAt: 0,
  sentDBs: [],        // the databases the run was asked to copy
  lines: [],          // the run's progress: the last lines of its log
  result: null,       // what the run did; null when it stopped before changing anything
  jobError: "",       // the run's last line when it failed
  retryDBs: [],       // databases waiting for Laragon's MySQL password
  triedPassword: false,
};
let focusDone = false; // move focus to the summary once it is drawn
const IMPORT_TITLE = /^Importing from Laragon/;
const tldOf = () => apps?.tld || "test";
const phpLine = (v) => short(v).split(".").slice(0, 2).join(".");
const plural = (n, one, many = one + "s") => `${n} ${n === 1 ? one : many}`;
const joinAnd = (parts) => parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`;
function fmtSize(b) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (b >= 1024 && i < units.length - 1) { b /= 1024; i++; }
  return `${i && b < 10 ? b.toFixed(1) : Math.round(b)} ${units[i]}`;
}
const importNeedsPassword = () => !!imp.result?.needsPassword || /asked for a password/i.test(imp.jobError);

function openImport() {
  if (imp.phase === "plan") loadImportPlan();
}

async function loadImportPlan() {
  if (imp.loading) return;
  imp.loading = true;
  imp.loadedAt = Date.now();
  const from = imp.from;
  let plan = null, error = "";
  try { plan = await api("GET", "/api/import/laragon" + (from ? `?from=${encodeURIComponent(from)}` : "")); } catch (e) { error = e.message; }
  imp.loading = false;
  if (from !== imp.from) { loadImportPlan(); return; } // the folder changed meanwhile
  const prev = imp.plan;
  imp.plan = plan;
  imp.error = error;
  if (plan) {
    // Tick what is new and not a copy, once; later polls keep the user's choice.
    const fresh = !prev || prev.root !== plan.root || prev.mariadbOff !== plan.mariadbOff;
    const can = new Set(plan.mariadbOff ? [] : plan.dbs.filter((d) => !d.exists).map((d) => d.name));
    imp.picked = fresh ? new Set(plan.dbs.filter((d) => can.has(d.name) && !d.copy).map((d) => d.name))
      : new Set([...imp.picked].filter((n) => can.has(n)));
  }
  render();
}

async function loadImportLog() {
  let log;
  try { log = await api("GET", "/api/import/laragon/log"); } catch { return; }
  if (imp.phase !== "running") return;
  imp.lines = log.lines || [];
  // The job's state comes with each refresh; one sent before the POST may
  // still say "not running", hence the wait before believing it.
  const job = vers?.job || {};
  const age = Date.now() - imp.startedAt;
  if (!job.running && age > 2500 && (log.result || job.error || age > 6000)) {
    imp.phase = "done";
    imp.result = log.result;
    imp.jobError = job.error || "";
    imp.retryDBs = !importNeedsPassword() ? []
      : log.result ? Object.keys(log.result.failed || {}).filter((k) => k.startsWith("db:")).map((k) => k.slice(3)) : imp.sentDBs;
    focusDone = true;
    drawn = {};
    refresh(); // the new sites, and the Home note goes
  }
  render();
}

async function runImport(dbs, password) {
  const was = { phase: imp.phase, lines: imp.lines };
  lastAct = Date.now();
  Object.assign(imp, { phase: "running", startedAt: Date.now(), sentDBs: dbs, lines: [] });
  render();
  $("implog").focus({ preventScroll: true });
  try {
    const job = await api("POST", "/api/import/laragon", { from: imp.from, dbs, password: password || "" });
    if (vers) vers.job = job;
  } catch (e) {
    Object.assign(imp, was); // back to the plan, or to the summary
    alertNote(e.message);
    if (imp.phase === "plan") { loadImportPlan(); $("impgo").focus({ preventScroll: true }); }
  }
  render();
}

// The password form outlives redraws, so what is typed stays.
const pwInput = el("input", { type: "password", id: "imppw", autocomplete: "off", spellcheck: "false" });
const pwHint = el("span");
const pwForm = el("form", { class: "imppass", novalidate: true, onsubmit: (e) => {
  e.preventDefault();
  const pw = pwInput.value;
  if (!pw) { pwInput.focus(); return; }
  pwInput.value = "";
  imp.triedPassword = true;
  runImport(imp.retryDBs, pw);
} },
  el("label", {}, pwHint, pwInput),
  el("button", { type: "submit", class: "primary" }, "Try again"));

$("impelse").addEventListener("click", () => {
  const form = $("impfromform");
  form.hidden = !form.hidden;
  $("impelse").setAttribute("aria-expanded", String(!form.hidden));
  if (!form.hidden) $("impfromdir").focus();
});
$("impfromform").addEventListener("submit", (e) => {
  e.preventDefault();
  const dir = $("impfromdir").value.trim().replace(/^"(.*)"$/, "$1");
  if (!dir) { $("impfromdir").focus(); return; }
  imp.from = dir;
  imp.plan = null;
  render(true);
  loadImportPlan();
});
$("impfromdef").addEventListener("click", () => {
  imp.from = "";
  imp.plan = null;
  $("impfromdir").value = "";
  $("impfromform").hidden = true;
  $("impelse").setAttribute("aria-expanded", "false");
  $("impelse").focus();
  render(true);
  loadImportPlan();
});
$("impgo").addEventListener("click", () => runImport([...imp.picked]));

// Plan: re-read every 3 seconds while Laragon runs. Run: progress every second.
setInterval(() => {
  if (currentView() !== "import" || document.body.classList.contains("down")) return;
  if (imp.phase === "running") loadImportLog();
  else if (imp.phase === "plan" && imp.plan?.blocked.length && Date.now() - imp.loadedAt >= 2900) loadImportPlan();
}, 1000);

function drawImport() {
  const job = vers?.job || {};
  // A run started in another tab, or before a reload, shows here too.
  if (imp.phase === "plan" && job.running && IMPORT_TITLE.test(job.message || "")) {
    Object.assign(imp, { phase: "running", startedAt: Date.now() - 10000, lines: [] });
  }
  if (currentView() !== "import") return;
  const pre = $("implog");
  const text = imp.lines.join("\n") || "Starting…";
  if (pre.textContent !== text) {
    const atEnd = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 8;
    pre.textContent = text;
    if (atEnd) pre.scrollTop = pre.scrollHeight;
  }
  const phpNow = imp.phase === "done" ? (imp.result?.php || []).map((e) => {
    const s = status.sites.find((x) => x.name === e.site);
    return [e.site, s?.php, s?.phpFit];
  }) : null;
  if (document.activeElement === pwInput) return; // a redraw would take the focus away
  if (!changed("import", [imp.plan, imp.error, imp.loading && !imp.plan, imp.from, [...imp.picked], imp.phase, imp.result, imp.jobError,
    imp.retryDBs, imp.triedPassword, job.running, phpNow, tldOf()])) return;
  renderImport(job);
  if (focusDone) {
    focusDone = false;
    const a = document.activeElement;
    if (!a || a === document.body || a === pre || !a.isConnected) $("impdonetitle")?.focus({ preventScroll: true });
  }
}

const impRow = (main, side, sub, cls = "") => el("div", { class: "improw " + cls },
  el("span", { class: "main" }, main), side == null ? el("span") : el("span", { class: "side" }, side),
  sub ? el("span", { class: "sub" }, sub) : null);
const impGroup = (title, why, rows, after) => rows.length
  ? el("div", { class: "impgrp" }, el("h3", {}, title), why ? el("p", { class: "why" }, why) : null, rows, after ? el("p", { class: "after" }, after) : null)
  : null;
const impTag = (text, title) => el("span", { class: "tag", title }, text);
const APP_URL_LINE = "Update APP_URL and any OAuth callback that uses the old address.";

function renderImport(job) {
  const p = imp.plan;
  const phase = imp.phase;
  const tld = tldOf();

  $("impfrom").hidden = phase !== "plan";
  $("impwhere").replaceChildren(...(p ? ["Laragon at ", el("span", { class: "mono" }, p.root)] : []));
  $("impfromdef").hidden = !imp.from;
  if (imp.error && $("impfromform").hidden) {
    $("impfromform").hidden = false;
    $("impelse").setAttribute("aria-expanded", "true");
  }

  // Laragon running (or not found) comes first.
  const notes = [];
  if (phase === "plan" && imp.error) notes.push(el("div", { class: "note err" }, el("span", {}, imp.error)));
  if (phase === "plan" && p?.blocked.length) {
    notes.push(el("div", { class: "note" }, el("span", {},
      `Quit Laragon (or click Stop All) first — still running: ${p.blocked.join(", ")}. If Laragon starts its servers by itself, turn off its Start All automatically setting.`)));
  }
  $("impblock").replaceChildren(...notes);

  $("impdone").replaceChildren(...(phase === "done" ? [importSummary(tld)] : []));
  $("impplan").replaceChildren(...(phase === "plan" ? importPlan(p, tld) : phase === "done" ? [importPHP(imp.result?.php || [], true)].filter(Boolean) : []));

  // The run panel: Import and what it does; then the progress.
  const blocked = !!p?.blocked.length;
  const otherJob = job.running && phase === "plan";
  $("imprun").hidden = phase === "plan" && !p;
  $("impacts").hidden = phase !== "plan";
  $("impgo").disabled = blocked || otherJob;
  $("impwhat").textContent = !p ? "" : blocked ? "Quit Laragon first." : otherJob ? "Another install is running…" : importWhat(p);
  const jobLine = $("impjob");
  jobLine.className = phase === "running" ? "step" : "job";
  jobLine.replaceChildren(...(phase === "running"
    ? [el("span", { class: "spin", "aria-hidden": "true" }), "Importing… copying databases can take a few minutes."] : []));
  $("implog").hidden = phase === "plan" || (phase === "done" && !imp.lines.length);
}

// "Adds 1 project folder, links 1 site and copies 3 databases (120 MB)."
function importWhat(p) {
  const folders = p.folders.filter((f) => !f.already).length;
  const links = p.links.filter((l) => !l.taken).length;
  const dbs = p.dbs.filter((d) => imp.picked.has(d.name));
  const parts = [];
  if (folders) parts.push(`adds ${plural(folders, "project folder")}`);
  if (links) parts.push(`links ${plural(links, "site")}`);
  if (dbs.length) parts.push(`copies ${plural(dbs.length, "database")} (${fmtSize(dbs.reduce((n, d) => n + d.size, 0))})`);
  const s = joinAnd(parts);
  return s ? s[0].toUpperCase() + s.slice(1) + "." : "Nothing new to import.";
}

function importPlan(p, tld) {
  if (!p) return imp.error ? [] : [el("div", { class: "panel empty-state" }, "Reading Laragon's folders and databases…")];
  const off = p.mariadbOff;

  const projects = [
    impGroup("Project folders", null, p.folders.map((f) => impRow(tidy(f.dir),
      f.already ? impTag("already in laman") : "each folder inside becomes a site", null, f.already ? "off" : ""))),
    impGroup("Sites outside www", null, p.links.map((l) => impRow(`${l.name}.${tld}`,
      l.taken ? impTag("name taken, skipped", `laman already has a site called ${l.name}. Link this folder by hand under another name.`) : "gets linked",
      tidy(l.dir), l.taken ? "off" : ""))),
    impGroup("Addresses that change", null, p.renamed.map((r) => impRow([r.from, el("span", { class: "arrow", "aria-label": "becomes" }, "→"), r.to])), APP_URL_LINE),
    impGroup("Check by hand", `laman can't copy these Laragon settings (rewrites, proxies, or a name outside .${tld}). Set them up again after the import.`,
      p.byHand.map((v) => impRow(v.host, null, tidy(v.file)))),
    impGroup("Not served", null, p.clashes.map((c) => impRow(c, null, null, "warn"))),
  ];
  const selectable = off ? [] : p.dbs.filter((d) => !d.exists);
  const dbRows = p.dbs.map((d) => {
    const can = !off && !d.exists;
    const box = el("input", { type: "checkbox", checked: can && imp.picked.has(d.name), disabled: !can,
      onchange: (e) => { e.target.checked ? imp.picked.add(d.name) : imp.picked.delete(d.name); render(); } });
    return el("div", { class: "impdb" + (d.exists ? " off" : "") },
      el("label", {}, box, el("span", { class: "name" }, d.name),
        d.exists ? impTag("already in laman") : d.copy ? impTag("looks like a copy") : null),
      el("span", { class: "size" }, fmtSize(d.size)));
  });
  const setAll = (on) => { imp.picked = new Set(on ? selectable.map((d) => d.name) : []); render(); };

  return [
    el("section", { class: "impsect", "aria-labelledby": "imp-projects" },
      el("div", { class: "sect-head" }, el("h2", { id: "imp-projects" }, "Projects")),
      el("div", { class: "panel" }, projects.filter(Boolean))),
    el("section", { class: "impsect", "aria-labelledby": "imp-dbs" },
      el("div", { class: "sect-head" },
        el("h2", { id: "imp-dbs" }, "Databases", p.dbs.length ? el("span", { class: "count-pill" }, String(p.dbs.length)) : null),
        el("span", { class: "hint" }, "Laragon's databases are read, not changed."),
        selectable.length > 1 ? el("span", { class: "impsel" },
          el("button", { class: "linkish", onclick: () => setAll(true) }, "Select all"),
          el("button", { class: "linkish", onclick: () => setAll(false) }, "None")) : null),
      off ? el("div", { class: "note" }, el("span", {}, "laman's MariaDB isn't running, so databases can't be copied now. ",
        el("a", { href: "#services" }, "Start it in Services"), ", then come back.")) : null,
      (p.notes || []).map((n) => el("div", { class: "note" }, el("span", {}, n))),
      el("div", { class: "panel" }, dbRows.length ? dbRows : el("div", { class: "empty-state" }, "Laragon has no databases of its own."))),
    importPHP(p.php, false),
  ].filter(Boolean);
}

// PHP: before the import a site isn't served yet, so this only says what it
// needs; afterwards each row has the same Use / Install button as Home.
function importPHP(list, live) {
  if (!list.length) return null;
  const rows = list.map((e) => {
    const name = el("b", {}, e.site);
    if (!live) {
      const fit = e.fit;
      return impRow([name, ` needs PHP ${fit.needs}, would run on ${phpLine(fit.runsOn)}`],
        fit.use ? `PHP ${short(fit.use)} fits` : "no installed PHP fits", fit.from);
    }
    const s = status.sites.find((x) => x.name === e.site);
    if (s && !s.phpFit) return impRow([name, ` runs on PHP ${phpLine(s.php)}`], el("span", { class: "ok" }, "fits"));
    const fit = s?.phpFit || e.fit;
    return impRow([name, ` needs PHP ${fit.needs}, runs on ${phpLine(fit.runsOn)}`], phpFitAction(e.site, s?.phpFit || e.fit), fit.from);
  });
  return el("section", { class: "impsect impphp", "aria-labelledby": "imp-php" },
    el("div", { class: "sect-head" }, el("h2", { id: "imp-php" }, "PHP"),
      el("span", { class: "hint" }, live ? "Pick a version that fits" : "You can pick a version once the import is done")),
    el("div", { class: "panel" }, rows));
}

// What the run did, from logs/import-laragon.json. Failed keys are kind-prefixed.
const FAILED_KIND = { db: "Database", folder: "Folder", link: "Link", config: "Saving" };
function importSummary(tld) {
  const r = imp.result;
  const failed = Object.entries(r?.failed || {});
  const pw = importNeedsPassword();
  const item = (dot, text, side, reason) => el("div", { class: "improw" },
    el("span", { class: "main" }, el("span", { class: "dot " + dot, "aria-hidden": "true" }), text),
    el("span", { class: "side" }, side),
    reason ? el("span", { class: "reason" }, reason) : null);
  const fail = ([key, why]) => {
    const [kind, ...rest] = key.split(":");
    const what = rest.join(":");
    return item("bad", FAILED_KIND[kind] ? `${FAILED_KIND[kind]} ${kind === "folder" || kind === "config" ? tidy(what) : what}` : key, "failed", why);
  };
  let title, dot, why = null;
  if (!r) {
    title = imp.jobError ? "Nothing was imported" : "Nothing to import";
    dot = imp.jobError ? "bad" : "";
    why = imp.jobError || "laman already has everything Laragon offered.";
  } else if (pw) {
    title = "Almost done: the databases need a password";
    dot = "warn";
  } else if (failed.length) {
    title = `Imported, with ${plural(failed.length, "problem")}`;
    dot = "warn";
  } else {
    title = "Imported";
    dot = "ok";
  }
  if (pw) why = `Laragon's MySQL asked for a password, so ${joinAnd(imp.retryDBs) || "the databases"} ${imp.retryDBs.length === 1 ? "wasn't" : "weren't"} copied.`;

  const projects = r ? [
    ...r.folders.map((f) => item("ok", tidy(f), "added")),
    ...r.links.map((n) => item("ok", `${n}.${tld}`, "linked")),
    ...failed.filter(([k]) => !k.startsWith("db:")).map(fail),
  ] : [];
  const dbs = r ? [
    ...r.copied.map((n) => item("ok", n, "copied")),
    ...r.skipped.map((n) => item("", n, "already in laman, skipped")),
    ...failed.filter(([k]) => k.startsWith("db:") && !pw).map(fail),
  ] : [];
  pwHint.textContent = imp.triedPassword ? "That password didn't work. Laragon's MySQL password:" : "Laragon's MySQL password";

  return el("section", { class: "panel impdone", "aria-labelledby": "impdonetitle" },
    el("div", { class: "head" }, el("span", { class: "dot " + dot, "aria-hidden": "true" }), el("h2", { id: "impdonetitle", tabindex: "-1" }, title)),
    why ? el("p", { class: "why" }, why) : null,
    impGroup("Projects", null, projects),
    impGroup("Databases", null, dbs),
    r?.notes?.length ? impGroup("Note", null, r.notes.map((n) => impRow(n, null, null, "warn"))) : null,
    r ? impGroup("Addresses that changed", null, r.renamed.map((x) => impRow([x.from, el("span", { class: "arrow", "aria-label": "becomes" }, "→"), x.to])), APP_URL_LINE) : null,
    r ? impGroup("Check by hand", null, r.byHand.map((v) => impRow(v))) : null,
    pw && imp.retryDBs.length ? pwForm : null,
    el("div", { class: "acts" },
      r && (r.folders.length || r.links.length || r.copied.length) ? el("a", { class: "btn primary", href: "#home" }, "See your sites") : null,
      el("button", { class: r ? "linkish" : "", onclick: () => {
        Object.assign(imp, { phase: "plan", plan: null, result: null, jobError: "", lines: [], retryDBs: [], triedPassword: false });
        render(true);
        loadImportPlan();
      } }, "Back to the plan")));
}

// Views: one per rail entry, chosen by the URL hash so reloads keep it.
// "import" has no rail entry: Home's Laragon note and Project folders link to it.
const VIEWS = ["home", "folders", "apps", "queues", "versions", "extensions", "services", "logs", "import"];
const currentView = () => {
  const h = location.hash.slice(1);
  return h.startsWith("site/") ? "site" : VIEWS.includes(h) ? h : "home";
};
function showView() {
  if (envGuard()) return; // unsaved .env edits: the page asks first
  const view = currentView();
  for (const sec of document.querySelectorAll(".view")) {
    const on = sec.dataset.view === view;
    if (on && sec.hidden) { sec.classList.remove("enter"); void sec.offsetWidth; sec.classList.add("enter"); }
    sec.hidden = !on;
  }
  const navView = view === "site" ? "home" : view; // sites are listed on Home
  for (const a of document.querySelectorAll("#nav a")) {
    if (a.dataset.view === navView) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  }
  if (view === "logs") loadLog(true);
  if (view === "queues") loadQueues();
  if (view === "services") loadShareSetup();
  if (view === "folders") loadEditors();
  if (view === "import") openImport();
  if (view === "site") {
    if (detail?.site.host !== siteHost()) { detail = null; detailErr = ""; }
    loadDetail();
  }
  // render() leaves a focused dropdown alone so a poll doesn't close it;
  // moving to another page must redraw anyway.
  if (document.activeElement?.tagName === "SELECT") document.activeElement.blur();
  render();
}
window.addEventListener("hashchange", () => { hostsPop = null; }); // before showView redraws
window.addEventListener("hashchange", showView);

// Add-on servers can be turned off; caddy and the PHP workers are laman.
const ADDONS = ["mariadb", "postgres", "redis", "mailpit"];

function toggle(kind, on) {
  const input = el("input", { type: "checkbox", role: "switch", "aria-label": `${kind} starts with laman`, checked: on });
  input.onchange = () => {
    input.disabled = true;
    act(() => api("POST", "/api/services/enable", { kind, enabled: input.checked }));
  };
  return el("label", { class: "switch" }, input);
}

const expanded = new Set(); // PHP versions whose workers are shown

const stateDot = (state) => el("span", { class: "dot " + (state === "running" ? "ok" : state === "stopped" || state === "off" ? "" : "warn"), style: "display:inline-block;margin-right:6px" });

const SERVICE_NAMES = { caddy: "Caddy (web)", mariadb: "MariaDB", postgres: "PostgreSQL", redis: "Redis", mailpit: "Mailpit" };
const label = (name) => SERVICE_NAMES[name] || name;
// Brand mark per component (versions and services tables, the rack).
const KIND_MARK = { caddy: "caddy", php: "php", node: "node", go: "go", rust: "rust", mariadb: "mariadb", postgres: "postgres", redis: "redis", mailpit: "inbox" };
const named = (kind, text) => el("span", { class: "comp" }, brandIcon(KIND_MARK[kind] || "inbox"), text);

// Stop / Start / Restart one server. Stopping lasts until Start or the
// next laman start; "Starts with laman" is the lasting switch.
let svcBusy = {}; // kind (or "php8.5") -> true while a request runs
async function controlService(key, body) {
  svcBusy = { ...svcBusy, [key]: true };
  render(true);
  lastAct = Date.now();
  try { await api("POST", "/api/services/control", body); } catch (e) { alertNote(e.message); }
  const { [key]: _, ...rest } = svcBusy;
  svcBusy = rest;
  drawn = {};
  await refresh();
}
function svcActions(key, body, state, name) {
  const busy = svcBusy[key];
  const b = (action, text, tip) => el("button", { disabled: !!busy, title: tip, "aria-label": `${text} ${name}`,
    onclick: () => controlService(key, { ...body, action }) }, text);
  if (busy) return el("span", { class: "svc-acts" }, el("span", { class: "muted" }, "Working…"));
  if (state === "stopped") return el("span", { class: "svc-acts" }, b("start", "Start", `Start ${name}`));
  const acts = [b("restart", "Restart", `Restart ${name}`)];
  if (ADDONS.includes(body.kind)) acts.push(b("stop", "Stop", `Stop ${name} until you start it again or laman restarts`));
  return el("span", { class: "svc-acts" }, acts);
}

function serviceRow(s, cls) {
  const addon = ADDONS.includes(s.name);
  return el("tr", cls ? { class: cls } : {},
    el("td", {}, cls === "worker" ? el("span", { class: "muted mono" }, s.name) : named(s.name, label(s.name))),
    el("td", {}, stateDot(s.state), s.state),
    el("td", {}, String(s.restarts ?? 0)),
    el("td", { class: s.lastError && s.state !== "running" ? "err" : "muted", "data-up": s.state === "running" ? s.name : undefined },
      s.state === "running" ? s.uptime || "" : s.lastError || (s.state === "stopped" ? "until you start it" : "")),
    el("td", {}, cls === "worker" ? null : svcActions(s.name, { kind: s.name }, s.state, label(s.name))),
    el("td", {}, addon ? toggle(s.name, true) : null));
}

// PHP runs as several php-cgi workers per version (each serves one request
// at a time). They show as one row per version; the workers on request.
function renderServices() {
  const rows = [];
  const groups = new Map(); // "8.5" -> workers, in order of first appearance
  for (const s of status.services) {
    const m = /^php(\d+\.\d+)-\d+$/.exec(s.name);
    if (!m) continue;
    if (!groups.has(m[1])) groups.set(m[1], []);
    groups.get(m[1]).push(s);
  }
  const done = new Set();
  for (const s of status.services) {
    const m = /^php(\d+\.\d+)-\d+$/.exec(s.name);
    if (!m) { rows.push(serviceRow(s)); continue; }
    if (done.has(m[1])) continue;
    done.add(m[1]);
    const ws = groups.get(m[1]);
    const up = ws.filter((w) => w.state === "running").length;
    const failing = ws.find((w) => w.state !== "running" && w.lastError);
    const open = expanded.has(m[1]);
    const btn = el("button", { class: "linkish", "aria-expanded": open ? "true" : "false",
      onclick: () => { open ? expanded.delete(m[1]) : expanded.add(m[1]); render(); } },
      `${open ? "▾" : "▸"} ${ws.length} worker${ws.length > 1 ? "s" : ""}`);
    rows.push(el("tr", {},
      el("td", {}, named("php", `PHP ${m[1]}`)),
      el("td", {}, stateDot(up === ws.length ? "running" : "warn"), up === ws.length ? "running" : `${up} of ${ws.length} running`),
      el("td", {}, String(ws.reduce((n, w) => n + w.restarts, 0))),
      el("td", { class: failing ? "err" : "muted" }, failing ? failing.lastError : btn),
      el("td", {}, svcActions(`php${m[1]}`, { kind: "php", version: m[1] }, "running", `PHP ${m[1]}`), failing ? btn : null),
      el("td")));
    if (open) for (const w of ws) rows.push(serviceRow(w, "worker"));
  }
  for (const kind of status.off || []) {
    rows.push(el("tr", { class: "off" },
      el("td", {}, named(kind, label(kind))),
      el("td", {}, stateDot("off"), "off"),
      el("td", {}, "-"),
      el("td", {}, "turned off"),
      el("td"),
      el("td", {}, toggle(kind, false))));
  }
  $("services").replaceChildren(...rows);
}

// lineOf mirrors the server: PostgreSQL and Node lines are the major alone,
// the rest are major.minor.
const lineOf = (kind, v) => {
  const parts = short(v).split(".");
  return kind === "postgres" || kind === "node" ? parts[0] : parts.slice(0, 2).join(".");
};
const newer = (a, b) => {
  const pa = a.split(".").map(Number), pb = b.split(".").map(Number);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) if ((pa[i] || 0) !== (pb[i] || 0)) return (pa[i] || 0) > (pb[i] || 0);
  return false;
};

function renderVersions() {
  const busy = vers.job.running;
  $("vers").replaceChildren(...vers.versions.map((v) => {
    const others = v.installed.filter((x) => x !== v.active).reverse();
    const have = new Set(v.installed.map((x) => lineOf(v.kind, x)));
    const lines = avail[v.kind] || [];
    const addable = lines.filter((l) => !have.has(l));

    let state = null;
    if (!v.active) state = el("span", { class: "tag" }, "not installed");
    else if (v.server && !v.enabled) state = el("span", { class: "tag" }, "off");
    else if (v.server && !v.running) state = el("span", { class: "tag err" }, "not running");

    const pick = (items, label, fmt) => el("select", { "aria-label": label, disabled: busy }, items.map((x) => el("option", { value: x }, fmt(x))));

    let use = el("td", { class: "empty" }, v.installed.length ? "only one installed" : "");
    if (others.length) {
      const sel = pick(others, `${v.name} version to use`, (x) => short(x));
      use = el("td", {}, el("span", { class: "pair" }, sel,
        el("button", { disabled: busy, onclick: () => act(() => api("POST", "/api/versions/use", { kind: v.kind, version: sel.value })) }, "Use")));
    }

    let add = el("td", { class: "empty" }, lines.length ? "all installed" : "…");
    if (addable.length) {
      const sel = pick(addable, `${v.name} version to install`, (x) => x);
      add = el("td", {}, el("span", { class: "pair" }, sel,
        el("button", { disabled: busy, onclick: () => act(() => api("POST", "/api/versions/install", { kind: v.kind, line: sel.value })) }, "Install")));
    }

    let up = el("td", { class: "empty" }, v.server ? (v.active ? "on the newest" : "") : "n/a");
    const targets = v.server && v.active ? lines.filter((l) => newer(l, lineOf(v.kind, v.active))) : [];
    if (targets.length) {
      const sel = pick(targets, `${v.name} line to upgrade to`, (x) => `to ${x}`);
      const waiting = pending && pending.kind === v.kind && Date.now() < pending.until;
      if (waiting) sel.value = pending.line;
      const btn = el("button", {
        class: waiting ? "confirm" : "", disabled: busy,
        title: "Copies your data to the newer version and restarts laman; the old version's data is kept as a way back",
        onclick: () => {
          if (!waiting || pending.line !== sel.value) {
            pending = { kind: v.kind, line: sel.value, until: Date.now() + 8000 };
            render(true);
            setTimeout(() => render(true), 8100);
            return;
          }
          pending = null;
          act(async () => {
            await api("POST", "/api/versions/upgrade", { kind: v.kind, line: sel.value });
            alertNote(`Upgrading ${v.name} to ${sel.value}. laman restarts for this, and the page reconnects by itself. Progress is in Logs > Upgrade.`, "note info");
            location.hash = "#logs";
            showLog("upgrade");
          });
        },
      }, waiting ? `Confirm: restart and upgrade to ${pending.line}` : "Upgrade…");
      up = el("td", {}, el("span", { class: "pair" }, sel, btn));
    }

    return el("tr", {},
      el("td", {}, named(v.kind, el("strong", {}, v.name))),
      el("td", {}, v.active ? el("span", { class: "ver" }, short(v.active)) : null, state),
      use, add, up);
  }));
  $("job").className = "job " + (vers.job.error ? "err" : "muted");
  $("job").textContent = jobText("versions", vers.job);
}

// PHP extensions: shipped ones get a switch; extras can be installed and
// uninstalled. Enabled first, then the rest alphabetically.
function renderExts() {
  const installed = vers?.versions.find((v) => v.kind === "php")?.installed || [];
  const pick = $("extphp");
  if (document.activeElement !== pick) {
    pick.replaceChildren(...installed.slice().reverse().map((v) => el("option", { value: v, selected: v === exts.php }, `PHP ${short(v)}`)));
  }
  const q = $("extfilter").value.trim().toLowerCase();
  const busy = exts.job.running;
  const list = exts.exts
    .filter((e) => !q || e.name.includes(q) || (e.note || "").toLowerCase().includes(q))
    .sort((a, b) => (b.enabled - a.enabled) || (b.present - a.present) || a.name.localeCompare(b.name));
  $("exts").replaceChildren(...list.map((e) => {
    let control;
    if (!e.present) {
      control = el("button", { disabled: busy, onclick: () => act(() => api("POST", "/api/ext/install", { php: exts.php, name: e.name })) }, "Install");
    } else {
      const input = el("input", { type: "checkbox", role: "switch", "aria-label": `${e.name} enabled`, checked: e.enabled, disabled: busy });
      input.onchange = () => {
        input.disabled = true;
        act(() => api("POST", "/api/ext/enable", { php: exts.php, name: e.name, enabled: input.checked }));
      };
      control = el("label", { class: "switch" }, input);
    }
    const extra = e.installable && e.present
      ? el("button", { class: "linkish", disabled: busy, title: "Remove its files", onclick: () => act(() => api("POST", "/api/ext/uninstall", { php: exts.php, name: e.name })) }, "uninstall")
      : null;
    return el("div", { class: "ext" + (e.present ? "" : " missing") },
      control,
      el("span", { class: "what" }, el("span", { class: "name" }, e.name), el("span", { class: "desc", title: e.note || "" }, e.note || (e.installable ? "extra" : ""))),
      extra);
  }));
  if (!list.length) $("exts").replaceChildren(el("p", { class: "muted" }, "No extension matches."));
  $("extjob").className = "job " + (exts.job.error ? "err" : "muted");
  $("extjob").textContent = jobText("exts", exts.job);
}

// Blur first: redraws pause while a dropdown has focus.
$("extphp").onchange = (e) => { extPHP = e.target.value; e.target.blur(); drawn.exts = ""; refresh(); };
$("extfilter").oninput = () => render();

async function loadAvailable() {
  for (const kind of ["php", "node", "mariadb", "postgres", "redis"]) {
    try {
      const r = await api("GET", `/api/versions/available?kind=${kind}`);
      avail[kind] = r.lines;
    } catch { /* offline: the Add column stays empty */ }
  }
  render(true);
}

// Theme: light, dark or "" (follow Windows). Saved in laman's config so the
// localhost page matches; theme.js applies the last choice before paint.
let themeSaving = null;
function applyTheme(t) {
  if (t) document.documentElement.dataset.theme = t;
  else delete document.documentElement.dataset.theme;
  try { t ? localStorage.setItem("laman.theme", t) : localStorage.removeItem("laman.theme"); } catch { /* private window */ }
  for (const b of $("theme").querySelectorAll("button")) {
    b.setAttribute("aria-checked", String(b.dataset.theme === t));
    b.tabIndex = b.dataset.theme === t ? 0 : -1;
  }
}
applyTheme(document.documentElement.dataset.theme || "");
for (const b of $("theme").querySelectorAll("button")) {
  b.addEventListener("click", async () => {
    const t = b.dataset.theme;
    applyTheme(t);
    themeSaving = t;
    try { await api("POST", "/api/theme", { theme: t }); } catch (e) { alertNote(e.message); }
    if (themeSaving === t) themeSaving = null;
  });
}
$("theme").addEventListener("keydown", (e) => {
  const list = [...$("theme").querySelectorAll("button")];
  const i = list.indexOf(document.activeElement);
  if (i < 0 || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)) return;
  e.preventDefault();
  const next = list[(i + (e.key === "ArrowLeft" || e.key === "ArrowUp" ? list.length - 1 : 1)) % list.length];
  next.focus();
  next.click();
});

async function refresh() {
  try {
    [status, vers, exts, apps] = await Promise.all([api("GET", "/status"), api("GET", "/api/versions"),
      api("GET", `/api/ext?php=${encodeURIComponent(extPHP)}`).catch(() => exts),
      api("GET", "/api/apps").catch(() => apps)]);
    document.body.classList.remove("down");
    if (themeSaving === null && (status.theme || "") !== (document.documentElement.dataset.theme || "")) applyTheme(status.theme || "");
    render();
  } catch {
    document.body.classList.add("down");
    $("dot").className = "dot bad";
    $("state").textContent = "stopped";
    drawn = {};
  }
}

let checkingUpdate = false;
async function checkUpdate() {
  checkingUpdate = true;
  render();
  try {
    const u = await api("POST", "/api/update/check");
    status.update = u;
    alertNote(u.error ? `Couldn't check for updates: ${u.error}`
      : u.available ? `laman ${u.available} is available.` : `laman ${u.current} is up to date.`,
      u.error ? "note err" : "note info");
  } catch (e) { alertNote(e.message); }
  checkingUpdate = false;
  render(true);
}

// Apps: look every app's newest version up now instead of waiting for the
// daemon's hourly check.
$("appcheck").addEventListener("click", async () => {
  const b = $("appcheck");
  b.disabled = true;
  b.textContent = "Checking…";
  try {
    const before = apps ? apps.apps : [];
    apps = await api("POST", "/api/apps/check");
    const found = apps.apps.filter((a) => a.installed && a.latest && a.latest !== a.installed
      && !before.some((o) => o.name === a.name && o.latest === a.latest));
    const outdated = apps.apps.filter((a) => a.installed && a.latest && a.latest !== a.installed);
    if (apps.failed && apps.failed.length) {
      alertNote(`Couldn't check ${apps.failed.join(", ")}. Try again in a while.`);
    } else if (found.length) {
      alertNote(found.map((a) => `${a.title} ${a.latest} is available.`).join(" "), "note info");
    } else {
      alertNote(outdated.length ? "No newer versions since the last check." : "All installed apps are up to date.", "note info");
    }
    drawn.apps = "";
    render(true);
  } catch (e) { alertNote(e.message); }
  b.disabled = false;
  b.textContent = "Check for updates";
});

async function act(fn) {
  lastAct = Date.now();
  try { await fn(); } catch (e) { alertNote(e.message); }
  drawn = {};
  refresh();
}

// alertNote floats a message bottom-right. The same message again bumps a
// counter on the toast that is already there instead of stacking a copy.
// Errors stay longer; hovering a toast keeps it until the pointer leaves.
const toasts = new Map(); // msg -> {node, count, timer}
// body, when given, is shown instead of msg (which still names the toast).
function alertNote(msg, cls = "note err", body) {
  const kind = /\binfo\b/.test(cls) ? "info" : /\berr\b/.test(cls) ? "err" : "warn";
  const life = kind === "err" ? 12000 : 8000;
  let t = toasts.get(msg);
  if (t) {
    t.count++;
    t.node.querySelector(".times").textContent = `×${t.count}`;
  } else {
    const node = el("div", { class: `toast ${kind}` },
      el("div", { class: "msg" }, body || msg, el("span", { class: "times" })),
      el("button", { class: "x", "aria-label": "Dismiss", title: "Dismiss", onclick: () => dropToast(msg) }, "×"));
    t = { node, count: 1, timer: 0 };
    node.addEventListener("mouseenter", () => clearTimeout(t.timer));
    node.addEventListener("mouseleave", () => { t.timer = setTimeout(() => dropToast(msg), 4000); });
    toasts.set(msg, t);
    $("toasts").append(node);
    // Keep the stack short: the oldest goes first.
    if (toasts.size > 4) dropToast(toasts.keys().next().value);
  }
  clearTimeout(t.timer);
  t.timer = setTimeout(() => dropToast(msg), life);
}

function dropToast(msg) {
  const t = toasts.get(msg);
  if (!t) return;
  toasts.delete(msg);
  clearTimeout(t.timer);
  t.node.classList.add("leaving");
  const gone = () => t.node.remove();
  t.node.addEventListener("animationend", gone, { once: true });
  setTimeout(gone, 300); // reduced motion: no animation, so no animationend
}

async function shareSite(host, opts = {}) {
  opening = { ...opening, [host]: true };
  render();
  try { await api("POST", "/api/share", { site: host, ...opts }); } catch (e) { alertNote(e.message); }
  const { [host]: _, ...rest } = opening;
  opening = rest;
  drawn = {};
  refresh();
}

async function copyLink(host, url) {
  try { await navigator.clipboard.writeText(url); } catch { return alertNote("Could not copy; select the link instead."); }
  copied = host;
  render();
  setTimeout(() => { if (copied === host) { copied = ""; render(); } }, 2000);
}

const setSitePHP = (site, version) => act(() => api("POST", "/api/sites/php", { site, version }));
$("reload").onclick = () => act(() => api("POST", "/reload"));
$("opensites").onclick = () => {
  if ((status?.sitesDirs || []).length > 1) location.hash = "#folders";
  else act(() => api("POST", "/api/sites/open-folder"));
};
// Stop takes down every server, so it asks first (like Remove).
let stopAsk = 0;
const TITLE_STOP = $("stop").title;
$("stop").onclick = () => {
  const b = $("stop");
  if (Date.now() > stopAsk) {
    stopAsk = Date.now() + 6000;
    b.classList.add("confirm");
    b.title = "Click again within 6 seconds to stop the web server, PHP and every database";
    b.textContent = "Stop all?";
    setTimeout(() => { if (Date.now() >= stopAsk) { b.classList.remove("confirm"); b.textContent = "Stop"; b.title = TITLE_STOP; } }, 6050);
    return;
  }
  stopAsk = 0;
  b.classList.remove("confirm");
  b.textContent = "Stop";
  b.title = TITLE_STOP;
  act(() => api("POST", "/stop"));
};

function showLog(name) {
  logName = name;
  for (const o of $("tabs").querySelectorAll("button")) {
    o.setAttribute("aria-selected", String(o.dataset.log === name));
    o.tabIndex = o.dataset.log === name ? 0 : -1;
  }
  $("log").setAttribute("aria-labelledby", `tab-${name}`);
  loadLog(true);
}
for (const b of $("tabs").querySelectorAll("button")) b.onclick = () => showLog(b.dataset.log);
$("tabs").addEventListener("keydown", (e) => {
  const list = [...$("tabs").querySelectorAll("button")];
  const i = list.indexOf(document.activeElement);
  const step = { ArrowLeft: -1, ArrowRight: 1, Home: -i, End: list.length - 1 - i }[e.key];
  if (i < 0 || step === undefined) return;
  e.preventDefault();
  const next = list[(i + step + list.length) % list.length];
  next.focus();
  showLog(next.dataset.log);
});

async function loadLog(jump) {
  const pre = $("log");
  const atBottom = jump || pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
  try {
    const text = await api("GET", `/api/logs?name=${logName}&lines=400`);
    if (pre.textContent !== text) pre.textContent = text;
  } catch {
    return;
  }
  if (atBottom) pre.scrollTop = pre.scrollHeight;
}

showView();
refresh();
loadShareSetup(); // site rows need the address style
loadAvailable();
setInterval(refresh, 2000);
setInterval(() => { if (!document.querySelector('[data-view="logs"]').hidden) loadLog(false); }, 3000);

$("sitefind").addEventListener("input", () => render());
$("sitefind").addEventListener("keydown", (e) => {
  if (e.key === "Escape") { if (e.target.value) { e.target.value = ""; render(); } else e.target.blur(); }
  if (e.key === "Enter") {
    // Enter opens the first match's website; its name links to its details.
    const first = $("sites").querySelector(".site .host");
    if (first && e.target.value.trim()) window.open(siteURL(first.textContent), "_blank", "noopener");
  }
});

// "/" jumps to the view's search box, as on the localhost page.
const FINDS = { home: "sitefind", queues: "qfind", extensions: "extfilter" };
document.addEventListener("keydown", (e) => {
  if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
  const t = e.target;
  if (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return;
  const box = $(FINDS[currentView()] || "");
  if (!box || box.hidden) return;
  e.preventDefault();
  box.focus();
  box.select();
});
$("skip").addEventListener("click", (e) => { e.preventDefault(); $("main").focus(); });

// A site's "start it" page links here with ?start=<name>; a group's or
// another site's page with ?site=<name>. Show that row and, for ?start,
// ask before running anything (a link alone never starts a server).
(function siteFromURL() {
  const p = new URLSearchParams(location.search);
  const start = p.get("start"), site = p.get("site");
  if (!start && !site) return;
  history.replaceState(null, "", location.pathname + (location.hash || "#home"));
  devAsk = start || "";
  flashSite = site || "";
  const name = start || site;
  let tries = 0;
  const show = () => {
    const s = status?.sites.find((x) => x.name === name);
    if (!s) { if (++tries < 40) setTimeout(show, 300); return; }
    foldChosen = true;
    if (s.kind === "none") folded.add(NONE);
    else if (s.folder) folded.delete(s.folder);
    render(true);
    document.getElementById(`site-${name}`)?.scrollIntoView({ block: "center" });
    setTimeout(() => { flashSite = ""; render(true); }, 6000);
  };
  show();
})();

setInterval(() => { if (devOpen.size && currentView() === "home") loadDevOut(); }, 2000);
