-- 002: remember which bookings have had their reminder.
--
-- The terms page has always told customers "you agree that we can send you
-- booking reminders", and nothing ever sent one. This is the column that
-- makes a reminder sendable exactly once: the sender claims a booking by
-- stamping it, so a restart, a second process, or a sender that runs twice
-- in the same minute cannot email the same person again.
--
-- NULL means "not yet reminded", which is every booking that exists today.

ALTER TABLE bookings ADD COLUMN reminder_sent_at TEXT;

-- The sender asks for confirmed bookings in a time window that have not
-- been reminded. Without this it reads the whole table every tick.
CREATE INDEX IF NOT EXISTS bookings_reminder_due
  ON bookings (start_time)
  WHERE reminder_sent_at IS NULL;
