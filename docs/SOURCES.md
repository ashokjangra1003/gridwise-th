# Data sources and validation checklist

GridWise TH begins with historical, publicly accessible regional aggregates. Data catalog links were checked on 18 December 2026. The actual raw files and API responses have not been downloaded or inspected in this project environment.

## Electricity

- EPPO official electricity statistics: https://www.eppo.go.th/energy-statistics/electricity-statistic/
  - Tables 5.3-1 through 5.3-4 cover MEA, PEA, direct customers and national electricity consumption sectors. Start with monthly MEA-area series.
- National electricity-by-sector CSV catalog: https://data.go.th/en/dataset/dataset_11_371
  - Catalog preview lists Year, Month, Sector, Quantity and UNIT. Coverage metadata and the underlying file should be confirmed before training.
- Ministry of Energy yearly electricity-by-province catalog: https://data.go.th/en/dataset/dataset_41_075
  - Annual geographic analysis; do not upsample into fabricated monthly measurements.
- Electricity Maps Thailand: https://app.electricitymaps.com/map/zone/TH/yearly
  - The service labels Thailand values synthetic; do not represent them as directly measured Thai grid demand. Check access and license before integrating.

## Water

- MWA monthly billed water consumption: https://opendata.mwa.co.th/dataset/cus_consumption
- Government catalog mirror: https://statprovince.gdcatalog.go.th/dataset/cus_consumption
  - Lists CSV years, an API resource and data dictionary. Confirm coverage, units and licensing. This is billed consumption, not available supply.
- PWA provincial public aggregate report: https://www.pwa.co.th/province/report
  - Provincial production, sales and capacity figures; confirm dates, definitions and completeness.
- HII historical datasets: https://data.hii.or.th
- ThaiWater: https://www.thaiwater.net/
  - Context about hydrology; reservoir levels are not local potable-water allocations.

## Weather

- Open-Meteo archive: https://open-meteo.com/en/docs/historical-weather-api
  - Reanalysis-based daily values, monthly aggregation. Confirm terms and scope.

## Before using any dataset

1. Record original agency, resource URL, download date, data dictionary, license and revision date.
2. Verify physical units, geography, time zone, calendar and sector definitions. Compare totals to the agency's publications.
3. Flag gaps and revisions; never automatically fill missing consumption values with zero.
4. Match electricity, water and weather observations to the same period and justified geographic footprint; do not present data for MEA-wide electricity as Bangkok city only.
5. Keep synthetic data isolated. Label model-based estimates distinctly.
6. Do not infer actual spare utility capacity, project-specific budgets or approval status from historical consumption alone. For future scenario models, use explicitly hypothetical aggregate budgets or approved aggregate estimates from a cooperating organization.

## Data access strategy

Begin with open CSVs and modelled historical weather. For future authorized planning collaboration, contact the relevant utilities for aggregate service-area capacity and utilization statistics or published planning reports. If information is unavailable, keep these inputs hypothetical and make that clear in results. Real site-level or production operational data is not required for the first version.
