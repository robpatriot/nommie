import { connect, createServer, type Socket } from "node:net";

/**
 * A TCP forwarder between one person's browser and the site, which cuts
 * their network path on demand. It copies bytes both ways and reads none of
 * them. The path is cut here, not by the browser's offline emulation, because
 * that fails new requests while an open stream goes on receiving, which is
 * not what a failing network does.
 */
export interface Forwarder {
  /** The loopback port it listens on. */
  readonly port: number;
  /** How many open connections are silent for good. */
  readonly dead: number;
  /** Silences the connections open now; later ones pass. */
  strand(): void;
  /** Silences every connection, open now or made later. */
  silence(): void;
  /** Closes every connection open now, and each later one when accepted. */
  refuse(): void;
  /** Lets connections made from now on pass. */
  restore(): void;
  /** Closes every connection and the listener. */
  close(): Promise<void>;
}

/** A connection and its onward half. */
interface Pair {
  readonly client: Socket;
  readonly upstream: Socket;
  /**
   * Bytes are dropped in both directions, for good: once bytes have been
   * dropped the TLS stream on it is broken, and no network would carry it
   * again.
   */
  dead: boolean;
}

type Mode = "pass" | "silence" | "refuse";

/** Where the site's proxy listens. */
const SITE_PORT = 8443;
const LOOPBACK = "127.0.0.1";

/** Listens on a free port of 127.0.0.1 and forwards to 127.0.0.1:8443. */
export async function startForwarder(): Promise<Forwarder> {
  const pairs = new Set<Pair>();
  let mode: Mode = "pass";

  const server = createServer((client) => {
    if (mode === "refuse") {
      client.destroy();
      return;
    }
    const upstream = connect(SITE_PORT, LOOPBACK);
    const pair: Pair = { client, upstream, dead: mode === "silence" };
    pairs.add(pair);
    const end = () => {
      client.destroy();
      upstream.destroy();
      pairs.delete(pair);
    };
    // A dead pair's sockets are still read, so that they stay open, and
    // what is read is dropped.
    client.on("data", (chunk) => {
      if (!pair.dead) upstream.write(chunk);
    });
    upstream.on("data", (chunk) => {
      if (!pair.dead) client.write(chunk);
    });
    for (const socket of [client, upstream]) {
      socket.on("close", end);
      socket.on("error", end);
    }
  });

  const silenceAll = () => {
    for (const pair of pairs) pair.dead = true;
  };
  const destroyAll = () => {
    for (const pair of pairs) {
      pair.client.destroy();
      pair.upstream.destroy();
    }
    pairs.clear();
  };

  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, LOOPBACK, () => {
      server.off("error", reject);
      resolve();
    });
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    throw new Error(`the forwarder has no port: ${String(address)}`);
  }

  return {
    port: address.port,
    get dead() {
      let n = 0;
      for (const pair of pairs) if (pair.dead) n++;
      return n;
    },
    strand() {
      silenceAll();
    },
    silence() {
      silenceAll();
      mode = "silence";
    },
    refuse() {
      mode = "refuse";
      destroyAll();
    },
    restore() {
      mode = "pass";
    },
    close() {
      mode = "refuse";
      destroyAll();
      return new Promise((resolve, reject) => {
        server.close((err) => {
          if (err) reject(err);
          else resolve();
        });
      });
    },
  };
}
