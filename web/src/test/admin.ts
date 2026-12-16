import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import {
  AdminUserSchema,
  AuditAction,
  AuditEntrySchema,
  type AdminUser,
  type AuditEntry,
} from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import { aUser } from "./fakeServer";

/**
 * A user as an admin sees them, with whatever a test does not say filled
 * in: user 2, "Kim", not an admin, kim@example.test, joined at 2026-03-14
 * 09:00 UTC. `createdAtMs` null sends no joining date.
 */
export function anAdminUser(
  fields: {
    readonly id?: bigint;
    readonly displayName?: string;
    readonly admin?: boolean;
    readonly email?: string;
    readonly createdAtMs?: number | null;
  } = {},
): AdminUser {
  const createdAtMs =
    fields.createdAtMs === undefined
      ? Date.UTC(2026, 2, 14, 9, 0)
      : fields.createdAtMs;
  return create(AdminUserSchema, {
    user: aUser({
      id: fields.id ?? 2n,
      displayName: fields.displayName ?? "Kim",
      admin: fields.admin ?? false,
    }),
    email: fields.email ?? "kim@example.test",
    ...(createdAtMs === null
      ? {}
      : { createdAt: timestampFromMs(createdAtMs) }),
  });
}

/**
 * An audit entry, with whatever a test does not say filled in: entry 1,
 * at 2026-06-01 18:30 UTC, Ada (user 1, an admin) granting admin to Kim
 * (user 2). `atMs` null sends no instant; `actor` or `target` null sends
 * no such person. The game's fields are sent only where given.
 */
export function anAuditEntry(
  fields: {
    readonly id?: bigint;
    readonly atMs?: number | null;
    readonly action?: AuditAction;
    readonly actor?: User | null;
    readonly target?: User | null;
    readonly gameId?: bigint;
    readonly gameName?: string;
    readonly gamePhase?: Phase;
  } = {},
): AuditEntry {
  const atMs =
    fields.atMs === undefined ? Date.UTC(2026, 5, 1, 18, 30) : fields.atMs;
  const actor =
    fields.actor === undefined
      ? aUser({ id: 1n, displayName: "Ada", admin: true })
      : fields.actor;
  const target =
    fields.target === undefined
      ? aUser({ id: 2n, displayName: "Kim", admin: true })
      : fields.target;
  return create(AuditEntrySchema, {
    id: fields.id ?? 1n,
    ...(atMs === null ? {} : { at: timestampFromMs(atMs) }),
    action: fields.action ?? AuditAction.GRANT_ADMIN,
    ...(actor === null ? {} : { actor }),
    ...(target === null ? {} : { target }),
    gameId: fields.gameId ?? 0n,
    gameName: fields.gameName ?? "",
    gamePhase: fields.gamePhase ?? Phase.UNSPECIFIED,
  });
}
