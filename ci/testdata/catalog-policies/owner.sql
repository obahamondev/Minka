set request.jwt.claims = '{"sub":"11111111-1111-4111-8111-111111111111","is_anonymous":false}';
do $$
begin
  perform checks.client('authenticated');
  perform checks.denied($s$insert into public.catalog_items(name,description,owner_id)
    values ('Spoofed','Synthetic','22222222-2222-4222-8222-222222222222')$s$);
  perform checks.denied($s$update storage.buckets set public=true where id='catalog-files'$s$);
end $$;

insert into public.catalog_items(name,description)
  values ('Original','One synthetic item') returning id as item \gset
set fixture.item = :'item';

do $$
declare
  item_id uuid := current_setting('fixture.item')::uuid;
  principal text := auth.uid()::text;
  other text := '22222222-2222-4222-8222-222222222222';
  object_name text := principal || '/' || item_id::text || '/file.txt';
begin
  if not exists (select id from public.catalog_items where id=item_id and owner_id=auth.uid() and name='Original') then
    raise exception 'Owner cannot read the created item';
  end if;
  update public.catalog_items set name='Edited', description='Revised' where id=item_id;
  if not found or not exists (select id from public.catalog_items where id=item_id
      and owner_id=auth.uid() and name='Edited' and description='Revised' and updated_at>=created_at) then
    raise exception 'Owner edit not retained';
  end if;
  perform checks.denied(format('update public.catalog_items set owner_id=%L where id=%L',other,item_id));
  perform checks.denied('delete from public.catalog_items');
  perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',object_name,other));
  perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',other||'/'||item_id||'/file.txt',principal));
  perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',principal||'/'||item_id||'/other.txt',principal));
  perform checks.denied(format('insert into storage.objects values (''catalog-files'',%L,%L)',principal||'/00000000-0000-4000-8000-000000000000/file.txt',principal));
  insert into storage.objects(bucket_id,name,owner_id) values ('catalog-files',object_name,principal);
  if not exists (select 1 from storage.objects where bucket_id='catalog-files' and name=object_name and owner_id=principal) then
    raise exception 'Owner cannot read the private object';
  end if;
end $$;
\echo :item
