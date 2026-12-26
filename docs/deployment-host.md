# Hosting Nommie

What a host must provide to run Nommie's stack, and the trust the host and
the stack place in each other. The stack itself is in `docs/deployment.md`;
this file is about the host underneath.

## What the host provides

- **Linux with Docker,** with Swarm on and kept to the host by the
  `docker swarm init` in `docs/deployment.md`. Swarm changes the Docker
  daemon for everything on the host, not only for Nommie.
- **An x86_64 processor,** which CI builds the published images for.
- **Security updates,** for the operating system and for Docker, installed
  as they come out. A new Docker or kernel needs a restart, which takes the
  site down for that time.
- **SSH by key alone,** where the host has SSH: `PasswordAuthentication no`
  and `KbdInteractiveAuthentication no` in its configuration, which
  `sudo sshd -T | grep -i authentication` shows as they are in effect, and
  no `Match` block, which that command leaves out, turning either back on. An
  account that can use Docker is root on the host, so every such account's
  key is guarded as root's.
- **A firewall that drops UDP port 4789 from outside,** the one port that
  needs it ("Ports", below).
- **`"no-new-privileges": true` in Docker's `daemon.json`.** Swarm cannot
  set it for a service, and it stops a process gaining rights it did not
  start with. There it is the default of every container on the host,
  Nommie's or not. The backend, Caddy, Postgres, the migration and the
  publish step have run with it on; the poller and monitoring's services
  have not been tried with it.
- **4 GB of memory for the stacks.** It covers the main stack's limits
  (`docs/deployment.md`, "What a container may do") with one backend, a second
  one while a deploy replaces it, and monitoring's. A host with less can run
  out before any service reaches its own limit. Each further backend adds its
  limit.
- **Addresses free for Swarm's networks.** Every network of the stacks is a
  Swarm overlay, given a /24 from `10.0.0.0/8` unless `docker swarm init`
  is given another pool (`--default-addr-pool <range>`). A host whose own
  networks use part of that range passes a free one. The pool is fixed once
  Swarm is on: changing it means leaving Swarm, which loses the secrets and
  the values.
- **Ports 80 and 443 reach Caddy.** Caddy publishes them in host mode, so it
  sees callers' addresses, which the rate limits key on; the host's network
  must deliver them unchanged, so a router forwards the ports rather than
  proxying them. "Setting up" in `docs/operator-guide.md` checks it. Port 80
  only redirects to HTTPS.
- **Outbound connections from the site's address, or a record set by
  hand.** With `SITE_DNS_RECORD=dynamic`, Caddy's dynamic DNS plugin sets
  the site's record to the address the host's outbound connections come
  from, so a host that sends them from any other address has its site
  pointed there. With `manual`, the plugin changes nothing and the record
  at Cloudflare is set by hand, for a host whose address is fixed or whose
  outbound connections leave from another one.
- **A weekly job that deletes old images.** Docker keeps every image a
  deploy pulls, on the disk Postgres writes to, and nothing in the stacks
  deletes them. The job is set up in
  `docs/operator-guide.md`, "Delete old images each week".
- **Outbound HTTPS** to GitHub's container registry (the images, from
  `ghcr.io` and `pkg-containers.githubusercontent.com`), Docker Hub
  (Postgres's image), Let's Encrypt (certificates), Cloudflare (the DNS
  challenge and dynamic DNS) and Google (sign-in).

## Ports

What Docker and the stacks could open on the host, each with what covers
it. Only 4789 needs the firewall.

- **80 and 443, on TCP:** Caddy's.
  - *Covered:* open on purpose, the site itself.
- **UDP 443:** HTTP/3.
  - *Covered:* Caddy serves no HTTP/3, and no stack publishes the port.
- **4789/udp:** Swarm's overlay traffic (VXLAN). It listens on every
  address, whatever `docker swarm init` is given.
  - *Covered:* the firewall drops it from outside. It is an ordinary
    socket, so a host firewall such as `ufw` or `firewalld` does.
- **2377/tcp, and 7946 on TCP and UDP:** Swarm's management and its
  nodes' gossip.
  - *Covered:* they listen on loopback alone, as the `init` asks.
- **IP protocol 50 (ESP):** the traffic of encrypted overlay networks.
  - *Covered:* no stack's network is encrypted, so Swarm sends and
    accepts none.
- **Docker's API:** Docker's own, not Nommie's, which needs no remote
  API. A daemon set to listen on TCP gives root on the host to whoever
  reaches it. A deploy from another machine reaches the socket over SSH
  ("What the host may offer", below).
  - *Covered:* Docker keeps it on its Unix socket unless told otherwise.
    To check, `sudo ss -ltnp | grep dockerd` shows what the daemon listens
    on over TCP: Swarm's 2377 and 7946 on `127.0.0.1`, and nothing on 2375
    or 2376, the API's usual ports.

A public environment's stacks publish no other port.

A port a container publishes is not covered by a firewall such as `ufw`:
Docker's own rules let its traffic in before `ufw`'s are read, so the port
is open whatever `ufw status` says. Publish only what may be reached from
outside, and close anything else in front of the host, at the router or the
provider's firewall, or in Docker's `DOCKER-USER` chain. Check from another
machine, not from the host.

## What the host is not asked for

- Nothing else installed outside Docker: no service, no tools. The deployer
  and the poller are containers.
- No inbound call to deploy. The poller asks the registry; nothing calls
  the host.
- No dynamic DNS of its own. A host whose public address changes needs
  nothing more with `SITE_DNS_RECORD=dynamic`: Caddy's dynamic DNS plugin,
  above, follows it.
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
