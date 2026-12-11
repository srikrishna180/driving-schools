-- Manual or automatic. Every driving school in the country asks this
-- first, and the app had nowhere to put the answer.
--
-- It is not a preference, it is a constraint: an instructor teaches in
-- the car they own. Booking a manual lesson with someone who drives an
-- automatic wastes the hour and the fee, and the learner finds out on the
-- kerb.
--
-- NULL on instructors means "no restriction" — which is what every
-- existing row means, and what a clone that does not teach driving always
-- means. Non-NULL is a comma-separated list of what they can teach.
-- NULL on bookings means the question was never asked.
ALTER TABLE instructors ADD COLUMN transmissions TEXT;
ALTER TABLE bookings ADD COLUMN transmission TEXT;
