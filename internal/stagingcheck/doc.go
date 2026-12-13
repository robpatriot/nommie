// Package stagingcheck holds the staging check: tests of local staging as a
// whole, run against https://localhost:8443 and the swarm that serves it.
// They are behind the staging build tag and run only through
// `scripts/test staging --integration`, which resets local staging and
// starts it with two backends first. They redeploy, so they never run in
// parallel. They watch real containers, so unlike every other test they wait
// on real time, each wait with a limit.
package stagingcheck
