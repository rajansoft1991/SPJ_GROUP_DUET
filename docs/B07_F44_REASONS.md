# F44 · Hindi reasons and repeated Units saves

Reasons are counted in Unicode letters. `httpx.CharCount` is used by head office, payroll and production. 300 letters are accepted. 301 letters are refused.

`TestF44ReasonBoundaries` sends 299, 300 and 301 letters in Hindi and in English to the head-office classification API. 299 and 300 succeed. 301 is refused and the branch stays an ordinary branch.

The Units form ignores a second submit while a save is pending and locks the fields. Frontend `masters` tests for D4 passed: repeated Enter sends one rename and one new unit.

A lost response is not re-proved in this note. The server still keeps one unit for one code.
