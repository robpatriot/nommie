# Hosting Nommie

What a host must provide to run Nommie's stack, and the trust the host and
the stack place in each other. The stack itself is in `docs/deployment.md`;
this file is about the host underneath.

## What the host provides

- **Linux with Docker,** with Swarm on and kept to the host by the
  `docker swarm init` in `docs/deployment.md`. Swarm changes the Docker
  daemon for everything on the host, not only for Nommie.
- **A firewall that drops UDP port 4789 from outside.** Swarm's overlay
  traffic listens on it on every address, whatever `init` is given. Swarm's
  other ports, 2377 and 7946, listen on loopback alone.
- **Addresses free for Swarm's networks.** Every network of the stacks is a
  Swarm overlay, given a /24 from `10.0.0.0/8` unless `docker swarm init`
  is given another pool (`--default-addr-pool <range>`). A host whose own
  networks use part of that range passes a free one. The pool is fixed once
  Swarm is on: changing it means leaving Swarm, which loses the secrets and
  the values.
- **Ports 80 and 443 reach Caddy.** Caddy publishes them in host mode, so it
  sees callers' addresses, which the rate limits key on; the host's network
  must deliver them unchanged. Port 80 only redirects to HTTPS.
- **Outbound connections from the site's address.** Caddy's dynamic DNS
  plugin runs in every public environment, whatever the host, and sets the
  site's record to the address the host's outbound connections come from.
  A host that sends them from any other address has its site pointed there.
- **Outbound HTTPS** to GitHub's container registry (the images), Docker
  Hub (Postgres's image), Let's Encrypt (certificates), Cloudflare (the DNS
  challenge and dynamic DNS) and Google (sign-in).

## What the host is not asked for

- Nothing installed outside Docker: no scheduled job, no service, no tools.
  The deployer and the poller are containers.
- No inbound call to deploy. The poller asks the registry; nothing calls
  the host.
- No dynamic DNS of its own. A host whose public address changes needs
  nothing more: Caddy's dynamic DNS plugin, above, follows it.
- CI holds no credential that can change an environment, and no CI job runs
  on the host or connects to its Docker. The host pulls its own deploys.

## What the host may offer

- **Automatic deploys.** A host that allows them runs the poller. One that
  refuses them runs none, and every deploy is started by hand.
- **SSH.** It lets a deploy be started from another machine, with
  `DOCKER_HOST=ssh://<host>`, and images built elsewhere be copied in when
  the registry cannot serve them (`docs/operator-guide.md`, "Deploy images
  built elsewhere"). Without it, every deploy is started on the host.

## Trust

- **The deployer and the poller are root on the host.** Each holds the Docker
  socket, and whoever can create containers can mount the host's disk. Only
  a host that trusts them should run them.
- **The host's root can read the secrets and the environment's values.**
  Swarm holds both.
