-- Run on the existing GridWise TH local PostgreSQL database.
-- Migrate only the metric/unit check from the original schema.
BEGIN;
DO $$
DECLARE
    old_name text;
    matching_count integer;
    existing_def text;
BEGIN
    SELECT pg_get_constraintdef(c.oid) INTO existing_def
      FROM pg_constraint c
     WHERE c.conrelid = 'public.observations'::regclass
       AND c.conname = 'observations_metric_unit_check';
    IF existing_def IS NOT NULL THEN
        IF position('water_billed_raw' in existing_def) > 0
           AND position('source_unit_unverified' in existing_def) > 0 THEN
            RETURN;
        END IF;
        RAISE EXCEPTION 'Named metric/unit constraint exists with unexpected definition; no changes applied';
    END IF;

    SELECT count(*), min(c.conname::text) INTO matching_count, old_name
      FROM pg_constraint c
     WHERE c.conrelid = 'public.observations'::regclass
       AND c.contype = 'c'
       AND position('electricity_consumption' in pg_get_constraintdef(c.oid)) > 0
       AND position('water_consumption' in pg_get_constraintdef(c.oid)) > 0
       AND position('temperature_mean' in pg_get_constraintdef(c.oid)) > 0
       AND position('rainfall_total' in pg_get_constraintdef(c.oid)) > 0
       AND position('unit' in pg_get_constraintdef(c.oid)) > 0;
    IF matching_count <> 1 THEN
        RAISE EXCEPTION 'Expected one original metric/unit constraint, found %; no changes applied', matching_count;
    END IF;
    EXECUTE format('ALTER TABLE public.observations DROP CONSTRAINT %I',old_name);
    ALTER TABLE public.observations ADD CONSTRAINT observations_metric_unit_check CHECK (
           (metric = 'electricity_consumption' AND unit = 'MWh' AND value >= 0)
        OR (metric = 'water_consumption' AND unit = 'm3' AND value >= 0)
        OR (metric = 'water_billed_raw' AND unit = 'source_unit_unverified' AND value >= 0)
        OR (metric = 'temperature_mean' AND unit = 'C')
        OR (metric = 'rainfall_total' AND unit = 'mm' AND value >= 0)
    );
END;
$$;
COMMIT;
