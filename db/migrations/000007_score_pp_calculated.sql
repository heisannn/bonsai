-- Legacy rows used 0 for both an unavailable result and a calculated zero.
-- A recalc can recover genuine zeroes when the beatmap is available.
ALTER TABLE scores ADD COLUMN pp_calculated BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE scores SET pp_calculated = TRUE WHERE passed AND pp > 0;
