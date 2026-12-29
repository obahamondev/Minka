do $$
declare col text;
begin
  if not (select relrowsecurity and relforcerowsecurity from pg_class where oid='public.catalog_items'::regclass)
     or not (select relrowsecurity from pg_class where oid='storage.objects'::regclass)
     or has_table_privilege('authenticated','public.catalog_items','DELETE,TRUNCATE,TRIGGER,REFERENCES')
     or has_any_column_privilege('anon','public.catalog_items','SELECT,INSERT,UPDATE,REFERENCES')
     or has_table_privilege('anon','public.catalog_items','DELETE,TRUNCATE,TRIGGER')
     or has_schema_privilege('authenticated','minka_catalog_private','USAGE')
     or has_schema_privilege('anon','minka_catalog_private','USAGE') then
    raise exception 'Incorrect table or schema privileges';
  end if;
  foreach col in array array['id','owner_id','name','description','created_at','updated_at'] loop
    if not has_column_privilege('authenticated','public.catalog_items',col,'SELECT')
       or has_column_privilege('authenticated','public.catalog_items',col,'INSERT') <> (col in ('name','description'))
       or has_column_privilege('authenticated','public.catalog_items',col,'UPDATE') <> (col in ('name','description')) then
      raise exception 'Wrong grants for %', col;
    end if;
  end loop;
  if not exists (select 1 from storage.buckets where id='catalog-files' and name=id
      and not public and file_size_limit=65536 and allowed_mime_types=array['text/plain']) then
    raise exception 'Expected a private text-only bucket capped at 65536 bytes';
  end if;
end $$;
