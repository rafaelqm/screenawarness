// Relatório e formulários usados pela página local e pelo painel dos pais.
"use strict";

// Cria elementos sem HTML em texto: nomes de apps nunca viram marcação.
function h(tag, props, ...kids) {
  const svg = ["svg", "rect", "path", "text", "line", "g"].includes(tag);
  const el = svg ? document.createElementNS("http://www.w3.org/2000/svg", tag) : document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value") el.value = v ?? "";
    else if (v === true) el.setAttribute(k, "");
    else if (v !== false && v != null) el.setAttribute(k, v);
  }
  el.append(...kids.flat().filter((x) => x != null && x !== false));
  return el;
}

const pad = (n) => String(n).padStart(2, "0");
const iso = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const addDays = (d, n) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
const parseDay = (s) => { const [y, m, d] = s.split("-").map(Number); return new Date(y, m - 1, d); };
const monday = (d) => addDays(d, -((d.getDay() + 6) % 7));
const isWeekend = (d) => d.getDay() === 0 || d.getDay() === 6;
const fmtDate = (d, o) => d.toLocaleDateString("pt-BR", o);

function dur(secs) {
  const m = Math.floor(secs / 60);
  if (secs > 0 && m === 0) return "< 1 min";
  if (m < 60) return `${m} min`;
  return m % 60 ? `${Math.floor(m / 60)}h${pad(m % 60)}` : `${m / 60}h`;
}

const isGame = (a) => (a.category ? a.category === "game" : a.game);

// Soma o uso por app, por hora e por dia, já separando jogos dos outros apps.
function summarize(data, from, to) {
  const apps = new Map(data.apps.map((a) => [a.key, a]));
  const s = { games: 0, other: 0, hours: {}, days: {}, apps: new Map(), activeDays: new Set() };
  for (const u of data.usage) {
    const a = apps.get(u.app);
    if (!a || a.category === "ignored" || u.day < from || u.day > to || !u.seconds) continue;
    const kind = isGame(a) ? "games" : "other";
    s[kind] += u.seconds;
    for (const [group, key] of [[s.hours, u.hour], [s.days, u.day]]) {
      group[key] ??= { games: 0, other: 0 };
      group[key][kind] += u.seconds;
    }
    s.apps.set(u.app, (s.apps.get(u.app) || 0) + u.seconds);
    s.activeDays.add(u.day);
  }
  s.total = s.games + s.other;
  s.list = [...s.apps].map(([key, seconds]) => ({ app: apps.get(key), seconds })).sort((a, b) => b.seconds - a.seconds);
  s.byKey = apps;
  return s;
}

function columns(slots, unit) {
  // No celular o desenho é mais estreito, para o texto não encolher junto.
  const W = Math.min(800, Math.max(300, window.innerWidth - 70)), H = 240, L = 52, B = 26, T = 20;
  const max = Math.max(...slots.map((s) => s.games + s.other), 60);
  const steps = [5, 10, 15, 30, 60, 120, 180, 240, 360].map((m) => m * 60);
  const step = steps.find((s) => max / s <= 4) || 360 * 60;
  const top = Math.ceil(max / step) * step;
  const y = (v) => T + (H - T - B) * (1 - v / top);
  const band = (W - L) / slots.length, bw = Math.min(24, band * 0.7);
  const svg = h("svg", { viewBox: `0 0 ${W} ${H}`, role: "group", "aria-label": `Tempo de uso por ${unit}` });
  for (let v = 0; v <= top; v += step) {
    svg.append(h("line", { class: "grid", x1: L, x2: W, y1: y(v), y2: y(v) }),
      h("text", { x: L - 8, y: y(v) + 4, "text-anchor": "end" }, v ? dur(v) : "0"));
  }
  const tip = h("div", { class: "tip", hidden: true });
  const box = h("div", { class: "chart" }, svg, tip);
  const biggest = slots.reduce((a, b) => (b.games + b.other > a.games + a.other ? b : a));
  slots.forEach((s, i) => {
    const x = L + band * i + (band - bw) / 2, total = s.games + s.other;
    // Ponta arredondada só no segmento de cima; 2 px de respiro entre os dois.
    const seg = (lo, hi, cls, last) => {
      const y1 = y(hi), y0 = y(lo) - (lo ? 2 : 0), hgt = y0 - y1;
      if (hgt <= 0) return;
      const r = last ? Math.min(4, hgt) : 0;
      svg.append(h("path", { class: cls, d: `M${x} ${y0}V${y1 + r}q0 ${-r} ${r} ${-r}h${bw - 2 * r}q${r} 0 ${r} ${r}V${y0}z` }));
    };
    if (s.games) seg(0, s.games, "g-fill", !s.other);
    if (s.other) seg(s.games, total, "o-fill", true);
    if (s.label) svg.append(h("text", { x: x + bw / 2, y: H - 6, "text-anchor": "middle" }, s.label));
    if (total && s === biggest) svg.append(h("text", { class: "cap", x: x + bw / 2, y: y(total) - 6, "text-anchor": "middle" }, dur(total)));
    const show = () => {
      tip.replaceChildren(h("strong", {}, s.title), h("br"), `Jogos: ${dur(s.games)}`, h("br"), `Outros: ${dur(s.other)}`);
      tip.hidden = false;
      const at = ((L + band * (i + 0.5)) / W) * box.clientWidth;
      tip.style.left = Math.max(0, Math.min(box.clientWidth - tip.offsetWidth, at - tip.offsetWidth / 2)) + "px";
    };
    const hide = () => { tip.hidden = true; };
    svg.append(h("rect", { class: "hit", x: L + band * i, y: T, width: band, height: H - T - B, tabindex: total ? 0 : null,
      role: "img", "aria-label": `${s.title}: jogos ${dur(s.games)}, outros ${dur(s.other)}`,
      onmouseenter: show, onmouseleave: hide, onfocus: show, onblur: hide }));
  });
  return box;
}

function scopeName(scope, apps) {
  if (scope === "games") return "jogos";
  if (scope === "total") return "tempo total";
  return apps.get(scope.slice(4))?.name || "um app";
}

// load(de, até) devolve {apps, usage, alerts}; limits() devolve os limites atuais.
function createReport(root, { load, limits }) {
  let mode = "day", date = new Date(), turn = 0;
  const body = h("div");
  const label = h("span", { class: "date" });
  const prev = h("button", { "aria-label": "Anterior", onclick: () => move(-1) }, "◀");
  const next = h("button", { "aria-label": "Próximo", onclick: () => move(1) }, "▶");
  const modes = ["day", "week"].map((m) =>
    h("button", { onclick: () => { mode = m; refresh(); } }, m === "day" ? "Dia" : "Semana"));
  root.replaceChildren(h("div", { class: "row controls" }, h("div", { class: "seg" }, modes), prev, label, next,
    h("button", { onclick: () => { date = new Date(); refresh(); } }, "Hoje")), body);

  function move(n) { date = addDays(date, mode === "day" ? n : 7 * n); refresh(); }

  async function refresh() {
    const mine = ++turn, today = new Date();
    if (iso(date) > iso(today)) date = today;
    const start = mode === "day" ? date : monday(date);
    const end = mode === "day" ? date : addDays(start, 6);
    modes[0].setAttribute("aria-pressed", mode === "day");
    modes[1].setAttribute("aria-pressed", mode === "week");
    next.disabled = iso(end) >= iso(today);
    label.textContent = mode === "day"
      ? (iso(date) === iso(today) ? "Hoje, " : "") + fmtDate(date, { weekday: "short", day: "numeric", month: "short" })
      : `${fmtDate(start, { day: "numeric", month: "short" })} a ${fmtDate(end, { day: "numeric", month: "short" })}`;
    try {
      const data = await load(iso(mode === "day" ? start : addDays(start, -7)), iso(end));
      if (mine !== turn) return; // chegou depois de outra escolha
      body.replaceChildren(...(mode === "day" ? dayView(data, start) : weekView(data, start, end)));
    } catch (e) {
      if (mine === turn) body.replaceChildren(h("p", { class: "card error" }, e.message));
    }
  }

  function tile(name, value, note, meter) {
    return h("div", { class: "card tile" }, h("span", { class: "muted" }, name), h("b", {}, value),
      meter && h("div", { class: "meter" + (meter >= 1 ? " over" : "") }, h("i", { style: `width:${Math.min(100, meter * 100)}%` })),
      note && h("span", { class: "muted" }, note));
  }

  function appList(s) {
    const max = s.list[0]?.seconds;
    return h("div", { class: "card" }, h("h2", {}, "Apps usados"),
      s.list.map(({ app, seconds }) => h("div", { class: "app" },
        h("span", { class: "name", title: app.name }, h("i", { class: "dot " + (isGame(app) ? "g" : "o") }), app.name),
        h("div", { class: "track" }, h("div", { class: "bar " + (isGame(app) ? "g" : "o"), style: `width:${(100 * seconds) / max}%` })),
        h("span", { class: "val" }, dur(seconds)))));
  }

  function chartCard(title, slots, unit) {
    return h("div", { class: "card" }, h("h2", {}, title),
      h("div", { class: "legend" }, h("span", {}, h("i", { class: "dot g" }), "Jogos"), h("span", {}, h("i", { class: "dot o" }), "Outros apps")),
      columns(slots, unit),
      h("details", {}, h("summary", {}, "Ver em tabela"), h("div", { class: "scroll" }, h("table", {},
        h("tr", {}, h("th", {}, unit === "hora" ? "Hora" : "Dia"), h("th", { class: "n" }, "Jogos"), h("th", { class: "n" }, "Outros"), h("th", { class: "n" }, "Total")),
        slots.filter((x) => x.games + x.other).map((x) => h("tr", {}, h("td", {}, x.title),
          h("td", { class: "n" }, dur(x.games)), h("td", { class: "n" }, dur(x.other)), h("td", { class: "n" }, dur(x.games + x.other))))))));
  }

  function alertCard(alerts, s, withDay) {
    if (!alerts.length) return null;
    return h("div", { class: "card" }, h("h2", {}, "Avisos mostrados"), h("ul", { class: "alerts" }, alerts.map((a) => {
      const at = new Date(a.at);
      const when = (withDay ? fmtDate(at, { weekday: "short" }) + " " : "") + at.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
      return h("li", {}, h("span", { class: "muted" }, when + "  "),
        a.kind === "over" ? `Limite de ${scopeName(a.scope, s.byKey)} atingido: ${dur(a.used_seconds)} de ${dur(a.limit_minutes * 60)}`
          : `Perto do limite de ${scopeName(a.scope, s.byKey)}: ${dur(a.used_seconds)} de ${dur(a.limit_minutes * 60)}`);
    })));
  }

  // Só o painel recebe os períodos; a página local não mostra este cartão.
  function presenceCard(periods, day) {
    const start = addDays(day, 0).getTime(), end = addDays(day, 1).getTime(); // meia-noite a meia-noite
    const list = (periods || []).map((p) => [Math.max(start, new Date(p.from)), Math.min(end, new Date(p.to))])
      .filter(([a, b]) => b >= a);
    if (!list.length) return null;
    const time = (t) => (t === end ? "24:00" : new Date(t).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" }));
    const pct = (t) => (100 * (t - start)) / (end - start);
    return h("div", { class: "card" }, h("h2", {}, "Computador online"),
      h("div", { class: "strip", "aria-hidden": "true" }, list.map(([a, b]) =>
        h("i", { style: `left:${pct(a)}%;width:${pct(b) - pct(a)}%`, title: `${time(a)} às ${time(b)}` }))),
      h("div", { class: "hours", "aria-hidden": "true" }, ["0h", "6h", "12h", "18h", "24h"].map((t) => h("span", {}, t))),
      h("ul", { class: "alerts" }, list.map(([a, b]) => h("li", {}, `${time(a)} às ${time(b)}  `, h("span", { class: "muted" }, dur((b - a) / 1000))))),
      h("p", { class: "muted" }, "Fora desses horários, o computador estava desligado, hibernando, sem internet ou com o monitoramento encerrado."));
  }

  const empty = () => h("p", { class: "card muted" }, "Nenhum uso registrado neste período.");

  function dayView(data, day) {
    const s = summarize(data, iso(day), iso(day)), l = limits() || {};
    const presence = presenceCard(data.presence, day);
    if (!s.total) return [presence, empty()].filter(Boolean);
    const gl = isWeekend(day) ? l.games_limit_weekend : l.games_limit_weekday;
    const tl = isWeekend(day) ? l.total_limit_weekend : l.total_limit_weekday;
    const note = (v, lim) => !lim ? "sem limite" : v >= lim * 60 ? `passou do limite de ${dur(lim * 60)}` : `de ${dur(lim * 60)}`;
    const over = data.alerts.filter((a) => a.kind === "over").length;
    const used = Object.keys(s.hours).map(Number), lo = Math.min(8, ...used), hi = Math.max(22, ...used);
    const slots = [];
    for (let i = lo; i <= hi; i++) slots.push({ ...(s.hours[i] || { games: 0, other: 0 }), label: i % 2 ? "" : i + "h", title: `${i}h às ${i + 1}h` });
    return [
      h("div", { class: "tiles" },
        tile("Jogos", dur(s.games), note(s.games, gl), gl && s.games / (gl * 60)),
        tile("Tempo total", dur(s.total), note(s.total, tl), tl && s.total / (tl * 60)),
        tile("Avisos de limite", String(over), over ? "veja os horários abaixo" : "nenhum neste dia")),
      chartCard("Uso por hora", slots, "hora"), appList(s), presence, alertCard(data.alerts, s, false)].filter(Boolean);
  }

  function weekView(data, start, end) {
    const s = summarize(data, iso(start), iso(end));
    const before = summarize(data, iso(addDays(start, -7)), iso(addDays(start, -1)));
    if (!s.total) return [empty()];
    const today = iso(new Date());
    // Semana em andamento: a média usa só os dias que já aconteceram.
    const elapsed = Array.from({ length: 7 }, (_, i) => iso(addDays(start, i))).filter((d) => d <= today).length;
    const avg = s.games / elapsed, avgBefore = before.games / 7;
    const alerts = data.alerts.filter((a) => a.day >= iso(start));
    const overDays = new Set(alerts.filter((a) => a.kind === "over").map((a) => a.day)).size;
    const slots = Array.from({ length: 7 }, (_, i) => {
      const d = addDays(start, i);
      return { ...(s.days[iso(d)] || { games: 0, other: 0 }), label: fmtDate(d, { weekday: "short" }), title: fmtDate(d, { weekday: "long", day: "numeric", month: "short" }) };
    });
    return [
      h("div", { class: "tiles" },
        tile("Jogos na semana", dur(s.games), `média de ${dur(avg)} por dia` + (before.total ? ` (semana anterior: ${dur(avgBefore)})` : "")),
        tile("Tempo total", dur(s.total), `média de ${dur(s.total / elapsed)} por dia`),
        tile("Dias acima do limite", String(overDays), `em ${elapsed} ${elapsed === 1 ? "dia" : "dias"}`)),
      chartCard("Uso por dia", slots, "dia"), appList(s),
      alertCard(alerts.filter((a) => a.kind === "over"), s, true)].filter(Boolean);
  }

  refresh();
  return { refresh };
}

// ------------------------------------------------------------ formulários

const field = (label, input) => h("label", { class: "f" }, label, input);
const num = (v, extra) => h("input", { type: "number", min: 1, max: 1440, step: 1, value: v, inputmode: "numeric", ...extra });
const intOrNull = (i) => (i.value.trim() === "" ? null : Number(i.value));

const LIMIT_FIELDS = [
  ["games_limit_weekday", "Jogos, segunda a sexta (min)"], ["games_limit_weekend", "Jogos, sábado e domingo (min)"],
  ["total_limit_weekday", "Tempo total, segunda a sexta (min)"], ["total_limit_weekend", "Tempo total, sábado e domingo (min)"],
];

function limitsForm(l) {
  const inputs = Object.fromEntries(LIMIT_FIELDS.map(([k]) => [k, num(l[k], { placeholder: "sem limite" })]));
  const before = num(l.warn_before_minutes, { min: 0, max: 120, required: true });
  const repeat = num(l.repeat_minutes, { max: 240, required: true });
  return {
    el: h("div", { class: "fields" }, LIMIT_FIELDS.map(([k, t]) => field(t, inputs[k])),
      field("Avisar antes do limite (min)", before), field("Repetir o aviso a cada (min de uso)", repeat)),
    value: () => ({ ...Object.fromEntries(LIMIT_FIELDS.map(([k]) => [k, intOrNull(inputs[k])])),
      warn_before_minutes: Number(before.value), repeat_minutes: Number(repeat.value) }),
  };
}

// Tabela de apps; save(app) é chamado ao mudar o tipo ou o limite de um deles.
function appsTable(apps, save) {
  const rows = [...apps].sort((a, b) => isGame(b) - isGame(a) || a.name.localeCompare(b.name, "pt-BR"));
  if (!rows.length) return h("p", { class: "muted" }, "Os apps aparecem aqui depois do primeiro uso.");
  return h("div", { class: "scroll" }, h("table", {},
    h("tr", {}, h("th", {}, "App"), h("th", {}, "Tipo"), h("th", {}, "Limite por dia (min)")),
    rows.map((a) => {
      const type = h("select", { "aria-label": `Tipo de ${a.name}` },
        h("option", { value: "" }, `${a.game ? "Jogo" : "Outro"} (automático)`),
        h("option", { value: "game" }, "Jogo"), h("option", { value: "other" }, "Outro app"), h("option", { value: "ignored" }, "Não contar"));
      type.value = a.category || "";
      const limit = num(a.limit_minutes, { placeholder: "sem limite", "aria-label": `Limite de ${a.name}` });
      const change = () => limit.reportValidity() && save({ key: a.key, category: type.value || null, limit_minutes: intOrNull(limit) });
      type.addEventListener("change", change);
      limit.addEventListener("change", change);
      return h("tr", {}, h("td", {}, a.name), h("td", {}, type), h("td", {}, limit));
    })));
}

// Executa a ação de um formulário e mostra o resultado embaixo dele.
function onSubmit(form, action) {
  const msg = h("p", { role: "status", hidden: true });
  form.append(msg);
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const buttons = form.querySelectorAll("button");
    buttons.forEach((b) => { b.disabled = true; });
    msg.hidden = true;
    try {
      const text = await action();
      if (text) { msg.className = "ok"; msg.textContent = text; msg.hidden = false; }
    } catch (err) {
      msg.className = "error"; msg.textContent = err.message; msg.hidden = false;
    }
    buttons.forEach((b) => { b.disabled = false; });
  });
  return form;
}
