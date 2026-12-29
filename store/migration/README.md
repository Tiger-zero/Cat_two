# SQLite schema

[`sqlite/LATEST.sql`](sqlite/LATEST.sql) initializes an empty Cat_two database. The current schema is `26.12.28` (SQLite file version `261228`). Supported single-account databases at `26.11.12`, `26.11.13`, `26.11.14` and `26.12.27` upgrade in one transaction. The first two also run the [cleanup migration](sqlite/26.11.14.sql), which preserves existing cleanup jobs and removes retired AI provider credentials.

The [daily review migration](sqlite/26.12.27.sql) adds an account and day key for each batch, including empty batches. Each memo ID and position is unique within its batch. Review rows hold no note bodies or attachments. Startup checks the required review columns and keys on databases at or beyond this version. An upgrade checks both the source and the resulting schema before updating the version markers.

The [body history migration](sqlite/26.12.28.sql) stores the previous Markdown in the transaction that changes it, starting with the first edit after upgrade. Metadata edits do not create snapshots. History is hidden in the trash and removed on permanent deletion. Versions expire after 30 days. Reads enforce this cutoff even before the next hourly cleanup. Existing volume backups may still contain older text.

Before upgrading, back up the complete volume with the application stopped or take a consistent snapshot. Use the matching backup and image for rollback. An incompatible database requires its original image and a separate volume for the new instance. [Deployment and backup](../../.agents/skills/cat-two-product-development/references/deployment.md#备份和升级)
