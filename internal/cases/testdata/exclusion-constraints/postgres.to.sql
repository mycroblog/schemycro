-- SPDX-License-Identifier: MIT
-- booking_gone goes, booking_changed changes its predicate, and booking_new comes, which the rows
-- satisfy.
CREATE TABLE booking (id text PRIMARY KEY, room integer NOT NULL, during int4range NOT NULL,
  CONSTRAINT booking_changed EXCLUDE USING gist (during WITH &&) WHERE (room > 1),
  CONSTRAINT booking_new EXCLUDE USING gist (during WITH &&) WHERE (room < 0));
