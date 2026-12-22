// Package stagingcheck holds the staging check: tests of local staging as a
// whole, run against https://localhost:8443 and the swarm that serves it.
// They are behind the staging build tag and run only through
// `scripts/test e2e --deploy`, which resets local staging and starts it with
// two backends first. They redeploy, so they never run in parallel. The
// release tests, behind the release tag too, are split: the one that
// deploys runs alone under `--release`, on staging started the same way, and
// the others, which touch only a registry and image tags of their own, run
// in parallel under `--publishing`, with no staging. All of them
// watch real containers, so unlike the backend's other tests they wait on
// real time, each wait with a limit.
package stagingcheck
