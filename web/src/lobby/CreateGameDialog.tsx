import { useNavigate } from "@tanstack/react-router";
import { useId, useRef, useState, type RefObject } from "react";
import { useTranslations } from "use-intl";
import { toApiError, type ApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { useServices } from "../app/services";
import { ModalDialog } from "../dialog/ModalDialog";
import { ErrorDetails } from "../errors/ErrorDetails";
import controls from "../styles/controls.module.css";
import styles from "./CreateGameDialog.module.css";

/**
 * Names a new game, creates it and opens it. The name is sent as typed,
 * empty included: its rules are the server's, which names a game left
 * blank after its host. A refusal is shown here, not as a toast, which
 * would lie behind this modal dialog. While the call is out the dialog
 * cannot be dismissed.
 */
export function CreateGameDialog({
  opener,
  onClose,
}: {
  opener: RefObject<HTMLElement | null>;
  onClose: () => void;
}) {
  const t = useTranslations("lobby.createDialog");
  const { api } = useServices();
  const navigate = useNavigate();
  const titleId = useId();
  const lockHelpId = useId();
  const field = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [locked, setLocked] = useState(false);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  // A second submit may come before the disabled button is drawn.
  const busy = useRef(false);

  const create = async () => {
    if (busy.current) return;
    busy.current = true;
    setCreating(true);
    setError(null);
    try {
      const response = await api.game.createGame({ name, locked });
      await navigate({
        to: "/games/$gameId",
        params: { gameId: String(response.gameId) },
      });
    } catch (reason) {
      const failure = toApiError(reason, newTraceId());
      // Signed out: the session reacts, and says so itself.
      if (failure.code !== "UNAUTHENTICATED") setError(failure);
      busy.current = false;
      setCreating(false);
    }
  };

  return (
    <ModalDialog
      className={styles.dialog}
      labelledBy={titleId}
      initialFocus={field}
      opener={opener}
      onClose={() => {
        if (!busy.current) onClose();
      }}
    >
      <form
        className={styles.content}
        onSubmit={(event) => {
          event.preventDefault();
          void create();
        }}
      >
        <header className={styles.heading}>
          <p className={styles.kicker}>{t("kicker")}</p>
          <h2 className={styles.title} id={titleId}>
            {t("title")}
          </h2>
          <p className={styles.muted}>{t("description")}</p>
        </header>
        <label className={styles.field}>
          <span>{t("name")}</span>
          <input
            ref={field}
            type="text"
            className={styles.input}
            value={name}
            onChange={(event) => {
              setName(event.target.value);
            }}
          />
        </label>
        <p className={styles.helper}>{t("helper")}</p>
        <div className={styles.lock}>
          <label className={styles.check}>
            <input
              type="checkbox"
              checked={locked}
              aria-describedby={lockHelpId}
              onChange={(event) => {
                setLocked(event.target.checked);
              }}
            />
            <span>{t("locked")}</span>
          </label>
          <p id={lockHelpId} className={styles.helper}>
            {t("lockedHelper")}
          </p>
        </div>
        {error && (
          <div role="alert">
            <ErrorDetails error={error} />
          </div>
        )}
        <div className={styles.buttons}>
          <button
            type="button"
            className={controls.quiet}
            disabled={creating}
            onClick={onClose}
          >
            {t("cancel")}
          </button>
          <button type="submit" className={controls.button} disabled={creating}>
            {creating ? t("creating") : t("create")}
          </button>
        </div>
      </form>
    </ModalDialog>
  );
}
