# F33 · Accessibility and platform coverage

Status on 22 December 2026 remains open. The [target matrix](TECHNICAL_BASELINE.md#owner-targets) requires real devices. Correction through PR #116 does not add real-device or native zoom proof.

## Linux Chrome recheck after main c9b2e51, 22 December 2026

Headless Chrome on Linux opened the candidate frontend at `http://127.0.0.1:3001` against the isolated API and synthetic PostgreSQL 17 demo database. `deepak@spj.local` signed in without two-step setup. No MFA bypass was used. Viewports were simulated. This is not a physical device and not native 200% zoom.

- At 375x812 and 1280x800, after a scroll of about 40 px, the New stock adjustment breadcrumb stayed fully below the sticky header.
- Keyboard focus on a breadcrumb link showed a 2 px outline and stayed below the header.
- A 640x400 viewport was used only as a simulated stand-in for 200% zoom. Native 200% zoom was not tested.
- Cancelling the company and branch switcher kept a typed note. Nothing was submitted.
- At 375 and 640 the page opened already scrolled because the item field took focus. The breadcrumb was above the visible area at that moment, and it was below the header after the later scroll check.

F33 stays open for physical devices, native 200% zoom, Linux Firefox, macOS Safari, Android and iOS.

## Linux Chrome recheck, 22 December 2026

Headless Google Chrome 157.0.8103.50 on Linux ran the candidate frontend at `http://127.0.0.1:3001` against an isolated API and PostgreSQL 17 demo database. Viewports were simulated. This is a real browser engine. It is not a physical device and not native 200% zoom.

- Sign-in Tab and Shift+Tab reached the password visibility button. Enter and Space changed Show password to Hide password, kept the value, and did not submit. A visible focus outline was present.
- `admin@spj.local` stopped at two-step sign-in setup, so the signed-in checks used `store@spj.local`.
- At 375x812 and 1280x800, Items, Stock ledger, Stock adjustments and New stock adjustment did not overflow the page. Wide tables scrolled inside their own container. On the new-adjustment page the breadcrumb sat partly under the sticky header; the Items page at the same width showed the breadcrumb in full. The later correction for that overlap is recorded below.
- Cancelling the company and branch switcher kept a typed stock-adjustment note.
- With the browser offline, Save showed "Cannot reach the server. Check your connection and try again." and kept the draft. After reconnect the write did not submit by itself. One explicit retry saved the draft. The database was not rechecked in this browser run.
- After sign-out, a second tab moved to sign-in and the previous draft was gone. The reverse direction, admin after the store user, stopped at two-step setup. No store draft remained visible.
- A 640x400 viewport was used only as a simulated stand-in for 200% zoom. Native 200% zoom was not tested.

Lost-response retry was not repeated in this Linux browser run. The earlier Windows Chrome and Edge record remains the lost-response evidence. Physical devices, native zoom, Linux Firefox, macOS Safari, Android and iOS stay on the owner checklist.

## New stock adjustment breadcrumb, 22 December 2026

The same Linux Chrome, candidate frontend on port 3001 and synthetic PostgreSQL 17 database were used. At scroll position 0 the breadcrumb was fully visible. After a 40 px scroll at 375x812 the breadcrumb sat under the sticky header and the title moved up against the header. That matches the earlier overlap note.

The breadcrumb now stays directly below the sticky header while the page header is on screen. Focused controls use a scroll offset so they stay below the header and the breadcrumb. Measured on New stock adjustment:

- 375x812 and 1280x800, at the top and after a 40 px scroll: the breadcrumb text was fully below the header and received the pointer hit.
- Keyboard focus on a breadcrumb link showed a 2 px outline and stayed below the header. Keyboard focus on Branch stayed below the breadcrumb.
- A 640x400 viewport was used only as a simulated stand-in for 200% zoom, at the top and after a 40 px scroll. The breadcrumb stayed below the header. Native 200% zoom was not tested.
- Horizontal menu at 1280x800, after a 48 px scroll: the breadcrumb stayed below the menu bar.

`admin@spj.local` and `ravi@spj.local` stopped at two-step setup. No MFA bypass was used. The lost-response check used `deepak@spj.local`, who signed in without two-step setup. On New stock adjustment, Save and approve committed, then the browser response was dropped. The form kept the reference and showed "Cannot reach the server. Check your connection and try again." One manual retry used the same idempotency key. PostgreSQL 17 then had one posted adjustment `BHWD/SA/2627/0002`, one line, one stock move, one creation audit and one approval audit. A second retry was not needed. This is a loopback browser simulation, not a physical disconnection.

F33 stays open. Physical devices, native 200% zoom, Linux Firefox, macOS Safari, Android and iOS remain on the owner checklist. F02 and F28 stay PENDING. F35 waits for the owner.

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
