"use strict";

const params = new URLSearchParams(location.hash.slice(1));

async function api(path, body) {
  let res;
  try {
    res = await fetch("/api/" + path, {
      method: body ? "POST" : "GET", headers: { "X-Key": params.get("k") || "" }, body: body && JSON.stringify(body),
    });
  } catch {
    throw new Error("O Tempo de Tela não está respondendo. Abra de novo pelo ícone perto do relógio.");
  }
  const data = await res.json();
  if (!res.ok) throw new Error(data.error);
  return data;
}

const reportEl = document.getElementById("report"), configEl = document.getElementById("config");
const toggle = document.getElementById("toggle");
let status, report;

function show(config) {
  reportEl.hidden = config;
  configEl.hidden = !config;
  toggle.textContent = config ? "Ver relatório" : "Configurações (pais)";
  if (config) renderConfig().catch(fail); else report?.refresh();
}

function fail(e) { configEl.replaceChildren(h("p", { class: "card error" }, e.message)); configEl.hidden = false; reportEl.hidden = true; }

async function renderConfig() {
  status = await api("status");
  const today = iso(new Date());
  const pin = h("input", { type: "password", autocomplete: "off", required: true, minlength: 4 });
  const pinCard = h("div", { class: "card" }, h("h2", {}, status.pin_set ? "PIN dos pais" : "Crie o PIN dos pais"),
    h("p", { class: "muted" }, status.pin_set ? "Digite o PIN para salvar qualquer mudança." :
      "Ele protege esta tela. O PIN passa a valer quando você salvar os limites ou conectar ao painel. Anote-o."), pin);
  const needPin = () => { if (!pin.reportValidity()) throw new Error("Digite o PIN (mínimo de 4 caracteres)."); return pin.value; };
  const parts = [pinCard];

  if (status.paired) {
    const when = status.last_sync ? new Date(status.last_sync).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" }) : "ainda não";
    parts.push(onSubmit(h("form", { class: "card" }, h("h2", {}, `Conectado como “${status.name}”`),
      h("p", { class: "muted" }, "Os limites e os tipos de app são definidos no painel dos pais."),
      h("p", {}, `Última sincronização: ${when}`), status.sync_error && h("p", { class: "error" }, `Falha na sincronização: ${status.sync_error}`),
      h("button", { class: "danger" }, "Desconectar do painel")), async () => {
      await api("unpair", { pin: needPin() });
      await renderConfig();
    }));
  } else {
    const form = limitsForm(status.limits);
    parts.push(onSubmit(h("form", { class: "card" }, h("h2", {}, "Limites por dia"),
      h("p", { class: "muted" }, "Em minutos. Deixe vazio para não ter limite."), form.el, h("button", { class: "primary" }, "Salvar limites")),
    async () => { await api("limits", { pin: needPin(), limits: form.value() }); status.limits = form.value(); return "Limites salvos."; }));

    const url = h("input", { type: "url", required: true, value: status.preset.url, placeholder: "https://….supabase.co" });
    const key = h("input", { required: true, value: status.preset.key, placeholder: "sb_publishable_…" });
    const code = h("input", { required: true, value: status.preset.code, autocomplete: "off" });
    parts.push(onSubmit(h("form", { class: "card" }, h("h2", {}, "Conectar ao painel dos pais"),
      h("p", { class: "muted" }, "Digite o código gerado no painel. O servidor já vem preenchido. Os limites e tipos de app daqui são levados para lá, e passam a ser mudados só no painel."),
      h("div", { class: "fields" }, field("Código do painel", code), field("Endereço do servidor", url), field("Chave publicável", key)),
      h("button", { class: "primary" }, "Conectar")), async () => {
      await api("pair", { pin: needPin(), url: url.value, key: key.value, code: code.value });
      await renderConfig();
    }));

    const { apps } = await api(`report?from=${today}&to=${today}`);
    const msg = h("p", { role: "status" });
    parts.push(h("div", { class: "card" }, h("h2", {}, "Apps"), appsTable(apps, async (app) => {
      try { await api("app", { pin: needPin(), app }); msg.className = "ok"; msg.textContent = "Salvo."; }
      catch (e) { msg.className = "error"; msg.textContent = e.message; }
    }), msg));
  }
  configEl.replaceChildren(...parts);
}

toggle.addEventListener("click", () => show(configEl.hidden));

(async () => {
  try { status = await api("status"); } catch (e) { return fail(e); }
  report = createReport(reportEl, { limits: () => status.limits, load: async (from, to) => {
    status = await api("status");
    return api(`report?from=${from}&to=${to}`);
  } });
  setInterval(() => { if (!document.hidden && !reportEl.hidden) report.refresh(); }, 60000);
  if (!status.pin_set || params.has("config")) show(true);
})();
