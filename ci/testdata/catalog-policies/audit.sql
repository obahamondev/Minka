-- Inspect the resulting database independently of the actors' visibility.
set fixture.item = :'item';
do $$
declare
  item_id uuid := current_setting('fixture.item')::uuid;
  owner uuid := '11111111-1111-4111-8111-111111111111';
begin
  if (select count(*) from public.catalog_items) <> 1
     or not exists (select 1 from public.catalog_items where id=item_id and owner_id=owner and name='Edited' and description='Revised')
     or (select count(*) from storage.objects) <> 1
     or not exists (select 1 from storage.objects where bucket_id='catalog-files' and owner_id=owner::text
       and name=owner::text||'/'||item_id::text||'/file.txt')
     or (select count(*) from storage.buckets) <> 1
     or exists (select 1 from storage.buckets where public) then
    raise exception 'Unexpected change to the catalog or storage';
  end if;
end $$;
