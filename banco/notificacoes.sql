-- Notificações no celular quando o computador fica online ou offline.
-- Rode depois de supabase.sql. Pode rodar de novo sem perder dados.
-- Se trocar de projeto, mude o endereço da função em private.push_config, abaixo.

create extension if not exists pg_cron;
create extension if not exists pg_net;

-- Aparelhos que pediram notificação.
create table if not exists public.push_subscriptions (
  endpoint    text primary key check (endpoint like 'https://%' and char_length(endpoint) < 2000),
  owner       uuid not null references auth.users(id) on delete cascade,
  p256dh      text not null check (char_length(p256dh) < 200),
  auth        text not null check (char_length(auth) < 100),
  created_at  timestamptz not null default now()
);
create index if not exists push_subscriptions_owner on public.push_subscriptions (owner);

-- Uma linha só. As chaves são criadas pela função avisar na primeira chamada.
create table if not exists private.push_config (
  id             boolean primary key default true check (id),
  function_url   text not null,
  token          text not null default replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''),
  vapid_public   text,
  vapid_private  text
);
insert into private.push_config (function_url)
values ('https://wiijkzzryjzqaaxbxcul.supabase.co/functions/v1/avisar') on conflict do nothing;

-- Último estado avisado de cada computador.
create table if not exists private.push_state (
  device_id  uuid primary key references public.devices(id) on delete cascade,
  online     boolean not null
);

alter table public.push_subscriptions enable row level security;
drop policy if exists push_owner on public.push_subscriptions;
create policy push_owner on public.push_subscriptions for all to authenticated
  using (owner = (select auth.uid())) with check (owner = (select auth.uid()));
revoke all on public.push_subscriptions from anon, authenticated;
grant select, delete on public.push_subscriptions to authenticated;

create or replace function private.send_push(p_events jsonb) returns void
language sql volatile set search_path = '' as $$
  select net.http_post(url := c.function_url, body := p_events,
           headers := jsonb_build_object('Content-Type', 'application/json', 'x-token', c.token),
           timeout_milliseconds := 20000)
    from private.push_config c;
$$;

-- Roda a cada minuto. Na primeira vez que vê um computador, só anota o estado.
create or replace function private.notify_presence() returns void
language plpgsql volatile set search_path = '' as $$
declare
  v_events jsonb;
begin
  with current_state as (
    select d.id, d.owner, d.name, d.last_seen, d.last_seen > now() - interval '5 minutes' as online
      from public.devices d where d.paired_at is not null
  ), changed as (
    select c.*, s.device_id is not null as known
      from current_state c left join private.push_state s on s.device_id = c.id
     where s.online is distinct from c.online
  ), saved as (
    insert into private.push_state (device_id, online) select id, online from changed
    on conflict (device_id) do update set online = excluded.online
  )
  select jsonb_agg(jsonb_build_object('owner', c.owner, 'name', c.name,
           'kind', case when c.online then 'online' else 'offline' end,
           'at', case when c.online
                   then (select max(p.started_at) from public.presence p where p.device_id = c.id)
                   else c.last_seen end))
    into v_events
    from changed c
   where c.known and exists (select 1 from public.push_subscriptions p where p.owner = c.owner);

  if v_events is not null then
    perform private.send_push(v_events);
  end if;
end $$;

-- Painel: chave pública que o navegador usa para se inscrever.
create or replace function public.push_key() returns text
language sql stable security definer set search_path = '' as
$$ select vapid_public from private.push_config $$;

-- Painel: inscreve este aparelho e manda uma notificação de confirmação só para ele.
create or replace function public.save_push(p_endpoint text, p_p256dh text, p_auth text) returns void
language plpgsql volatile security definer set search_path = '' as $$
begin
  if auth.uid() is null then
    raise exception 'entre no painel' using errcode = '42501';
  end if;
  insert into public.push_subscriptions (endpoint, owner, p256dh, auth)
  values (p_endpoint, auth.uid(), p_p256dh, p_auth)
  on conflict (endpoint) do update
    set owner = excluded.owner, p256dh = excluded.p256dh, auth = excluded.auth;
  perform private.send_push(jsonb_build_array(jsonb_build_object(
    'owner', auth.uid(), 'endpoint', p_endpoint, 'kind', 'welcome', 'at', now())));
end $$;

revoke execute on all functions in schema private from public, anon, authenticated;
revoke execute on function public.push_key()                  from public, anon, authenticated;
revoke execute on function public.save_push(text, text, text) from public, anon, authenticated;
grant execute on function public.push_key()                  to authenticated;
grant execute on function public.save_push(text, text, text) to authenticated;

select cron.schedule('avisar-presenca', '* * * * *', 'select private.notify_presence()');
select cron.schedule('limpar-historico-do-cron', '17 6 * * *',
  $$delete from cron.job_run_details where end_time < now() - interval '2 days'$$);
