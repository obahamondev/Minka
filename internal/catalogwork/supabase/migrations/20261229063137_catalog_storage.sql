-- The storage service owns object metadata. Only policies and the dedicated
-- bucket are created here. Existing unrelated buckets retain their policy.
do $check$
begin
  if not (select relrowsecurity from pg_catalog.pg_class where oid = 'storage.objects'::regclass) then
    raise exception 'Storage row security is required';
  end if;
end;
$check$;

insert into storage.buckets (id, name, public, file_size_limit, allowed_mime_types)
  values ('catalog-files','catalog-files',false,65536,array['text/plain']::text[]);

-- A different permissive policy must never share this bucket with another
-- caller. This extra guard changes no other bucket's access.
create policy catalog_files_scope on storage.objects as restrictive for all to public
  using (bucket_id <> 'catalog-files' or (
    owner_id = (select auth.uid()::text) and (select auth.jwt()->>'is_anonymous') = 'false'
    and exists (select 1 from public.catalog_items i
      where i.owner_id = (select auth.uid())
        and storage.objects.name = i.owner_id::text || '/' || i.id::text || '/file.txt')
  ))
  with check (bucket_id <> 'catalog-files' or (
    owner_id = (select auth.uid()::text) and (select auth.jwt()->>'is_anonymous') = 'false'
    and exists (select 1 from public.catalog_items i
      where i.owner_id = (select auth.uid())
        and storage.objects.name = i.owner_id::text || '/' || i.id::text || '/file.txt')
  ));
create policy catalog_files_read on storage.objects for select to authenticated
  using (bucket_id = 'catalog-files' and owner_id = (select auth.uid()::text));
create policy catalog_files_create on storage.objects for insert to authenticated
  with check (bucket_id = 'catalog-files' and owner_id = (select auth.uid()::text));
