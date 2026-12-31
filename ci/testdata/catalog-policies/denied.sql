-- A guest with the real owner's UUID exercises is_anonymous separately
-- from ownership. The anon role has no JWT at all.
set fixture.actor = :'actor';
set fixture.item = :'item';
select case :'actor'
  when 'second' then '{"sub":"22222222-2222-4222-8222-222222222222","is_anonymous":false}'
  when 'guest' then '{"sub":"11111111-1111-4111-8111-111111111111","is_anonymous":true}'
  when 'anon' then '{}'
  end as claims \gset
set request.jwt.claims = :'claims';

do $$
declare
  actor text := current_setting('fixture.actor');
  item_id uuid := current_setting('fixture.item')::uuid;
  owner text := '11111111-1111-4111-8111-111111111111';
  object_name text := owner || '/' || item_id::text || '/file.txt';
begin
  perform checks.client(case when actor='anon' then 'anon'::name else 'authenticated'::name end);
  perform checks.denied('select id from public.catalog_items',true);
  perform checks.denied(format('select description from public.catalog_items where id=%L',item_id),true);
  perform checks.denied(format('update public.catalog_items set name=''Changed'' where id=%L',item_id),true);
  perform checks.denied('delete from public.catalog_items',true);
  perform checks.denied(format('insert into public.catalog_items(name,description,owner_id) values (''Spoofed'',''Bad'',%L)',owner));
  if actor <> 'second' then
    perform checks.denied($s$insert into public.catalog_items(name,description) values ('Anonymous','Bad')$s$);
  end if;

  perform checks.denied('select name from storage.objects',true);
  perform checks.denied(format('update storage.objects set name=''changed'' where name=%L',object_name),true);
  perform checks.denied(format('delete from storage.objects where name=%L',object_name),true);
  perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',object_name,owner));
  if actor='second' then
    -- The path and metadata both match the caller, but this item belongs to someone else.
    perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',
      auth.uid()::text||'/'||item_id::text||'/file.txt',auth.uid()::text));
  end if;
end $$;
