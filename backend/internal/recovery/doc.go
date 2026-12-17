// Package recovery holds the F08 backup and recovery drill (tests only, see drill_test.go).
//
// The drill makes its own throwaway PostgreSQL clusters with initdb under a work folder, on free
// localhost ports, and never connects to any other server. It proves, with synthetic demo data:
//
//   - the application's own backup (the Database backup screen, a pg_dump custom file) restores
//     into a separate cluster with the same schema version, rows, totals, references, roles,
//     permissions and audit trail, and the API runs on it;
//   - missing, truncated, damaged and unreadable backup material is refused and a failed restore
//     changes nothing;
//   - a physical base backup plus continuous WAL archiving recovers to a chosen point in time and
//     to the latest archived change, with the target, the recovered cutoff, the measured loss and
//     the time to a validated, ready API recorded.
//
// SPJ_RECOVERY_PHASE splits the drill so the restore can run on another machine: "source" makes
// the material in SPJ_RECOVERY_DIR, "restore" recovers from it, "all" (the default) does both.
package recovery
