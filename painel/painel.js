"use strict";

const main = document.getElementById("main"), actions = document.getElementById("actions");
const store = {
  get: (k) => JSON.parse(localStorage.getItem("tempodetela." + k) || "null"),
  set: (k, v) => (v == null ? localStorage.removeItem("tempodetela." + k) : localStorage.setItem("tempodetela." + k, JSON.stringify(v))),
};
let server = SERVIDOR.url ? SERVIDOR : store.get("server");
let session = store.get("session");
let selected = store.get("device");
let timer, renewing, refresh, installPrompt;

class LoggedOut extends Error {}

async function request(path, { method = "GET", body, token } = {}) {
  let res;
  try {
    res = await fetch(server.url + path, {
      method, body: body && JSON.stringify(body),
      headers: { apikey: server.key, ...(body && { "Content-Type": "application/json" }), ...(token && { Authorization: "Bearer " + token }) },
    });
  } catch {
    throw new Error("Sem conexão com o servidor. Se o projeto do Supabase estiver pausado, reative-o no site deles.");
  }
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { /* resposta sem JSON */ }
  if (!res.ok) {
    const e = new Error(data?.message || data?.msg || `O servidor respondeu com erro ${res.status}.`);
    e.status = res.status; e.code = data?.error_code || data?.code;
    throw e;
  }
  return data;
}

function keep(r) {
  session = r && { access: r.access_token, refresh: r.refresh_token, until: Date.now() + (r.expires_in - 60) * 1000 };
  store.set("session", session);
}

async function api(path, opts) {
  if (!session) throw new LoggedOut();
  if (Date.now() > session.until) {
    // Uma renovação por vez: o token de renovação só vale uma vez.
    renewing ??= request("/auth/v1/token?grant_type=refresh_token", { method: "POST", body: { refresh_token: session.refresh } })
      .then(keep).finally(() => { renewing = null; });
    try { await renewing; } catch (e) {
      if (!e.status || e.status >= 500) throw e;
      keep(null);
      loginView("Sua sessão terminou. Entre de novo.");
      throw new LoggedOut("Sessão encerrada.");
    }
  }
  return request("/rest/v1/" + path, { ...opts, token: session.access });
}
const rpc = (fn, body) => api("rpc/" + fn, { method: "POST", body });

function loginView(note) {
  stopRefresh();
  actions.replaceChildren();
  const url = h("input", { type: "url", required: true, value: server?.url, placeholder: "https://….supabase.co" });
  const key = h("input", { required: true, value: server?.key, placeholder: "sb_publishable_…" });
  const email = h("input", { type: "email", required: true, autocomplete: "username" });
  const password = h("input", { type: "password", required: true, autocomplete: "current-password" });
  main.replaceChildren(onSubmit(h("form", { class: "card narrow" }, h("h2", {}, "Entrar"), note && h("p", {}, note),
    h("div", { class: "fields", style: "grid-template-columns:1fr" },
      !SERVIDOR.url && [field("Endereço do servidor", url), field("Chave publicável", key)],
      field("E-mail", email), field("Senha", password)),
    h("button", { class: "primary" }, "Entrar")), async () => {
    if (!SERVIDOR.url) {
      if (key.value.trim().startsWith("sb_secret_")) throw new Error("Essa é a chave secreta. Use a chave publicável (sb_publishable_…).");
      server = { url: new URL(url.value).origin, key: key.value.trim() };
      store.set("server", server);
    }
    try {
      keep(await request("/auth/v1/token?grant_type=password", { method: "POST", body: { email: email.value, password: password.value } }));
    } catch (e) {
      throw e.code === "invalid_credentials" ? new Error("E-mail ou senha incorretos.") : e;
    }
    await home();
  }));
}

// O app dá sinal a cada 2 minutos; 5 minutos sem sinal contam como offline.
const OFFLINE_AFTER = 5 * 60000;

function seen(d) {
  if (!d.paired_at) return h("p", {}, h("span", { class: "badge off" }, "Ainda não conectado"));
  const last = new Date(d.last_seen), away = Date.now() - last;
  if (away < OFFLINE_AFTER) {
    return h("div", { class: "card state" }, h("div", {}, h("b", {}, "Online"),
      h("span", { class: "muted" }, "Computador ligado e monitoramento rodando.")));
  }
  const time = last.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  const since = iso(last) === iso(new Date()) ? `às ${time}` : `em ${fmtDate(last, { day: "numeric", month: "short" })} às ${time}`;
  const ago = away < 86400000 ? dur(away / 1000) : `${Math.floor(away / 86400000)} d`;
  return h("div", { class: "card state off" }, h("div", {}, h("b", {}, `Offline há ${ago}`),
    h("span", { class: "muted" }, `Último sinal ${since}. O computador está desligado, hibernando, sem internet ou com o monitoramento encerrado.`)));
}

function stopRefresh() {
  clearInterval(timer);
  refresh = null;
}
// Ao voltar para o app no celular, mostra o estado atual sem esperar o próximo minuto.
document.addEventListener("visibilitychange", () => refresh?.());

// ---- App no celular e notificações

const worker = "serviceWorker" in navigator && location.protocol !== "file:" ? navigator.serviceWorker.register("sw.js").catch(() => null) : null;
const canPush = worker && "PushManager" in window && "Notification" in window;

addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  installPrompt = e;
  document.querySelector("[data-phone]")?.replaceWith(phoneCard());
});
addEventListener("appinstalled", () => {
  installPrompt = null;
  document.querySelector("[data-phone]")?.replaceWith(phoneCard());
});

async function pushSubscription() {
  return canPush ? (await worker)?.pushManager.getSubscription() : null;
}

async function turnOnPush() {
  // O pedido de permissão vem primeiro: o iPhone só aceita logo depois do toque.
  if (await Notification.requestPermission() !== "granted") throw new Error("As notificações não foram permitidas neste aparelho.");
  const reg = await worker, key = await rpc("push_key", {});
  if (!reg || !key) throw new Error("As notificações ainda não estão disponíveis. Tente de novo em alguns minutos.");
  await navigator.serviceWorker.ready;
  const options = { userVisibleOnly: true, applicationServerKey: key };
  const s = (await reg.pushManager.subscribe(options)).toJSON();
  await rpc("save_push", { p_endpoint: s.endpoint, p_p256dh: s.keys.p256dh, p_auth: s.keys.auth });
}

async function turnOffPush() {
  const s = await pushSubscription();
  if (!s) return;
  try { await api("push_subscriptions?endpoint=eq." + encodeURIComponent(s.endpoint), { method: "DELETE" }); }
  finally { await s.unsubscribe(); }
}

function phoneCard() {
  const body = h("div"), msg = h("p", { role: "status" });
  const action = (label, fn, cls) => {
    const b = h("button", { class: cls, onclick: async () => {
      b.disabled = true; msg.textContent = "";
      try { await fn(); await draw(); } catch (e) { msg.className = "error"; msg.textContent = e.message; b.disabled = false; }
    } }, label);
    return b;
  };
  const install = () => installPrompt && action("Instalar app", async () => {
    const p = installPrompt;
    installPrompt = null;
    await p.prompt();
  });
  const iphone = /iPhone|iPad/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  async function draw() {
    let on = await pushSubscription().catch(() => null);
    if (on) {
      // Se o servidor não tem mais este aparelho, a inscrição não vale: oferece ligar de novo.
      const known = await api("push_subscriptions?select=endpoint&endpoint=eq." + encodeURIComponent(on.endpoint)).catch(() => [on]);
      if (!known.length) { await on.unsubscribe().catch(() => {}); on = null; }
    }
    if (iphone && !navigator.standalone) {
      body.replaceChildren(h("p", {}, "Para receber notificações no iPhone, abra esta página no Safari, toque em Compartilhar e em Adicionar à Tela de Início. Depois entre pelo ícone novo."));
    } else if (!canPush) {
      body.replaceChildren(h("p", {}, "Este navegador não recebe notificações. No celular, abra o painel no Chrome (Android) ou no Safari (iPhone)."));
    } else if (Notification.permission === "denied") {
      body.replaceChildren(h("p", {}, "As notificações estão bloqueadas neste aparelho. Libere-as nas configurações do navegador ou do app."));
    } else {
      body.replaceChildren(
        h("p", {}, on ? "Ligadas neste aparelho. Você recebe um aviso quando o computador fica online ou offline." : "Receba um aviso neste aparelho quando o computador ficar online ou offline."),
        h("div", { class: "row" }, on ? action("Desligar notificações", turnOffPush) : action("Ligar notificações", turnOnPush, "primary"), install()));
    }
  }
  draw();
  return h("div", { class: "card", "data-phone": true }, h("h2", {}, "Notificações"), body, msg);
}

async function home() {
  const devices = await api("devices?select=*&order=created_at");
  const device = devices.find((d) => d.id === selected) || devices[0];
  stopRefresh();
  const logout = h("button", { onclick: async () => {
    // Quem sai da conta deixa de receber notificações neste aparelho.
    await turnOffPush().catch(() => {});
    keep(null); loginView();
  } }, "Sair");
  if (!device) {
    actions.replaceChildren(logout);
    main.replaceChildren(addForm());
    return;
  }
  const pick = h("select", { "aria-label": "Computador", onchange: () => { selected = pick.value; store.set("device", selected); home().catch(fail); } },
    devices.map((d) => h("option", { value: d.id }, d.name)));
  pick.value = device.id;
  const settings = h("button", { onclick: () => settingsView(device).catch(fail) }, "Limites e apps");
  actions.replaceChildren(pick, settings, logout);

  const badge = h("div", {}, seen(device));
  const root = h("div");
  main.replaceChildren(badge, device.paired_at ? root : codeCard(device), phoneCard());
  if (device.paired_at) {
    const report = createReport(root, { limits: () => device,
      load: (from, to) => rpc("usage_report", { p_device: device.id, p_from: from, p_to: to }) });
    refresh = async () => {
      if (document.hidden) return;
      try {
        const [d] = await api(`devices?select=*&id=eq.${device.id}`);
        if (d) { Object.assign(device, d); badge.replaceChildren(seen(d)); }
        report.refresh();
      } catch { /* tenta de novo no próximo minuto */ }
    };
    timer = setInterval(refresh, 60000);
  }
}

function fail(e) {
  if (e instanceof LoggedOut) { if (!session) loginView(); return; }
  main.replaceChildren(h("p", { class: "card error" }, e.message), h("button", { onclick: () => start() }, "Tentar de novo"));
}

function addForm() {
  const name = h("input", { required: true, maxlength: 80, placeholder: "PC do quarto" });
  return onSubmit(h("form", { class: "card" }, h("h2", {}, "Adicionar computador"),
    h("div", { class: "fields" }, field("Nome", name)), h("button", { class: "primary" }, "Gerar código")), async () => {
    const r = await rpc("create_pair_code", { p_name: name.value });
    selected = r.device_id; store.set("device", selected);
    await home();
    main.querySelector("[data-code]")?.replaceWith(codeView(r.code));
  });
}

function codeCard(device) {
  return onSubmit(h("form", { class: "card", "data-code": true }, h("h2", {}, "Conectar o computador"),
    h("p", { class: "muted" }, "O código vale por 24 horas e só pode ser usado uma vez."), downloads(), h("button", { class: "primary" }, "Gerar código")),
  async () => {
    const r = await rpc("create_pair_code", { p_device: device.id });
    main.querySelector("[data-code]").replaceWith(codeView(r.code));
  });
}

function downloads() {
  return h("p", {}, "Instalador para Windows 11: ", h("a", { href: "instalador.exe" }, "baixar .exe"), " ou ",
    h("a", { href: "instalador.zip" }, "baixar .zip com instruções"));
}

function codeView(code) {
  const file = URL.createObjectURL(new Blob([JSON.stringify({ ...server, code }, null, 2)], { type: "application/json" }));
  return h("div", { class: "card", "data-code": true }, h("h2", {}, "Código de conexão"),
    h("p", { class: "code" }, code.slice(0, 4) + "-" + code.slice(4)),
    h("p", { class: "muted" }, "Vale por 24 horas. Digite-o no computador do seu filho depois de instalar."),
    downloads(),
    h("p", { class: "muted" }, "Para não digitar nada, baixe também o ", h("a", { href: file, download: "servidor.json" }, "servidor.json"), " e deixe-o na mesma pasta do instalador."),
    h("div", { class: "row" },
      h("button", { onclick: () => home().catch(fail) }, "Já conectei")));
}

async function settingsView(device) {
  stopRefresh();
  const [d] = await api(`devices?select=*&id=eq.${device.id}`);
  const apps = (await api(`apps?select=*&device_id=eq.${device.id}&order=app_key&limit=1000`))
    .map((a) => ({ key: a.app_key, name: a.name, game: a.detected_game, category: a.category, limit_minutes: a.limit_minutes }));
  const form = limitsForm(d);
  const name = h("input", { required: true, maxlength: 80, value: d.name });
  const msg = h("p", { role: "status" });
  main.replaceChildren(
    h("p", {}, h("button", { onclick: () => home().catch(fail) }, "◀ Voltar ao relatório")),
    onSubmit(h("form", { class: "card" }, h("h2", {}, "Limites por dia"),
      h("p", { class: "muted" }, "Em minutos. Deixe vazio para não ter limite. Chega ao computador em até 2 minutos."),
      form.el, h("div", { class: "fields" }, field("Nome do computador", name)), h("button", { class: "primary" }, "Salvar")), async () => {
      await api(`devices?id=eq.${d.id}`, { method: "PATCH", body: { ...form.value(), name: name.value.trim() } });
      return "Salvo.";
    }),
    h("div", { class: "card" }, h("h2", {}, "Apps"),
      h("p", { class: "muted" }, "Se um jogo não foi reconhecido, mude o tipo para Jogo. Isso vale também para o que já foi contado."),
      appsTable(apps, async (a) => {
        try {
          await api(`apps?device_id=eq.${d.id}&app_key=eq.${encodeURIComponent(a.key)}`,
            { method: "PATCH", body: { category: a.category, limit_minutes: a.limit_minutes } });
          msg.className = "ok"; msg.textContent = "Salvo.";
        } catch (e) { msg.className = "error"; msg.textContent = e.message; }
      }), msg),
    codeCard(d), addForm(), removeForm(d));
}

function removeForm(d) {
  const confirmName = h("input", { required: true, autocomplete: "off" });
  return onSubmit(h("form", { class: "card" }, h("h2", {}, "Excluir computador"),
    h("p", { class: "muted" }, `Apaga também todo o histórico dele, sem volta. Para confirmar, digite “${d.name}”.`),
    h("div", { class: "fields" }, field("Nome", confirmName)), h("button", { class: "danger" }, "Excluir")), async () => {
    if (confirmName.value.trim() !== d.name) throw new Error("O nome não confere.");
    await api(`devices?id=eq.${d.id}`, { method: "DELETE" });
    await home();
  });
}

function start() {
  if (session && server) home().catch(fail); else loginView();
}
start();
