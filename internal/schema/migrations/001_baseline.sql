-- 001: the schema as it stood when migrations were introduced.
--
-- Everything is IF NOT EXISTS, so this is a no-op against the live database
-- (which already has all of it) and creates the world from nothing on a
-- fresh one — a test, or a new customer's clone.
--
-- Taken from the running database rather than written by hand, so the
-- baseline is what production actually has and not what anyone remembers
-- it having.

CREATE TABLE IF NOT EXISTS "__drizzle_migrations" (
				id SERIAL PRIMARY KEY,
				hash text NOT NULL,
				created_at numeric
			);
CREATE TABLE IF NOT EXISTS `account_credits` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`client_id` text NOT NULL,
	`amount` real NOT NULL,
	`type` text NOT NULL,
	`source_booking_id` text,
	`non_cash` integer DEFAULT true NOT NULL,
	`note` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `stripe_payment_intent_id` text, `package_slug` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`client_id`) REFERENCES `clients`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`source_booking_id`) REFERENCES `bookings`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `bookings` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`client_id` text NOT NULL,
	`start_time` text NOT NULL,
	`end_time` text NOT NULL,
	`price` real NOT NULL,
	`status` text DEFAULT 'confirmed' NOT NULL,
	`stripe_payment_intent_id` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `payment_group_id` text, `location_id` text REFERENCES `locations`(`id`), `online_via` text, `meeting_url` text, `service_address` text, `quote_status` text, `quoted_amount` real, `balance_paid_at` text, `balance_payment_intent_id` text, `outside_service_area` integer,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`client_id`) REFERENCES `clients`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `cancellation_policy` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`notice_hours` integer DEFAULT 24 NOT NULL,
	`fee_type` text DEFAULT 'percent' NOT NULL,
	`fee_value` real DEFAULT 100 NOT NULL,
	`no_show_fee_type` text DEFAULT 'percent' NOT NULL,
	`no_show_fee_value` real DEFAULT 100 NOT NULL,
	`instructor_cancel_refund_percent` integer DEFAULT 100 NOT NULL,
	`version` integer DEFAULT 1 NOT NULL,
	`updated_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `cancellations` (
	`id` text PRIMARY KEY NOT NULL,
	`booking_id` text NOT NULL,
	`cancelled_by` text NOT NULL,
	`cancelled_at` text DEFAULT CURRENT_TIMESTAMP,
	`notice_hours` real NOT NULL,
	`fee_amount` real NOT NULL,
	`credited_amount` real NOT NULL,
	`policy_version` integer NOT NULL, `reason` text,
	FOREIGN KEY (`booking_id`) REFERENCES `bookings`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `clients` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`name` text NOT NULL,
	`email` text NOT NULL,
	`phone` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `user_id` text, `address` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `instructors` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`name` text NOT NULL,
	`email` text NOT NULL,
	`role` text DEFAULT 'instructor' NOT NULL,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `user_id` text NOT NULL, `hourly_rate` real DEFAULT 60 NOT NULL, `takes_bookings` integer DEFAULT true NOT NULL, `deactivated_at` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `tenants` (
	`id` text PRIMARY KEY NOT NULL,
	`name` text NOT NULL,
	`slug` text NOT NULL,
	`created_at` text DEFAULT CURRENT_TIMESTAMP
, `timezone` text DEFAULT 'Australia/Brisbane' NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS `tenants_slug_unique` ON `tenants` (`slug`);
CREATE TABLE IF NOT EXISTS `account` (
	`id` text PRIMARY KEY NOT NULL,
	`account_id` text NOT NULL,
	`provider_id` text NOT NULL,
	`user_id` text NOT NULL,
	`access_token` text,
	`refresh_token` text,
	`id_token` text,
	`access_token_expires_at` integer,
	`refresh_token_expires_at` integer,
	`scope` text,
	`password` text,
	`created_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL,
	`updated_at` integer NOT NULL, `issuer` text DEFAULT 'local:credential' NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `user`(`id`) ON UPDATE no action ON DELETE cascade
);
CREATE INDEX IF NOT EXISTS `account_userId_idx` ON `account` (`user_id`);
CREATE TABLE IF NOT EXISTS `session` (
	`id` text PRIMARY KEY NOT NULL,
	`expires_at` integer NOT NULL,
	`token` text NOT NULL,
	`created_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL,
	`updated_at` integer NOT NULL,
	`ip_address` text,
	`user_agent` text,
	`user_id` text NOT NULL,
	FOREIGN KEY (`user_id`) REFERENCES `user`(`id`) ON UPDATE no action ON DELETE cascade
);
CREATE UNIQUE INDEX IF NOT EXISTS `session_token_unique` ON `session` (`token`);
CREATE INDEX IF NOT EXISTS `session_userId_idx` ON `session` (`user_id`);
CREATE TABLE IF NOT EXISTS `user` (
	`id` text PRIMARY KEY NOT NULL,
	`name` text NOT NULL,
	`email` text NOT NULL,
	`email_verified` integer DEFAULT false NOT NULL,
	`image` text,
	`created_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL,
	`updated_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS `user_email_unique` ON `user` (`email`);
CREATE TABLE IF NOT EXISTS `verification` (
	`id` text PRIMARY KEY NOT NULL,
	`identifier` text NOT NULL,
	`value` text NOT NULL,
	`expires_at` integer NOT NULL,
	`created_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL,
	`updated_at` integer DEFAULT (cast(unixepoch('subsecond') * 1000 as integer)) NOT NULL
);
CREATE INDEX IF NOT EXISTS `verification_identifier_idx` ON `verification` (`identifier`);
CREATE TABLE IF NOT EXISTS `availability_templates` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`day_of_week` integer NOT NULL,
	`start_time` text NOT NULL,
	`end_time` text NOT NULL,
	`slot_minutes` integer DEFAULT 60 NOT NULL,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `break_start` text, `break_end` text, `location_id` text REFERENCES `locations`(`id`),
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `blocked_dates` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`date` text NOT NULL,
	`reason` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `start_time` text, `end_time` text, `group_id` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `refund_audit_log` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`booking_id` text NOT NULL,
	`admin_user_id` text NOT NULL,
	`refund_amount` real NOT NULL,
	`reason` text,
	`reversed_credit_id` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`booking_id`) REFERENCES `bookings`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE UNIQUE INDEX IF NOT EXISTS `cancellations_booking_id_unique` ON `cancellations` (`booking_id`);
CREATE UNIQUE INDEX IF NOT EXISTS `bookings_stripe_payment_intent_id_unique` ON `bookings` (`stripe_payment_intent_id`);
CREATE UNIQUE INDEX IF NOT EXISTS `instructors_user_id_unique` ON `instructors` (`user_id`);
CREATE UNIQUE INDEX IF NOT EXISTS `bookings_instructor_slot_unique` ON `bookings` (`instructor_id`,`start_time`) WHERE status = 'confirmed';
CREATE TABLE IF NOT EXISTS `invitations` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`email` text NOT NULL,
	`role` text DEFAULT 'instructor' NOT NULL,
	`token` text NOT NULL,
	`invited_by_user_id` text NOT NULL,
	`expires_at` integer NOT NULL,
	`accepted_at` integer,
	`created_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE UNIQUE INDEX IF NOT EXISTS `invitations_token_unique` ON `invitations` (`token`);
CREATE UNIQUE INDEX IF NOT EXISTS `account_credits_stripe_payment_intent_id_unique` ON `account_credits` (`stripe_payment_intent_id`);
CREATE TABLE IF NOT EXISTS `extra_availability` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`date` text NOT NULL,
	`start_time` text NOT NULL,
	`end_time` text NOT NULL,
	`slot_minutes` integer DEFAULT 60 NOT NULL,
	`note` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP, `group_id` text, `location_id` text REFERENCES `locations`(`id`),
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE TABLE IF NOT EXISTS `waitlist_entries` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`client_id` text NOT NULL,
	`date` text NOT NULL,
	`notified_at` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`client_id`) REFERENCES `clients`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE UNIQUE INDEX IF NOT EXISTS `waitlist_unique` ON `waitlist_entries` (`instructor_id`,`client_id`,`date`);
CREATE INDEX IF NOT EXISTS `bookings_payment_group_idx` ON `bookings` (`payment_group_id`);
CREATE TABLE IF NOT EXISTS `activity_log` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	-- "staff" | "customer" | "guest" | "system"
	`actor_type` text NOT NULL,
	`actor_name` text NOT NULL,
	`action` text NOT NULL,
	`summary` text NOT NULL,
	`subject_type` text,
	`subject_id` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP NOT NULL,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE INDEX IF NOT EXISTS `activity_log_created_idx` ON `activity_log` (`created_at`);
CREATE TABLE IF NOT EXISTS `booking_notes` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`booking_id` text NOT NULL,
	`client_id` text NOT NULL,
	`author_instructor_id` text NOT NULL,
	`body` text NOT NULL,
	`created_at` text DEFAULT CURRENT_TIMESTAMP NOT NULL,
	`updated_at` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`booking_id`) REFERENCES `bookings`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`client_id`) REFERENCES `clients`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`author_instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE INDEX IF NOT EXISTS `booking_notes_client_idx` ON `booking_notes` (`client_id`,`created_at`);
CREATE UNIQUE INDEX IF NOT EXISTS `booking_notes_booking_unique` ON `booking_notes` (`booking_id`);
CREATE TABLE IF NOT EXISTS `locations` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`name` text NOT NULL,
	`address` text,
	`sort_order` integer DEFAULT 0 NOT NULL,
	`deactivated_at` text,
	`created_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE INDEX IF NOT EXISTS `availability_templates_location_idx` ON `availability_templates` (`location_id`);
CREATE TABLE IF NOT EXISTS `calendar_feeds` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`url` text NOT NULL,
	`last_synced_at` text,
	`last_error` text,
	`skipped_recurring` integer DEFAULT 0 NOT NULL,
	`created_at` text DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE UNIQUE INDEX IF NOT EXISTS `calendar_feeds_instructor_unique` ON `calendar_feeds` (`instructor_id`);
CREATE TABLE IF NOT EXISTS `external_busy` (
	`id` text PRIMARY KEY NOT NULL,
	`tenant_id` text NOT NULL,
	`instructor_id` text NOT NULL,
	`start_time` text NOT NULL,
	`end_time` text NOT NULL,
	`summary` text,
	FOREIGN KEY (`tenant_id`) REFERENCES `tenants`(`id`) ON UPDATE no action ON DELETE no action,
	FOREIGN KEY (`instructor_id`) REFERENCES `instructors`(`id`) ON UPDATE no action ON DELETE no action
);
CREATE INDEX IF NOT EXISTS `external_busy_instructor_idx` ON `external_busy` (`instructor_id`,`start_time`);
