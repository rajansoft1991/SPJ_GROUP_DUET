# F61 · View List date contract

Master and Voucher View Lists only. Twelve choices. Default Current Quarter. All Dates only on those lists. Current Year and Previous Year use the group year 1 April–31 March in IST. The year is a list filter only.

Master lists filter `created_at` in IST. Voucher lists keep the document date they already used. Reports keep their own dates. Lookups, duplicate checks and item-form unit lists send no list dates.

Reset clears the list back to Current Quarter.

## Proof

`frontend/src/lib/list-dates.test.ts`: twelve choices, Current Quarter default, midnight IST, 29 February, All Dates, custom future due date.

`backend/internal/masters/f61_dates_db_test.go` `TestF61ListDates`: a quarter range hides an older unit in both companies of the group; a request with no dates still finds it.
