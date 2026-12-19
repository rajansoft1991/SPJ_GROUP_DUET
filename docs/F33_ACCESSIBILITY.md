# F33 · Accessibility and platform coverage

Status on 19 December 2026 remains open. The [target matrix](TECHNICAL_BASELINE.md#owner-targets) requires real devices.

## Automated browser record, 19 December 2026

On Windows, headless Google Chrome 159.0.8154.59 and Edge 159.0.4402.55 ran the built frontend, local
API and isolated PostgreSQL 17 demo cluster. The revision is the commit introducing this record on top
of `cfeb4e6`. These are real browser engines with automated inputs and simulated viewports.

- Before the fix, signing out of the company picker and signing in as the store user left an administrator
  and five companies visible in a second tab. Now a successful sign-out or sign-in invalidates peer tabs.
  Tested with an unsaved journal in the second tab. Sign out, sign in as the restricted store user, go
  Back, refresh both tabs and revisit the old journal URL. No old form returned, and the old action was denied.
  A change of user discards the old session's drafts. Save work in all tabs before signing out.
- A draft previously lacked a leave guard on the account and command menus. Type a unique narration, cancel
  both company switches, then change navigation style. The same draft and context remained. Component tests
  also cover accepting the switches.
- The accessible Remove header previously widened a 375 px journal page to 821 px. At 375x812, 812x375,
  683x384 and 1366x768 the document now fits and the wide grid can scroll within its own container.
  Sign-in also covered 768x1024, Tab/Shift+Tab, focus outline, Enter/Space and a simulated touch toggle.
- Post a balanced synthetic journal draft. Drop the HTTP 201 response after the API has committed.
  Check that the error and input remain, then retry. Both requests used the same idempotency key.
  For each unique narration the database showed one journal and one creation audit event.

## Offline follow-up on top of 743c875

With the browser offline **before** clicking Save, the previous client paused the journal mutation silently.
Restoring connectivity sent the write without a second click. This differs from the lost-response case above.
The shared mutation policy now attempts a write once and exposes the error to the editor instead of scheduling
a reconnect replay. Read-query behaviour is unchanged. The provider regression failed before this change
and passed afterward.

In both Windows browsers above, switch the test context offline, click Save, verify the connection error and
unchanged narration, then restore connectivity. Retry explicitly. The draft used the same request key.
Each case produced one journal and one creation audit event. This was a browser network simulation on
loopback, not a physical disconnection.

These checks do not cover physical touch, native 200% zoom or physical device coverage. The manual rows below remain open. Use test data only.

## Earlier keyboard issue and regression (18 December 2026)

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
