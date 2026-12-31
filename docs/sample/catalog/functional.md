# Functional overview

example · catalog · CAT-17 · r1  
Proposed design · sha256:7cf1fe9f8b457e509432030821411938562d3263de3f6d944bd868f9063f4e97

## Summary

- A reader can tell whether a catalog item exists while an additive schema change is in progress.

## Actors

- Catalog reader
- Release reviewer

## find · Catalog reader

- Look up an item in the current catalog.
- An item identifier → The visible item or a clear missing-item response.
- AC-01, AC-02  ·  reader, lookup, records

## compatibility · Release reviewer

- Check the result before retiring the previous reader.
- A record that predates the schema change → Both readers return the same identifier.
- AC-03  ·  lookup, records

## Scope exclusions

- No catalog mutations or destructive schema changes.
