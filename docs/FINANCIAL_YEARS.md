# Financial years

Owner decisions, 25 December 2026:

- Each company starts and closes its own financial years. This is a company books record, not a seventh organisational level, and not a group master.
- Any year from 2008 up to the current year can be started, including a year earlier than one already started. A year that has not begun cannot be started.
- The year selected on screen binds entry dates. A voucher saves only when its date falls in that year, the year is started, and the year is not closed.
- A closed year stays locked until it is reopened. Years close in order, only after they have ended.
- Dates follow the company's "Financial year starts in" month. The default is April.
- The group list-date filter stays 1 April to 31 March.

Existing companies that already have books are backfilled as started years by migration `00072`. A new company has no year until someone starts one. Starting and closing need `finance.period` for the whole company.

A draft, import, conversion or approval is refused unless its date is in a started year of that company and is after the latest closed year. Closing or reopening a year names the year it changes.
