# Hosting Nommie

What a host must provide to run Nommie's stack, and what the stack asks of
it. The stack itself is in `docs/staging.md`; this file is about the host
underneath.

## What the host provides

- **Linux with Docker,** with Swarm on (`docker swarm init`). Swarm changes
  the Docker daemon for everything on the host, not only for Nommie.
- **Ports 80 and 443 reach Caddy.** Caddy publishes them in host mode, so it
  sees callers' addresses, which the rate limits key on. If host mode does
  not show them, Caddy runs outside Swarm, in front of the stack; Swarm
  stays. Port 80 only redirects to HTTPS.
- **Outbound HTTPS** to GitHub's container registry (the images), Docker
  Hub (Postgres's image), Let's Encrypt (certificates), Cloudflare (the DNS
  challenge and the site's record) and Google (sign-in).
- **A name in a Cloudflare zone,** with an API token limited to that zone
  (Zone Read and DNS Edit).

## What the host is not asked for

- Nothing installed outside Docker: no scheduled job, no service, no tools.
  The deployer and the poller are containers.
- No inbound call to deploy. The poller asks the registry; nothing calls
  the host.
- No SSH to the host's Docker from outside. A deploy is started on the host,
  from the deployer's container.
- CI holds no credential that can change an environment, and no CI job runs
  on the host or connects to its Docker. The host pulls its own deploys.

## What that implies

- **The deployer and the poller are root on the host.** Each holds the Docker
  socket, and whoever can create containers can mount the host's disk. Only
  a host that may be trusted this far can run them.
- **The host's root can read the secrets and the environment's values.**
  Swarm holds both. Keep a copy of every credential off the host.
- **A host with a changing address** needs the dynamic DNS block in Caddy,
  which keeps the site's record on the current address. A host with a fixed
  address does not.
- **A host may refuse automatic deploys.** It then runs no poller, and every
  deploy is started by hand.
- **Each deploy briefly disconnects** anyone playing, until rolling updates
  run. A change of Caddy or Postgres drops every connection; they reconnect.
- **The registry can be unreachable.** A deploy started by hand then uses the
  images already on the host. A registry that answers that an image does not
  exist refuses the deploy.
- **Keep the Caddy data volume.** It holds the certificate, and Let's Encrypt
  limits how often one is issued for a name (`docs/staging.md`).
