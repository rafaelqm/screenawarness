"use strict";
// Recebe as notificações do painel. Não guarda páginas: o painel sempre abre atualizado.

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("push", (e) => {
  let d = {};
  try { d = e.data.json(); } catch { /* sem conteúdo */ }
  const time = new Date(d.at || Date.now()).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  const [title, body] = {
    online: [`${d.name} ficou online`, `Ligado e monitorando desde ${time}.`],
    offline: [`${d.name} ficou offline`, `Último sinal às ${time}. Desligado, hibernando, sem internet ou monitoramento encerrado.`],
    welcome: ["Notificações ligadas", "Você vai saber quando o computador ficar online ou offline."],
  }[d.kind] || ["Tempo de Tela", "Abra o painel para ver a novidade."];
  e.waitUntil(self.registration.showNotification(title, { body, icon: "icone-192.png", badge: "icone-aviso.png", lang: "pt-BR", timestamp: Date.parse(d.at) || Date.now() }));
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  e.waitUntil(self.clients.matchAll({ type: "window" }).then((list) => (list[0] ? list[0].focus() : self.clients.openWindow("./"))));
});
