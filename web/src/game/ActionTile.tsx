import { useId, type ComponentPropsWithRef, type ReactNode } from "react";
import styles from "./ActionTile.module.css";

/**
 * What a tile does, which sets its icon and its colours: sharing tints with
 * the accent on hover, leaving with the danger colour, and deleting carries
 * the danger colour even at rest, since it cannot be undone.
 */
export type TileKind = "share" | "rename" | "leave" | "delete";

/**
 * A quick action in a game room: a small heading over the action's name,
 * with its icon on the right. The button is named by its label alone, as
 * the heading mostly restates it; deleting's heading is a warning instead,
 * so it describes that button.
 */
export function ActionTile({
  kind,
  kicker,
  label,
  ...button
}: {
  kind: TileKind;
  kicker: string;
  label: string;
} & Omit<ComponentPropsWithRef<"button">, "className" | "children" | "type">) {
  const kickerId = useId();
  return (
    <button
      type="button"
      className={styles[kind]}
      aria-describedby={kind === "delete" ? kickerId : undefined}
      {...button}
    >
      <span className={styles.text}>
        <span id={kickerId} className={styles.kicker} aria-hidden="true">
          {kicker}
        </span>
        <span className={styles.label}>{label}</span>
      </span>
      <span className={styles.icon}>
        <ActionIcon kind={kind} />
      </span>
    </button>
  );
}

/** An action's icon alone, sized by its container and hidden from screen readers. */
export function ActionIcon({ kind }: { kind: TileKind }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {ICONS[kind]}
    </svg>
  );
}

const ICONS: Record<TileKind, ReactNode> = {
  share: (
    <>
      <path d="M18 13v6a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />
      <path d="M15 3h6v6" />
      <path d="m10 14 11-11" />
    </>
  ),
  rename: (
    <>
      <path d="M12 20h9" />
      <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" />
    </>
  ),
  leave: (
    <>
      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
      <polyline points="16 17 21 12 16 7" />
      <line x1="21" x2="9" y1="12" y2="12" />
    </>
  ),
  delete: (
    <>
      <path d="M3 6h18" />
      <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6" />
      <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
      <line x1="10" x2="10" y1="11" y2="17" />
      <line x1="14" x2="14" y1="11" y2="17" />
    </>
  ),
};
