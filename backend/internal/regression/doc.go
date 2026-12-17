// Package regression holds the black-box regression suite for SPJ_GROUP_DUET (F07).
//
// The suite starts a built API binary against a throwaway PostgreSQL database, signs in as the
// synthetic demo users and checks behaviour through HTTP only, so the same suite can run against
// any build: the pre-B02 baseline and the B02 candidate. See docs/REGRESSION_MATRIX.md and
// scripts/regression/run.sh. Without SPJ_REGRESSION_API every test is skipped.
package regression
