# Design Documents

This archive preserves design records inherited from Memos and their historical status labels.
The [Cat_two development guide](../../SKILL.md) describes current development practices.

A design document records a decision and the reasoning behind it. Source code, tests, and package `README.md` or `doc.go` files describe current
behavior; a design document does not have to.

## Lifecycle

- **Draft.** A design that is not yet shipped in a tagged release may change freely, even after its code is merged. Keep it in step with the
  implementation until the release, because the design itself often changes while a feature settles.
- **Implemented.** Once the feature ships in a release, set `Status: Implemented` and freeze the body. Do not edit it to track later code changes.
- **Amendments.** When a later release changes a frozen design, add or extend a dated `## Amendments` section at the end that states what changed and why.
  Leave the original body intact, so the original rationale stays readable. A change large enough to need its own rationale gets a new design document
  that links back to the one it replaces.

## Index

Implemented, awaiting release:

- [Markup: image annotation and saving](drawing-annotation-and-recovery.md)

Implemented and frozen:

- [API abuse controls](api-abuse-controls.md)
- [Declarative configuration](declarative-configuration.md)
- [Memo attachment and image filters](memo-attachment-filters.md)
- [Memos Export Format](memos-export-format.md), including the versioned schemas under `memo-export/`
- [Multi-Spaces](multi-spaces.md)
- [Unique email](unique-email.md)
- [User usage limits](user-usage-limits.md)

## Historical database compatibility

As of 2026-11-24, Cat_two supports and verifies SQLite only. The [MariaDB compatibility design](mariadb-compatibility-testing.md) preserves the earlier multi-database decisions and test results. See the [current storage verification policy](../../SKILL.md#验证).

## Historical links

- The Unique Email design cites `signup-abuse-controls.md` as “Signup Abuse Controls.” The file is absent from the recorded repository history. The archived API Abuse Controls design describes the [signup policy seam](api-abuse-controls.md#signup-policy-seam).
