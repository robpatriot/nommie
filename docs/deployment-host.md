# Hosting Nommie

What a host must provide to run Nommie's stack, and the trust the host and
the stack place in each other. The stack itself is in `docs/deployment.md`;
this file is about the host underneath, and
ends with the jobs set up on it.

## What the host provides

- **Linux with Docker,** with Swarm on and kept to the host by the
  `docker swarm init` of "Setting up" in `docs/operator-guide.md`. Swarm changes the Docker
  daemon for everything on the host, not only for Nommie.
- **Docker 28 or later,** where monitoring runs: an earlier one lets machines
  on the same network reach a port published on loopback, which is Grafana's
  only guard.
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
- **`"no-new-privileges": true` in Docker's `daemon.json`,** since Swarm
  cannot set it for a service. It applies to every container on the host. The backend, Caddy, Postgres, the migration and the
  publish step have run with it on; the poller and monitoring's services
  have not been tried with it.
- **4.5 GB of memory for the stacks.** It covers the main stack's limits
  (set in the stack files under `deploy/`) with one backend, a second
  one while a deploy replaces it, and monitoring's. A host with less can run
  out before any service reaches its own limit. Each further backend, set
  with `SITE_BACKENDS`, adds its limit.
- **Addresses free for Swarm's networks.** Every network of the site's stacks is a
  Swarm overlay, given a /24 from `10.0.0.0/8` unless `docker swarm init`
  is given another pool (`--default-addr-pool <range>`). A host whose own
  networks use part of that range passes a free one. The pool is fixed once
  Swarm is on: changing it means leaving Swarm, which loses the secrets and
  the values. Monitoring's three networks are ordinary bridges, from Docker's
  own pool (`default-address-pools` in `daemon.json`).
- **Ports 80 and 443 reach Caddy.** Caddy publishes them in host mode, so it
  sees callers' addresses, which the rate limits key on; the host's network
  must deliver them unchanged, so a router forwards the ports rather than
  proxying them. "Setting up" in `docs/operator-guide.md` checks it. Port 80
  only redirects to HTTPS.
- **Outbound connections from the site's address,** or
  `SITE_DNS_RECORD=manual`. With `dynamic`, Caddy sets the site's record to
  the address the host's outbound connections come from.
- **A weekly job that deletes old images.** Docker keeps every image a
  deploy pulls, on the disk Postgres writes to, and nothing in the stacks
  deletes them ("Delete old images each week", below).
- **A nightly backup to a USB stick.** The database's only other copy is the
  volume on the host's disk ("Back up the database each night", below). The
  stick stays plugged in, so whatever destroys or takes the whole machine
  takes the backups too: that risk is accepted.
- **Outbound HTTPS** to GitHub's container registry (the images, from
  `ghcr.io` and `pkg-containers.githubusercontent.com`), Docker Hub
  (Postgres's image), Let's Encrypt (certificates), Cloudflare (the DNS
  challenge and dynamic DNS) and Google (sign-in).

## Ports

What Docker and the stacks could open on the host, each with what covers
it. Only 4789 needs the firewall.

- **80 and 443, on TCP:** Caddy's.
  - *Covered:* open on purpose, the site itself.
- **4789/udp:** Swarm's overlay traffic (VXLAN). It listens on every
  address, whatever `docker swarm init` is given.
  - *Covered:* the firewall drops it from outside. It is an ordinary
    socket, so a host firewall such as `ufw` or `firewalld` does.
- **2377/tcp, and 7946 on TCP and UDP:** Swarm's management and its
  nodes' gossip.
  - *Covered:* they listen on loopback alone, as the `init` asks.
- **Docker's API:** Docker's own, not Nommie's, which needs no remote
  API. A daemon set to listen on TCP gives root on the host to whoever
  reaches it. A deploy from another machine reaches the socket over SSH,
  with `DOCKER_HOST=ssh://<host>`.
  - *Covered:* Docker keeps it on its Unix socket unless told otherwise.
    To check, `sudo ss -ltnp | grep dockerd` shows what the daemon listens
    on over TCP: Swarm's 2377 and 7946 on `127.0.0.1`, and nothing on 2375
    or 2376, the API's usual ports.

- **3001, 3002 or 3003, on TCP:** Grafana's, where monitoring runs
  (`docs/monitoring.md`). It has no sign-in.
  - *Covered:* it is published on loopback alone. SSH is the way in from
    another machine.

A public environment publishes no other port.

A port a container publishes is not covered by a firewall such as `ufw`:
Docker's own rules let its traffic in before `ufw`'s are read, so the port
is open whatever `ufw status` says. Publish only what may be reached from
outside, and close anything else in front of the host, at the router or the
provider's firewall, or in Docker's `DOCKER-USER` chain. Check from another
machine, not from the host.

Nothing else is installed on the host but the two jobs above and `age`, which
encrypts the backups. The host pulls its own deploys: nothing calls it, and
CI holds no credential that can change an environment.

## Trust

- **The deployer and the poller are root on the host.** Each holds the Docker
  socket, and whoever can create containers can mount the host's disk. Only
  a host that trusts them should run them.
- **The host's root can read the secrets and the environment's values.**
  Swarm holds both.

## Setting up the host's jobs

Once for each host, after the site's first deploy: both jobs fail or do
nothing without it. `docs/operator-guide.md`, "Setting up", comes first. The
examples use `staging`; another environment is named in its place, in the
script and the jobs too.

### Back up the database each night

The dump holds people's email addresses, so it is encrypted to a public key.
The host holds that key alone: it can make a backup and cannot read one.

1. Install `age`, from the distribution's packages (`sudo apt install age`
   on Debian or Ubuntu), and make the key pair:

   ```
   age-keygen
   ```

   Keep all it prints in a password manager, off this host: without the
   `AGE-SECRET-KEY-` line no backup can be read. Then clear the terminal, and
   store the public key, which starts `age1`:

   ```
   echo '<the public key>' | sudo tee /etc/nommie-backup.pub
   ```
2. Format the stick, which erases it. `lsblk` names its partition: check the
   size, since the wrong name erases another disk.

   ```
   lsblk -o NAME,SIZE,MODEL,LABEL,MOUNTPOINTS
   sudo mkfs.ext4 -L nommie-backup /dev/<the stick's partition>
   ```
3. Mount it, now and at each start. With `nofail` the host starts without it:

   ```
   sudo mkdir -p /mnt/nommie-backup
   echo 'LABEL=nommie-backup /mnt/nommie-backup ext4 nofail,noatime 0 2' | sudo tee -a /etc/fstab
   sudo systemctl daemon-reload
   sudo mount /mnt/nommie-backup
   sudo chmod 700 /mnt/nommie-backup
   ```
4. Write the script. It fails when no stick is mounted, rather than fill a
   folder on the host's own disk, and deletes all but the newest 30 dumps
   only after a new one has been read back:

   ```
   sudo tee /usr/local/sbin/nommie-backup >/dev/null <<'EOF'
   #!/bin/bash
   set -euo pipefail
   umask 077
   stick=/mnt/nommie-backup
   fail() { echo "nommie-backup: $*" >&2; exit 1; }

   mountpoint -q "$stick" || fail "no stick is mounted at $stick"
   postgres=$(docker ps -q --filter name=nommie-staging_postgres --filter health=healthy)
   [ -n "$postgres" ] || fail "Postgres is not running"

   partial=$stick/partial
   written=$(docker exec "$postgres" pg_dump -U nommie -d nommie --format=custom |
     age -R /etc/nommie-backup.pub | tee "$partial" | sha256sum)
   sync "$partial"
   # Read from the stick itself, not from the copy in memory.
   read_back=$(dd if="$partial" iflag=direct bs=1M status=none | sha256sum)
   [ "$written" = "$read_back" ] || fail "the stick does not hold what was written"

   dump=$stick/nommie-staging-$(date -u +%Y%m%dT%H%M%SZ).dump.age
   mv "$partial" "$dump"
   sync "$stick"
   printf '%s\n' "$stick"/nommie-staging-*.dump.age | head -n -30 | xargs -r rm --
   echo "nommie-backup: wrote $dump"
   EOF
   sudo chmod 755 /usr/local/sbin/nommie-backup
   ```
5. Write the job and its timer. A run missed while the host was off is made
   when it is next on:

   ```
   sudo tee /etc/systemd/system/nommie-backup.service >/dev/null <<'EOF'
   [Unit]
   Description=Back up the Nommie database
   Requires=docker.service
   After=docker.service
   RequiresMountsFor=/mnt/nommie-backup

   [Service]
   Type=oneshot
   TimeoutStartSec=1h
   ExecStart=/usr/local/sbin/nommie-backup
   EOF
   sudo tee /etc/systemd/system/nommie-backup.timer >/dev/null <<'EOF'
   [Unit]
   Description=Back up the Nommie database each night

   [Timer]
   OnCalendar=daily
   Persistent=true

   [Install]
   WantedBy=timers.target
   EOF
   ```
6. Turn the timer on, and make the first backup:

   ```
   sudo systemctl daemon-reload
   sudo systemctl enable --now nommie-backup.timer
   sudo systemctl start nommie-backup.service
   ```

Done when `journalctl -u nommie-backup` ends with `wrote` and the dump's
name, and a trial of "Restore a backup" in `docs/operator-guide.md` loads it.
Then restart the host, and look the next day: `findmnt /mnt/nommie-backup`
shows the stick mounted, `systemctl list-timers nommie-backup.timer` shows
under `LAST` that the timer ran by itself, and there is a new dump from that
time.

Nothing reports a backup that fails. Look now and then:
`systemctl status nommie-backup` shows the last run, and
`sudo ls -l /mnt/nommie-backup` the dumps. Before a deploy that might go
wrong, make one by hand with the last command of step 6.

### Delete old images each week

The job deletes from the host the published
Nommie images built more than 30 days ago and before the deployer last
deployed; the registry keeps them. Never set it up on the development machine.

A rollback to a version whose images are gone pulls them again. Old images
of Postgres and monitoring are left alone.

1. Write the job:

   ```
   sudo tee /etc/systemd/system/nommie-prune-images.service >/dev/null <<'EOF'
   [Unit]
   Description=Delete old Nommie images
   Requires=docker.service
   After=docker.service

   [Service]
   Type=oneshot
   ExecStart=-/bin/sh -c 'docker image ls --filter "reference=ghcr.io/robpatriot/nommie-*" --filter before=nommie-deployer:staging --filter until=720h --format "{{.Repository}}:{{.Tag}}" | xargs -r docker image rm'
   EOF
   ```

   Docker refuses to delete an image a container uses. The `-` before the
   command keeps such a refusal from failing the job.
2. Write its timer. A run missed while the host was off is made when it is
   next on:

   ```
   sudo tee /etc/systemd/system/nommie-prune-images.timer >/dev/null <<'EOF'
   [Unit]
   Description=Delete old Nommie images each week

   [Timer]
   OnCalendar=weekly
   Persistent=true

   [Install]
   WantedBy=timers.target
   EOF
   ```
3. Turn the timer on, and run the job once:

   ```
   sudo systemctl daemon-reload
   sudo systemctl enable --now nommie-prune-images.timer
   sudo systemctl start nommie-prune-images.service
   ```

Done when `systemctl list-timers nommie-prune-images.timer` names the next
run, and `journalctl -u nommie-prune-images` shows no error but `conflict:
unable to delete`, which is an image in use. On a new host there is nothing
to delete yet.
