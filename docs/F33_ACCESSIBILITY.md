# F33 · Accessibility and platform coverage

Status on 18 December 2026 remains open. The [target matrix](TECHNICAL_BASELINE.md#owner-targets) requires real devices.

## Keyboard issue and regression

The shared password reveal button had a negative tab index. A keyboard user tabbing from the password skipped the visibility control and reached the submit button. This affected sign-in and the other forms using PasswordInput. Restored the native button's place in the tab order, gave it a visible focus outline, linked it to the input ID when supplied and disabled it along with its input.

From frontend run `npm test -- src/components/ui/form.test.tsx src/components/shell/menu-switch.test.tsx src/components/shell/app-shell.test.tsx`. The new test failed before the fix at the second Tab. After the fix the three suites passed all 23 cases. The focused test covers Tab and Shift+Tab, Enter and Space, changing accessible labels, retained value and focus, and avoiding unintended submit. The shell tests include unsaved work while changing navigation. Widths in these tests are simulations in jsdom. The F32 offline retry test uses a simulated transport.

The local dependency copy matched mandatory package versions and the source lock's integrity entries. Local typecheck and lint of the two edited frontend files passed. Google Fonts was unreachable during the local Next build. Check the clean build in CI. Windows browser launch and loopback checks did not produce valid browser evidence. Do not count them as passes.

## Outstanding real sessions

Record the exact revision, date, OS and browser versions, hardware type, screen and zoom, input method, observed result and any issue for each session. Cover Windows Chrome and Edge, Linux Firefox, macOS Safari, Android Chrome and iOS Safari across desktop, laptop, tablet and phone. Use only synthetic accounts with different allowed companies and branches.

1. Tab through sign-in in both directions. Show and hide the test password with Enter and Space. Check the visible outline, retained focus and value, changing accessible name and absence of accidental submission. Repeat on touch with the software keyboard open.
2. Check narrow and wide orientations and 200% browser zoom. Verify labels, errors, dialogs and actions remain visible and operable. Log simulated widths separately.
3. Type a unique draft, change navigation and cancel a company switch. Confirm the draft and context stay together. Interrupt connectivity during a synthetic save. Reconnect and reconcile the server and audit before retrying. Check for exactly one change.
4. End the session, sign in as the other user and try browser back, refresh and a second tab. Confirm no prior company, cached data, draft or action is visible or usable. Stop on any mismatch and keep the batch open.

## Owner checklist (19 December 2026)

These sessions need real devices, so they cannot run from the cloud agent. Rajan, or a tester he names, runs
them on the candidate build with synthetic accounts and fills one row per device. F33 stays open until every
row is filled and nothing failed.

| Device and OS | Browser and version | Screen, zoom | Input | 1 Keyboard | 2 Zoom and widths | 3 Draft and offline save | 4 Switch user | Issue |
|---|---|---|---|---|---|---|---|---|
| Windows desktop or laptop | Chrome | | keyboard, mouse | | | | | |
| Windows desktop or laptop | Edge | | keyboard, mouse | | | | | |
| Linux desktop | Firefox | | keyboard, mouse | | | | | |
| Mac | Safari | | keyboard, trackpad | | | | | |
| Android tablet or phone | Chrome | | touch | | | | | |
| iPhone or iPad | Safari | | touch | | | | | |

Write PASS, FAIL or N/A in each check column, with the revision and date at the top of the filled table.
