import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { useId } from "react";
import { useLocale, useTranslations } from "use-intl";
import type { AdminUser } from "../gen/nommie/v1/admin_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import controls from "../styles/controls.module.css";
import styles from "./rows.module.css";

/** A user as the list shows them. */
export interface Account {
  readonly user: User;
  readonly email: string;
  readonly createdAt: Timestamp | undefined;
}

/** The account an answer gives, or null for one sent with no user. */
export function accountOf(entry: AdminUser): Account | null {
  if (!entry.user) return null;
  return { user: entry.user, email: entry.email, createdAt: entry.createdAt };
}

/**
 * One user: their name with the role's and the viewer's markers, their
 * email, id and joining date, and the button that grants or revokes the
 * admin role. The row takes the focus when "Show more" places it there.
 */
export function UserRow({
  account,
  self,
  disabled,
  onAction,
}: {
  account: Account;
  /** The row is the signed-in user's own. */
  self: boolean;
  disabled: boolean;
  onAction: () => void;
}) {
  const t = useTranslations();
  const locale = useLocale();
  const titleId = useId();
  const { user, email, createdAt } = account;
  const joined = createdAt && timestampDate(createdAt);

  return (
    <article className={styles.row} aria-labelledby={titleId} tabIndex={-1}>
      <div className={styles.user}>
        <div className={styles.details}>
          <div className={styles.who}>
            <h2 className={styles.name} id={titleId}>
              {user.displayName}
            </h2>
            {user.admin && (
              <span className={[styles.marker, styles.admin].join(" ")}>
                {t("admin.users.admin")}
              </span>
            )}
            {self && (
              <span className={[styles.marker, styles.you].join(" ")}>
                {t("table.you")}
              </span>
            )}
          </div>
          <p className={styles.email}>{email}</p>
          <p className={styles.facts}>
            <span>{t("admin.users.id", { id: String(user.id) })}</span>
            {joined && (
              <span>
                {/* A tag places the element: t.rich types a plain argument as text. */}
                {t.rich("admin.users.joined", {
                  date: new Intl.DateTimeFormat(locale, {
                    dateStyle: "medium",
                  }).format(joined),
                  time: (chunks) => (
                    <time dateTime={joined.toISOString()}>{chunks}</time>
                  ),
                })}
              </span>
            )}
          </p>
        </div>
        <button
          type="button"
          className={[controls.quiet, styles.button].join(" ")}
          data-user-id={String(user.id)}
          disabled={self || disabled}
          onClick={onAction}
        >
          {user.admin ? t("admin.revoke.button") : t("admin.grant.button")}
        </button>
      </div>
    </article>
  );
}
