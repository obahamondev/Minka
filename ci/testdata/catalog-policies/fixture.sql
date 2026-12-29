-- Only the API and storage metadata needed by the checked SQL. These are
-- synthetic sessions, not JWT verification or a Supabase installation.
do $$
begin
  if inet_server_addr() is not null or current_setting('listen_addresses') <> ''
     or current_user <> 'catalog_setup' then
    raise exception 'A private, socket-only cluster is required';
  end if;
end $$;

create role authenticated login nosuperuser noinherit nocreatedb nocreaterole noreplication nobypassrls;
create role anon login nosuperuser noinherit nocreatedb nocreaterole noreplication nobypassrls;
create schema auth;
create schema storage;
create schema checks;
grant usage on schema auth, storage, checks to anon, authenticated;
create table auth.users (id uuid primary key);
insert into auth.users values
  ('11111111-1111-4111-8111-111111111111'),
  ('22222222-2222-4222-8222-222222222222');

create function auth.jwt() returns jsonb language sql stable security invoker
  as $$ select coalesce(nullif(current_setting('request.jwt.claims',true), '')::jsonb, '{}'::jsonb) $$;
create function auth.uid() returns uuid language sql stable security invoker
  as $$ select (auth.jwt()->>'sub')::uuid $$;

create table storage.buckets (
  id text primary key, name text unique not null, public boolean not null,
  file_size_limit bigint, allowed_mime_types text[]
);
create table storage.objects (
  bucket_id text not null references storage.buckets(id),
  name text not null, owner_id text, primary key (bucket_id, name)
);
alter table storage.objects enable row level security;
-- Wide object privileges make the migration's policies responsible for access.
grant select, insert, update, delete on storage.objects to authenticated, anon;

create function checks.client(expected name) returns void language plpgsql security invoker as $$
begin
  if current_user <> expected or session_user <> expected
     or exists (select 1 from pg_roles where rolname=current_user and (rolsuper or rolbypassrls))
     or not row_security_active('public.catalog_items')
     or not row_security_active('storage.objects') then
    raise exception 'Expected a direct connection with RLS active for %', expected;
  end if;
end $$;

-- A denied read/update can legitimately affect zero rows. Insert denial
-- must raise 42501. Duplicate keys and unrelated SQL failures are never success.
create function checks.denied(statement text, allow_empty boolean default false)
returns void language plpgsql security invoker as $$
declare affected bigint;
begin
  begin
    execute statement;
    get diagnostics affected = row_count;
  exception when insufficient_privilege then
    return;
  end;
  if not allow_empty or affected <> 0 then
    raise exception 'Unexpected access by % in %', current_user, statement;
  end if;
end $$;
