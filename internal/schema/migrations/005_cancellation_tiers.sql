-- The sliding cancellation scale, which used to live in Go source.
--
-- It sat in school-config because it is the same text as the terms of
-- service, and the argument was that changing it should be a deploy and a
-- notice to customers rather than an afternoon's setting. That holds for
-- the wording; it does not hold for the numbers. An owner who decides a
-- 12-hour cancellation should cost 50% rather than 100% should not need a
-- developer, and every clone of this app wanting its own scale meant a
-- customer-specific build.
--
-- Rows are seeded from the configured scale the first time a school's
-- terms are read, so an existing deployment keeps charging exactly what it
-- charged before this table existed.
--
-- No foreign key to cancellations: a fee already taken is a fact about
-- that day's terms, and editing the scale afterwards must not rewrite what
-- somebody was charged.
CREATE TABLE cancellation_tiers (
    id           TEXT PRIMARY KEY,
    tenant_id    TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    within_hours REAL NOT NULL,
    fee_type     TEXT NOT NULL,
    fee_value    REAL NOT NULL,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- One rule per threshold. Two rows both claiming "under 12 hours" have no
-- defined winner, and a cancellation fee decided by row order is how a
-- customer gets charged a different amount than the page quoted.
CREATE UNIQUE INDEX cancellation_tiers_tenant_hours_unique
    ON cancellation_tiers (tenant_id, within_hours);

-- Whether this school's scale has been seeded from the configured one.
--
-- Emptiness cannot answer that question. An owner who deletes every rule
-- is stating a policy — we charge nothing for a late cancellation — and
-- inferring "not seeded yet" from an empty table put the factory scale
-- straight back on the next page load, quietly re-imposing fees they had
-- just removed.
ALTER TABLE tenants ADD COLUMN cancellation_tiers_seeded INTEGER NOT NULL DEFAULT 0;
