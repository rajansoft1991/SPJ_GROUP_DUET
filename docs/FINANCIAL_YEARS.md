# Financial years

Owner decisions, 25 December 2026 (this chat):

- Each company starts and closes its own financial years. This is a company books record, not a seventh organisational level, and not a group master.
- A working year is chosen. Entry is dated in that started year. A closed year stays locked until it is reopened.
- An authorised user starts the year explicitly. Nothing is entered until the year is started.
- The next year starts only after the current year has ended.
- Dates follow the company's "Financial year starts in" month. The default is April.
- The group list-date filter stays 1 April to 31 March.

Existing companies that already have books are backfilled as started years by migration `00072`. A new company has no year until someone starts one. Starting and closing need `finance.period` for the whole company.

A draft, import, conversion or approval is refused unless its date is in a started year of that company, matches the working year when one is chosen, and is after the latest closed year. Closing or reopening a year is not limited by the working year, because that action names the year it changes. Reopening reverses the closing journals after the closing is marked reopened.

Codex left no financial-year specification in this repository.
