# F37 · Migration history and upgrade jobs

`db.Migrate` holds a database advisory lock for the whole upgrade. Two callers on the same database run one after the other.

After migration `00062`, each applied migration has a SHA-256 in `migration_checksums`. A later migrate refuses to continue when a stored checksum or filename no longer matches the file in this build. Applied migration files on main are not rewritten.

An upgrade that stops after the previous schema can be resumed by calling `Migrate` again. Goose applies each pending version once. Audit rows written before the resume stay.

A migration whose down step cannot restore business data is recovered by restore from backup, not by an automatic rewrite. `00062` itself can be rolled back in a disposable test database by dropping `migration_checksums`.

## Proof

`TestF37MigrationGuard`:

- a changed stored checksum is refused
- two runners finish on the current schema, with one version row and one checksum row per migration
- a database left on the previous schema resumes to the current schema and keeps the audit row written before the resume

CI runs that test with `SPJ_REQUIRE_DB_TESTS=1`.
