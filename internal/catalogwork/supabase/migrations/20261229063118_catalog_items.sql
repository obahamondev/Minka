-- CAT-18, isolated application only. Apply once under separate review.
-- An existing table or schema is an error. Never adopt another app's data.
create schema minka_catalog_private;
revoke all on schema minka_catalog_private from public, anon, authenticated;

create table public.catalog_items (
  id uuid primary key default gen_random_uuid(),
  owner_id uuid not null default auth.uid() references auth.users(id),
  name text not null check (
    char_length(name) between 1 and 100 and name = btrim(name)
    and name !~ '[[:cntrl:]<>]'
  ),
  description text not null check (
    char_length(description) between 1 and 1000 and description = btrim(description)
    and description !~ '[[:cntrl:]<>]'
  ),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index catalog_owner_items on public.catalog_items(owner_id, created_at desc, id);
alter table public.catalog_items enable row level security;
alter table public.catalog_items force row level security;
revoke all on public.catalog_items from public, anon, authenticated;
grant select (id,owner_id,name,description,created_at,updated_at),
      insert (name,description), update (name,description)
    on public.catalog_items to authenticated;

create policy catalog_owner_read on public.catalog_items for select to authenticated
  using (owner_id = (select auth.uid()) and (select auth.jwt()->>'is_anonymous') = 'false');
create policy catalog_owner_create on public.catalog_items for insert to authenticated
  with check (owner_id = (select auth.uid()) and (select auth.jwt()->>'is_anonymous') = 'false');
create policy catalog_owner_edit on public.catalog_items for update to authenticated
  using (owner_id = (select auth.uid()) and (select auth.jwt()->>'is_anonymous') = 'false')
  with check (owner_id = (select auth.uid()) and (select auth.jwt()->>'is_anonymous') = 'false');

create function minka_catalog_private.touch_item() returns trigger
language plpgsql security invoker set search_path = '' as $body$
begin
  new.updated_at := statement_timestamp();
  return new;
end;
$body$;
revoke all on function minka_catalog_private.touch_item() from public, anon, authenticated;
create trigger catalog_items_updated before update on public.catalog_items
  for each row execute function minka_catalog_private.touch_item();
