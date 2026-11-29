# SQLite schema

[`sqlite/LATEST.sql`](sqlite/LATEST.sql) initializes an empty Cat_two database. The current schema is `26.11.14`. A supported single-account database at `26.11.12` or `26.11.13` upgrades in one transaction. Startup preserves live and trashed notes and existing attachment cleanup jobs. The upgrade also removes the retired AI provider configuration, which could contain provider credentials. [Migration](sqlite/26.11.14.sql)

Before upgrading, back up the complete volume with the application stopped or take a consistent snapshot. Use the matching backup and image for rollback. An incompatible database requires its original image and a separate volume for the new instance. [Deployment and backup](../../.agents/skills/cat-two-product-development/references/deployment.md#备份和升级)
