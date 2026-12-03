-- SPDX-License-Identifier: MIT
CREATE TABLE booking (id text PRIMARY KEY, room integer NOT NULL, during int4range NOT NULL,
  CONSTRAINT booking_gone EXCLUDE USING gist (during WITH &&),
  CONSTRAINT booking_changed EXCLUDE USING gist (during WITH &&) WHERE (room > 0));
