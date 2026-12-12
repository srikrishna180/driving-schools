-- What the school sells, out of the Go source and into the database.
--
-- Lessons and packages were literals in config.DriveAcademy, so adding a
-- package meant an edit, a build and a deploy. The owner is the one who
-- knows what they sell and when the price changes; they should not need a
-- developer for it.
--
-- No foreign key from bookings to services, deliberately. A booking stores
-- its own minutes and its own price, because what was sold that day is a
-- fact about that lesson and must not change when the catalogue does. That
-- is also what makes deleting a service safe: history keeps its numbers.

CREATE TABLE IF NOT EXISTS `services` (
	`id`          text PRIMARY KEY NOT NULL,
	`tenant_id`   text NOT NULL REFERENCES `tenants`(`id`),
	`name`        text NOT NULL,
	`minutes`     integer NOT NULL,
	`description` text NOT NULL DEFAULT '',
	-- Zero prices from the instructor's own hourly rate instead. That is
	-- the normal case: each instructor charges their own.
	`price`       real NOT NULL DEFAULT 0,
	`position`    integer NOT NULL DEFAULT 0,
	`created_at`  text DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS `services_tenant_position`
	ON `services` (`tenant_id`, `position`);

CREATE TABLE IF NOT EXISTS `packages` (
	`id`           text PRIMARY KEY NOT NULL,
	`tenant_id`    text NOT NULL REFERENCES `tenants`(`id`),
	-- The slug is in the URL and must match the marketing site's own list.
	-- Unique per school so two packages cannot claim one address.
	`slug`         text NOT NULL,
	`name`         text NOT NULL,
	`price`        real NOT NULL,
	`credit_value` real NOT NULL,
	`blurb`        text NOT NULL DEFAULT '',
	-- One bullet a line. A table of its own would buy nothing: nothing
	-- queries an individual bullet.
	`includes`     text NOT NULL DEFAULT '',
	`note`         text NOT NULL DEFAULT '',
	`position`     integer NOT NULL DEFAULT 0,
	`created_at`   text DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS `packages_tenant_slug_unique`
	ON `packages` (`tenant_id`, `slug`);
CREATE INDEX IF NOT EXISTS `packages_tenant_position`
	ON `packages` (`tenant_id`, `position`);
