-- Tempo de Tela: banco no Supabase.
-- Cole este arquivo inteiro em SQL Editor > New query e clique em Run.
-- Pode ser executado mais de uma vez sem apagar dados.

-- ---------------------------------------------------------------- tabelas

create table if not exists public.devices (
  id                    uuid primary key default gen_random_uuid(),
  owner                 uuid not null default auth.uid() references auth.users(id) on delete cascade,
  name                  text not null check (char_length(name) between 1 and 80),
  -- limites em minutos por dia; null = sem limite
  games_limit_weekday   int check (games_limit_weekday between 1 and 1440),
  games_limit_weekend   int check (games_limit_weekend between 1 and 1440),
  total_limit_weekday   int check (total_limit_weekday between 1 and 1440),
  total_limit_weekend   int check (total_limit_weekend between 1 and 1440),
  warn_before_minutes   int not null default 10 check (warn_before_minutes between 0 and 120),
  repeat_minutes        int not null default 15 check (repeat_minutes between 1 and 240),
  app_version           text,
  paired_at             timestamptz,
  last_seen             timestamptz,
  created_at            timestamptz not null default now()
);

create table if not exists public.apps (
  device_id      uuid not null references public.devices(id) on delete cascade,
  app_key        text not null check (char_length(app_key) between 1 and 120),
  name           text not null check (char_length(name) between 1 and 120),
  detected_game  boolean not null default false,
  -- escolha do pai; null = usar a detecção automática
  category       text check (category in ('game', 'other', 'ignored')),
  limit_minutes  int check (limit_minutes between 1 and 1440),
  primary key (device_id, app_key)
);

create table if not exists public.usage (
  device_id  uuid not null,
  day        date not null,
  hour       smallint not null check (hour between 0 and 23),
  app_key    text not null,
  seconds    int not null check (seconds between 0 and 3600),
  primary key (device_id, day, hour, app_key),
  foreign key (device_id, app_key) references public.apps(device_id, app_key) on delete cascade
);

create table if not exists public.alerts (
  device_id      uuid not null references public.devices(id) on delete cascade,
  at             timestamptz not null,
  day            date not null,
  kind           text not null check (kind in ('soon', 'over')),
  scope          text not null check (char_length(scope) <= 130),
  used_seconds   int not null,
  limit_minutes  int not null,
  primary key (device_id, at, scope)
);
create index if not exists alerts_day on public.alerts (device_id, day);

-- Períodos em que o monitoramento esteve rodando. O app dá sinal a cada 2 minutos.
create table if not exists public.presence (
  device_id   uuid not null references public.devices(id) on delete cascade,
  started_at  timestamptz not null,
  ended_at    timestamptz not null,
  primary key (device_id, started_at)
);

-- Segredos ficam fora do schema público, que é o único exposto pela API.
create schema if not exists private;
revoke all on schema private from public, anon, authenticated;

create table if not exists private.device_secrets (
  device_id        uuid primary key references public.devices(id) on delete cascade,
  token_hash       text unique,
  pair_hash        text unique,
  pair_expires_at  timestamptz
);

-- ------------------------------------------------------------- permissões

alter table public.devices enable row level security;
alter table public.apps    enable row level security;
alter table public.usage   enable row level security;
alter table public.alerts  enable row level security;
alter table public.presence enable row level security;

drop policy if exists devices_owner on public.devices;
create policy devices_owner on public.devices for all to authenticated
  using (owner = (select auth.uid())) with check (owner = (select auth.uid()));

drop policy if exists apps_owner on public.apps;
create policy apps_owner on public.apps for all to authenticated
  using (device_id in (select id from public.devices where owner = (select auth.uid())))
  with check (device_id in (select id from public.devices where owner = (select auth.uid())));

drop policy if exists usage_owner on public.usage;
create policy usage_owner on public.usage for select to authenticated
  using (device_id in (select id from public.devices where owner = (select auth.uid())));

drop policy if exists alerts_owner on public.alerts;
create policy alerts_owner on public.alerts for select to authenticated
  using (device_id in (select id from public.devices where owner = (select auth.uid())));

drop policy if exists presence_owner on public.presence;
create policy presence_owner on public.presence for select to authenticated
  using (device_id in (select id from public.devices where owner = (select auth.uid())));

revoke all on public.devices, public.apps, public.usage, public.alerts, public.presence from anon, authenticated;
grant select, delete on public.devices to authenticated;
grant update (name, games_limit_weekday, games_limit_weekend, total_limit_weekday,
              total_limit_weekend, warn_before_minutes, repeat_minutes)
  on public.devices to authenticated;
grant select on public.apps, public.usage, public.alerts, public.presence to authenticated;
grant update (category, limit_minutes) on public.apps to authenticated;

-- ---------------------------------------------------------------- funções

create or replace function private.sha256_hex(v text) returns text
language sql immutable set search_path = '' as
$$ select encode(sha256(convert_to(v, 'UTF8')), 'hex') $$;

-- 8 caracteres sem letras que se confundem (0/O, 1/I/L, U/V).
create or replace function private.random_code() returns text
language plpgsql volatile set search_path = '' as $$
declare
  alphabet constant text := '23456789ABCDEFGHJKMNPQRSTVWXYZ';
  raw bytea;
  b int;
  v_out text := '';
begin
  while char_length(v_out) < 8 loop
    raw := sha256(uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()));
    for i in 0..31 loop
      b := get_byte(raw, i);
      if b < 240 and char_length(v_out) < 8 then  -- 240 = 8 * 30: sem viés
        v_out := v_out || substr(alphabet, b % 30 + 1, 1);
      end if;
    end loop;
  end loop;
  return v_out;
end $$;

-- Painel: cria um computador (p_device null) ou gera outro código para um existente.
create or replace function public.create_pair_code(p_name text default null, p_device uuid default null)
returns jsonb
language plpgsql security definer set search_path = '' as $$
declare
  v_id uuid;
  v_code text := private.random_code();
begin
  if auth.uid() is null then
    raise exception 'login necessário' using errcode = '42501';
  end if;
  if p_device is null then
    insert into public.devices (owner, name) values (auth.uid(), trim(p_name)) returning id into v_id;
  else
    select id into v_id from public.devices where id = p_device and owner = auth.uid();
    if v_id is null then
      raise exception 'computador não encontrado' using errcode = 'P0002';
    end if;
  end if;
  insert into private.device_secrets (device_id, pair_hash, pair_expires_at)
  values (v_id, private.sha256_hex(v_code), now() + interval '24 hours')
  on conflict (device_id) do update
    set pair_hash = excluded.pair_hash, pair_expires_at = excluded.pair_expires_at;
  return jsonb_build_object('device_id', v_id, 'code', v_code);
end $$;

-- App do Windows: troca o código (uso único, 24 h) por um token permanente. Na
-- primeira conexão, aproveita os limites já definidos no computador, a não ser
-- que o painel já tenha algum.
create or replace function public.pair_device(p_code text, p_limits jsonb default null) returns jsonb
language plpgsql security definer set search_path = '' as $$
declare
  v_id uuid;
  v_name text;
  v_token text := replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');
begin
  update private.device_secrets
     set token_hash = private.sha256_hex(v_token), pair_hash = null, pair_expires_at = null
   where pair_hash = private.sha256_hex(upper(regexp_replace(p_code, '[^0-9A-Za-z]', '', 'g')))
     and pair_expires_at > now()
  returning device_id into v_id;
  if v_id is null then
    raise exception 'código inválido ou vencido' using errcode = '22023';
  end if;
  update public.devices d
     set games_limit_weekday = (p_limits->>'games_limit_weekday')::int,
         games_limit_weekend = (p_limits->>'games_limit_weekend')::int,
         total_limit_weekday = (p_limits->>'total_limit_weekday')::int,
         total_limit_weekend = (p_limits->>'total_limit_weekend')::int,
         warn_before_minutes = coalesce((p_limits->>'warn_before_minutes')::int, d.warn_before_minutes),
         repeat_minutes = coalesce((p_limits->>'repeat_minutes')::int, d.repeat_minutes)
   where id = v_id and paired_at is null and p_limits is not null
     and coalesce(games_limit_weekday, games_limit_weekend, total_limit_weekday, total_limit_weekend) is null;
  update public.devices set paired_at = now(), last_seen = now() where id = v_id returning name into v_name;
  return jsonb_build_object('token', v_token, 'name', v_name);
end $$;

-- App do Windows: envia o uso e recebe limites, categorias e o que o servidor já
-- tem do dia. Os segundos são totais da hora, nunca diferenças, então repetir um
-- envio não duplica nada, e greatest() impede que um total diminua.
create or replace function public.agent_sync(p_token text, p_payload jsonb) returns jsonb
language plpgsql security definer set search_path = '' as $$
declare
  v_id uuid;
  v_day date := (p_payload->>'today')::date;
begin
  select device_id into v_id from private.device_secrets
   where token_hash = private.sha256_hex(p_token);
  if v_id is null then
    raise exception 'computador desconectado' using errcode = '42501';
  end if;
  if jsonb_array_length(coalesce(p_payload->'usage', '[]')) > 5000
     or jsonb_array_length(coalesce(p_payload->'apps', '[]')) > 1000
     or jsonb_array_length(coalesce(p_payload->'alerts', '[]')) > 1000 then
    raise exception 'envio grande demais' using errcode = '22023';
  end if;

  -- Tipo e limite do computador só valem para app novo; depois, manda o painel.
  insert into public.apps (device_id, app_key, name, detected_game, category, limit_minutes)
  select distinct on (a.key) v_id, a.key, left(a.name, 120), coalesce(a.game, false), a.category, a.limit_minutes
    from jsonb_to_recordset(coalesce(p_payload->'apps', '[]'))
         as a(key text, name text, game boolean, category text, limit_minutes int)
  on conflict (device_id, app_key) do update
    set name = excluded.name, detected_game = excluded.detected_game;

  insert into public.usage (device_id, day, hour, app_key, seconds)
  select v_id, u.day, u.hour, u.app, max(least(u.seconds, 3600))
    from jsonb_to_recordset(coalesce(p_payload->'usage', '[]'))
         as u(day date, hour smallint, app text, seconds int)
   where u.day between current_date - 60 and current_date + 2
     and exists (select 1 from public.apps a where a.device_id = v_id and a.app_key = u.app)
   group by u.day, u.hour, u.app
  on conflict (device_id, day, hour, app_key) do update
    set seconds = greatest(public.usage.seconds, excluded.seconds);

  insert into public.alerts (device_id, at, day, kind, scope, used_seconds, limit_minutes)
  select v_id, x.at, x.day, x.kind, x.scope, x.used_seconds, x.limit_minutes
    from jsonb_to_recordset(coalesce(p_payload->'alerts', '[]'))
         as x(at timestamptz, day date, kind text, scope text, used_seconds int, limit_minutes int)
  on conflict do nothing;

  update public.devices
     set last_seen = now(), app_version = left(p_payload->>'version', 40)
   where id = v_id;

  -- Continua o período atual ou, depois de 5 minutos sem sinal, abre outro.
  update public.presence p set ended_at = now()
   where p.device_id = v_id and p.ended_at > now() - interval '5 minutes'
     and p.started_at = (select max(q.started_at) from public.presence q where q.device_id = v_id);
  if not found then
    insert into public.presence (device_id, started_at, ended_at) values (v_id, now(), now())
    on conflict do nothing;
  end if;

  return jsonb_build_object(
    'limits', (select to_jsonb(d) - 'id' - 'owner' - 'created_at' - 'paired_at' - 'last_seen' - 'app_version'
                 from public.devices d where d.id = v_id),
    'apps', (select coalesce(jsonb_agg(jsonb_build_object('key', app_key, 'name', name,
               'game', detected_game, 'category', category, 'limit_minutes', limit_minutes)), '[]')
               from public.apps where device_id = v_id),
    'usage', (select coalesce(jsonb_agg(jsonb_build_object('day', day, 'hour', hour, 'app', app_key,
               'seconds', seconds)), '[]')
                from public.usage where device_id = v_id and day = v_day));
end $$;

-- Painel: tudo o que o relatório precisa em uma chamada. Roda com as permissões
-- de quem chama, então só enxerga os computadores da própria conta.
create or replace function public.usage_report(p_device uuid, p_from date, p_to date) returns jsonb
language sql stable security invoker set search_path = '' as $$
  select jsonb_build_object(
    'apps', (select coalesce(jsonb_agg(jsonb_build_object('key', app_key, 'name', name,
               'game', detected_game, 'category', category, 'limit_minutes', limit_minutes)), '[]')
               from public.apps where device_id = p_device),
    'usage', (select coalesce(jsonb_agg(jsonb_build_object('day', day, 'hour', hour, 'app', app_key,
               'seconds', seconds)), '[]')
                from public.usage where device_id = p_device and day between p_from and p_to),
    'alerts', (select coalesce(jsonb_agg(jsonb_build_object('at', at, 'day', day, 'kind', kind,
               'scope', scope, 'used_seconds', used_seconds, 'limit_minutes', limit_minutes) order by at), '[]')
                from public.alerts where device_id = p_device and day between p_from and p_to),
    -- Um dia de folga de cada lado: quem sabe o fuso horário é o navegador.
    'presence', (select coalesce(jsonb_agg(jsonb_build_object('from', started_at, 'to', ended_at) order by started_at), '[]')
                from public.presence where device_id = p_device
                 and ended_at >= p_from::timestamptz - interval '1 day'
                 and started_at < p_to::timestamptz + interval '2 days'))
$$;

revoke execute on all functions in schema private from public, anon, authenticated;
revoke execute on function public.create_pair_code(text, uuid)       from public, anon, authenticated;
revoke execute on function public.pair_device(text, jsonb)           from public, anon, authenticated;
revoke execute on function public.agent_sync(text, jsonb)            from public, anon, authenticated;
revoke execute on function public.usage_report(uuid, date, date)     from public, anon, authenticated;
grant execute on function public.create_pair_code(text, uuid)        to authenticated;
grant execute on function public.usage_report(uuid, date, date)      to authenticated;
grant execute on function public.pair_device(text, jsonb)            to anon, authenticated;
grant execute on function public.agent_sync(text, jsonb)             to anon, authenticated;

-- Avisa a API que há tabelas e funções novas.
notify pgrst, 'reload schema';
