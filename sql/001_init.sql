CREATE TABLE IF NOT EXISTS observations (
    period date NOT NULL CHECK (EXTRACT(DAY FROM period) = 1),
    region text NOT NULL CHECK (length(trim(region)) > 0),
    metric text NOT NULL,
    value double precision NOT NULL CHECK (value > '-Infinity'::float8 AND value < 'Infinity'::float8),
    unit text NOT NULL,
    provenance text NOT NULL CHECK (provenance IN ('reported','modelled','synthetic')),
    dataset text NOT NULL CHECK (length(trim(dataset)) > 0),
    source_url text NOT NULL CHECK (length(trim(source_url)) > 0),
    PRIMARY KEY (dataset, region, metric, period),
    CONSTRAINT observations_metric_unit_check CHECK ((metric = 'electricity_consumption' AND unit = 'MWh' AND value >= 0)
        OR (metric = 'water_consumption' AND unit = 'm3' AND value >= 0)
        OR (metric = 'water_billed_raw' AND unit = 'source_unit_unverified' AND value >= 0)
        OR (metric = 'temperature_mean' AND unit = 'C')
        OR (metric = 'rainfall_total' AND unit = 'mm' AND value >= 0))
);
