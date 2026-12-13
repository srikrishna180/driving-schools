-- The three scheduling numbers an owner actually asks to change, moved
-- out of the binary.
--
-- "Stop people booking two hours ahead" and "let them book further out"
-- were code changes and a deploy, which meant ringing the developer for
-- a number. They are nullable on purpose: NULL means "whatever the
-- deployment ships with", so an untouched school keeps the configured
-- behaviour and there is nothing to seed.

ALTER TABLE tenants ADD COLUMN minimum_notice_hours REAL;
ALTER TABLE tenants ADD COLUMN booking_window_days INTEGER;
ALTER TABLE tenants ADD COLUMN travel_buffer_minutes INTEGER;
