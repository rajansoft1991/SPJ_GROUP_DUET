# F32 · Single-host capacity rehearsal

## Reproduce

Use a fresh empty PostgreSQL 17 database with a local test URL accepted by internal/testdb. Never point this at a shared database. Set SPJ_CAPACITY_DATABASE_URL privately, then run `go test -count=1 -v -run '^TestCapacityF32$' ./cmd/api` from backend. The test migrates the empty fixture, creates synthetic identities, opens the real API on loopback and leaves the disposable database for inspection. Use a new target for each run. CI uses its job-owned cluster, requires the test to run and removes the cluster. From the repository root run `node --experimental-transform-types --test scripts/ci/retries.test.mjs` with the pinned Node version.

## Result on 18 December 2026

One Windows host, four logical processors, about 24 GiB installed RAM, PostgreSQL 17 with 32 MiB shared buffers and 35 connections configured. The API uses its normal 20-connection pool. The load generator and API share a Go test process. 100 companies each have five branches and one user per branch. One user per company signs in before the timed phase. The 100 clients start together and each performs five cycles. Each duration covers a loopback HTTP request through reading its response body. The nearest-rank percentiles include the first cycle.

| Request | Count | Expected | p50 ms | p95 ms |
|---|---:|---|---:|---:|
| Profile and allowed companies | 500 | 200 with own ID, company and branch | 100.13 | 981.05 |
| Permissions at own branch | 500 | 200 with own company and branch | 17.89 | 704.44 |
| Another company | 500 | 403 no_access | 83.37 | 221.73 |
| Another branch of the same company | 500 | 403 no_branch_access | 17.33 | 37.46 |

2,000 requests took 2.558 seconds with zero unexpected responses or context mismatches. The 1,000 expected denials are included. The fixture occupied 14 MiB. Go reported 211.5 MiB of runtime system memory after load. This measure includes the generator and excludes PostgreSQL and web. All 20 database connections had been opened by the end, and 8,599 successful pool acquisitions found no idle connection. Many requests make several acquisitions.

The test then held all 20 connections until a readiness check failed. A session revocation returned 503. Releasing the pool restored a successful authenticated read in 27.12 ms including an explicit readiness check, with at most three checks allowed. The session was still active. A revoke returned 204 and the replay returned 401. Exactly one matching audit row existed. Client tests verified no automatic reissue of a DELETE on lost transport or 503, and one refresh and one retry on repeated 401. The app's query provider allows one query retry. This drill covers a session change only. Repeat sensitive workflows after integrating B05.

## Sizing and limits

Keep the initial single-server estimate of 4 vCPU, 8 GiB RAM and 100 GB SSD as a trial configuration. Four logical processors handled the tested burst. The measured footprint leaves room for testing that estimate, but the host had more RAM, no enforced 8 GiB ceiling and a tiny synthetic database. Validate sustained mixed business traffic, web, TLS, report sizes, backup overlap, WAL retention and disk growth on a capped candidate before procurement or release. A short loopback read workload cannot establish production capacity. There is no owner-approved latency threshold. Profile latency and empty pool acquisitions warrant query and wait-time measurements before changing indexes or pool size. No runtime tuning was applied.

Before adding a second API process, budget both pools against PostgreSQL limits with headroom for recovery. Coordinate permission cache invalidation and login throttling, maintenance gates, backup storage and restore exclusion across instances. Keep schema release single-writer. Test revocation and company isolation through alternating instances and drain both during recovery.
