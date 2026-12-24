# F44 · Hindi reasons and repeated Units saves

Reasons are counted in Unicode letters. `httpx.CharCount` is used by head office, payroll and production. 300 letters are accepted. 301 letters are refused.

`TestF44ReasonBoundaries` sends 299, 300 and 301 letters in Hindi and in English to the head-office classification API. 299 and 300 succeed. 301 is refused and the branch stays an ordinary branch.

The Units form ignores a second submit while a save is pending and locks the fields. Frontend `masters` tests for D4 passed: repeated Enter sends one rename and one new unit.

A lost reply that already saved the unit is treated as that save when the retry finds the same code and name. A genuine duplicate with a different or missing unit still shows the field error. Frontend `masters` test `D4: a lost reply that already saved the unit is not shown as a conflict on retry` passed.
