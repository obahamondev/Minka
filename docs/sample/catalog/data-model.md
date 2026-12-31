# Data model

example · catalog · CAT-17 · r1  
Proposed design · sha256:7cf1fe9f8b457e509432030821411938562d3263de3f6d944bd868f9063f4e97

## Catalog · supabase

- Group the items in each accessible collection.
- Existing retention policy
- AC-01
- id · uuid · internal · PK · Stable collection identifier

## Catalog item · supabase

- Identify each record across application revisions.
- Existing retention policy
- AC-01, AC-02, AC-03
- id · uuid · internal · PK · Stable before and after expansion
- catalog_id · uuid · internal · FK → catalog.id (N:1) · Must reference a visible catalog
