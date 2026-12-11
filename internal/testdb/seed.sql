-- Fixture data for the test suite.
--
-- Everybody here is invented. The suite used to run against a copy of the
-- real database, which meant it could only run on a machine that had one —
-- so in CI every database-backed test SKIPPED, and `go test ./...` printed
-- a confident "ok" having run about half of what exists.
--
-- Dates are wall-clock strings in the school's timezone, as everywhere else
-- in this app, and the future ones are far enough out that they do not go
-- stale and turn a passing suite red years from now.

INSERT INTO tenants (id, name, slug, created_at, timezone) VALUES
  ('t_test', 'Test Driving School', 'test-driving-school', '2024-01-01T09:00', 'Australia/Brisbane');

-- better-auth's tables.
--
-- The owner carries a password hash that better-auth itself produced, for
-- the password "123". It is here because the single most important claim
-- this port makes is that Go reads hashes the TypeScript app wrote — if
-- that breaks, every existing customer is locked out — and a hash this
-- repo generated for itself would prove nothing about better-auth.
--
-- It is not a production hash. It was minted fresh from better-auth's own
-- hashPassword for a throwaway password, so there is no real credential in
-- this file. Regenerate it with:
--
--   node -e "import('better-auth/crypto').then(m=>m.hashPassword('123').then(console.log))"
--
-- Everyone else has none: the test helper mints a session directly.
INSERT INTO user (id, name, email, email_verified, created_at, updated_at) VALUES
  ('u_owner',  'Olive Owner',    'owner@owner.com', 1, '2024-01-01T09:00', '2024-01-01T09:00'),
  ('u_inst1',  'Ivan Instructor','inst1@inst1.com', 1, '2024-01-01T09:00', '2024-01-01T09:00'),
  ('u_inst2',  'Ingrid Second',  'inst2@inst2.com', 1, '2024-01-01T09:00', '2024-01-01T09:00'),
  ('u_gone',   'Greta Departed', 'gone@gone.com',   1, '2024-01-01T09:00', '2024-01-01T09:00'),
  ('u_user1',  'Uma Learner',    'user1@user1.com', 1, '2024-01-01T09:00', '2024-01-01T09:00'),
  ('u_user2',  'Udo Learner',    'user2@user2.com', 1, '2024-01-01T09:00', '2024-01-01T09:00');

INSERT INTO account (id, account_id, provider_id, user_id, password, created_at, updated_at) VALUES
  ('a_owner', 'owner@owner.com', 'credential', 'u_owner',
   'd7971cace5022b58bef47a9576d7624d:d4d9fd0f3a1f36c3c3534691744a1bd75561c38f9851c4f5a254dfc25877a9e937b5cac89e2ab485e8e7d14ee49462e20b0e013c06107dc06c6cf91547dd5ea5',
   '2024-01-01T09:00', '2024-01-01T09:00');

INSERT INTO account (id, account_id, provider_id, user_id, created_at, updated_at) VALUES
  ('a_inst1', 'inst1@inst1.com', 'credential', 'u_inst1', '2024-01-01T09:00', '2024-01-01T09:00'),
  ('a_inst2', 'inst2@inst2.com', 'credential', 'u_inst2', '2024-01-01T09:00', '2024-01-01T09:00'),
  ('a_gone',  'gone@gone.com',   'credential', 'u_gone',  '2024-01-01T09:00', '2024-01-01T09:00'),
  ('a_user1', 'user1@user1.com', 'credential', 'u_user1', '2024-01-01T09:00', '2024-01-01T09:00'),
  ('a_user2', 'user2@user2.com', 'credential', 'u_user2', '2024-01-01T09:00', '2024-01-01T09:00');

-- One owner, two working instructors, and one who has been removed. The
-- removed row is deliberate: "is this user staff?" must exclude it, and
-- without an example in the fixture nothing proves that it does.
INSERT INTO instructors
  (id, tenant_id, name, email, role, created_at, user_id, hourly_rate, takes_bookings, deactivated_at) VALUES
  ('i_owner', 't_test', 'Olive Owner',     'owner@owner.com', 'owner',      '2024-01-01T09:00', 'u_owner', 70, 1, NULL),
  ('i_one',   't_test', 'Ivan Instructor', 'inst1@inst1.com', 'instructor', '2024-01-01T09:00', 'u_inst1', 70, 1, NULL),
  ('i_two',   't_test', 'Ingrid Second',   'inst2@inst2.com', 'instructor', '2024-01-01T09:00', 'u_inst2', 75, 1, NULL),
  ('i_gone',  't_test', 'Greta Departed',  'gone@gone.com',   'instructor', '2024-01-01T09:00', 'u_gone',  70, 0, '2024-06-01T09:00');

INSERT INTO clients (id, tenant_id, name, email, phone, created_at, user_id, address) VALUES
  ('c_one',   't_test', 'Uma Learner', 'user1@user1.com', '0400 000 001', '2024-02-01T09:00', 'u_user1', '1 Test Street, Brisbane QLD 4000'),
  ('c_two',   't_test', 'Udo Learner', 'user2@user2.com', '0400 000 002', '2024-02-01T09:00', 'u_user2', NULL),
  -- A guest: a client row with nobody behind it.
  ('c_guest', 't_test', 'Gale Guest',  'guest@guest.com', '0400 000 003', '2024-02-01T09:00', NULL,      NULL);

-- A full working week for each active instructor: 09:00–17:00 weekdays with
-- an hour for lunch. Monday is 1 and Friday is 5.
INSERT INTO availability_templates
  (id, tenant_id, instructor_id, day_of_week, start_time, end_time, slot_minutes, created_at, break_start, break_end, location_id)
VALUES
  ('at_o1','t_test','i_owner',1,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_o2','t_test','i_owner',2,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_o3','t_test','i_owner',3,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_o4','t_test','i_owner',4,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_o5','t_test','i_owner',5,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_a1','t_test','i_one',  1,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_a2','t_test','i_one',  2,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_a3','t_test','i_one',  3,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_a4','t_test','i_one',  4,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_a5','t_test','i_one',  5,'09:00','17:00',30,'2024-01-01T09:00','12:00','13:00',NULL),
  ('at_b1','t_test','i_two',  1,'09:00','17:00',30,'2024-01-01T09:00',NULL,NULL,NULL),
  ('at_b3','t_test','i_two',  3,'09:00','17:00',30,'2024-01-01T09:00',NULL,NULL,NULL),
  ('at_b5','t_test','i_two',  5,'09:00','17:00',30,'2024-01-01T09:00',NULL,NULL,NULL);

-- The tiered policy the published terms promise: 24h+ free, then 10 / 50 /
-- 100 per cent as the lesson gets closer.
INSERT INTO cancellation_policy
  (id, tenant_id, notice_hours, fee_type, fee_value, no_show_fee_type, no_show_fee_value,
   instructor_cancel_refund_percent, version, updated_at)
VALUES
  ('cp_test', 't_test', 24, 'percent', 100, 'percent', 100, 100, 1, '2024-01-01T09:00');

-- Credit on one account, so balance maths has something to sum. Debits are
-- stored negative; this is a single credit of $140.
INSERT INTO account_credits (id, tenant_id, client_id, amount, type, note, created_at) VALUES
  ('ac_one', 't_test', 'c_one', 140.0, 'credit', 'Goodwill credit for the fixture', '2024-03-01T09:00');
