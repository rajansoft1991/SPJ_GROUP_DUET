# F30 · Build and release controls

Run these checks from a clean checkout of the exact candidate. CI builds a candidate for verification. Nothing here publishes a release.

## Policy

- Run `node scripts/ci/policy.mjs` and `node --test scripts/ci/policy.test.mjs`. The checks use built-in Node modules. The tests deliberately submit a mutable tag, an unknown SHA, write permissions, persisted credentials, a missing checksum, an unapproved URL, a changed manifest and a synthetic credential. Unexpected acceptance fails the test.
- Keep CI token access at contents read. Do not pass secrets to PR jobs. Checkouts discard credentials. The contract check uses the main ref from full history. For an update, review the upstream commit and changes, then change the workflow and the allowed SHA together. Initial pins match the actions resolved by [run 50260114174](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/50260114174). The workflow check covers this repository's explicit steps. Review every workflow edit independently, including triggers and shell commands.
- Review manifest and lock changes together. Use the designated toolchain, `npm ci` with the v3 lock and HTTPS npm registry SHA-512 tarball integrity, and `go mod verify` with checked-in h1 sums and a read-only module build. Investigate dependency, lifecycle script and license changes before accepting them. The inventory covers the locked npm graph and explicit Go requirements, including indirect requirements. Review container base images and OS packages separately before deployment. They are outside the application artifact proof.
- The scanner checks tracked files for private keys, selected provider token formats and private file names. It does not inspect repository history or detect every secret. On a finding, stop promotion, notify the owner privately and have the owner revoke any real credential. Never copy the match into a report. There is no skip flag. Any future exception must record scope, owner, reason, compensating control and expiry, and be reviewed before use. No exceptions are active.

## Trace a candidate

The Backend and Frontend jobs generate and recheck `api.json` and `web.json` before uploading only those reports as api-evidence and web-evidence. Each includes the checked-out SHA and tree, run and attempt, tool version, input digests, dependency inventory, action pins, artifact size and SHA-256. On a PR the checkout may be the merge candidate. Use the recorded SHA. Never relabel its report as a different commit.

For local evidence, build outside the checkout. With an empty external evidence directory, run the following from the root, substituting your artifact paths. The API recipe is in CI. The web archive contains the standalone server, static assets and public files.

```sh
node scripts/ci/provenance.mjs record api ../api ../evidence
node scripts/ci/provenance.mjs verify api ../api ../evidence
node scripts/ci/provenance.mjs record web ../web.tar.gz ../evidence
node scripts/ci/provenance.mjs verify web ../web.tar.gz ../evidence
```

Record refuses to overwrite an existing report. Compare a candidate against the original trusted evidence from its successful build. A missing report, changed input or different artifact blocks promotion. Preserve the original outside the build workspace. This is a checksum record with CI provenance. It is unsigned and cannot establish trust if both the report and binary are replaced. Rebuild and reverify after integrating B05. No production approval is implied.
