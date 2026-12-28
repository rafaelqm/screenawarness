// Envia as notificações do painel. Só o banco chama esta função, com o token de
// private.push_config; por isso ela é publicada com verify_jwt desligado.
import postgres from "npm:postgres@3.4.7";
import webpush from "npm:web-push@3.6.7";

const sql = postgres(Deno.env.get("SUPABASE_DB_URL")!, { prepare: false, max: 2 });

type Subscription = { endpoint: string; p256dh: string; auth: string; fresh: boolean };
type Event = { owner: string; endpoint?: string; name?: string; kind: string; at: string };

async function config() {
  const [c] = await sql`select token, vapid_public, vapid_private from private.push_config`;
  if (c.vapid_public) return c;
  const k = webpush.generateVAPIDKeys();
  await sql`update private.push_config set vapid_public = ${k.publicKey}, vapid_private = ${k.privateKey}
             where vapid_public is null`;
  return (await sql`select token, vapid_public, vapid_private from private.push_config`)[0];
}

async function send(c: Record<string, string>, s: Subscription, event: Event) {
  const { owner: _owner, endpoint: _endpoint, ...payload } = event;
  const r = webpush.generateRequestDetails(
    { endpoint: s.endpoint, keys: { p256dh: s.p256dh, auth: s.auth } }, JSON.stringify(payload),
    {
      vapidDetails: { subject: "https://screenawarness.vercel.app", publicKey: c.vapid_public, privateKey: c.vapid_private },
      TTL: 12 * 3600, urgency: "high",
    });
  // Uma inscrição recém-criada às vezes é recusada como se não existisse. Na primeira
  // hora ela ganha outras tentativas e não é apagada.
  const waits = s.fresh ? [3000, 8000] : [];
  let res: Response, gone: boolean;
  while (true) {
    res = await fetch(r.endpoint, { method: "POST", headers: r.headers as HeadersInit, body: r.body, signal: AbortSignal.timeout(10000) });
    await res.body?.cancel();
    gone = res.status === 404 || res.status === 410;
    if (!gone || !waits.length) break;
    await new Promise((ok) => setTimeout(ok, waits.shift()));
  }
  // O aparelho cancelou a inscrição ou desinstalou o app.
  if (gone && !s.fresh) await sql`delete from public.push_subscriptions where endpoint = ${s.endpoint}`;
  if (!res.ok) console.error("envio recusado", new URL(s.endpoint).host, res.status);
  return res.status;
}

Deno.serve(async (req) => {
  const c = await config();
  if (req.headers.get("x-token") !== c.token) return new Response("não autorizado", { status: 401 });
  const events: Event[] = await req.json();
  const jobs = [];
  for (const e of events) {
    const subs = await sql<Subscription[]>`select endpoint, p256dh, auth, created_at > now() - interval '1 hour' as fresh from public.push_subscriptions
      where owner = ${e.owner} and (${e.endpoint ?? null}::text is null or endpoint = ${e.endpoint ?? null})`;
    for (const s of subs) {
      jobs.push(send(c, s, e).catch((err) => { console.error("falha no envio", new URL(s.endpoint).host, String(err)); return 0; }));
    }
  }
  return Response.json({ sent: await Promise.all(jobs) });
});
