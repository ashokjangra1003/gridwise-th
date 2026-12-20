-- Deterministic synthetic, immutable catalog and sales fixture. Local lab only.
BEGIN;
CREATE TABLE products (
    id integer PRIMARY KEY,
    name text NOT NULL,
    category integer NOT NULL,
    price_cents integer NOT NULL CHECK (price_cents >= 0)
);
CREATE TABLE sales (
    product_id integer NOT NULL REFERENCES products(id),
    ordinal integer NOT NULL,
    sale_day date NOT NULL,
    qty integer NOT NULL CHECK (qty > 0),
    unit_cents integer NOT NULL CHECK (unit_cents >= 0),
    PRIMARY KEY (product_id, ordinal)
);
INSERT INTO products (id,name,category,price_cents)
SELECT id, 'Product ' || id, id % 12, 1000 + (id * 37) % 30000
FROM generate_series(1,6000) AS id;
INSERT INTO sales (product_id,ordinal,sale_day,qty,unit_cents)
SELECT p.id, n, DATE '2026-12-01' - (n % 60),
       1 + ((p.id * 7 + n * 3) % 5), p.price_cents - (n % 11) * 10
FROM products p CROSS JOIN generate_series(1,96) AS n;
CREATE INDEX sales_lookup ON sales (product_id,sale_day) INCLUDE (qty,unit_cents);
CREATE INDEX products_category ON products (category,id);
CREATE MATERIALIZED VIEW category_day_sales AS
SELECT p.category,s.sale_day,COUNT(*)::bigint AS sale_rows,
       SUM(s.qty)::bigint AS units,SUM(s.qty::bigint*s.unit_cents)::bigint AS revenue_cents
FROM products p JOIN sales s ON s.product_id=p.id
GROUP BY p.category,s.sale_day;
CREATE UNIQUE INDEX category_day_sales_lookup ON category_day_sales (category,sale_day);
CREATE ROLE gridwise_reader LOGIN PASSWORD 'gridwise_v5_local_reader';
GRANT CONNECT ON DATABASE gridwise_v5 TO gridwise_reader;
GRANT USAGE ON SCHEMA public TO gridwise_reader;
GRANT SELECT ON products,sales,category_day_sales TO gridwise_reader;
ALTER ROLE gridwise_reader SET default_transaction_read_only TO on;
COMMIT;
VACUUM (ANALYZE) products;
VACUUM (ANALYZE) sales;

VACUUM (ANALYZE) category_day_sales;
